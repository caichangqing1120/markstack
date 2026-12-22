package main

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type proposalMarkdownPreview struct {
	document         markdown.Document
	view             components.MarkdownView
	source           string
	width            float32
	size, lineHeight float32
	fonts            fontLayoutIdentity
}

func (ctrl aiController) paintProposalPreview(canvas *gfx.Canvas, palette colors, bounds ui.Rect, review *proposalReview, proposal editproposal.Proposal) {
	preview := &review.preview
	fonts := ctrl.state.fontLayoutIdentity(canvas)
	size := float32(ctrl.state.preferences.ReadingSize)
	lineHeight := ctrl.state.preferences.BodyLineHeight(size)
	if preview.source != proposal.ProposedText || preview.width != bounds.Width || preview.fonts != fonts || preview.size != size || preview.lineHeight != lineHeight {
		preview.source, preview.width, preview.fonts = proposal.ProposedText, bounds.Width, fonts
		preview.size, preview.lineHeight = size, lineHeight
		preview.document.Parse(proposal.ProposedText)
		preview.view.Layout(canvas, ctrl.state.markdownStyle(size, lineHeight), &preview.document, max(1, bounds.Width-16))
	}
	ctrl.state.proposals.maxScroll = max(0, preview.view.Height()+16-bounds.Height)
	review.scroll = min(review.scroll, ctrl.state.proposals.maxScroll)
	look := components.MarkdownLook{Text: palette.ink, Muted: palette.muted, Link: palette.accent, CodeFill: palette.bar, InlineCodeFill: palette.well, Line: palette.border, Radius: radiusSM}
	canvas.Rounded(bounds, radiusSM, palette.well)
	preview.view.Paint(canvas, components.MarkdownPaint{X: bounds.X + 8, Y: bounds.Y + 8 - review.scroll, Clip: bounds, Look: look})
}

func (ctrl aiController) proposalReviewControls(proposal editproposal.Proposal, review *proposalReview) []proposalButton {
	previewLabel := ctrl.state.local("富文本预览", "Preview")
	if review.showPreview {
		previewLabel = ctrl.state.local("查看差异", "Diff")
	}
	expandLabel := ctrl.state.local("展开审阅", "Expand")
	if review.expanded {
		expandLabel = ctrl.state.local("收起", "Collapse")
	}
	if review.mermaidRepair {
		return []proposalButton{{proposalExpand, expandLabel, btnGhost, false}}
	}
	buttons := []proposalButton{{proposalTogglePreview, previewLabel, btnGhost, false}, {proposalExpand, expandLabel, btnGhost, false}}
	if proposal.Status != editproposal.StatusPending || review.conflict {
		return buttons
	}
	if _, ok := ctrl.state.ai.replay[proposal.ID]; proposal.Source == editproposal.SourceAI && ok && ctrl.state.ai.aiEnabled() {
		buttons = append(buttons, proposalButton{proposalRefine, ctrl.state.local("继续微调", "Refine"), btnSecondary, false})
	}
	if !review.unchanged(proposal) {
		buttons = append(buttons, proposalButton{proposalAppend, ctrl.state.local("追加文末", "Append"), btnGhost, false}, proposalButton{proposalNewDraft, ctrl.state.local("新建草稿", "New draft"), btnGhost, false})
	}
	return buttons
}

func (ctrl aiController) openAIRefine(proposal editproposal.Proposal, review *proposalReview) bool {
	params, exists := ctrl.state.ai.replay[proposal.ID]
	if !exists || proposal.Status != editproposal.StatusPending || review.conflict {
		return false
	}
	ctrl.openAIBar(params.Target, review.buttonID(proposalRefine))
	ctrl.state.ai.bar.refineID = proposal.ID
	return true
}

func (ctrl aiController) refineAIProposal(id, instruction string) bool {
	proposal, review := ctrl.currentProposal()
	params, exists := ctrl.state.ai.replay[id]
	instruction = strings.TrimSpace(instruction)
	if !exists || proposal.ID != id || review == nil || proposal.Status != editproposal.StatusPending || review.conflict || instruction == "" || len(instruction) > aiChatPromptBytes || !ctrl.state.ai.aiEnabled() {
		return false
	}
	_, committed, err := ctrl.newAIProposal(params.Target, editproposal.SourceAI)
	if err != nil {
		ctrl.aiFeedback(err)
		return false
	}
	previous := params
	params.PriorInstruction = params.Refinement
	if params.PriorInstruction == "" {
		params.PriorInstruction = params.Instruction
	}
	params.PriorDraft, params.Refinement = proposal.ProposedText, instruction
	parent := proposal
	review.refineParent, review.refineParams = &parent, previous
	updated, ok := ctrl.state.proposals.queue.UpdateProposal(id, func(value *editproposal.Proposal) {
		value.Status = editproposal.StatusStreaming
		value.ProposedText = ""
		value.ErrText = ""
	})
	if !ok {
		return false
	}
	ctrl.resetProposalDelta(id)
	review.reasoning, review.customStageText, review.scroll = "", "", 0
	review.startedAt, review.stage = time.Now(), aiclient.StageConnecting
	stream, cancel := context.WithCancel(context.Background())
	review.cancel = cancel
	ctrl.state.ai.replay[id] = params
	cfg := ctrl.state.ai.config
	req := ctrl.aiProposalRequest(params, updated, committed)
	return ctrl.dispatchAIProposalStream(updated, params, cfg, ctrl.state.mcp.runtime.ClientManager, review, stream, cancel, req, isMermaidAIRequest(params, updated.OriginalText), 0)
}

