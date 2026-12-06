package main

import (
	"errors"
	"fmt"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"strings"
	"time"
	"unicode/utf8"
)

const proposalPreviewLines = 120

var errProposalRequiresMarkdown = errors.New("proposals require a Markdown document")

type proposalAction int

const (
	proposalReplace proposalAction = iota
	proposalInsert
	proposalRegenerate
	proposalReject
	proposalDiscard
	proposalStop
	proposalConfirmExport
	proposalCancelExport
	proposalActionCount
)

var (
	proposalButtons          = controlTree.Sub(page, controlTree.Name("proposal-buttons"))
	proposalHunkButtons      = controlTree.Sub(page, controlTree.Name("proposal-hunk-buttons"))
	proposalHunkAcceptNowIDs = controlTree.Sub(page, controlTree.Name("proposal-hunk-accept-now"))
	proposalHunkRejectNowIDs = controlTree.Sub(page, controlTree.Name("proposal-hunk-reject-now"))
	exportPathID             = controlTree.ID(page, "export-proposal-path")
)

type proposalReview struct {
	providerLabel     string
	startedAt         time.Time
	stage             aiclient.StreamStage
	reasoning         string
	followDelta       bool
	key               int
	cancel            func()
	diff              []editproposal.DiffLine
	truncated         bool
	conflict          bool
	scroll            float32
	returnTo          gfx.ID
	hasDelta          bool
	customStageText   string
	validationWarning string
	hunks             []editproposal.Hunk
	hunkSourceText    string
}

func (review *proposalReview) ensureHunks(proposal editproposal.Proposal) {
	if proposal.OriginalText == "" || review.hunkSourceText == proposal.ProposedText {
		return
	}
	review.hunkSourceText = proposal.ProposedText
	review.hunks = editproposal.BuildHunks(proposal.OriginalText, proposal.ProposedText)
}

func (review *proposalReview) hunkCounts() (accepted, total int) {
	total = len(review.hunks)
	for _, h := range review.hunks {
		if h.Decision == editproposal.HunkAccepted {
			accepted++
		}
	}
	return accepted, total
}

func (review *proposalReview) unchanged(proposal editproposal.Proposal) bool {
	return proposal.Status == editproposal.StatusPending && !review.conflict && len(review.diff) == 0 && proposal.OriginalText == proposal.ProposedText
}

func (review *proposalReview) buttonID(action proposalAction) gfx.ID {
	return proposalButtons.At(review.key*int(proposalActionCount) + int(action))
}

type exportReview struct {
	proposalReview
	request editproposal.ExportRequest
	confirm func(editproposal.ExportRequest) error
	cancel  func(editproposal.ExportRequest)
}

type proposalManager struct {
	queue     editproposal.Queue
	reviews   map[string]*proposalReview
	exports   map[int]*exportReview
	nextKey   int
	onRemove  func(string)
	rect      ui.Rect
	maxScroll float32
}

func (manager *proposalManager) newReview() proposalReview {
	manager.nextKey++
	return proposalReview{key: manager.nextKey}
}

func (manager *proposalManager) removeReview(id string) {
	review := manager.reviews[id]
	delete(manager.reviews, id)
	if manager.onRemove != nil {
		manager.onRemove(id)
	}
	if review != nil && review.cancel != nil {
		review.cancel()
	}
}

func (manager *proposalManager) expireDocument(docID int) {
	manager.endDocument(docID, editproposal.StatusExpired)
}

func (manager *proposalManager) endDocument(docID int, status editproposal.Status) {
	for proposal, ok := manager.queue.Active(docID); ok; proposal, ok = manager.queue.Active(docID) {
		manager.queue.Finish(proposal.ID, status)
		manager.removeReview(proposal.ID)
	}
	manager.finishExport(docID, status)
}

