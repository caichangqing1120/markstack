package chromestate

import "strings"

// ReferenceAnchor keeps a viewport attached to the source of its first
// visible block. Fraction measures the offset within a reflowable block.
type ReferenceAnchor struct {
	Byte     int
	Inside   int // Offset within generated embed content. Not a source byte.
	Fraction float32
}

// Rebase uses the unchanged prefix and suffix of an editor transaction.
// For edits spanning multiple blocks, look for a unique surviving line in
// the changed region. A removed anchor falls back to the following text.
// The result is for viewing only, never a source patch.
func (a *ReferenceAnchor) Rebase(before, after string) (removed bool) {
	at := snapRune(before, min(max(a.Byte, 0), len(before)))
	a.Byte = at
	if before == after {
		return false
	}
	start := 0
	for start < min(len(before), len(after)) && before[start] == after[start] {
		start++
	}
	start = snapRune(before, start)
	if at < start {
		return false
	}
	p, q := len(before), len(after)
	for p > start && q > start && before[p-1] == after[q-1] {
		p--
		q--
	}
	if at >= p {
		a.Byte = snapRune(after, q+at-p)
		return false
	}
	lineStart := strings.LastIndexByte(before[:at], '\n') + 1
	lineEnd := len(before)
	if n := strings.IndexByte(before[at:], '\n'); n >= 0 {
		lineEnd = at + n
	}
	line := before[lineStart:lineEnd]
	if len(line) > 0 {
		if i := strings.Index(after, line); i >= 0 && i == strings.LastIndex(after, line) {
			a.Byte = i + at - lineStart
			return false
		}
	}
	a.Byte = snapRune(after, start)
	a.Fraction = 0
	a.Inside = 0
	return true
}

// ReferenceLayout retains explicit preferences across temporary narrow frames.
// The divider is measured from the left (or top), regardless of edit focus.
type ReferenceLayout struct {
	Leading, Stacked     bool
	Horizontal, Vertical float32
}

type ReferenceGeometry struct {
	Stacked                                bool
	Span, Minimum, Divider                 float32
	MainStart, MainSize, RefStart, RefSize float32
}

func (l ReferenceLayout) Geometry(width, height float32) ReferenceGeometry {
	stacked := l.Stacked || width < 660
	span, limit, ratio := width, float32(310), l.Horizontal
	if stacked {
		span, limit, ratio = height, 112, l.Vertical
	}
	span = max(0, span)
	limit = min(span/2, limit)
	if ratio <= 0 {
		ratio = 0.5
	}
	center := max(limit, min(span-limit, span*ratio))
	first, last := max(0, center-0.5), min(span, center+0.5)
	g := ReferenceGeometry{Stacked: stacked, Span: span, Minimum: limit, Divider: center, MainSize: first, RefStart: last, RefSize: span - last}
	if l.Leading {
		g.MainStart, g.RefStart = g.RefStart, g.MainStart
		g.MainSize, g.RefSize = g.RefSize, g.MainSize
	}
	return g
}

func (l *ReferenceLayout) Resize(g ReferenceGeometry, position float32) {
	if g.Span <= 0 {
		return
	}
	fraction := max(g.Minimum, min(g.Span-g.Minimum, position)) / g.Span
	if g.Stacked {
		l.Vertical = fraction
	} else {
		l.Horizontal = fraction
	}
}
