package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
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

	limitedDoc, _ := mcpTextLimit(docText, aiChatDocumentBytes)
	var citations []workspace.NoteSnippet
	var vaultSection string
	if ctrl.state.session.Root != "" {
		if retrieved, rErr := workspace.HybridRetrieveRelevantNotes(context.Background(), ctrl.state.session.Root, limitedDoc, cur.Path, 3); rErr == nil && len(retrieved) > 0 {
			citations = retrieved
			var buf strings.Builder
			for _, note := range retrieved {
				buf.WriteString("[[" + note.Relative + "]]\n" + note.Snippet + "\n\n")
			}
			vaultSection = "\n\n参考工作区关联笔记（用于核对术语一致性）：\n" + buf.String()
		}
	}

	systemPrompt := "You are MarkStack's calm editorial margin reviewer. Review the user's Markdown document for terminology consistency, logical transitions, clarity, and conciseness. Output ONLY a valid JSON array (1 to 6 items) where each object has exact keys: \"quote\" (exact verbatim substring from the document, <= 120 chars), \"category\" (one of \"术语一致\", \"逻辑衔接\", \"精炼表达\", \"结构建议\"), \"comment\" (concise constructive note in the document's language), and \"replacement\" (suggested revised text for that exact quote, or empty string if comment-only)."
	userPrompt := "请审校以下文档并返回结构化批注 JSON 数组：\n\n<document>\n" + limitedDoc + "\n</document>" + vaultSection

	req := aiclient.ChatRequest{
		SystemPrompt: systemPrompt,
		Prompt:       userPrompt,
		MaxTokens:    16384,
	}
	cfg := ctrl.state.ai.config
	stream, cancel := context.WithCancel(context.Background())
	endStream := ctrl.beginAIStream()
	panel.cancel = func() { cancel(); endStream() }
	panel.seq++
	seq := panel.seq
	if len(panel.messages) >= aiChatStoredMessages {
		panel.messages = slices.Delete(panel.messages, 0, 2)
	}
	userLabel := ctrl.state.local("AI 审校批注：", "AI Editorial Review: ") + cur.Title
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
			message.errText = boundedProposalLabel(aiclient.RedactError(update.err, aiSecrets(cfg)...))
			if notes := parseAIEditorialReviews(message.text); len(notes) > 0 {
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
	panel.autoFollow = true
	ctrl.state.invalidator.Invalidate()
}

func (ctrl aiController) locateAIReviewQuote(quote string) {
	cur := ctrl.state.session.Current()
	if cur == nil || quote == "" {
		return
	}
	committed := cur.Editor.CommittedString()
	byteIdx := strings.Index(committed, quote)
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
	cur := ctrl.state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind || cur.ReadOnly() || cur.Composing() || note.Quote == "" || note.Replacement == "" {
		return
	}
	committed := cur.Editor.CommittedString()
	byteIdx := strings.Index(committed, note.Quote)
	if byteIdx < 0 {
		msg := ctrl.state.local("原文已变更，无法定位该审校片段", "Quote not found in current document text")
		ctrl.state.showToast(msg, msg)
		return
	}
	proposal := editproposal.Proposal{
		ID:           newMCPRequestID(),
		Source:       editproposal.SourceAI,
		DocumentID:   cur.ID,
		Generation:   ctrl.state.documentGeneration(cur),
		Path:         cur.Path,
		Start:        byteIdx,
		End:          byteIdx + len(note.Quote),
		BaseHash:     editproposal.ComputeHash(committed),
		OriginalText: note.Quote,
		ProposedText: note.Replacement,
		Summary:      note.Category + " · " + note.Comment,
		Mode:         editproposal.ModeReplace,
		Status:       editproposal.StatusPending,
		CreatedAt:    time.Now(),
	}
	if err := ctrl.enqueueEditProposal(proposal, nil); err != nil {
		ctrl.aiFeedback(err)
		return
	}
	ctrl.locateAIReviewQuote(note.Quote)
}

func measureAIReviewCardsHeight(reviews []aiReviewNote) float32 {
	if len(reviews) == 0 {
		return 0
	}
	return float32(len(reviews))*86 + 4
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
			headerText := "[" + note.Category + "] “" + note.Quote + "”"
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
			}, false, func() { ctrl.locateAIReviewQuote(noteCopy.Quote) })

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
