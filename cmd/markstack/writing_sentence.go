package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// sentenceRange returns byte offsets in the same projection used for caret hits.
func sentenceRange(value string, caret int) (int, int) {
	caret = min(max(0, caret), len(value))
	start := 0
	for i := 0; i < len(value); {
		r, n := utf8.DecodeRuneInString(value[i:])
		i += n
		if !strings.ContainsRune(".!?。！？\r\n", r) {
			continue
		}
		if r == '.' && i < len(value) {
			next, _ := utf8.DecodeRuneInString(value[i:])
			if unicode.IsLetter(next) || unicode.IsDigit(next) {
				continue
			}
		}
		for i < len(value) {
			next, n := utf8.DecodeRuneInString(value[i:])
			if !strings.ContainsRune("!?！？。’”」』）)]\"\r\n", next) {
				break
			}
			i += n
		}
		if caret < i || caret == len(value) && i == len(value) {
			return start, i
		}
		start = i
	}
	return start, len(value)
}

func paintSentenceMask(state *model, canvas *gfx.Canvas, bounds ui.Rect, color ui.Color) {
	rich := &state.rich
	if !rich.active || rich.input == nil || rich.richComposing() {
		return
	}
	value := rich.input.String()
	a, b := sentenceRange(value, rich.input.ByteOffset(rich.input.Caret()))
	left, ok := rich.caretBoundsAt(a, false)
	right, endOK := rich.caretBoundsAt(b, true)
	if !ok || !endOK {
		return
	}
	fill := func(x, y, w, h float32) {
		if w > 0 && h > 0 {
			canvas.Fill(ui.Rect{X: x, Y: y, Width: w, Height: h}, color)
		}
	}
	fill(bounds.X, bounds.Y, bounds.Width, left.Y-bounds.Y)
	fill(bounds.X, left.Y, left.X-bounds.X, left.Height)
	fill(right.X, right.Y, bounds.X+bounds.Width-right.X, right.Height)
	fill(bounds.X, right.Y+right.Height, bounds.Width, bounds.Y+bounds.Height-right.Y-right.Height)
}

func (writing *writingMotion) sentenceSourceRuns(line string, palette colors, runs []components.CodeEditorRun, start, end int) []components.CodeEditorRun {
	if end <= 0 || start >= len(line) {
		return writing.sourceFocusRuns(line, palette, runs, true)
	}
	if start <= 0 && end >= len(line) {
		return markdownSourceRuns(line, palette, runs)
	}
	base := markdownSourceRuns(line, palette, writing.focusRuns[:0])
	writing.focusRuns = base
	runs = runs[:0]
	emit := func(a, b int, c ui.Color) {
		for a < b {
			stop := b
			color := c
			if a < start {
				stop = min(stop, start)
				color = dimmed(c, palette.background)
			} else if a >= end {
				color = dimmed(c, palette.background)
			} else {
				stop = min(stop, end)
			}
			runs = append(runs, components.CodeEditorRun{Start: a, End: stop, Color: color})
			a = stop
		}
	}
	pos := 0
	for _, r := range base {
		emit(pos, r.Start, palette.ink)
		emit(r.Start, r.End, r.Color)
		pos = r.End
	}
	emit(pos, len(line), palette.ink)
	return runs
}
