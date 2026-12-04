package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/session"
	"markstack/internal/workspace"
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
	proposalButtons     = controlTree.Sub(page, controlTree.Name("proposal-buttons"))
	proposalHunkButtons = controlTree.Sub(page, controlTree.Name("proposal-hunk-buttons"))
	exportPathID        = controlTree.ID(page, "export-proposal-path")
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
	if identity, tracked := state.docIdentities[current.ID]; tracked && identity != (documentIdentity{current, current.Editor, current.Path}) {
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

func (state *model) proposalCardVisible() bool {
	if state.settingsOpen || state.palette.query != nil || state.session.Pending() != nil || state.updates.prompt ||
		state.mediaManager.open || state.diskWatch.confirm != nil || state.imageInspector.open || state.fileAction == fileActionTrashConfirm {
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
		if _, canReplay := state.aiReplay[proposal.ID]; proposal.Source == editproposal.SourceAI && state.aiEnabled() && canReplay {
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

func (state *model) paintProposalCard(canvas *gfx.Canvas, palette colors, editor ui.Rect) {
	state.proposals.rect = ui.Rect{}
	state.proposals.maxScroll = 0
	if editor.Width < 120 || editor.Height < 108 || !state.proposalCardVisible() {
		return
	}
	proposal, review := state.currentProposal()
	export := state.currentExportReview()
	var title, summary, detail string
	var buttons []proposalButton
	var lines []editproposal.DiffLine
	var streamText string
	var truncated bool
	height := palette.scaled(195)
	if review == nil {
		review = &export.proposalReview
		title = state.local("导出确认", "Confirm export")
		summary = export.request.RelativePath
		detail = state.exportProposalSummary(export.request)
		buttons = state.exportProposalButtons()
		height = palette.scaled(108)
	} else {
		title = state.local("MCP 提案", "MCP proposal")
		switch proposal.Source {
		case editproposal.SourceAI:
			title = state.local("AI 建议", "AI suggestion")
		case editproposal.SourceMCPResource:
			title = state.local("MCP 资源", "MCP resource")
		}
		summary = proposal.Summary
		waiting := state.proposals.queue.Waiting(proposal.DocumentID)
		if waiting > 0 {
			detail = state.local(fmt.Sprintf("排队 %d 条", waiting), fmt.Sprintf("%d queued", waiting))
		}
		if review.conflict {
			summary = state.local("文档已变更，无法安全应用这条提案", "The document changed. This proposal cannot be applied safely.")
		}
		buttons = state.editProposalButtons(proposal, review)
		switch {
		case proposal.Status == editproposal.StatusStreaming:
			title = state.local("AI 生成中", "AI generating")
			elapsed := time.Duration(0)
			if !review.startedAt.IsZero() {
				elapsed = time.Since(review.startedAt)
			}
			summary = state.aiStreamStatus(review.stage, review.providerLabel, proposal.ProposedText, elapsed)
			if review.customStageText != "" {
				summary = review.customStageText
			}
			lines, truncated = streamingPreview(proposal.ProposedText)
			if len(lines) == 0 {
				streamText = strings.TrimSpace(review.reasoning)
				if streamText == "" {
					streamText = state.aiStreamPhase(review.stage) + strings.Repeat(".", 1+int(elapsed/(250*time.Millisecond))%3)
				}
				review.followDelta = true
			}
		case review.unchanged(proposal):
			summary = state.local("AI 未对原文作修改", "AI made no changes")
			height = palette.scaled(126)
			lines = []editproposal.DiffLine{{Kind: editproposal.DiffContext, Text: state.local("返回结果与原文一致", "The result matches the original")}}
			if proposal.OriginalText != "" {
				lines = append(lines, editproposal.DiffLine{Kind: editproposal.DiffContext, Text: boundedProposalLabel(strings.SplitN(proposal.OriginalText, "\n", 2)[0])})
			}
		default:
			lines, truncated = review.diff, review.truncated
		}
	}
	width := min(palette.scaled(590), editor.Width-16)
	height = min(height, editor.Height-12)
	card := ui.Rect{X: editor.X + (editor.Width-width)/2, Y: editor.Y + editor.Height - height - 8, Width: width, Height: height}
	state.proposals.rect = card
	if focus := canvas.Focused(); focus == sourceID || focus == richInputID || focus == codeInputID || focus == tableInputID {
		review.returnTo = focus
	}
	canvas.PushLayer(8)
	defer canvas.PopLayer()
	canvas.Block(card)
	canvas.Elevate(card, radiusLG, gfx.ShadowMD)
	canvas.RoundedBorder(card, radiusLG, 1, palette.borderControl, palette.elevated)
	padding, row := palette.scaled(12), palette.scaled(20)
	inner := card.Inset(gfx.Insets{Top: padding, Right: padding, Bottom: padding, Left: padding})
	badge := ui.Rect{X: inner.X, Y: inner.Y, Width: min(inner.Width, canvas.TextWidthWeight(title, palette.textSize(11), gfx.WeightSemibold)+16), Height: row}
	canvas.Rounded(badge, radiusPill, palette.selected)
	canvas.LabelCenter(title, badge, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.accent})
	label := ui.Rect{X: badge.X + badge.Width + 8, Y: inner.Y, Width: max(0, inner.Width-badge.Width-8), Height: row}
	ink := palette.ink
	if review.conflict || review.validationWarning != "" {
		ink = palette.warning
	}
	if review.validationWarning != "" && proposal.Status == editproposal.StatusPending && !review.conflict {
		summary = review.validationWarning
	}
	if proposal.ID != "" {
		if truncated {
			if detail != "" {
				detail += " · "
			}
			detail += state.local("预览已截断", "preview truncated")
		}
		detailWidth := min(label.Width, canvas.TextWidth(detail, palette.textSize(11)))
		detailRect := ui.Rect{X: label.X + label.Width - detailWidth, Y: label.Y, Width: detailWidth, Height: row}
		proposalLabel(canvas, palette, detailRect, detail, palette.muted, 11)
		label.Width = max(0, label.Width-detailWidth-8)
		proposalLabel(canvas, palette, label, summary, ink, 12)
	} else if label.Width > 0 {
		size := palette.textSize(12)
		canvas.Label(canvas.FitLineMiddle(summary, size, gfx.WeightRegular, label.Width), label, gfx.TextStyle{Size: size, Color: ink})
		canvas.HitWithOptions(exportPathID, label, summary, gfx.HitOptions{Hint: summary, SkipFocus: true})
	}
	buttonHeight := palette.scaled(28)
	buttonY := inner.Y + inner.Height - buttonHeight
	if proposal.ID == "" {
		proposalLabel(canvas, palette, ui.Rect{X: inner.X, Y: inner.Y + row + 2, Width: inner.Width, Height: row}, detail, palette.inkSecondary, 12)
	} else {
		preview := ui.Rect{X: inner.X, Y: inner.Y + row + 6, Width: inner.Width, Height: max(0, buttonY-inner.Y-row-12)}
		if streamText != "" && preview.Width > 18 {
			rows := canvas.WrapRows(nil, streamText, palette.textSize(11), gfx.WeightRegular, preview.Width-18)
			for _, row := range rows {
				lines = append(lines, editproposal.DiffLine{Kind: editproposal.DiffContext, Text: streamText[row.Start:row.End]})
			}
		}
		state.paintProposalDiff(canvas, palette, preview, review, proposal.Status, lines)
	}
	gap := palette.scaled(6)
	available := max(0, inner.Width-gap*float32(len(buttons)-1))
	x := inner.X + inner.Width
	for index := len(buttons) - 1; index >= 0; index-- {
		button := buttons[index]
		buttonWidth := min(available/float32(len(buttons)), max(palette.scaled(58), canvas.TextWidthWeight(button.label, palette.textSize(12), gfx.WeightSemibold)+palette.scaled(20)))
		x -= buttonWidth
		bounds := ui.Rect{X: x, Y: buttonY, Width: buttonWidth, Height: buttonHeight}
		paintStyledButton(canvas, review.buttonID(button.action), button.label, button.label, gfx.Icon{}, bounds, button.variant, false, button.disabled, palette, func() {
			if button.disabled {
				return
			}
			if state.runProposalAction(button.action, proposal, export) {
				state.focusRequest = state.proposalReturnFocus(review)
				state.invalidator.Invalidate()
			}
		})
		x -= gap
	}
}

func (state *model) exportProposalSummary(request editproposal.ExportRequest) string {
	parts := []string{strings.ToUpper(request.Format)}
	if request.IncludeTOC {
		parts = append(parts, state.local("含目录", "TOC"))
	}
	if request.ShowHeader {
		parts = append(parts, state.local("含页眉", "header"))
	}
	if request.FooterPageNumbers {
		parts = append(parts, state.local("含页码", "page numbers"))
	}
	if request.Preset != "" {
		parts = append(parts, request.Preset)
	}
	return strings.Join(parts, " · ")
}

func streamingPreview(value string) ([]editproposal.DiffLine, bool) {
	if value == "" {
		return nil, false
	}
	start := len(value)
	truncated := true
	for range proposalPreviewLines {
		start = strings.LastIndexByte(value[:start], '\n')
		if start < 0 {
			truncated = false
			break
		}
	}
	var lines []editproposal.DiffLine
	for line := range strings.SplitSeq(value[start+1:], "\n") {
		lines = append(lines, editproposal.DiffLine{Kind: editproposal.DiffContext, Text: strings.TrimSuffix(line, "\r")})
	}
	return lines, truncated
}

type proposalDiffDisplayRow struct {
	line      editproposal.DiffLine
	spans     []editproposal.DiffSpan
	hunkIndex int
	isHeader  bool
	dimmed    bool
}

func buildProposalDiffDisplayRows(review *proposalReview, status editproposal.Status, lines []editproposal.DiffLine) []proposalDiffDisplayRow {
	if status == editproposal.StatusPending && review != nil && len(review.hunks) > 1 {
		rows := make([]proposalDiffDisplayRow, 0, len(review.hunks)*4)
		for hi := range review.hunks {
			h := &review.hunks[hi]
			dimmed := h.Decision == editproposal.HunkRejected
			rows = append(rows, proposalDiffDisplayRow{hunkIndex: hi, isHeader: true, dimmed: dimmed})
			inlineMap := pairHunkInlineSpans(h.Lines)
			for li, line := range h.Lines {
				rows = append(rows, proposalDiffDisplayRow{
					line:      line,
					spans:     inlineMap[li],
					hunkIndex: hi,
					dimmed:    dimmed,
				})
			}
		}
		return rows
	}
	inlineMap := pairHunkInlineSpans(lines)
	rows := make([]proposalDiffDisplayRow, len(lines))
	for i, line := range lines {
		rows[i] = proposalDiffDisplayRow{line: line, spans: inlineMap[i], hunkIndex: -1}
	}
	return rows
}

func pairHunkInlineSpans(lines []editproposal.DiffLine) [][]editproposal.DiffSpan {
	out := make([][]editproposal.DiffSpan, len(lines))
	for i := 0; i < len(lines); {
		if lines[i].Kind != editproposal.DiffRemoved {
			i++
			continue
		}
		remStart := i
		for i < len(lines) && lines[i].Kind == editproposal.DiffRemoved {
			i++
		}
		remEnd := i
		addStart := i
		for i < len(lines) && lines[i].Kind == editproposal.DiffAdded {
			i++
		}
		addEnd := i
		pairs := min(remEnd-remStart, addEnd-addStart)
		for k := 0; k < pairs; k++ {
			bSpans, aSpans := editproposal.ComputeInlineDiffSpans(lines[remStart+k].Text, lines[addStart+k].Text)
			out[remStart+k] = bSpans
			out[addStart+k] = aSpans
		}
	}
	return out
}

func (state *model) paintProposalDiff(canvas *gfx.Canvas, palette colors, preview ui.Rect, review *proposalReview, status editproposal.Status, lines []editproposal.DiffLine) {
	if preview.Height <= 0 {
		return
	}
	canvas.Rounded(preview, radiusSM, palette.well)
	canvas.Clip(preview)
	defer canvas.Unclip()
	lineHeight := palette.scaled(18)
	rows := buildProposalDiffDisplayRows(review, status, lines)
	state.proposals.maxScroll = max(0, float32(len(rows))*lineHeight-preview.Height)
	if status == editproposal.StatusStreaming && review.followDelta {
		review.scroll = state.proposals.maxScroll
		review.followDelta = false
	}
	review.scroll = min(review.scroll, state.proposals.maxScroll)
	if len(rows) == 0 {
		message := state.local("没有文本差异", "No text changes")
		if status == editproposal.StatusStreaming {
			message = state.local("正在生成…", "Generating…")
		}
		proposalLabel(canvas, palette, ui.Rect{X: preview.X + 8, Y: preview.Y, Width: preview.Width - 16, Height: lineHeight}, message, palette.muted, 11)
	}
	fontSize := palette.textSize(11)
	for index := int(review.scroll / lineHeight); index < len(rows); index++ {
		y := preview.Y + float32(index)*lineHeight - review.scroll
		if y >= preview.Y+preview.Height {
			break
		}
		entry := rows[index]
		if entry.isHeader {
			h := &review.hunks[entry.hunkIndex]
			headerRect := ui.Rect{X: preview.X, Y: y, Width: preview.Width, Height: lineHeight}
			canvas.Fill(headerRect, palette.hover)
			title := state.local(fmt.Sprintf("变更 #%d", h.ID), fmt.Sprintf("Change #%d", h.ID))
			titleInk := palette.inkSecondary
			if entry.dimmed {
				titleInk = palette.muted
			}
			proposalLabel(canvas, palette, ui.Rect{X: preview.X + 8, Y: y, Width: preview.Width - 92, Height: lineHeight}, title, titleInk, 10.5)
			toggleLabel := state.local("✓ 已选", "✓ Keep")
			toggleFill, toggleInk := palette.selected, palette.accent
			if h.Decision == editproposal.HunkRejected {
				toggleLabel = state.local("已跳过", "Skipped")
				toggleFill, toggleInk = palette.elevated, palette.muted
			}
			pillWidth := min(palette.scaled(74), max(palette.scaled(52), canvas.TextWidthWeight(toggleLabel, palette.textSize(10), gfx.WeightSemibold)+palette.scaled(14)))
			pillBounds := ui.Rect{X: preview.X + preview.Width - pillWidth - 10, Y: y + 1, Width: pillWidth, Height: max(14, lineHeight-2)}
			id := proposalHunkButtons.At(entry.hunkIndex)
			canvas.Rounded(pillBounds, radiusPill, toggleFill)
			canvas.LabelCenter(toggleLabel, pillBounds, gfx.TextStyle{Size: palette.textSize(10), Weight: gfx.WeightSemibold, Color: toggleInk})
			canvas.HitWithOptions(id, pillBounds, title+" "+toggleLabel, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: h.Decision == editproposal.HunkAccepted, SkipFocus: true})
			if canvas.Clicked(id) {
				if h.Decision == editproposal.HunkAccepted {
					h.Decision = editproposal.HunkRejected
				} else {
					h.Decision = editproposal.HunkAccepted
				}
				state.invalidator.Invalidate()
			}
			continue
		}
		line := entry.line
		prefix, ink := "", palette.inkSecondary
		var bg, spanHighlight gfx.Color
		switch line.Kind {
		case editproposal.DiffAdded:
			prefix, ink = "+ ", palette.success
			bg = palette.successBg
			spanHighlight = palette.success.WithAlpha(0.24)
		case editproposal.DiffRemoved:
			prefix, ink = "- ", palette.danger
			bg = palette.dangerBg
			spanHighlight = palette.danger.WithAlpha(0.24)
		}
		if entry.dimmed {
			bg.Alpha *= 0.35
			spanHighlight.Alpha *= 0.35
			ink.Alpha *= 0.45
		}
		if bg.Alpha > 0 {
			canvas.Fill(ui.Rect{X: preview.X, Y: y, Width: preview.Width, Height: lineHeight}, bg)
		}
		displayText := boundedProposalLabel(line.Text)
		if len(entry.spans) > 0 && spanHighlight.Alpha > 0 && len(displayText) == len(line.Text) {
			prefixWidth := canvas.TextWidth(prefix, fontSize)
			textLeft := preview.X + 8 + prefixWidth
			maxRight := preview.X + preview.Width - 10
			for _, sp := range entry.spans {
				if !sp.Changed || sp.Start >= sp.End || sp.End > len(line.Text) {
					continue
				}
				beforeWidth := canvas.TextWidth(line.Text[:sp.Start], fontSize)
				spanWidth := canvas.TextWidth(line.Text[sp.Start:sp.End], fontSize)
				rectX := textLeft + beforeWidth
				if rectX >= maxRight || spanWidth <= 0 {
					continue
				}
				rectW := min(spanWidth, maxRight-rectX)
				canvas.Rounded(ui.Rect{X: rectX, Y: y + 1, Width: rectW, Height: max(12, lineHeight-2)}, 2, spanHighlight)
			}
		}
		proposalLabel(canvas, palette, ui.Rect{X: preview.X + 8, Y: y, Width: preview.Width - 18, Height: lineHeight}, prefix+displayText, ink, 11)
	}
	if state.proposals.maxScroll > 0 {
		height := min(preview.Height, max(12, preview.Height*preview.Height/(state.proposals.maxScroll+preview.Height)))
		top := preview.Y + (preview.Height-height)*review.scroll/state.proposals.maxScroll
		canvas.Rounded(ui.Rect{X: preview.X + preview.Width - 5, Y: top, Width: 3, Height: height}, radiusPill, palette.scrollbar)
	}
}

func proposalLabel(canvas *gfx.Canvas, palette colors, bounds ui.Rect, value string, ink ui.Color, size float32) {
	if bounds.Width > 0 {
		size = palette.textSize(size)
		canvas.Label(ellipsize(canvas, boundedProposalLabel(value), bounds.Width, size), bounds, gfx.TextStyle{Size: size, Color: ink})
	}
}

func boundedProposalLabel(value string) string {
	const limit = 512
	if len(value) <= limit {
		return value
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + "…"
}
