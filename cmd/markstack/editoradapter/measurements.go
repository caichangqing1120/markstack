package editoradapter

import "github.com/vivaui/viva/gfx"

// Measurements adapts the active canvas text engine for offscreen selection,
// marker and caret geometry without duplicating native font state.
type Measurements struct {
	Canvas *gfx.Canvas
}

func (measure *Measurements) Width(value string, size, weight float32) float32 {
	return measure.Canvas.TextWidthWeight(value, size, weight)
}
func (measure *Measurements) Caret(value string, size, weight float32, offset int) float32 {
	return measure.Canvas.TextCaret(value, size, weight, offset)
}
func (measure *Measurements) Selection(dst []gfx.TextSpan, value string, size, weight float32, start, end int) []gfx.TextSpan {
	return measure.Canvas.TextSelection(dst, value, size, weight, start, end)
}
func (measure *Measurements) OffsetAt(value string, size, weight, position float32) int {
	return measure.Canvas.TextOffsetAt(value, size, weight, position)
}
func (measure *Measurements) WidthStyle(value string, size, weight float32, italic bool) float32 {
	return measure.Canvas.TextWidthStyle(value, gfx.TextStyle{Size: size, Weight: weight, Italic: italic})
}
func (measure *Measurements) CaretStyle(value string, size, weight float32, italic bool, offset int) float32 {
	return measure.Canvas.TextCaretStyle(value, gfx.TextStyle{Size: size, Weight: weight, Italic: italic}, offset)
}
func (measure *Measurements) SelectionStyle(dst []gfx.TextSpan, value string, size, weight float32, italic bool, start, end int) []gfx.TextSpan {
	return measure.Canvas.TextSelectionStyle(dst, value, gfx.TextStyle{Size: size, Weight: weight, Italic: italic}, start, end)
}
func (measure *Measurements) OffsetAtStyle(value string, size, weight float32, italic bool, position float32) int {
	return measure.Canvas.TextOffsetAtStyle(value, gfx.TextStyle{Size: size, Weight: weight, Italic: italic}, position)
}
func (measure *Measurements) WidthFace(value string, style gfx.TextStyle) float32 {
	return measure.Canvas.TextWidthStyle(value, style)
}
func (measure *Measurements) CaretFace(value string, style gfx.TextStyle, offset int) float32 {
	return measure.Canvas.TextCaretStyle(value, style, offset)
}
func (measure *Measurements) SelectionFace(dst []gfx.TextSpan, value string, style gfx.TextStyle, start, end int) []gfx.TextSpan {
	return measure.Canvas.TextSelectionStyle(dst, value, style, start, end)
}
func (measure *Measurements) HitFace(value string, style gfx.TextStyle, position float32) gfx.TextHit {
	return measure.Canvas.TextHitAtStyle(value, style, position)
}