func (ctrl aiController) restoreRefineParent(id string, review *proposalReview) bool {
	if review == nil || review.refineParent == nil {
		return false
	}
	parent := *review.refineParent
	if _, ok := ctrl.state.proposals.queue.UpdateProposal(id, func(value *editproposal.Proposal) { *value = parent }); !ok {
		return false
	}
	if review.cancel != nil {
		review.cancel()
		review.cancel = nil
	}
	ctrl.state.ai.replay[id] = review.refineParams
	review.refineParent = nil
	review.diff, review.truncated = editproposal.BuildLineDiff(parent.OriginalText, parent.ProposedText, proposalPreviewLines)
	review.hunkSourceText, review.reasoning, review.customStageText = "", "", ""
	review.ensureHunks(parent)
	review.hasDelta, review.followDelta = parent.ProposedText != "", false
	ctrl.state.invalidator.Invalidate()
	return true
}

func (ctrl aiController) verifyProposalBaseline(proposal editproposal.Proposal) (string, error) {
	if err := ctrl.proposalDocumentError(proposal.DocumentID, proposal.Generation, proposal.Path); err != nil {
		return "", err
	}
	if !ctrl.state.prepareDocumentNavigation() {
		return "", errors.New("could not commit the current editor text")
	}
	committed := ctrl.state.session.Current().Editor.CommittedString()
	if err := editproposal.ValidateRange(committed, proposal.Start, proposal.End); err != nil {
		return "", err
	}
	if editproposal.ComputeHash(committed) != proposal.BaseHash || committed[proposal.Start:proposal.End] != proposal.OriginalText {
		return "", editproposal.ErrStaleDocument
	}
	return committed, nil
}

func (ctrl aiController) appendEditProposal(proposal editproposal.Proposal) bool {
	committed, err := ctrl.verifyProposalBaseline(proposal)
	if err != nil {
		ctrl.aiFeedback(err)
		return false
	}
	if _, ok := ctrl.state.proposals.queue.UpdateProposal(proposal.ID, func(value *editproposal.Proposal) {
		value.Start = len(committed)
		value.End = len(committed)
		value.OriginalText = ""
		value.Mode = editproposal.ModeInsertAfter
	}); !ok {
		return false
	}
	if ctrl.applyEditProposal(editproposal.ModeInsertAfter) {
		return true
	}
	ctrl.state.proposals.queue.UpdateProposal(proposal.ID, func(value *editproposal.Proposal) { *value = proposal })
	return false
}

func (ctrl aiController) newDraftFromProposal(proposal editproposal.Proposal) bool {
	if _, err := ctrl.verifyProposalBaseline(proposal); err != nil {
		ctrl.aiFeedback(err)
		return false
	}
	value := proposal.ProposedText
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) || strings.HasPrefix(value, "\ufeff") || len(value) > workspace.MaxDocumentSize {
		ctrl.state.showToast("草稿包含无法保存的字符或超出大小限制", "The draft contains unsavable characters or exceeds the size limit")
		return false
	}
	originalActive := ctrl.state.session.Active
	document := ctrl.state.session.NewDocument()
	value = editproposal.NormalizeNewlines(value, document.Newline())
	if !document.FitsSavedSize(len(value)) {
		ctrl.state.session.RequestClose(ctrl.state.session.Active)
		ctrl.state.session.Active = originalActive
		ctrl.state.showToast("更改超出文档大小限制", "Change exceeds the document size limit")
		return false
	}
	end := utf8.RuneCountInString(value)
	if err := document.EditRange(0, 0, value, session.RangeEditSelection{After: text.Range{Start: end, End: end}}); err != nil {
		ctrl.state.session.RequestClose(ctrl.state.session.Active)
		ctrl.state.session.Active = originalActive
		ctrl.aiFeedback(err)
		return false
	}
	ctrl.finishEditProposal(proposal, editproposal.StatusAccepted)
	ctrl.state.retainSingleDocumentTabs()
	ctrl.state.resetDocumentView()
	if ctrl.state.mode == readMode {
		ctrl.state.mode = editMode
	}
	ctrl.state.deferEditingFocus()
	return true
}