func (manager *proposalManager) shutdown() {
	for id := range manager.reviews {
		manager.queue.Finish(id, editproposal.StatusCancelled)
		manager.removeReview(id)
	}
	for docID := range manager.exports {
		manager.finishExport(docID, editproposal.StatusCancelled)
	}
}

func (state *model) proposalDocumentError(docID int, generation uint64, path string) error {
	current := state.session.Current()
	if current == nil || current.ID != docID || current.Path != path || state.documentGeneration(current) != generation {
		return editproposal.ErrStaleDocument
	}
	if current.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if current.Kind != workspace.MarkdownKind {
		return errProposalRequiresMarkdown
	}
	if state.documentComposing(current) || !state.pendingCompositionFocus().IsZero() {
		return session.ErrCompositionPending
	}
	return nil
}

func (state *model) enqueueEditProposal(proposal editproposal.Proposal, cancel func()) error {
	if err := state.proposalDocumentError(proposal.DocumentID, proposal.Generation, proposal.Path); err != nil {
		return err
	}
	committed := state.session.Current().Editor.CommittedString()
	if err := editproposal.ValidateRange(committed, proposal.Start, proposal.End); err != nil {
		return err
	}
	if editproposal.ComputeHash(committed) != proposal.BaseHash || committed[proposal.Start:proposal.End] != proposal.OriginalText {
		return editproposal.ErrStaleDocument
	}
	if !utf8.ValidString(proposal.ProposedText) || strings.IndexByte(proposal.ProposedText, 0) >= 0 {
		return workspace.ErrReadOnlyEncoding
	}
	manager := &state.proposals
	prior := manager.queue.StreamingID(proposal.DocumentID)
	if err := manager.queue.Enqueue(proposal); err != nil {
		return err
	}
	if manager.reviews == nil {
		manager.reviews = make(map[string]*proposalReview)
	}
	review := manager.newReview()
	review.cancel = cancel
	if proposal.Status == editproposal.StatusStreaming {
		endStream := state.beginAIStream()
		review.cancel = func() {
			if cancel != nil {
				cancel()
			}
			endStream()
		}
	}
	if proposal.Status == editproposal.StatusPending {
		review.diff, review.truncated = editproposal.BuildLineDiff(proposal.OriginalText, proposal.ProposedText, proposalPreviewLines)
		review.ensureHunks(proposal)
	}
	manager.reviews[proposal.ID] = &review
	if prior != "" && proposal.Status == editproposal.StatusStreaming {
		manager.removeReview(prior)
	}
	state.invalidator.Invalidate()
	return nil
}

func (state *model) proposalStatus(id string) editproposal.Status {
	state.syncDocumentGenerations()
	return state.proposals.queue.Status(id)
}

func (state *model) appendProposalDelta(id, delta string) bool {
	state.syncDocumentGenerations()
	if strings.ContainsRune(delta, 0) || !utf8.ValidString(delta) {
		return false
	}
	if !state.proposals.queue.AppendDelta(id, delta) {
		return false
	}
	review := state.proposals.reviews[id]
	if review == nil {
		return false
	}
	review.hasDelta = true
	review.followDelta = true
	state.invalidator.Invalidate()
	return true
}

func (state *model) resetProposalDelta(id string) bool {
	state.syncDocumentGenerations()
	if !state.proposals.queue.ResetDelta(id) {
		return false
	}
	review := state.proposals.reviews[id]
	if review == nil {
		return false
	}
	review.hasDelta = false
	review.followDelta = false
	review.validationWarning = ""
	review.hunks = nil
	review.hunkSourceText = ""
	state.invalidator.Invalidate()
	return true
}

func (state *model) finishProposalStream(id string) bool {
	state.syncDocumentGenerations()
	proposal, ok := state.proposals.queue.MarkPending(id)
	if !ok {
		return false
	}
	review := state.proposals.reviews[id]
	if review == nil {
		return false
	}
	review.diff, review.truncated = editproposal.BuildLineDiff(proposal.OriginalText, proposal.ProposedText, proposalPreviewLines)
	review.hunkSourceText = ""
	review.ensureHunks(proposal)
	review.scroll = 0
	if review.cancel != nil {
		review.cancel()
		review.cancel = nil
	}
	state.invalidator.Invalidate()
	return true
}

