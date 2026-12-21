package chromestate

import (
	"math"
	"strings"
)

// TextPoint is a byte-offset place in one painted surface in reading order.
type TextPoint struct {
	Surface int
	Offset  int
}

func (p TextPoint) before(other TextPoint) bool {
	return p.Surface < other.Surface || p.Surface == other.Surface && p.Offset < other.Offset
}

// TextRange is the selected part of one surface in byte offsets.
type TextRange struct {
	Anchor, Focus int
}

// Range orders and clamps the offsets to text, snapping to rune boundaries.
func (r TextRange) Range(text []byte) (start, end int) {
	start, end = r.Anchor, r.Focus
	if start > end {
		start, end = end, start
	}
	start = snapRune(text, min(max(start, 0), len(text)))
	end = snapRune(text, min(max(end, 0), len(text)))
	return start, end
}

func snapRune[T string | []byte](text T, offset int) int {
	for offset > 0 && offset < len(text) && text[offset]&0xC0 == 0x80 {
		offset--
	}
	return offset
}

// TextSelection is a pointer/reading selection across painted surfaces.
type TextSelection struct {
	Anchor TextPoint
	Focus  TextPoint
}

// Empty reports whether nothing is selected.
func (s *TextSelection) Empty() bool { return s.Anchor == s.Focus }

// Clear drops the selection.
func (s *TextSelection) Clear() { *s = TextSelection{} }

// Select sets the selection from anchor to focus.
func (s *TextSelection) Select(anchor, focus TextPoint) {
	*s = TextSelection{Anchor: anchor, Focus: focus}
}

// SelectAll selects every character across surfaces whose length is non-zero.
func (s *TextSelection) SelectAll(surfaces int, length func(surface int) int) {
	first, last := -1, -1
	for surface := range surfaces {
		if length(surface) > 0 {
			if first < 0 {
				first = surface
			}
			last = surface
		}
	}
	if first < 0 {
		s.Clear()
		return
	}
	s.Select(TextPoint{Surface: first}, TextPoint{Surface: last, Offset: length(last)})
}

// In returns the selected byte range of one surface.
func (s *TextSelection) In(surface int) TextRange {
	if s.Empty() {
		return TextRange{}
	}
	first, last := s.Anchor, s.Focus
	if last.before(first) {
		first, last = last, first
	}
	if surface < first.Surface || surface > last.Surface {
		return TextRange{}
	}
	if first.Surface == last.Surface {
		return TextRange{Anchor: s.Anchor.Offset, Focus: s.Focus.Offset}
	}
	switch surface {
	case first.Surface:
		return TextRange{Anchor: first.Offset, Focus: math.MaxInt}
	case last.Surface:
		return TextRange{Anchor: 0, Focus: last.Offset}
	}
	return TextRange{Anchor: 0, Focus: math.MaxInt}
}

// Text extracts the selected text across surfaces with separator between
// non-empty pieces.
func (s *TextSelection) Text(surfaces int, separator string, text func(surface int, part TextRange) string) string {
	if s.Empty() {
		return ""
	}
	first, last := s.Anchor.Surface, s.Focus.Surface
	if last < first {
		first, last = last, first
	}
	first, last = max(first, 0), min(last, surfaces-1)
	var out strings.Builder
	for surface := first; surface <= last; surface++ {
		piece := text(surface, s.In(surface))
		if piece == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteString(separator)
		}
		out.WriteString(piece)
	}
	return out.String()
}

// ReadingSelection is the read-mode selection together with the document
// identity it was made against and whether a drag is in progress.
type ReadingSelection struct {
	Selection  TextSelection
	Dragging   bool
	Source     string
	DocumentID int
}

// Valid reports whether the selection still matches the active read-mode
// Markdown document.
func (r *ReadingSelection) Valid(readMode, markdown bool, documentID int, source string) bool {
	return readMode && markdown && r.DocumentID == documentID && r.Source == source
}

// Reset clears the selection, drag flag and document identity.
func (r *ReadingSelection) Reset() { *r = ReadingSelection{} }
