package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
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

var (
	aiChatReviewBtnID  = controlTree.ID(page, "ai-chat-editorial-review")
	aiReviewLocateIDs  = controlTree.Sub(page, controlTree.Name("ai-review-locate"))
	aiReviewProposeIDs = controlTree.Sub(page, controlTree.Name("ai-review-propose"))
)

type aiReviewNote struct {
	Quote       string `json:"quote"`
	Category    string `json:"category"`
	Comment     string `json:"comment"`
	Replacement string `json:"replacement,omitempty"`
	baseline    editproposal.Proposal
}

func parseAIEditorialReviews(raw string) []aiReviewNote {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	// Extract JSON array [...] even if surrounded by prose or ```json fences.
	start := strings.IndexByte(trimmed, '[')
	end := strings.LastIndexByte(trimmed, ']')
	if start < 0 || end <= start {
		return nil
	}
	candidate := trimmed[start : end+1]
	var parsed []aiReviewNote
	if err := json.Unmarshal([]byte(candidate), &parsed); err != nil {
		return nil
	}
	out := make([]aiReviewNote, 0, len(parsed))
	for _, n := range parsed {
		n.Quote = strings.TrimSpace(n.Quote)
		n.Category = strings.TrimSpace(n.Category)
		n.Comment = strings.TrimSpace(n.Comment)
		n.Replacement = strings.TrimSpace(n.Replacement)
		if n.Quote == "" || n.Comment == "" {
			continue
		}
		if n.Category == "" {
			n.Category = "审校建议"
		}
		out = append(out, n)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func (ctrl aiController) runAIEditorialReview() {
	if !ctrl.state.ai.aiEnabled() {
		ctrl.state.openSettingsSection(settingsAI)
		return
	}
	cur := ctrl.state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind {
		msg := ctrl.state.local("请先打开 Markdown 文档再运行 AI 审校批注", "Open a Markdown document to run AI editorial review")
		ctrl.state.message = msg
		ctrl.state.showToast(msg, msg)
		return
	}
	docText := cur.Editor.CommittedString()
	if strings.TrimSpace(docText) == "" {
		msg := ctrl.state.local("当前文档为空，暂无可审校内容", "Document is empty")
		ctrl.state.message = msg
		ctrl.state.showToast(msg, msg)
		return
	}
	if !ctrl.state.outline || !ctrl.state.aiChat.selected {
		ctrl.state.outline = true
		ctrl.selectRightPane("ai")
	}
	panel := &ctrl.state.aiChat
	if panel.cancel != nil {
		return
	}

	panel.includeDoc = true
	panel.editorialReview = true
	userLabel := fmt.Sprintf(ctrl.state.local("AI 审校批注：%s", "AI Editorial Review: %s"), cur.Title)
	attachments, ready := ctrl.chatContextForSend(userLabel)
	if !ready {
		return
	}
	var limitedDoc string
	var citations []workspace.NoteSnippet
	var references strings.Builder
	var referenceInstructions strings.Builder
	for _, item := range attachments {
		references.WriteString(aiChatReference(item, item.text))
		referenceInstructions.WriteString(aiChatReferenceInstruction(item.marker))
		if item.kind == "document" && item.documentID == cur.ID {
			limitedDoc = item.text
			continue
		}
		if item.relative != "" {
			citations = append(citations, workspace.NoteSnippet{Path: filepath.Join(ctrl.state.session.Root, filepath.FromSlash(item.relative)), Relative: item.relative, Heading: item.heading, Snippet: boundedUTF8Slice(item.text, 360)})
		}
	}
	if limitedDoc == "" {
		ctrl.state.showToast("请恢复当前文档引用后再审校", "Restore the current document reference before reviewing")
		return
	}
	systemPrompt := "You are MarkStack's calm editorial margin reviewer. Review the user's Markdown document for terminology consistency, logical transitions, clarity, and conciseness. Output ONLY a valid JSON array (1 to 6 items) where each object has exact keys: \"quote\" (exact verbatim substring from the document, <= 120 chars), \"category\" (one of \"术语一致\", \"逻辑衔接\", \"精炼表达\", \"结构建议\"), \"comment\" (concise constructive note in the document's language), and \"replacement\" (suggested revised text for that exact quote, or empty string if comment-only)."
	systemPrompt += referenceInstructions.String()
	userPrompt := "请审校以下文档并返回结构化批注 JSON 数组：" + references.String()

	req := aiclient.ChatRequest{
		SystemPrompt: systemPrompt,
		Prompt:       userPrompt,
		MaxTokens:    16384,
	}
	baseline := editproposal.Proposal{DocumentID: cur.ID, Generation: ctrl.state.documentGeneration(cur), Path: cur.Path, BaseHash: editproposal.ComputeHash(docText)}
	cfg := ctrl.state.ai.config
	stream, cancel := context.WithCancel(context.Background())
	endStream := ctrl.beginAIStream()
	panel.cancel = func() { cancel(); endStream() }
	panel.seq++
	seq := panel.seq
	if len(panel.messages) >= aiChatStoredMessages {
		panel.messages = slices.Delete(panel.messages, 0, 2)
	}
	panel.messages = append(panel.messages,
		aiChatMessage{role: "user", text: userLabel},
		aiChatMessage{role: "assistant", streaming: true, stage: aiclient.StageConnecting, providerLabel: ctrl.activeAIStatusLabel(), startedAt: time.Now(), citations: citations},
	)

	if !ctrl.startAIStream(stream, cancel, cfg, ctrl.state.mcp.clientManager, nil, req, func(update aiStreamUpdate) {
		if panel.seq != seq || panel.cancel == nil {
			return
		}
		message := &panel.messages[len(panel.messages)-1]
		if update.stage != "" {
			message.stage = update.stage
		}
		message.reasoning = aiTextTail(message.reasoning+update.reasoning, 2000)
		message.text += update.text
		if update.done {
			message.recovery = aiRecoveryForError(update.err, aiSecrets(cfg)...)
			message.errText = message.recovery.detail
			if message.recovery.kind != "" {
				title, _, _ := aiRecoveryLabels(message.recovery, ctrl.state.local)
				message.errText = title + " · " + message.recovery.detail
			}
			if update.err == nil {
				clearAIErrorRecovery(ctrl.state)
			}
			if notes := parseAIEditorialReviews(message.text); len(notes) > 0 {
				for index := range notes {
					notes[index].baseline = baseline
				}
				message.reviews = notes
				message.text = ctrl.state.local("已生成审校批注卡（点击定位原文或一键转为非破坏性修订建议）：", "Editorial margin notes ready:")
			} else if message.text == "" && message.errText == "" {
				message.errText = ctrl.state.local("AI 未返回审校结果", "AI returned no review notes")
			}
			ctrl.finishAIChat()
		}
	}) {
		ctrl.finishAIChat()
		panel.messages = slices.Delete(panel.messages, len(panel.messages)-2, len(panel.messages))
		return
	}
	panel.autoFollow, panel.editorialReview = true, false
	if panel.context != nil {
		panel.context.visible = false
	}
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) reviewNoteDocument(note aiReviewNote) (*session.Document, error) {
	baseline := note.baseline
	if err := ctrl.proposalDocumentError(baseline.DocumentID, baseline.Generation, baseline.Path); err != nil {
		return nil, err
	}
	current := ctrl.state.session.Current()
	if editproposal.ComputeHash(current.Editor.CommittedString()) != baseline.BaseHash {
		return nil, editproposal.ErrStaleDocument
	}
	return current, nil
}

func (ctrl aiController) locateAIReviewNote(note aiReviewNote) {
	cur, err := ctrl.reviewNoteDocument(note)
	if err != nil {
		ctrl.aiFeedback(err)
		return
	}
	if note.Quote == "" {
		return
	}
	committed := cur.Editor.CommittedString()
	quote := note.Quote
	byteIdx := strings.Index(committed, quote)
	if byteIdx < 0 {
		quote = editproposal.NormalizeNewlines(quote, cur.Newline())
		byteIdx = strings.Index(committed, quote)
	}
	if byteIdx < 0 {
		msg := ctrl.state.local("原文中未找到该片段（可能已被修改）", "Quote no longer matches current document")
		ctrl.state.showToast(msg, msg)
		return
	}
	startRune := utf8.RuneCountInString(committed[:byteIdx])
	endRune := startRune + utf8.RuneCountInString(quote)
	cur.Editor.SetSelection(text.Range{Start: startRune, End: endRune})
	ctrl.state.resetDocumentView()
	ctrl.state.deferEditingFocus()
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) proposeAIReviewFix(note aiReviewNote) {
	cur, err := ctrl.reviewNoteDocument(note)
	if err != nil {
		ctrl.aiFeedback(err)
		return
	}
	if note.Quote == "" || note.Replacement == "" {
		return
	}
	committed := cur.Editor.CommittedString()
	quote := note.Quote
	byteIdx := strings.Index(committed, quote)
	if byteIdx < 0 {
		quote = editproposal.NormalizeNewlines(quote, cur.Newline())
		byteIdx = strings.Index(committed, quote)
	}
	if byteIdx < 0 {
		msg := ctrl.state.local("原文已变更，无法定位该审校片段", "Quote not found in current document text")
		ctrl.state.showToast(msg, msg)
		return
	}
	proposal := editproposal.Proposal{
		ID:           newMCPRequestID(),
		Source:       editproposal.SourceAI,
		DocumentID:   note.baseline.DocumentID,
		Generation:   note.baseline.Generation,
		Path:         note.baseline.Path,
		Start:        byteIdx,
		End:          byteIdx + len(quote),
		BaseHash:     note.baseline.BaseHash,
		OriginalText: quote,
		ProposedText: note.Replacement,
		Summary:      aiReviewCategory(ctrl.state.local, note.Category) + " · " + note.Comment,
		Mode:         editproposal.ModeReplace,
		Status:       editproposal.StatusPending,
		CreatedAt:    time.Now(),
	}
	if err := ctrl.enqueueEditProposal(proposal, nil); err != nil {
		ctrl.aiFeedback(err)
		return
	}
	ctrl.locateAIReviewNote(note)
}

func measureAIReviewCardsHeight(reviews []aiReviewNote) float32 {
	if len(reviews) == 0 {
		return 0
	}
	return float32(len(reviews))*86 + 4
}

func aiReviewCategory(local func(string, string) string, category string) string {
	switch category {
	case "审校建议":
		return local("审校建议", "Review suggestion")
	case "术语一致":
		return local("术语一致", "Terminology")
	case "逻辑衔接":
		return local("逻辑衔接", "Logical flow")
	case "精炼表达":
		return local("精炼表达", "Concise wording")
	case "结构建议":
		return local("结构建议", "Structure")
	default:
		return category
	}
}

func (ctrl aiController) paintAIReviewCards(canvas *gfx.Canvas, palette colors, viewport ui.Rect, msgIdx int, reviews []aiReviewNote, x, y, width float32) float32 {
	if len(reviews) == 0 {
		return 0
	}
	local := ctrl.state.local
	const cardH = float32(80)
	curY := y
	for i, note := range reviews {
		card := ui.Rect{X: x, Y: curY, Width: width, Height: cardH}
		if card.Bottom() > viewport.Y && card.Y < viewport.Bottom() {
			canvas.RoundedBorder(card, radiusSM, 1, palette.border, palette.background)
			headerText := "[" + aiReviewCategory(local, note.Category) + "] “" + note.Quote + "”"
			canvas.Label(ellipsizeWeight(canvas, headerText, card.Width-16, palette.textSize(11), gfx.WeightSemibold), ui.Rect{
				X: card.X + 8, Y: card.Y + 6, Width: card.Width - 16, Height: 16,
			}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.accent})

			canvas.Label(ellipsize(canvas, note.Comment, card.Width-16, palette.textSize(11)), ui.Rect{
				X: card.X + 8, Y: card.Y + 25, Width: card.Width - 16, Height: 18,
			}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.ink})

			btnY := card.Bottom() - 26
			locID := aiReviewLocateIDs.At(msgIdx*16 + i)
			noteCopy := note
			paintAIButton(canvas, palette, locID, local("定位原文", "Locate"), ui.Rect{
				X: card.X + 8, Y: btnY, Width: 64, Height: 20,
			}, false, func() { ctrl.locateAIReviewNote(noteCopy) })

			if note.Replacement != "" && note.Replacement != note.Quote {
				propID := aiReviewProposeIDs.At(msgIdx*16 + i)
				paintAIButton(canvas, palette, propID, local("转为修订建议", "Propose Fix"), ui.Rect{
					X: card.X + 78, Y: btnY, Width: 86, Height: 20,
				}, true, func() { ctrl.proposeAIReviewFix(noteCopy) })
			}
		}
		curY += cardH + 6
	}
	return curY - y
}