func (state *model) currentProposal() (editproposal.Proposal, *proposalReview) {
	current := state.session.Current()
	if current == nil {
		return editproposal.Proposal{}, nil
	}
	if identity, tracked := state.runtime.docIdentities[current.ID]; tracked && identity != (documentIdentity{current, current.Editor, current.Path}) {
		state.syncDocumentGenerations()
	}
	if proposal, ok := state.proposals.queue.Active(current.ID); ok {
		return proposal, state.proposals.reviews[proposal.ID]
	}
	return editproposal.Proposal{}, nil
}

func (state *model) finishEditProposal(proposal editproposal.Proposal, status editproposal.Status) {
	if state.proposals.queue.Finish(proposal.ID, status) {
		state.proposals.removeReview(proposal.ID)
		state.invalidator.Invalidate()
	}
}

func (state *model) applyEditProposal(mode editproposal.ApplyMode) bool {
	proposal, review := state.currentProposal()
	if proposal.Status != editproposal.StatusPending || review != nil && review.conflict {
		return false
	}
	if err := state.proposalDocumentError(proposal.DocumentID, proposal.Generation, proposal.Path); err != nil {
		state.showToast(err.Error(), err.Error())
		return false
	}
	current := state.session.Current()
	if !state.prepareDocumentNavigation() {
		return false
	}
	committed := current.Editor.CommittedString()
	if err := editproposal.ValidateRange(committed, proposal.Start, proposal.End); err != nil ||
		editproposal.ComputeHash(committed) != proposal.BaseHash || committed[proposal.Start:proposal.End] != proposal.OriginalText {
		if review != nil {
			review.conflict = true
		}
		state.invalidator.Invalidate()
		return false
	}
	if mode == editproposal.ModeReplace && review != nil && proposal.OriginalText != "" {
		review.ensureHunks(proposal)
		if len(review.hunks) > 1 {
			accepted, _ := review.hunkCounts()
			if accepted == 0 {
				return false
			}
			if accepted < len(review.hunks) {
				proposal.ProposedText = editproposal.ApplyHunks(proposal.OriginalText, review.hunks, current.Newline())
			}
		}
	}
	start, end, normalizedReplacement, err := editproposal.TargetRange(committed, proposal, mode, current.Newline())
	if err != nil {
		state.showToast(err.Error(), err.Error())
		return false
	}
	if normalizedReplacement == committed[start:end] {
		state.finishEditProposal(proposal, editproposal.StatusAccepted)
		state.showToast("文档无需更改", "No document changes needed")
		return true
	}
	if !utf8.ValidString(normalizedReplacement) || strings.IndexByte(normalizedReplacement, 0) >= 0 ||
		!current.HasBOM() && start == 0 && (strings.HasPrefix(normalizedReplacement, "\ufeff") || normalizedReplacement == "" && strings.HasPrefix(committed[end:], "\ufeff")) {
		state.showToast("更改包含无法无损保存的字符", "The change contains characters that cannot be saved losslessly")
		return false
	}
	nextLen := len(committed) - (end - start) + len(normalizedReplacement)
	if !current.FitsSavedSize(nextLen) {
		state.showToast("更改超出文档大小限制", "Change exceeds the document size limit")
		return false
	}
	beforeSel := current.Editor.Selection()
	if current.Editor.Caret() == beforeSel.Start {
		beforeSel.Start, beforeSel.End = beforeSel.End, beforeSel.Start
	}
	afterRune := utf8.RuneCountInString(committed[:start]) + utf8.RuneCountInString(normalizedReplacement)
	afterSel := text.Range{Start: afterRune, End: afterRune}
	if err := current.EditRange(start, end, normalizedReplacement, session.RangeEditSelection{Before: beforeSel, After: afterSel}); err != nil {
		state.showToast(err.Error(), err.Error())
		return false
	}
	state.deactivateRenderedView(current)
	state.finishEditProposal(proposal, editproposal.StatusAccepted)
	if primaryModifier() == gfx.ModifierMeta {
		state.showToast("已应用更改（⌘Z 可撤销）", "Change applied (⌘Z to undo)")
	} else {
		state.showToast("已应用更改（Ctrl+Z 可撤销）", "Change applied (Ctrl+Z to undo)")
	}
	return true
}

