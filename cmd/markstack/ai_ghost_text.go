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

func (ctrl aiController) clearAIGhost() {
	if ctrl.state.ai.ghost.debounce != nil {
		ctrl.state.ai.ghost.debounce.Stop()
		ctrl.state.ai.ghost.debounce = nil
	}
	if ctrl.state.ai.ghost.cancel != nil {
		ctrl.state.ai.ghost.cancel()
		ctrl.state.ai.ghost.cancel = nil
	}
	if ctrl.state.ai.ghost.active || ctrl.state.ai.ghost.suggestion != "" {
		ctrl.state.ai.ghost.active = false
		ctrl.state.ai.ghost.suggestion = ""
		ctrl.state.invalidator.Invalidate()
	}
}

func (ctrl aiController) currentGhostCaretByte() (int, bool) {
	current := ctrl.state.session.Current()
	if current == nil || current.ReadOnly() || current.Kind != workspace.MarkdownKind || !ctrl.state.pendingCompositionFocus().IsZero() {
		return 0, false
	}
	committed := current.Editor.CommittedString()
	switch ctrl.state.mode {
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
		if !ctrl.state.rich.active || ctrl.state.rich.input == nil || ctrl.state.rich.documentID != current.ID || ctrl.state.rich.source != committed {
			return 0, false
		}
		sel := ctrl.state.rich.input.Selection()
		if sel.Start != sel.End || sel.End != ctrl.state.rich.input.RuneCount() {
			return 0, false
		}
		if ctrl.state.rich.virtual {
			pos := ctrl.state.rich.virtualBlock.end - len(ctrl.state.rich.virtualBlock.suffix)
			return max(0, min(len(committed), pos)), true
		}
		return ctrl.state.rich.block.End, true
	}
	return 0, false
}

func (ctrl aiController) ghostSuggestionValid() bool {
	if !ctrl.state.labEnabled(labGhostText) || !ctrl.state.ai.aiEnabled() || !ctrl.state.ai.ghost.active || ctrl.state.ai.ghost.suggestion == "" {
		return false
	}
	current := ctrl.state.session.Current()
	if current == nil || current.ID != ctrl.state.ai.ghost.docID || ctrl.state.documentGeneration(current) != ctrl.state.ai.ghost.generation {
		return false
	}
	caretByte, ok := ctrl.currentGhostCaretByte()
	return ok && caretByte == ctrl.state.ai.ghost.caretByte
}

func (ctrl aiController) onEditorTypingForGhost() {
	ctrl.clearAIGhost()
	if !ctrl.state.labEnabled(labGhostText) || !ctrl.state.ai.aiEnabled() {
		return
	}
	if _, ok := ctrl.currentGhostCaretByte(); !ok {
		return
	}
	if !ctrl.state.ai.ghost.nextAfter.IsZero() && time.Now().Before(ctrl.state.ai.ghost.nextAfter) {
		return
	}
	ctrl.state.ai.ghost.seq++
	seq := ctrl.state.ai.ghost.seq
	ctrl.state.ai.ghost.debounce = time.AfterFunc(520*time.Millisecond, func() {
		_ = ctrl.state.dispatchUIAsync(context.Background(), func() {
			if ctrl.state.ai.ghost.seq == seq {
				ctrl.requestAIGhostCompletion()
			}
		})
	})
}

