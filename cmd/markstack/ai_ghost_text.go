package main

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/aiclient"
	"markstack/internal/workspace"
)

var aiGhostPillID = controlTree.ID(page, "ai-ghost-accept-pill")

type aiGhostState struct {
	docID      int
	generation uint64
	caretByte  int
	suggestion string
	active     bool
	seq        uint64
	cancel     context.CancelFunc
	debounce   *time.Timer
	failures   int
	nextAfter  time.Time
}

func (state *model) clearAIGhost() {
	if state.ai.ghost.debounce != nil {
		state.ai.ghost.debounce.Stop()
		state.ai.ghost.debounce = nil
	}
	if state.ai.ghost.cancel != nil {
		state.ai.ghost.cancel()
		state.ai.ghost.cancel = nil
	}
	if state.ai.ghost.active || state.ai.ghost.suggestion != "" {
		state.ai.ghost.active = false
		state.ai.ghost.suggestion = ""
		state.invalidator.Invalidate()
	}
}

func (state *model) currentGhostCaretByte() (int, bool) {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || current.Kind != workspace.MarkdownKind || !state.pendingCompositionFocus().IsZero() {
		return 0, false
	}
	committed := current.Editor.CommittedString()
	switch state.mode {
	case editMode, splitMode:
		sel := current.Editor.Selection()
		if sel.Start != sel.End {
			return 0, false
		}
		off := byteOffsetOfRune(committed, sel.End)
		if off < len(committed) && committed[off] != '\n' && committed[off] != '\r' {
			return 0, false
		}
		return off, true
	case renderedMode:
		if !state.rich.active || state.rich.input == nil || state.rich.documentID != current.ID || state.rich.source != committed {
			return 0, false
		}
		sel := state.rich.input.Selection()
		if sel.Start != sel.End || sel.End != state.rich.input.RuneCount() {
			return 0, false
		}
		if state.rich.virtual {
			pos := state.rich.virtualBlock.end - len(state.rich.virtualBlock.suffix)
			return max(0, min(len(committed), pos)), true
		}
		return state.rich.block.End, true
	}
	return 0, false
}

func (state *model) ghostSuggestionValid() bool {
	if !state.labEnabled(labGhostText) || !state.ai.aiEnabled() || !state.ai.ghost.active || state.ai.ghost.suggestion == "" {
		return false
	}
	current := state.session.Current()
	if current == nil || current.ID != state.ai.ghost.docID || state.documentGeneration(current) != state.ai.ghost.generation {
		return false
	}
	caretByte, ok := state.currentGhostCaretByte()
	return ok && caretByte == state.ai.ghost.caretByte
}

func (state *model) onEditorTypingForGhost() {
	state.clearAIGhost()
	if !state.labEnabled(labGhostText) || !state.ai.aiEnabled() {
		return
	}
	if _, ok := state.currentGhostCaretByte(); !ok {
		return
	}
	if !state.ai.ghost.nextAfter.IsZero() && time.Now().Before(state.ai.ghost.nextAfter) {
		return
	}
	state.ai.ghost.seq++
	seq := state.ai.ghost.seq
	state.ai.ghost.debounce = time.AfterFunc(520*time.Millisecond, func() {
		_ = state.dispatchUIAsync(context.Background(), func() {
			if state.ai.ghost.seq == seq {
				state.requestAIGhostCompletion()
			}
		})
	})
}