func (state *model) queueExportRequest(request editproposal.ExportRequest, confirm func(editproposal.ExportRequest) error, cancel func(editproposal.ExportRequest)) error {
	if err := state.proposalDocumentError(request.DocumentID, request.Generation, request.Path); err != nil {
		return err
	}
	manager := &state.proposals
	if manager.exports[request.DocumentID] != nil {
		return editproposal.ErrQueueFull
	}
	if manager.exports == nil {
		manager.exports = make(map[int]*exportReview)
	}
	request.Status = editproposal.StatusPending
	manager.exports[request.DocumentID] = &exportReview{proposalReview: manager.newReview(), request: request, confirm: confirm, cancel: cancel}
	state.invalidator.Invalidate()
	return nil
}

func (manager *proposalManager) finishExport(docID int, status editproposal.Status) {
	if review := manager.exports[docID]; review != nil {
		delete(manager.exports, docID)
		review.request.Status = status
		if status != editproposal.StatusAccepted && review.cancel != nil {
			review.cancel(review.request)
		}
	}
}

func (state *model) currentExportReview() *exportReview {
	if current := state.session.Current(); current != nil {
		return state.proposals.exports[current.ID]
	}
	return nil
}

func (state *model) stageProposalHunkImmediate(hunkIndex int, accept bool) bool {
	proposal, review := state.currentProposal()
	if proposal.Status != editproposal.StatusPending || proposal.Mode != editproposal.ModeReplace || review == nil || review.conflict || proposal.OriginalText == "" {
		return false
	}
	review.ensureHunks(proposal)
	if hunkIndex < 0 || hunkIndex >= len(review.hunks) {
		return false
	}
	if err := state.proposalDocumentError(proposal.DocumentID, proposal.Generation, proposal.Path); err != nil {
		state.showToast(err.Error(), err.Error())
		return false
	}
	current := state.session.Current()
	if !state.prepareDocumentNavigation() {
		return false
	}
	committed := current.Editor.CommittedString()
	if err := editproposal.ValidateRange(committed, proposal.Start, proposal.End); err != nil ||
		editproposal.ComputeHash(committed) != proposal.BaseHash || committed[proposal.Start:proposal.End] != proposal.OriginalText {
		review.conflict = true
		state.invalidator.Invalidate()
		return false
	}
	nl := current.Newline()
	newBefore, newAfter := editproposal.StageSingleHunk(proposal.OriginalText, review.hunks, hunkIndex, accept, nl)
	if accept && newBefore != proposal.OriginalText {
		beforeSel := current.Editor.Selection()
		afterRune := utf8.RuneCountInString(committed[:proposal.Start]) + utf8.RuneCountInString(newBefore)
		afterSel := text.Range{Start: afterRune, End: afterRune}
		if err := current.EditRange(proposal.Start, proposal.End, newBefore, session.RangeEditSelection{Before: beforeSel, After: afterSel}); err != nil {
			state.showToast(err.Error(), err.Error())
			return false
		}
		state.deactivateRenderedView(current)
		state.syncDocumentGenerations()
	}
	if newAfter == newBefore {
		status := editproposal.StatusAccepted
		if !accept && newBefore == proposal.OriginalText {
			status = editproposal.StatusRejected
		}
		state.finishEditProposal(proposal, status)
		if accept {
			state.showToast("已完成全部分段审阅", "All diff hunks reviewed")
		}
		return true
	}
	newCommitted := current.Editor.CommittedString()
	newGen := state.documentGeneration(current)
	newHash := editproposal.ComputeHash(newCommitted)
	updated, ok := state.proposals.queue.UpdateProposal(proposal.ID, func(p *editproposal.Proposal) {
		p.Generation = newGen
		p.BaseHash = newHash
		p.End = p.Start + len(newBefore)
		p.OriginalText = newBefore
		p.ProposedText = newAfter
	})
	if !ok {
		return false
	}
	review.diff, review.truncated = editproposal.BuildLineDiff(updated.OriginalText, updated.ProposedText, proposalPreviewLines)
	review.hunkSourceText = ""
	review.ensureHunks(updated)
	state.invalidator.Invalidate()
	return true
}