func (ctrl aiController) requestAIGhostCompletion() bool {
	if !ctrl.state.labEnabled(labGhostText) || !ctrl.state.ai.aiEnabled() {
		return false
	}
	current := ctrl.state.session.Current()
	caretByte, ok := ctrl.currentGhostCaretByte()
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
	ctrl.clearAIGhost()
	ctrl.state.ai.ghost.seq++
	seq := ctrl.state.ai.ghost.seq
	docID := current.ID
	gen := ctrl.state.documentGeneration(current)
	cfg := ctrl.state.ai.config
	ctx, cancel := context.WithCancel(context.Background())
	ctrl.state.ai.ghost.cancel = cancel

	req := aiclient.ChatRequest{
		SystemPrompt: "You are an inline Markdown autocomplete engine. Continue the user's unfinished sentence naturally in the same language and style. Output ONLY the short continuation text (at most 16 words, single line, no surrounding quotes, do not repeat existing text).",
		Prompt:       prefix,
		MaxTokens:    64,
	}
	return ctrl.startAIMCPWork(func(lifetime context.Context) {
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
				_ = ctrl.state.dispatchUIAsync(context.Background(), func() {
					if ctrl.state.ai.ghost.seq != seq {
						return
					}
					ctrl.state.ai.ghost.failures = min(ctrl.state.ai.ghost.failures+1, 6)
					backoff := min(60*time.Second, time.Second<<ctrl.state.ai.ghost.failures)
					ctrl.state.ai.ghost.nextAfter = time.Now().Add(backoff)
				})
			}
			return
		}
		suggestion := cleanGhostSuggestion(out.String())
		_ = ctrl.state.dispatchUIAsync(context.Background(), func() {
			if ctrl.state.ai.ghost.seq != seq {
				return
			}
			ctrl.state.ai.ghost.failures = 0
			ctrl.state.ai.ghost.nextAfter = time.Time{}
			if suggestion == "" || !ctrl.state.labEnabled(labGhostText) || !ctrl.state.ai.aiEnabled() {
				return
			}
			cur := ctrl.state.session.Current()
			cb, stillOK := ctrl.currentGhostCaretByte()
			if cur == nil || !stillOK || cur.ID != docID || ctrl.state.documentGeneration(cur) != gen || cb != caretByte {
				return
			}
			ctrl.state.ai.ghost.docID = docID
			ctrl.state.ai.ghost.generation = gen
			ctrl.state.ai.ghost.caretByte = caretByte
			ctrl.state.ai.ghost.suggestion = suggestion
			ctrl.state.ai.ghost.active = true
			ctrl.state.invalidator.Invalidate()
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

func (ctrl aiController) acceptAIGhost(wordOnly bool) bool {
	if !ctrl.ghostSuggestionValid() {
		return false
	}
	full := ctrl.state.ai.ghost.suggestion
	insertText := full
	remainder := ""
	if wordOnly {
		insertText, remainder = nextGhostChunk(full)
	}
	ctrl.clearAIGhost()
	if insertText == "" {
		return false
	}
	switch ctrl.state.mode {
	case renderedMode:
		if !ctrl.state.rich.active || ctrl.state.rich.input == nil {
			return false
		}
		if _, err := ctrl.state.onRenderedTextEvent(app.TextEvent{Kind: app.TextInsert, Text: insertText}); err != nil {
			return false
		}
		if cur := ctrl.state.session.Current(); cur != nil && !ctrl.state.rich.richComposing() {
			ctrl.state.syncRendered(cur)
		}
	case editMode, splitMode:
		if _, err := ctrl.state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: insertText}); err != nil {
			return false
		}
	default:
		return false
	}
	ctrl.state.syncDocumentGenerations()
	if remainder != "" {
		if ctrl.state.ai.ghost.debounce != nil {
			ctrl.state.ai.ghost.debounce.Stop()
			ctrl.state.ai.ghost.debounce = nil
		}
		ctrl.state.ai.ghost.seq++
		if cur := ctrl.state.session.Current(); cur != nil {
			if cb, ok := ctrl.currentGhostCaretByte(); ok {
				ctrl.state.ai.ghost.docID = cur.ID
				ctrl.state.ai.ghost.generation = ctrl.state.documentGeneration(cur)
				ctrl.state.ai.ghost.caretByte = cb
				ctrl.state.ai.ghost.suggestion = remainder
				ctrl.state.ai.ghost.active = true
			}
		}
	}
	ctrl.state.invalidator.Invalidate()
	return true
}

func (ctrl aiController) onAIGhostKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	if (event.Text == "\\" || event.Key == gfx.KeySpace) && event.Modifiers == gfx.ModifierAlt && ctrl.state.labEnabled(labGhostText) && ctrl.state.ai.aiEnabled() {
		ctrl.state.ai.ghost.failures = 0
		ctrl.state.ai.ghost.nextAfter = time.Time{}
		if ctrl.requestAIGhostCompletion() {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if !ctrl.ghostSuggestionValid() {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyTab && event.Modifiers == 0 {
		if ctrl.acceptAIGhost(false) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Key == gfx.KeyRight && (event.Modifiers == primaryModifier() || event.Modifiers == gfx.ModifierAlt) {
		if ctrl.acceptAIGhost(true) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		ctrl.clearAIGhost()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (ctrl aiController) paintAIGhostOverlay(canvas *gfx.Canvas, palette colors, editorBounds ui.Rect) {
	if !ctrl.ghostSuggestionValid() || editorBounds.Width < 160 || editorBounds.Height < 60 {
		return
	}
	textPreview := ctrl.state.ai.ghost.suggestion
	hint := ctrl.state.local("Tab 采纳", "Tab")
	fontSize := palette.textSize(11.5)
	hintW := canvas.TextWidthWeight(hint, palette.textSize(10), gfx.WeightSemibold) + 14
	maxW := min(float32(520), editorBounds.Width-24)
	labelW := min(maxW-hintW-24, canvas.TextWidth(textPreview, fontSize)+8)
	pillW := max(140, labelW+hintW+24)
	pillH := float32(26)

	x := editorBounds.X + 20
	y := editorBounds.Y + editorBounds.Height - pillH - 10
	if ctrl.state.mode == renderedMode && ctrl.state.rich.rect.Width > 0 {
		x = max(editorBounds.X+12, min(ctrl.state.rich.rect.X, editorBounds.X+editorBounds.Width-pillW-12))
		candidateY := ctrl.state.rich.rect.Y + ctrl.state.rich.rect.Height + 4
		if candidateY+pillH <= editorBounds.Y+editorBounds.Height-6 {
			y = candidateY
		}
	} else if (ctrl.state.mode == editMode || ctrl.state.mode == splitMode) && ctrl.state.sourceRect.Width > 0 {
		if cur := ctrl.state.session.Current(); cur != nil {
			src := cur.Editor.CommittedString()
			off := min(len(src), ctrl.state.ai.ghost.caretByte)
			lineIdx := strings.Count(src[:off], "\n")
			lineH := float32(ctrl.state.preferences.SourceSize) * 1.55
			x = max(ctrl.state.sourceRect.X+44, editorBounds.X+24)
			candidateY := ctrl.state.sourceRect.Y + 18 + float32(lineIdx+1)*lineH + 6
			if candidateY >= editorBounds.Y+16 && candidateY+pillH <= editorBounds.Y+editorBounds.Height-8 {
				y = candidateY
			}
		}
	}
	pill := ui.Rect{X: x, Y: y, Width: pillW, Height: pillH}

	canvas.PushLayer(layerAIGhostOverlay)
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
	canvas.HitWithOptions(aiGhostPillID, pill, ctrl.state.local("采纳 AI 续写建议", "Accept AI ghost completion"), gfx.HitOptions{
		Role:      gfx.RoleButton,
		SkipFocus: true,
	})
	if canvas.Clicked(aiGhostPillID) {
		canvas.AfterPaint(func() { ctrl.acceptAIGhost(false) })
	}
}
