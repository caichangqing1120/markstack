package main

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/i18n"
	"markstack/internal/mcpbridge"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const proposalPreviewLines = 120

var errProposalRequiresMarkdown = mcpbridge.ErrProposalRequiresMarkdown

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
	proposalTogglePreview
	proposalExpand
	proposalRefine
	proposalAppend
	proposalNewDraft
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
	mermaidRepair     bool
	repairValidated   bool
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
	expanded          bool
	showPreview       bool
	preview           proposalMarkdownPreview
	refineParent      *editproposal.Proposal
	refineParams      aiRunParams
	streamSeq         uint64
}

func (review *proposalReview) ensureHunks(proposal editproposal.Proposal) {
	if review.mermaidRepair || proposal.OriginalText == "" || review.hunkSourceText == proposal.ProposedText {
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

func (ctrl aiController) proposalDocumentError(docID int, generation uint64, path string) error {
	current := ctrl.state.session.Current()
	if current == nil || current.ID != docID || current.Path != path || ctrl.state.documentGeneration(current) != generation {
		return editproposal.ErrStaleDocument
	}
	if current.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if current.Kind != workspace.MarkdownKind {
		return errProposalRequiresMarkdown
	}
	if ctrl.state.documentComposing(current) || !ctrl.state.pendingCompositionFocus().IsZero() {
		return session.ErrCompositionPending
	}
	return nil
}

func (ctrl aiController) enqueueEditProposal(proposal editproposal.Proposal, cancel func()) error {
	if err := ctrl.proposalDocumentError(proposal.DocumentID, proposal.Generation, proposal.Path); err != nil {
		return err
	}
	committed := ctrl.state.session.Current().Editor.CommittedString()
	if err := editproposal.ValidateRange(committed, proposal.Start, proposal.End); err != nil {
		return err
	}
	if editproposal.ComputeHash(committed) != proposal.BaseHash || committed[proposal.Start:proposal.End] != proposal.OriginalText {
		return editproposal.ErrStaleDocument
	}
	if !utf8.ValidString(proposal.ProposedText) || strings.IndexByte(proposal.ProposedText, 0) >= 0 {
		return workspace.ErrReadOnlyEncoding
	}
	manager := &ctrl.state.proposals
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
		endStream := ctrl.beginAIStream()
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
	ctrl.state.invalidator.Invalidate()
	return nil
}

func (ctrl aiController) proposalStatus(id string) editproposal.Status {
	ctrl.state.syncDocumentGenerations()
	return ctrl.state.proposals.queue.Status(id)
}

func (ctrl aiController) appendProposalDelta(id, delta string) bool {
	ctrl.state.syncDocumentGenerations()
	if strings.ContainsRune(delta, 0) || !utf8.ValidString(delta) {
		return false
	}
	if !ctrl.state.proposals.queue.AppendDelta(id, delta) {
		return false
	}
	review := ctrl.state.proposals.reviews[id]
	if review == nil {
		return false
	}
	review.hasDelta = true
	review.followDelta = true
	ctrl.state.invalidator.Invalidate()
	return true
}

func (ctrl aiController) resetProposalDelta(id string) bool {
	ctrl.state.syncDocumentGenerations()
	if !ctrl.state.proposals.queue.ResetDelta(id) {
		return false
	}
	review := ctrl.state.proposals.reviews[id]
	if review == nil {
		return false
	}
	review.hasDelta = false
	review.repairValidated = false
	review.followDelta = false
	review.validationWarning = ""
	review.hunks = nil
	review.hunkSourceText = ""
	ctrl.state.invalidator.Invalidate()
	return true
}

func (ctrl aiController) finishProposalStream(id string) bool {
	ctrl.state.syncDocumentGenerations()
	proposal, ok := ctrl.state.proposals.queue.MarkPending(id)
	if !ok {
		return false
	}
	review := ctrl.state.proposals.reviews[id]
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
	ctrl.state.invalidator.Invalidate()
	return true
}

func (ctrl aiController) currentProposal() (editproposal.Proposal, *proposalReview) {
	current := ctrl.state.session.Current()
	if current == nil {
		return editproposal.Proposal{}, nil
	}
	if identity, tracked := ctrl.state.runtime.docIdentities[current.ID]; tracked && identity != (documentIdentity{current, editoradapter.Native(current.Editor), current.Path}) {
		ctrl.state.syncDocumentGenerations()
	}
	if proposal, ok := ctrl.state.proposals.queue.Active(current.ID); ok {
		return proposal, ctrl.state.proposals.reviews[proposal.ID]
	}
	return editproposal.Proposal{}, nil
}

func (ctrl aiController) finishEditProposal(proposal editproposal.Proposal, status editproposal.Status) {
	if ctrl.state.proposals.queue.Finish(proposal.ID, status) {
		ctrl.state.proposals.removeReview(proposal.ID)
		ctrl.state.invalidator.Invalidate()
	}
}

func (ctrl aiController) applyEditProposal(mode editproposal.ApplyMode) bool {
	proposal, review := ctrl.currentProposal()
	if proposal.Status != editproposal.StatusPending || review != nil && review.conflict {
		return false
	}
	if err := ctrl.proposalDocumentError(proposal.DocumentID, proposal.Generation, proposal.Path); err != nil {
		showFeedback(ctrl.state, feedbackError, err.Error(), err.Error())
		return false
	}
	current := ctrl.state.session.Current()
	if !ctrl.state.prepareDocumentNavigation() {
		return false
	}
	committed := current.Editor.CommittedString()
	if err := editproposal.ValidateRange(committed, proposal.Start, proposal.End); err != nil ||
		editproposal.ComputeHash(committed) != proposal.BaseHash || committed[proposal.Start:proposal.End] != proposal.OriginalText {
		if review != nil {
			review.conflict = true
		}
		ctrl.state.invalidator.Invalidate()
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
		showFeedback(ctrl.state, feedbackError, err.Error(), err.Error())
		return false
	}
	if review != nil && review.mermaidRepair && (mode != editproposal.ModeReplace || !review.repairValidated || !validMermaidReplacement(committed, proposal, normalizedReplacement)) {
		review.validationWarning = i18n.Text(ctrl.state.effectiveLocale(), "ui.mermaid.error.invalid")
		ctrl.state.invalidator.Invalidate()
		return false
	}
	if normalizedReplacement == committed[start:end] {
		ctrl.finishEditProposal(proposal, editproposal.StatusAccepted)
		ctrl.state.showToast("文档无需更改", "No document changes needed")
		return true
	}
	if !utf8.ValidString(normalizedReplacement) || strings.IndexByte(normalizedReplacement, 0) >= 0 ||
		!current.HasBOM() && start == 0 && (strings.HasPrefix(normalizedReplacement, "\ufeff") || normalizedReplacement == "" && strings.HasPrefix(committed[end:], "\ufeff")) {
		showFeedback(ctrl.state, feedbackError, "更改包含无法无损保存的字符", "The change contains characters that cannot be saved losslessly")
		return false
	}
	nextLen := len(committed) - (end - start) + len(normalizedReplacement)
	if !current.FitsSavedSize(nextLen) {
		showFeedback(ctrl.state, feedbackError, "更改超出文档大小限制", "Change exceeds the document size limit")
		return false
	}
	beforeSel := current.Editor.Selection()
	if current.Editor.Caret() == beforeSel.Start {
		beforeSel.Start, beforeSel.End = beforeSel.End, beforeSel.Start
	}
	afterRune := utf8.RuneCountInString(committed[:start]) + utf8.RuneCountInString(normalizedReplacement)
	afterSel := text.Range{Start: afterRune, End: afterRune}
	if err := current.EditRange(start, end, normalizedReplacement, session.RangeEditSelection{Before: beforeSel, After: afterSel}); err != nil {
		showFeedback(ctrl.state, feedbackError, err.Error(), err.Error())
		return false
	}
	ctrl.state.deactivateRenderedView(current)
	ctrl.finishEditProposal(proposal, editproposal.StatusAccepted)
	if primaryModifier() == gfx.ModifierMeta {
		ctrl.state.showToast("已应用更改（⌘Z 可撤销）", "Change applied (⌘Z to undo)")
	} else {
		ctrl.state.showToast("已应用更改（Ctrl+Z 可撤销）", "Change applied (Ctrl+Z to undo)")
	}
	return true
}

func (ctrl aiController) queueExportRequest(request editproposal.ExportRequest, confirm func(editproposal.ExportRequest) error, cancel func(editproposal.ExportRequest)) error {
	if err := ctrl.proposalDocumentError(request.DocumentID, request.Generation, request.Path); err != nil {
		return err
	}
	manager := &ctrl.state.proposals
	if manager.exports[request.DocumentID] != nil {
		return editproposal.ErrQueueFull
	}
	if manager.exports == nil {
		manager.exports = make(map[int]*exportReview)
	}
	request.Status = editproposal.StatusPending
	manager.exports[request.DocumentID] = &exportReview{proposalReview: manager.newReview(), request: request, confirm: confirm, cancel: cancel}
	ctrl.state.invalidator.Invalidate()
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

func (ctrl aiController) currentExportReview() *exportReview {
	if current := ctrl.state.session.Current(); current != nil {
		return ctrl.state.proposals.exports[current.ID]
	}
	return nil
}

func (ctrl aiController) stageProposalHunkImmediate(hunkIndex int, accept bool) bool {
	proposal, review := ctrl.currentProposal()
	if proposal.Status != editproposal.StatusPending || proposal.Mode != editproposal.ModeReplace || review == nil || review.conflict || proposal.OriginalText == "" {
		return false
	}
	review.ensureHunks(proposal)
	if hunkIndex < 0 || hunkIndex >= len(review.hunks) {
		return false
	}
	if err := ctrl.proposalDocumentError(proposal.DocumentID, proposal.Generation, proposal.Path); err != nil {
		showFeedback(ctrl.state, feedbackError, err.Error(), err.Error())
		return false
	}
	current := ctrl.state.session.Current()
	if !ctrl.state.prepareDocumentNavigation() {
		return false
	}
	committed := current.Editor.CommittedString()
	if err := editproposal.ValidateRange(committed, proposal.Start, proposal.End); err != nil ||
		editproposal.ComputeHash(committed) != proposal.BaseHash || committed[proposal.Start:proposal.End] != proposal.OriginalText {
		review.conflict = true
		ctrl.state.invalidator.Invalidate()
		return false
	}
	nl := current.Newline()
	newBefore, newAfter := editproposal.StageSingleHunk(proposal.OriginalText, review.hunks, hunkIndex, accept, nl)
	if accept && newBefore != proposal.OriginalText {
		beforeSel := current.Editor.Selection()
		afterRune := utf8.RuneCountInString(committed[:proposal.Start]) + utf8.RuneCountInString(newBefore)
		afterSel := text.Range{Start: afterRune, End: afterRune}
		if err := current.EditRange(proposal.Start, proposal.End, newBefore, session.RangeEditSelection{Before: beforeSel, After: afterSel}); err != nil {
			showFeedback(ctrl.state, feedbackError, err.Error(), err.Error())
			return false
		}
		ctrl.state.deactivateRenderedView(current)
		ctrl.state.syncDocumentGenerations()
	}
	if newAfter == newBefore {
		status := editproposal.StatusAccepted
		if !accept && newBefore == proposal.OriginalText {
			status = editproposal.StatusRejected
		}
		ctrl.finishEditProposal(proposal, status)
		if accept {
			ctrl.state.showToast("已完成全部分段审阅", "All diff hunks reviewed")
		}
		return true
	}
	newCommitted := current.Editor.CommittedString()
	newGen := ctrl.state.documentGeneration(current)
	newHash := editproposal.ComputeHash(newCommitted)
	updated, ok := ctrl.state.proposals.queue.UpdateProposal(proposal.ID, func(p *editproposal.Proposal) {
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
	ctrl.state.invalidator.Invalidate()
	return true
}

func (ctrl aiController) proposalCardVisible() bool {
	if bar := ctrl.visibleAIBar(); bar != nil && bar.refineID != "" {
		return false
	}
	if ctrl.state.settingsOpen || ctrl.state.palette.query != nil || ctrl.state.session.Pending() != nil || ctrl.state.updates.prompt ||
		ctrl.state.media.manager.open || ctrl.state.persistence.diskWatch.confirm != nil || ctrl.state.media.imageInspector.open || ctrl.state.tree.fileAction == fileActionTrashConfirm || ctrl.state.quickCapture.open {
		return false
	}
	_, review := ctrl.currentProposal()
	return review != nil || ctrl.currentExportReview() != nil
}

type proposalButton struct {
	action   proposalAction
	label    string
	variant  buttonVariant
	disabled bool
}

func (ctrl aiController) editProposalButtons(proposal editproposal.Proposal, review *proposalReview) []proposalButton {
	switch {
	case review.conflict:
		return []proposalButton{{proposalDiscard, ctrl.state.local("丢弃提案", "Discard proposal"), btnDangerSubtle, false}}
	case proposal.Status == editproposal.StatusStreaming:
		return []proposalButton{{proposalStop, ctrl.state.local("停止生成", "Stop generating"), btnSecondary, false}}
	default:
		unchanged := review.unchanged(proposal)
		reject := ctrl.state.local("拒绝", "Reject")
		if unchanged {
			reject = ctrl.state.local("关闭", "Close")
		}
		buttons := []proposalButton{{proposalReject, reject, btnGhost, false}}
		if _, canReplay := ctrl.state.ai.replay[proposal.ID]; proposal.Source == editproposal.SourceAI && ctrl.state.ai.aiEnabled() && canReplay {
			buttons = append(buttons, proposalButton{proposalRegenerate, ctrl.state.local("重新生成", "Regenerate"), btnSecondary, false})
		}
		if unchanged {
			return buttons
		}
		if proposal.Mode == editproposal.ModeInsertAfter && (proposal.Source == editproposal.SourceAI || proposal.Source == editproposal.SourceMCPResource) {
			return append(buttons, proposalButton{proposalInsert, ctrl.state.local("确认插入", "Confirm insertion"), btnPrimary, false})
		}
		if proposal.OriginalText != "" && !review.mermaidRepair {
			buttons = append(buttons, proposalButton{proposalInsert, ctrl.state.local("插入下方", "Insert below"), btnSecondary, false})
		}
		replaceLabel := ctrl.state.local("接受替换", "Accept replacement")
		replaceDisabled := review.mermaidRepair && !review.repairValidated
		review.ensureHunks(proposal)
		if accepted, total := review.hunkCounts(); total > 1 {
			replaceLabel = fmt.Sprintf(ctrl.state.local("应用已选 (%d/%d)", "Apply Selected (%d/%d)"), accepted, total)
			replaceDisabled = accepted == 0
		}
		return append(buttons, proposalButton{proposalReplace, replaceLabel, btnPrimary, replaceDisabled})
	}
}

func (ctrl aiController) exportProposalButtons() []proposalButton {
	return []proposalButton{
		{action: proposalCancelExport, label: ctrl.state.local("取消", "Cancel"), variant: btnGhost},
		{action: proposalConfirmExport, label: ctrl.state.local("确认导出", "Confirm export"), variant: btnPrimary},
	}
}

func (ctrl aiController) runProposalAction(action proposalAction, proposal editproposal.Proposal, export *exportReview) bool {
	switch action {
	case proposalTogglePreview:
		if review := ctrl.state.proposals.reviews[proposal.ID]; review != nil {
			review.showPreview = !review.showPreview
			review.scroll = 0
			ctrl.state.invalidator.Invalidate()
		}
		return false
	case proposalExpand:
		if review := ctrl.state.proposals.reviews[proposal.ID]; review != nil {
			review.expanded = !review.expanded
			ctrl.state.invalidator.Invalidate()
		}
		return false
	case proposalRefine:
		if review := ctrl.state.proposals.reviews[proposal.ID]; review != nil {
			ctrl.openAIRefine(proposal, review)
		}
		return false
	case proposalAppend:
		return ctrl.appendEditProposal(proposal)
	case proposalNewDraft:
		return ctrl.newDraftFromProposal(proposal)
	case proposalReplace:
		return ctrl.applyEditProposal(editproposal.ModeReplace)
	case proposalInsert:
		return ctrl.applyEditProposal(editproposal.ModeInsertAfter)
	case proposalRegenerate:
		return ctrl.regenerateAIProposal(proposal)
	case proposalReject:
		ctrl.finishEditProposal(proposal, editproposal.StatusRejected)
	case proposalDiscard:
		ctrl.finishEditProposal(proposal, editproposal.StatusExpired)
	case proposalStop:
		if review := ctrl.state.proposals.reviews[proposal.ID]; review != nil && !review.hasDelta && ctrl.restoreRefineParent(proposal.ID, review) {
			return true
		}
		if review := ctrl.state.proposals.reviews[proposal.ID]; proposal.Source == editproposal.SourceAI && review != nil && !review.hasDelta {
			ctrl.finishEditProposal(proposal, editproposal.StatusCancelled)
			return true
		}
		return ctrl.finishProposalStream(proposal.ID)
	case proposalConfirmExport:
		request := export.request
		if err := ctrl.proposalDocumentError(request.DocumentID, request.Generation, request.Path); err != nil {
			showFeedback(ctrl.state, feedbackError, err.Error(), err.Error())
			return false
		}
		if export.confirm == nil || !ctrl.state.prepareDocumentNavigation() {
			return false
		}
		if err := export.confirm(request); err != nil {
			showFeedback(ctrl.state, feedbackError, err.Error(), err.Error())
			export.request.ErrText = err.Error()
			ctrl.state.proposals.finishExport(request.DocumentID, editproposal.StatusError)
		} else {
			ctrl.state.proposals.finishExport(request.DocumentID, editproposal.StatusAccepted)
		}
	case proposalCancelExport:
		ctrl.state.proposals.finishExport(export.request.DocumentID, editproposal.StatusCancelled)
	}
	return true
}

func (ctrl aiController) proposalReturnFocus(review *proposalReview) gfx.ID {
	if focus := ctrl.state.pendingCompositionFocus(); !focus.IsZero() {
		return focus
	}
	switch ctrl.state.mode {
	case editMode, splitMode:
		return sourceID
	case renderedMode:
		if review.returnTo == richInputID && ctrl.state.rich.active || review.returnTo == codeInputID && ctrl.state.codeBlock.active || review.returnTo == tableInputID && ctrl.state.table.active {
			return review.returnTo
		}
		return renderedModeID
	default:
		return readModeID
	}
}

func (ctrl aiController) onProposalKey(event gfx.KeyEvent) gfx.EventResult {
	if _, ok := event.Target.In(proposalButtons); !ok || event.Release || event.Modifiers != 0 ||
		event.Key != gfx.KeyEnter && event.Key != gfx.KeyEscape || !ctrl.proposalCardVisible() {
		return gfx.EventResult{}
	}
	proposal, review := ctrl.currentProposal()
	export := ctrl.currentExportReview()
	var buttons []proposalButton
	if review != nil {
		buttons = append(ctrl.editProposalButtons(proposal, review), ctrl.proposalReviewControls(proposal, review)...)
	} else {
		review = &export.proposalReview
		buttons = ctrl.exportProposalButtons()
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
				if ctrl.restoreRefineParent(proposal.ID, review) {
					return gfx.EventResult{Handled: true, Repaint: true, Focus: ctrl.proposalReturnFocus(review)}
				}
				ctrl.finishEditProposal(proposal, editproposal.StatusCancelled)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: ctrl.proposalReturnFocus(review)}
			default:
				action = proposalReject
			}
		}
		result := gfx.EventResult{Handled: true, Repaint: true}
		if ctrl.runProposalAction(action, proposal, export) {
			result.Focus = ctrl.proposalReturnFocus(review)
		}
		return result
	}
	return gfx.EventResult{}
}

func (ctrl aiController) onProposalScroll(event gfx.ScrollEvent) gfx.EventResult {
	if !contains(ctrl.state.proposals.rect, ui.Point{X: event.X, Y: event.Y}) || !ctrl.proposalCardVisible() {
		return gfx.EventResult{}
	}
	_, review := ctrl.currentProposal()
	if review != nil {
		review.scroll = max(0, min(review.scroll+event.DeltaY, ctrl.state.proposals.maxScroll))
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}
