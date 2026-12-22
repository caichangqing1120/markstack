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
	"markstack/internal/aicontext"
	"markstack/internal/editproposal"
	"markstack/internal/mcpbridge"
	"markstack/internal/reviewmatch"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	aiChatReviewBtnID  = controlTree.ID(page, "ai-chat-editorial-review")
	aiReviewLocateIDs  = controlTree.Sub(page, controlTree.Name("ai-review-locate"))
	aiReviewProposeIDs = controlTree.Sub(page, controlTree.Name("ai-review-propose"))
)

type aiReviewNote struct {
	Paragraph   int    `json:"paragraph,omitempty"`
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
	if !ctrl.state.panes.Outline || !ctrl.state.aiChat.selected {
		ctrl.state.panes.Outline = true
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
			citations = append(citations, workspace.NoteSnippet{Path: filepath.Join(ctrl.state.session.Root, filepath.FromSlash(item.relative)), Relative: item.relative, Heading: item.heading, Snippet: aicontext.BoundedUTF8Slice(item.text, 360)})
		}
	}
	if limitedDoc == "" {
		ctrl.state.showToast("请恢复当前文档引用后再审校", "Restore the current document reference before reviewing")
		return
	}
	systemPrompt := "You are MarkStack's calm editorial margin reviewer. Review the user's Markdown document for terminology consistency, logical transitions, clarity, and conciseness. Output ONLY a valid JSON array (1 to 6 items) where each object has keys: \"paragraph\" (optional 1-based paragraph index), \"quote\" (exact verbatim substring from the document, <= 120 chars), \"category\" (one of \"术语一致\", \"逻辑衔接\", \"精炼表达\", \"结构建议\"), \"comment\" (concise constructive note in the document's language), and \"replacement\" (suggested revised text for that exact quote, or empty string if comment-only)."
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

	if !ctrl.startAIStream(stream, cancel, cfg, ctrl.state.mcp.runtime.ClientManager, nil, req, func(update aiStreamUpdate) {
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

func resolveReviewQuoteRange(committed, newline string, note aiReviewNote) (start, end int, ok bool) {
	return reviewmatch.ResolveQuoteRange(committed, newline, reviewmatch.Note{Paragraph: note.Paragraph, Quote: note.Quote})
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
	start, end, ok := resolveReviewQuoteRange(committed, cur.Newline(), note)
	if !ok {
		msg := ctrl.state.local("原文中未找到该片段（可能已被修改）", "Quote no longer matches current document")
		ctrl.state.showToast(msg, msg)
		return
	}
	startRune := utf8.RuneCountInString(committed[:start])
	endRune := startRune + utf8.RuneCountInString(committed[start:end])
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
	start, end, ok := resolveReviewQuoteRange(committed, cur.Newline(), note)
	if !ok {
		msg := ctrl.state.local("原文已变更，无法定位该审校片段", "Quote not found in current document text")
		ctrl.state.showToast(msg, msg)
		return
	}
	originalBytes := committed[start:end]
	proposal := editproposal.Proposal{
		ID:           mcpbridge.NewRequestID(),
		Source:       editproposal.SourceAI,
		DocumentID:   note.baseline.DocumentID,
		Generation:   note.baseline.Generation,
		Path:         note.baseline.Path,
		Start:        start,
		End:          end,
		BaseHash:     note.baseline.BaseHash,
		OriginalText: originalBytes,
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

type aiReviewCardLayout struct {
	headerText    string
	headerRows    []gfx.TextRow
	headerTrunc   bool
	commentRows   []gfx.TextRow
	commentTrunc  bool
	fontSize      float32
	headerLineH   float32
	commentLineH  float32
	headerYOffset float32
	commentYOff   float32
	btnYOffset    float32
	height        float32
}

const (
	aiReviewMaxHeaderRows  = 2
	aiReviewMaxCommentRows = 6
)

func measureAIReviewCardLayout(canvas *gfx.Canvas, palette colors, local func(string, string) string, note aiReviewNote, width float32) aiReviewCardLayout {
	fontSize := palette.textSize(11)
	headerLineH := max(float32(16), fontSize+4)
	commentLineH := max(float32(16), fontSize+5)
	innerW := max(40, width-16)
	headerText := "[" + aiReviewCategory(local, note.Category) + "] “" + note.Quote + "”"

	var headerRows, commentRows []gfx.TextRow
	if canvas != nil {
		headerRows = canvas.WrapRows(nil, headerText, fontSize, gfx.WeightSemibold, innerW)
		commentRows = canvas.WrapRows(nil, note.Comment, fontSize, gfx.WeightRegular, innerW)
	}
	if len(headerRows) == 0 {
		headerRows = []gfx.TextRow{{Start: 0, End: len(headerText)}}
	}
	if len(commentRows) == 0 {
		commentRows = []gfx.TextRow{{Start: 0, End: len(note.Comment)}}
	}
	headerTrunc := len(headerRows) > aiReviewMaxHeaderRows
	if headerTrunc {
		headerRows = headerRows[:aiReviewMaxHeaderRows]
	}
	commentTrunc := len(commentRows) > aiReviewMaxCommentRows
	if commentTrunc {
		commentRows = commentRows[:aiReviewMaxCommentRows]
	}

	const topPad = float32(6)
	const headerGap = float32(4)
	const btnGap = float32(8)
	const btnH = float32(20)
	const bottomPad = float32(6)

	headerH := float32(len(headerRows)) * headerLineH
	commentH := float32(len(commentRows)) * commentLineH
	commentYOff := topPad + headerH + headerGap
	btnYOff := commentYOff + commentH + btnGap
	totalH := btnYOff + btnH + bottomPad

	return aiReviewCardLayout{
		headerText:    headerText,
		headerRows:    headerRows,
		headerTrunc:   headerTrunc,
		commentRows:   commentRows,
		commentTrunc:  commentTrunc,
		fontSize:      fontSize,
		headerLineH:   headerLineH,
		commentLineH:  commentLineH,
		headerYOffset: topPad,
		commentYOff:   commentYOff,
		btnYOffset:    btnYOff,
		height:        totalH,
	}
}

func measureAIReviewCardsHeight(canvas *gfx.Canvas, palette colors, local func(string, string) string, reviews []aiReviewNote, width float32) float32 {
	if len(reviews) == 0 {
		return 0
	}
	var total float32
	for _, note := range reviews {
		layout := measureAIReviewCardLayout(canvas, palette, local, note, width)
		total += layout.height + 6
	}
	return total + 4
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
	curY := y
	innerW := max(40, width-16)
	for i, note := range reviews {
		layout := measureAIReviewCardLayout(canvas, palette, local, note, width)
		card := ui.Rect{X: x, Y: curY, Width: width, Height: layout.height}
		if card.Bottom() > viewport.Y && card.Y < viewport.Bottom() {
			canvas.RoundedBorder(card, radiusSM, 1, palette.border, palette.background)
			headerStyle := gfx.TextStyle{Size: layout.fontSize, Weight: gfx.WeightSemibold, Color: palette.accent}
			for rIdx, row := range layout.headerRows {
				line := layout.headerText[row.Start:row.End]
				if layout.headerTrunc && rIdx == len(layout.headerRows)-1 {
					line = ellipsizeWeight(canvas, strings.TrimRight(line, " \t")+"…", innerW, layout.fontSize, gfx.WeightSemibold)
				}
				canvas.Label(line, ui.Rect{
					X: card.X + 8, Y: card.Y + layout.headerYOffset + float32(rIdx)*layout.headerLineH, Width: innerW, Height: layout.headerLineH,
				}, headerStyle)
			}

			commentStyle := gfx.TextStyle{Size: layout.fontSize, Color: palette.ink}
			for rIdx, row := range layout.commentRows {
				line := note.Comment[row.Start:row.End]
				if layout.commentTrunc && rIdx == len(layout.commentRows)-1 {
					line = ellipsize(canvas, strings.TrimRight(line, " \t")+"…", innerW, layout.fontSize)
				}
				canvas.Label(line, ui.Rect{
					X: card.X + 8, Y: card.Y + layout.commentYOff + float32(rIdx)*layout.commentLineH, Width: innerW, Height: layout.commentLineH,
				}, commentStyle)
			}

			btnY := card.Y + layout.btnYOffset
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
		curY += layout.height + 6
	}
	return curY - y
}