func (state *model) requestAIGhostCompletion() bool {
	if !state.labEnabled(labGhostText) || !state.ai.aiEnabled() {
		return false
	}
	current := state.session.Current()
	caretByte, ok := state.currentGhostCaretByte()
	if !ok || current == nil {
		return false
	}
	committed := current.Editor.CommittedString()
	if caretByte <= 0 || caretByte > len(committed) {
		return false
	}
	prefixStart := max(0, caretByte-1600)
	for prefixStart < caretByte && !utf8.RuneStart(committed[prefixStart]) {
		prefixStart++
	}
	prefix := strings.TrimRight(committed[prefixStart:caretByte], "\r\n")
	if strings.TrimSpace(prefix) == "" {
		return false
	}
	state.clearAIGhost()
	state.ai.ghost.seq++
	seq := state.ai.ghost.seq
	docID := current.ID
	gen := state.documentGeneration(current)
	cfg := state.ai.config
	ctx, cancel := context.WithCancel(context.Background())
	state.ai.ghost.cancel = cancel

	req := aiclient.ChatRequest{
		SystemPrompt: "You are an inline Markdown autocomplete engine. Continue the user's unfinished sentence naturally in the same language and style. Output ONLY the short continuation text (at most 16 words, single line, no surrounding quotes, do not repeat existing text).",
		Prompt:       prefix,
		MaxTokens:    64,
	}
	return state.startAIMCPWork(func(lifetime context.Context) {
		defer cancel()
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
		var out strings.Builder
		stoppedEarly := false
		runeCount := 0
		err := aiclient.StreamChat(ctx, cfg, req, func(delta string) {
			if stoppedEarly {
				return
			}
			if nl := strings.IndexAny(delta, "\r\n"); nl >= 0 {
				out.WriteString(delta[:nl])
				stoppedEarly = true
				cancel()
				return
			}
			out.WriteString(delta)
			runeCount += utf8.RuneCountInString(delta)
			if runeCount >= 96 {
				stoppedEarly = true
				cancel()
			}
		})
		if !stoppedEarly && (err != nil || ctx.Err() != nil) {
			if err != nil && lifetime.Err() == nil && ctx.Err() == nil {
				_ = state.dispatchUIAsync(context.Background(), func() {
					if state.ai.ghost.seq != seq {
						return
					}
					state.ai.ghost.failures = min(state.ai.ghost.failures+1, 6)
					backoff := min(60*time.Second, time.Second<<state.ai.ghost.failures)
					state.ai.ghost.nextAfter = time.Now().Add(backoff)
				})
			}
			return
		}
		suggestion := cleanGhostSuggestion(out.String())
		_ = state.dispatchUIAsync(context.Background(), func() {
			if state.ai.ghost.seq != seq {
				return
			}
			state.ai.ghost.failures = 0
			state.ai.ghost.nextAfter = time.Time{}
			if suggestion == "" || !state.labEnabled(labGhostText) || !state.ai.aiEnabled() {
				return
			}
			cur := state.session.Current()
			cb, stillOK := state.currentGhostCaretByte()
			if cur == nil || !stillOK || cur.ID != docID || state.documentGeneration(cur) != gen || cb != caretByte {
				return
			}
			state.ai.ghost.docID = docID
			state.ai.ghost.generation = gen
			state.ai.ghost.caretByte = caretByte
			state.ai.ghost.suggestion = suggestion
			state.ai.ghost.active = true
			state.invalidator.Invalidate()
		})
	})
}

func cleanGhostSuggestion(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	if idx := strings.IndexByte(raw, '\n'); idx >= 0 {
		raw = raw[:idx]
	}
	raw = strings.TrimRight(raw, " \t")
	if utf8.RuneCountInString(raw) > 96 {
		runes := []rune(raw)
		raw = string(runes[:96])
	}
	return raw
}

func nextGhostChunk(s string) (chunk, rest string) {
	if s == "" {
		return "", ""
	}
	i := 0
	for i < len(s) {
		r, w := utf8.DecodeRuneInString(s[i:])
		if r == ' ' || r == '\t' {
			i += w
		} else {
			break
		}
	}
	if i >= len(s) {
		return s, ""
	}
	r, w := utf8.DecodeRuneInString(s[i:])
	if r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
		i += w
		for i < len(s) {
			nr, nw := utf8.DecodeRuneInString(s[i:])
			if nr <= unicode.MaxASCII && (unicode.IsLetter(nr) || unicode.IsDigit(nr) || nr == '-' || nr == '\'') {
				i += nw
			} else {
				break
			}
		}
	} else {
		// Advance up to 2 CJK runes or 1 punctuation mark for ergonomic phrase acceptance.
		i += w
		if unicode.Is(unicode.Han, r) && i < len(s) {
			nr, nw := utf8.DecodeRuneInString(s[i:])
			if unicode.Is(unicode.Han, nr) {
				i += nw
			}
		}
	}
	return s[:i], s[i:]
}

func (state *model) acceptAIGhost(wordOnly bool) bool {
	if !state.ghostSuggestionValid() {
		return false
	}
	full := state.ai.ghost.suggestion
	insertText := full
	remainder := ""
	if wordOnly {
		insertText, remainder = nextGhostChunk(full)
	}
	state.clearAIGhost()
	if insertText == "" {
		return false
	}
	switch state.mode {
	case renderedMode:
		if !state.rich.active || state.rich.input == nil {
			return false
		}
		if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextInsert, Text: insertText}); err != nil {
			return false
		}
	case editMode, splitMode:
		if _, err := state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: insertText}); err != nil {
			return false
		}
	default:
		return false
	}
	state.syncDocumentGenerations()
	if remainder != "" {
		if state.ai.ghost.debounce != nil {
			state.ai.ghost.debounce.Stop()
			state.ai.ghost.debounce = nil
		}
		state.ai.ghost.seq++
		if cur := state.session.Current(); cur != nil {
			if cb, ok := state.currentGhostCaretByte(); ok {
				state.ai.ghost.docID = cur.ID
				state.ai.ghost.generation = state.documentGeneration(cur)
				state.ai.ghost.caretByte = cb
				state.ai.ghost.suggestion = remainder
				state.ai.ghost.active = true
			}
		}
	}
	state.invalidator.Invalidate()
	return true
}