func (state *model) proposalCardVisible() bool {
	if state.settingsOpen || state.palette.query != nil || state.session.Pending() != nil || state.updates.prompt ||
		state.media.manager.open || state.persistence.diskWatch.confirm != nil || state.media.imageInspector.open || state.tree.fileAction == fileActionTrashConfirm || state.quickCapture.open {
		return false
	}
	_, review := state.currentProposal()
	return review != nil || state.currentExportReview() != nil
}

type proposalButton struct {
	action   proposalAction
	label    string
	variant  buttonVariant
	disabled bool
}

func (state *model) editProposalButtons(proposal editproposal.Proposal, review *proposalReview) []proposalButton {
	switch {
	case review.conflict:
		return []proposalButton{{proposalDiscard, state.local("丢弃提案", "Discard proposal"), btnDangerSubtle, false}}
	case proposal.Status == editproposal.StatusStreaming:
		return []proposalButton{{proposalStop, state.local("停止生成", "Stop generating"), btnSecondary, false}}
	default:
		unchanged := review.unchanged(proposal)
		reject := state.local("拒绝", "Reject")
		if unchanged {
			reject = state.local("关闭", "Close")
		}
		buttons := []proposalButton{{proposalReject, reject, btnGhost, false}}
		if _, canReplay := state.ai.replay[proposal.ID]; proposal.Source == editproposal.SourceAI && state.ai.aiEnabled() && canReplay {
			buttons = append(buttons, proposalButton{proposalRegenerate, state.local("重新生成", "Regenerate"), btnSecondary, false})
		}
		if unchanged {
			return buttons
		}
		if proposal.Mode == editproposal.ModeInsertAfter && (proposal.Source == editproposal.SourceAI || proposal.Source == editproposal.SourceMCPResource) {
			return append(buttons, proposalButton{proposalInsert, state.local("确认插入", "Confirm insertion"), btnPrimary, false})
		}
		if proposal.OriginalText != "" {
			buttons = append(buttons, proposalButton{proposalInsert, state.local("插入下方", "Insert below"), btnSecondary, false})
		}
		replaceLabel := state.local("接受替换", "Accept replacement")
		replaceDisabled := false
		review.ensureHunks(proposal)
		if accepted, total := review.hunkCounts(); total > 1 {
			replaceLabel = state.local(fmt.Sprintf("应用已选 (%d/%d)", accepted, total), fmt.Sprintf("Apply Selected (%d/%d)", accepted, total))
			replaceDisabled = accepted == 0
		}
		return append(buttons, proposalButton{proposalReplace, replaceLabel, btnPrimary, replaceDisabled})
	}
}

func (state *model) exportProposalButtons() []proposalButton {
	return []proposalButton{
		{action: proposalCancelExport, label: state.local("取消", "Cancel"), variant: btnGhost},
		{action: proposalConfirmExport, label: state.local("确认导出", "Confirm export"), variant: btnPrimary},
	}
}

