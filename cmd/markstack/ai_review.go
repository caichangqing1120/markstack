package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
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

type reviewByteSpan struct {
	start int
	end   int
}

func splitReviewParagraphs(committed string) []reviewByteSpan {
	if committed == "" {
		return nil
	}
	var out []reviewByteSpan
	inPara := false
	paraStart := 0
	paraEnd := 0
	pos := 0
	for pos < len(committed) {
		lineStart := pos
		nl := strings.IndexByte(committed[pos:], '\n')
		var lineEnd, nextPos int
		if nl < 0 {
			lineEnd = len(committed)
			nextPos = len(committed)
		} else {
			lineEnd = pos + nl
			nextPos = lineEnd + 1
		}
		lineBody := strings.TrimSuffix(committed[lineStart:lineEnd], "\r")
		if strings.TrimSpace(lineBody) == "" {
			if inPara {
				out = append(out, reviewByteSpan{start: paraStart, end: paraEnd})
				inPara = false
			}
		} else {
			if !inPara {
				paraStart = lineStart
				inPara = true
			}
			paraEnd = lineEnd
			if paraEnd > lineStart && committed[paraEnd-1] == '\r' {
				paraEnd--
			}
		}
		pos = nextPos
	}
	if inPara {
		out = append(out, reviewByteSpan{start: paraStart, end: paraEnd})
	}
	return out
}

func validReviewByteRange(committed string, start, end int) bool {
	if start < 0 || end <= start || end > len(committed) {
		return false
	}
	if !utf8.RuneStart(committed[start]) {
		return false
	}
	if end < len(committed) && !utf8.RuneStart(committed[end]) {
		return false
	}
	// Never split a CRLF pair.
	if start > 0 && committed[start-1] == '\r' && committed[start] == '\n' {
		return false
	}
	if end > 0 && end < len(committed) && committed[end-1] == '\r' && committed[end] == '\n' {
		return false
	}
	return true
}

const (
	reviewMatchNone      = 0
	reviewMatchUnique    = 1
	reviewMatchAmbiguous = 2
)

func findUniqueSubstringInSpan(committed string, win reviewByteSpan, needle string) (start, end, status int) {
	if needle == "" || win.start < 0 || win.end > len(committed) || win.start >= win.end {
		return 0, 0, reviewMatchNone
	}
	seg := committed[win.start:win.end]
	first := strings.Index(seg, needle)
	if first < 0 {
		return 0, 0, reviewMatchNone
	}
	if nextFrom := first + max(1, len(needle)); nextFrom < len(seg) {
		if strings.Index(seg[nextFrom:], needle) >= 0 {
			return 0, 0, reviewMatchAmbiguous
		}
	}
	absStart := win.start + first
	absEnd := absStart + len(needle)
	if !validReviewByteRange(committed, absStart, absEnd) {
		return 0, 0, reviewMatchNone
	}
	return absStart, absEnd, reviewMatchUnique
}

func buildNewlineNormalizedMap(src string) (norm string, origStart, origEnd []int) {
	var b strings.Builder
	b.Grow(len(src))
	origStart = make([]int, 0, len(src))
	origEnd = make([]int, 0, len(src))
	for i := 0; i < len(src); {
		if src[i] == '\r' && i+1 < len(src) && src[i+1] == '\n' {
			b.WriteByte('\n')
			origStart = append(origStart, i)
			origEnd = append(origEnd, i+2)
			i += 2
			continue
		}
		if src[i] == '\r' {
			b.WriteByte('\n')
			origStart = append(origStart, i)
			origEnd = append(origEnd, i+1)
			i++
			continue
		}
		b.WriteByte(src[i])
		origStart = append(origStart, i)
		origEnd = append(origEnd, i+1)
		i++
	}
	return b.String(), origStart, origEnd
}

func findNewlineFoldedInSpan(committed string, win reviewByteSpan, quote string) (start, end, status int) {
	if quote == "" || win.start < 0 || win.end > len(committed) || win.start >= win.end {
		return 0, 0, reviewMatchNone
	}
	normQuote := strings.ReplaceAll(strings.ReplaceAll(quote, "\r\n", "\n"), "\r", "\n")
	if normQuote == "" {
		return 0, 0, reviewMatchNone
	}
	normSeg, origStart, origEnd := buildNewlineNormalizedMap(committed[win.start:win.end])
	first := strings.Index(normSeg, normQuote)
	if first < 0 {
		return 0, 0, reviewMatchNone
	}
	if nextFrom := first + max(1, len(normQuote)); nextFrom < len(normSeg) {
		if strings.Index(normSeg[nextFrom:], normQuote) >= 0 {
			return 0, 0, reviewMatchAmbiguous
		}
	}
	absStart := win.start + origStart[first]
	absEnd := win.start + origEnd[first+len(normQuote)-1]
	if !validReviewByteRange(committed, absStart, absEnd) {
		return 0, 0, reviewMatchNone
	}
	return absStart, absEnd, reviewMatchUnique
}