func (state *model) onAIGhostKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	if (event.Text == "\\" || event.Key == gfx.KeySpace) && event.Modifiers == gfx.ModifierAlt && state.labEnabled(labGhostText) && state.ai.aiEnabled() {
		state.ai.ghost.failures = 0
		state.ai.ghost.nextAfter = time.Time{}
		if state.requestAIGhostCompletion() {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if !state.ghostSuggestionValid() {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyTab && event.Modifiers == 0 {
		if state.acceptAIGhost(false) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Key == gfx.KeyRight && (event.Modifiers == primaryModifier() || event.Modifiers == gfx.ModifierAlt) {
		if state.acceptAIGhost(true) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		state.clearAIGhost()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (state *model) paintAIGhostOverlay(canvas *gfx.Canvas, palette colors, editorBounds ui.Rect) {
	if !state.ghostSuggestionValid() || editorBounds.Width < 160 || editorBounds.Height < 60 {
		return
	}
	textPreview := state.ai.ghost.suggestion
	hint := state.local("Tab 采纳", "Tab")
	fontSize := palette.textSize(11.5)
	hintW := canvas.TextWidthWeight(hint, palette.textSize(10), gfx.WeightSemibold) + 14
	maxW := min(float32(520), editorBounds.Width-24)
	labelW := min(maxW-hintW-24, canvas.TextWidth(textPreview, fontSize)+8)
	pillW := max(140, labelW+hintW+24)
	pillH := float32(26)

	x := editorBounds.X + 20
	y := editorBounds.Y + editorBounds.Height - pillH - 10
	if state.mode == renderedMode && state.rich.rect.Width > 0 {
		x = max(editorBounds.X+12, min(state.rich.rect.X, editorBounds.X+editorBounds.Width-pillW-12))
		candidateY := state.rich.rect.Y + state.rich.rect.Height + 4
		if candidateY+pillH <= editorBounds.Y+editorBounds.Height-6 {
			y = candidateY
		}
	} else if (state.mode == editMode || state.mode == splitMode) && state.sourceRect.Width > 0 {
		if cur := state.session.Current(); cur != nil {
			src := cur.Editor.CommittedString()
			off := min(len(src), state.ai.ghost.caretByte)
			lineIdx := strings.Count(src[:off], "\n")
			lineH := float32(state.preferences.SourceSize) * 1.55
			x = max(state.sourceRect.X+44, editorBounds.X+24)
			candidateY := state.sourceRect.Y + 18 + float32(lineIdx+1)*lineH + 6
			if candidateY >= editorBounds.Y+16 && candidateY+pillH <= editorBounds.Y+editorBounds.Height-8 {
				y = candidateY
			}
		}
	}
	pill := ui.Rect{X: x, Y: y, Width: pillW, Height: pillH}

	canvas.PushLayer(14)
	defer canvas.PopLayer()
	canvas.Block(pill)
	canvas.Elevate(pill, radiusMD, gfx.ShadowSM)
	canvas.RoundedBorder(pill, radiusMD, 1, palette.borderControl, palette.elevated)

	textRect := ui.Rect{X: pill.X + 10, Y: pill.Y, Width: pill.Width - hintW - 18, Height: pillH}
	canvas.Label(ellipsize(canvas, textPreview, textRect.Width, fontSize), textRect, gfx.TextStyle{
		Size:  fontSize,
		Color: palette.muted,
	})
	badge := ui.Rect{X: pill.X + pill.Width - hintW - 6, Y: pill.Y + 4, Width: hintW, Height: pillH - 8}
	canvas.Rounded(badge, radiusSM, palette.selected)
	canvas.LabelCenter(hint, badge, gfx.TextStyle{Size: palette.textSize(10), Weight: gfx.WeightSemibold, Color: palette.accent})
	canvas.HitWithOptions(aiGhostPillID, pill, state.local("采纳 AI 续写建议", "Accept AI ghost completion"), gfx.HitOptions{
		Role:      gfx.RoleButton,
		SkipFocus: true,
	})
	if canvas.Clicked(aiGhostPillID) {
		canvas.AfterPaint(func() { state.acceptAIGhost(false) })
	}
}
