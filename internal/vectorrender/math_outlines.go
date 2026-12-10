package vectorrender

import "unicode/utf8"

type mathOutline struct {
	advance, up, down float64
	points            []Point
}

// OutlineMathText returns font-independent contours for supported mathematical
// glyphs missing from the publication font. Points are relative to the baseline.
func OutlineMathText(value string, size float64) (width, up, down float64, points []Point) {
	r, n := utf8.DecodeRuneInString(value)
	if n != len(value) {
		return
	}
	glyph, ok := mathOutlines[r]
	if !ok {
		return
	}
	points = make([]Point, len(glyph.points))
	for i, point := range glyph.points {
		points[i] = Point{point.X * size, point.Y * size}
	}
	return glyph.advance * size, glyph.up * size, glyph.down * size, points
}