func foldReviewRune(r rune) rune {
	switch r {
	case '“', '”', '「', '」', '＂':
		return '"'
	case '‘', '’', '『', '』', '＇':
		return '\''
	default:
		return r
	}
}

func foldReviewText(src string) (folded string, origStart, origEnd []int) {
	var b strings.Builder
	b.Grow(len(src))
	origStart = make([]int, 0, len(src))
	origEnd = make([]int, 0, len(src))
	var buf [utf8.UTFMax]byte

	i := 0
	for i < len(src) {
		r, w := utf8.DecodeRuneInString(src[i:])
		if unicode.IsSpace(r) {
			wsStart := i
			for i < len(src) {
				nr, nw := utf8.DecodeRuneInString(src[i:])
				if !unicode.IsSpace(nr) {
					break
				}
				i += nw
			}
			// Skip leading whitespace and avoid trailing whitespace.
			if b.Len() > 0 && i < len(src) {
				b.WriteByte(' ')
				origStart = append(origStart, wsStart)
				origEnd = append(origEnd, i)
			}
			continue
		}
		fr := foldReviewRune(r)
		n := utf8.EncodeRune(buf[:], fr)
		b.Write(buf[:n])
		for k := 0; k < n; k++ {
			origStart = append(origStart, i)
			origEnd = append(origEnd, i+w)
		}
		i += w
	}
	s := b.String()
	// Trim any trailing space that could have been queued before trailing spaces.
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
		origStart = origStart[:len(s)]
		origEnd = origEnd[:len(s)]
	}
	return s, origStart, origEnd
}

func firstNRunesPrefix(s string, n int) string {
	if n <= 0 || s == "" {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}

func lastNRunesSuffix(s string, n int) string {
	if n <= 0 || s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[len(runes)-n:])
}

func findFoldedOrAnchoredInSpan(committed string, win reviewByteSpan, quote string) (start, end, status int) {
	if quote == "" || win.start < 0 || win.end > len(committed) || win.start >= win.end {
		return 0, 0, reviewMatchNone
	}
	foldedQuote, _, _ := foldReviewText(quote)
	if foldedQuote == "" {
		return 0, 0, reviewMatchNone
	}
	foldedSeg, origStart, origEnd := foldReviewText(committed[win.start:win.end])
	if foldedSeg == "" {
		return 0, 0, reviewMatchNone
	}

	// 3a: whitespace/quote folded exact match via origStart/origEnd map.
	if first := strings.Index(foldedSeg, foldedQuote); first >= 0 {
		if nextFrom := first + max(1, len(foldedQuote)); nextFrom < len(foldedSeg) {
			if strings.Index(foldedSeg[nextFrom:], foldedQuote) >= 0 {
				return 0, 0, reviewMatchAmbiguous
			}
		}
		absStart := win.start + origStart[first]
		absEnd := win.start + origEnd[first+len(foldedQuote)-1]
		if !validReviewByteRange(committed, absStart, absEnd) {
			return 0, 0, reviewMatchNone
		}
		return absStart, absEnd, reviewMatchUnique
	}

	// 3b: dual 12-rune head+tail anchor match on folded text when quote is long enough.
	if utf8.RuneCountInString(foldedQuote) < 24 {
		return 0, 0, reviewMatchNone
	}
	headAnchor := firstNRunesPrefix(foldedQuote, 12)
	tailAnchor := lastNRunesSuffix(foldedQuote, 12)
	if headAnchor == "" || tailAnchor == "" {
		return 0, 0, reviewMatchNone
	}
	var headPositions []int
	for off := 0; off < len(foldedSeg); {
		idx := strings.Index(foldedSeg[off:], headAnchor)
		if idx < 0 {
			break
		}
		headPositions = append(headPositions, off+idx)
		off += idx + 1
	}
	if len(headPositions) == 0 {
		return 0, 0, reviewMatchNone
	}
	var tailPositions []int
	for off := 0; off < len(foldedSeg); {
		idx := strings.Index(foldedSeg[off:], tailAnchor)
		if idx < 0 {
			break
		}
		tailPositions = append(tailPositions, off+idx)
		off += idx + 1
	}
	if len(tailPositions) == 0 {
		return 0, 0, reviewMatchNone
	}

	minSpan := max(len(headAnchor)+len(tailAnchor), len(foldedQuote)*55/100)
	maxSpan := max(len(foldedQuote)*165/100, len(foldedQuote)+64)
	type anchorPair struct {
		absStart int
		absEnd   int
	}
	var candidates []anchorPair
	for _, h := range headPositions {
		for _, t := range tailPositions {
			if t < h+len(headAnchor) {
				continue
			}
			endIdx := t + len(tailAnchor)
			spanLen := endIdx - h
			if spanLen < minSpan || spanLen > maxSpan {
				continue
			}
			absStart := win.start + origStart[h]
			absEnd := win.start + origEnd[endIdx-1]
			if !validReviewByteRange(committed, absStart, absEnd) {
				continue
			}
			candidates = append(candidates, anchorPair{absStart: absStart, absEnd: absEnd})
			if len(candidates) > 1 {
				return 0, 0, reviewMatchAmbiguous
			}
		}
	}
	if len(candidates) == 1 {
		return candidates[0].absStart, candidates[0].absEnd, reviewMatchUnique
	}
	return 0, 0, reviewMatchNone
}

