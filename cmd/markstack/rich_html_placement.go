package main

import (
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type htmlTextSegment struct {
	start, end int
	bounds     ui.Rect
	style      gfx.TextStyle
}

func htmlTextAdvance(canvas *gfx.Canvas, value string, style gfx.TextStyle) float32 {
	total := float32(0)
	previous := 0
	for offset, character := range value {
		if !unicode.In(character, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			continue
		}
		total += canvas.TextWidthStyle(value[previous:offset], style)
		end := offset + utf8.RuneLen(character)
		total += max(canvas.TextWidthStyle(value[offset:end], style), style.Size)
		previous = end
	}
	total += canvas.TextWidthStyle(value[previous:], style)
	return max(canvas.TextWidthStyle(value, style), total)
}

func htmlTextOffsetAt(canvas *gfx.Canvas, value string, style gfx.TextStyle, x float32) int {
	previousWidth, previousOffset := float32(0), 0
	for offset, character := range value {
		end := offset + utf8.RuneLen(character)
		width := htmlTextAdvance(canvas, value[:end], style)
		if x < (previousWidth+width)/2 {
			return previousOffset
		}
		previousWidth, previousOffset = width, end
	}
	return len(value)
}

func (view *richHTMLView) OffsetAt(point ui.Point) (int, bool) {
	if view.input == nil || view.wrapCanvas == nil || len(view.segments) == 0 {
		return 0, false
	}
	value := view.input.String()
	var nearest *htmlTextSegment
	for i := range view.segments {
		segment := &view.segments[i]
		if point.Y >= segment.bounds.Y && point.Y < segment.bounds.Y+segment.bounds.Height {
			nearest = segment
			if point.X < segment.bounds.X+segment.bounds.Width {
				end := min(segment.end, len(value))
				return segment.start + htmlTextOffsetAt(view.wrapCanvas, value[segment.start:end], segment.style, point.X-segment.bounds.X), true
			}
		}
	}
	if nearest != nil {
		return nearest.end, true
	}
	if point.Y < view.segments[0].bounds.Y {
		return 0, true
	}
	return len(value), true
}

func (view *richHTMLView) CaretBounds() (ui.Rect, bool) {
	if view.input == nil || view.wrapCanvas == nil || len(view.segments) == 0 {
		return ui.Rect{}, false
	}
	value := view.input.String()
	caret := byteOffsetOfRune(value, view.input.Caret())
	for index := len(view.segments) - 1; index >= 0; index-- {
		segment := view.segments[index]
		if caret < segment.start {
			continue
		}
		end := min(caret, segment.end, len(value))
		x := segment.bounds.X + htmlTextAdvance(view.wrapCanvas, value[segment.start:end], segment.style)
		return ui.Rect{X: x, Y: segment.bounds.Y, Width: 1, Height: segment.style.Size * 1.4}, true
	}
	return ui.Rect{}, false
}

func (view *richHTMLView) containsActivePoint(point ui.Point) bool {
	for _, segment := range view.segments {
		if contains(segment.bounds, point) {
			return true
		}
	}
	return false
}

func (view *richHTMLView) moveKey(event gfx.KeyEvent) bool {
	if view.input == nil || len(view.segments) == 0 || view.wrapCanvas == nil {
		return false
	}
	value := view.input.String()
	caret := byteOffsetOfRune(value, view.input.Caret())
	index := 0
	for segmentIndex, segment := range view.segments {
		if caret >= segment.start {
			index = segmentIndex
		}
	}
	first, last := index, index
	for first > 0 && view.segments[first-1].bounds.Y == view.segments[index].bounds.Y {
		first--
	}
	for last+1 < len(view.segments) && view.segments[last+1].bounds.Y == view.segments[index].bounds.Y {
		last++
	}
	target := caret
	switch event.Key {
	case gfx.KeyHome:
		target = view.segments[first].start
		view.goalActive = false
	case gfx.KeyEnd:
		target = view.segments[last].end
		view.goalActive = false
	case gfx.KeyUp, gfx.KeyDown:
		next := first - 1
		if event.Key == gfx.KeyDown {
			next = last + 1
		}
		if next < 0 || next >= len(view.segments) {
			view.goalActive = false
			return false
		}
		caretBounds, ok := view.CaretBounds()
		if !ok {
			return false
		}
		goal := caretBounds.X
		if view.goalActive && view.goalCaret == caret {
			goal = view.goalX
		}
		segment := view.segments[next]
		if offset, ok := view.OffsetAt(ui.Point{X: goal, Y: segment.bounds.Y + segment.bounds.Height/2}); ok {
			target = offset
		}
		view.goalX, view.goalCaret, view.goalActive = goal, target, true
	default:
		view.goalActive = false
		return false
	}
	target = max(0, min(target, len(value)))
	view.input.MoveTo(utf8.RuneCountInString(value[:target]), event.Modifiers&gfx.ModifierShift != 0)
	return true
}

func paintRichHTMLRun(canvas *gfx.Canvas, value string, style gfx.TextStyle, left, right float32, x, y *float32, lineHeight float32, underline, strike bool, visit func(start, end int, bounds ui.Rect)) {
	position := 0
	for len(value) > 0 {
		available := max(8, right-*x-4)
		row, next := canvas.WrapRow(value, 0, style.Size, style.Weight, available)
		segment := value[row.Start:row.End]
		measured := htmlTextAdvance(canvas, segment, style)
		if measured > right-*x && *x > left {
			*x, *y = left, *y+lineHeight
			continue
		}
		if segment != "" {
			bounds := ui.Rect{X: *x, Y: *y, Width: min(measured+2, right-*x), Height: lineHeight}
			if visit != nil {
				visit(position+row.Start, position+row.End, bounds)
			}
			canvas.Label(segment, bounds, style)
			if underline || strike {
				lineY := *y + lineHeight - 5
				if strike {
					lineY = *y + lineHeight/2
				}
				canvas.Fill(ui.Rect{X: *x, Y: lineY, Width: min(measured, right-*x), Height: 1}, style.Color)
			}
			*x += measured
		}
		if next < 0 {
			break
		}
		position += next
		value = value[next:]
		*x, *y = left, *y+lineHeight
	}
}

func paintRichHTMLText(canvas *gfx.Canvas, value string, style gfx.TextStyle, left, top, width, lineHeight float32) float32 {
	x, y := left, top
	paintRichHTMLRun(canvas, value, style, left, left+width, &x, &y, lineHeight, false, false, nil)
	return max(lineHeight, y-top+lineHeight)
}

func (state *model) paintRichHTMLTable(canvas *gfx.Canvas, palette colors, first, end, leafBase int, left, top, width float32) float32 {
	columns := 1
	for _, cell := range state.html.parsed.Blocks[first:end] {
		columns = max(columns, cell.Column+1)
	}
	cellWidth := width / float32(columns)
	y := top
	for rowStart := first; rowStart < end; {
		rowEnd := rowStart + 1
		for rowEnd < end && state.html.parsed.Blocks[rowEnd].Row == state.html.parsed.Blocks[rowStart].Row {
			rowEnd++
		}
		rowHeight := float32(34)
		for index := rowStart; index < rowEnd; index++ {
			cell := &state.html.parsed.Blocks[index]
			state.html.blockY[index] = y - (state.html.rect.Y - state.html.scroll)
			x := left + float32(cell.Column)*cellWidth
			contentHeight := state.paintRichHTMLBlock(canvas, palette, cell, index, leafBase, x+9, y+4, cellWidth-18)
			rowHeight = max(rowHeight, contentHeight+8)
			leafBase += len(cell.Leaves)
		}
		canvas.Fill(ui.Rect{X: left, Y: y, Width: width, Height: 1}, palette.border)
		for column := 0; column <= columns; column++ {
			canvas.Fill(ui.Rect{X: left + float32(column)*cellWidth, Y: y, Width: 1, Height: rowHeight}, palette.border)
		}
		y += rowHeight
		rowStart = rowEnd
	}
	canvas.Fill(ui.Rect{X: left, Y: y - 1, Width: width, Height: 1}, palette.border)
	return y - top
}