func (state *model) runProposalAction(action proposalAction, proposal editproposal.Proposal, export *exportReview) bool {
	switch action {
	case proposalReplace:
		return state.applyEditProposal(editproposal.ModeReplace)
	case proposalInsert:
		return state.applyEditProposal(editproposal.ModeInsertAfter)
	case proposalRegenerate:
		return state.regenerateAIProposal(proposal)
	case proposalReject:
		state.finishEditProposal(proposal, editproposal.StatusRejected)
	case proposalDiscard:
		state.finishEditProposal(proposal, editproposal.StatusExpired)
	case proposalStop:
		if review := state.proposals.reviews[proposal.ID]; proposal.Source == editproposal.SourceAI && review != nil && !review.hasDelta {
			state.finishEditProposal(proposal, editproposal.StatusCancelled)
			return true
		}
		return state.finishProposalStream(proposal.ID)
	case proposalConfirmExport:
		request := export.request
		if err := state.proposalDocumentError(request.DocumentID, request.Generation, request.Path); err != nil {
			state.showToast(err.Error(), err.Error())
			return false
		}
		if export.confirm == nil || !state.prepareDocumentNavigation() {
			return false
		}
		if err := export.confirm(request); err != nil {
			state.showToast(err.Error(), err.Error())
			export.request.ErrText = err.Error()
			state.proposals.finishExport(request.DocumentID, editproposal.StatusError)
		} else {
			state.proposals.finishExport(request.DocumentID, editproposal.StatusAccepted)
		}
	case proposalCancelExport:
		state.proposals.finishExport(export.request.DocumentID, editproposal.StatusCancelled)
	}
	return true
}

func (state *model) proposalReturnFocus(review *proposalReview) gfx.ID {
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		return focus
	}
	switch state.mode {
	case editMode, splitMode:
		return sourceID
	case renderedMode:
		if review.returnTo == richInputID && state.rich.active || review.returnTo == codeInputID && state.codeBlock.active || review.returnTo == tableInputID && state.table.active {
			return review.returnTo
		}
		return renderedModeID
	default:
		return readModeID
	}
}

func (state *model) onProposalKey(event gfx.KeyEvent) gfx.EventResult {
	if _, ok := event.Target.In(proposalButtons); !ok || event.Release || event.Modifiers != 0 ||
		event.Key != gfx.KeyEnter && event.Key != gfx.KeyEscape || !state.proposalCardVisible() {
		return gfx.EventResult{}
	}
	proposal, review := state.currentProposal()
	export := state.currentExportReview()
	var buttons []proposalButton
	if review != nil {
		buttons = state.editProposalButtons(proposal, review)
	} else {
		review = &export.proposalReview
		buttons = state.exportProposalButtons()
	}
	for _, button := range buttons {
		if event.Target != review.buttonID(button.action) {
			continue
		}
		action := button.action
		if event.Key == gfx.KeyEscape {
			switch {
			case proposal.ID == "":
				action = proposalCancelExport
			case review.conflict:
				action = proposalDiscard
			case proposal.Status == editproposal.StatusStreaming:
				state.finishEditProposal(proposal, editproposal.StatusCancelled)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.proposalReturnFocus(review)}
			default:
				action = proposalReject
			}
		}
		result := gfx.EventResult{Handled: true, Repaint: true}
		if state.runProposalAction(action, proposal, export) {
			result.Focus = state.proposalReturnFocus(review)
		}
		return result
	}
	return gfx.EventResult{}
}

func (state *model) onProposalScroll(event gfx.ScrollEvent) gfx.EventResult {
	if !contains(state.proposals.rect, ui.Point{X: event.X, Y: event.Y}) || !state.proposalCardVisible() {
		return gfx.EventResult{}
	}
	_, review := state.currentProposal()
	if review != nil {
		review.scroll = max(0, min(review.scroll+event.DeltaY, state.proposals.maxScroll))
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}