func paragraphWindowsForNote(committed string, paragraphs []reviewByteSpan, paragraph int) (exactWin, neighborWin reviewByteSpan, hasPara bool) {
	if paragraph < 1 || paragraph > len(paragraphs) {
		return reviewByteSpan{}, reviewByteSpan{}, false
	}
	idx := paragraph - 1
	exactWin = paragraphs[idx]
	lo := max(0, idx-1)
	hi := min(len(paragraphs)-1, idx+1)
	neighborWin = reviewByteSpan{start: paragraphs[lo].start, end: paragraphs[hi].end}
	return exactWin, neighborWin, true
}

// resolveReviewQuoteRange resolves an AI editorial review quote to an exact,
// UTF-8- and CRLF-safe byte range in committed via 3-tier matching:
//
//	Level 1: exact verbatim match (target paragraph -> paragraph neighborhood -> full doc)
//	Level 2: newline-normalized match (target paragraph -> neighborhood -> full doc)
//	Level 3: whitespace/quote folded mapping or dual 12-rune anchors in [P-1..P+1] (or full doc)
//
// Ambiguous ties return ok=false to avoid mis-targeted edits.
func resolveReviewQuoteRange(committed, newline string, note aiReviewNote) (start, end int, ok bool) {
	if note.Quote == "" || committed == "" {
		return 0, 0, false
	}
	fullWin := reviewByteSpan{start: 0, end: len(committed)}
	paragraphs := splitReviewParagraphs(committed)
	exactWin, neighborWin, hasPara := paragraphWindowsForNote(committed, paragraphs, note.Paragraph)

	searchScoped := func(fn func(reviewByteSpan) (int, int, int)) (int, int, int) {
		if hasPara {
			if s, e, st := fn(exactWin); st != reviewMatchNone {
				return s, e, st
			}
			if neighborWin != exactWin {
				if s, e, st := fn(neighborWin); st != reviewMatchNone {
					return s, e, st
				}
			}
		}
		return fn(fullWin)
	}

	// Level 1: exact verbatim match.
	if s, e, st := searchScoped(func(win reviewByteSpan) (int, int, int) {
		return findUniqueSubstringInSpan(committed, win, note.Quote)
	}); st == reviewMatchUnique {
		return s, e, true
	} else if st == reviewMatchAmbiguous {
		return 0, 0, false
	}

	// Level 2: newline-normalized match.
	normQuote := editproposal.NormalizeNewlines(note.Quote, newline)
	if normQuote != note.Quote {
		if s, e, st := searchScoped(func(win reviewByteSpan) (int, int, int) {
			return findUniqueSubstringInSpan(committed, win, normQuote)
		}); st == reviewMatchUnique {
			return s, e, true
		} else if st == reviewMatchAmbiguous {
			return 0, 0, false
		}
	}
	if strings.ContainsAny(note.Quote, "\r\n") {
		if s, e, st := searchScoped(func(win reviewByteSpan) (int, int, int) {
			return findNewlineFoldedInSpan(committed, win, note.Quote)
		}); st == reviewMatchUnique {
			return s, e, true
		} else if st == reviewMatchAmbiguous {
			return 0, 0, false
		}
	}

	// Level 3: paragraph neighborhood [P-1..P+1] (or full doc) whitespace/quote folded + dual 12-rune anchors.
	if s, e, st := searchScoped(func(win reviewByteSpan) (int, int, int) {
		return findFoldedOrAnchoredInSpan(committed, win, note.Quote)
	}); st == reviewMatchUnique {
		return s, e, true
	}
	return 0, 0, false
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
		ID:           newMCPRequestID(),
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
