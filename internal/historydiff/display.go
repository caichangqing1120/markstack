package historydiff

import (
	"strings"
	"unicode/utf8"
)

type Point struct {
	Line   int
	Offset int // byte offset in display string
}

func (a Point) less(b Point) bool {
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Offset < b.Offset
}

// DisplaySpans maps byte offsets in raw text to byte offsets in display
// text where tabs are expanded to 4 spaces and invalid UTF-8 bytes become U+FFFD.
func DisplaySpans(raw string, spans []InlineSpan) []InlineSpan {
	if len(spans) == 0 {
		return nil
	}
	rawToDisp := make([]int, len(raw)+1)
	dispPos := 0
	for i := 0; i < len(raw); {
		rawToDisp[i] = dispPos
		r, sz := utf8.DecodeRuneInString(raw[i:])
		switch {
		case r == utf8.RuneError && sz == 1 && raw[i] >= utf8.RuneSelf:
			dispPos += len("\uFFFD")
			i++
		case r == '\t':
			dispPos += 4
			i++
		default:
			for k := 1; k < sz && i+k < len(raw); k++ {
				rawToDisp[i+k] = dispPos
			}
			dispPos += sz
			i += sz
		}
	}
	rawToDisp[len(raw)] = dispPos

	out := make([]InlineSpan, 0, len(spans))
	for _, sp := range spans {
		s := max(0, min(sp.Start, len(raw)))
		e := max(s, min(sp.End, len(raw)))
		ds, de := rawToDisp[s], rawToDisp[e]
		if de > ds {
			out = append(out, InlineSpan{Start: ds, End: de, Changed: sp.Changed})
		}
	}
	return out
}

// RawOffset maps a byte offset in display text back to the original
// logical line byte offset so copied text preserves raw tabs and valid UTF-8 boundaries.
func RawOffset(raw string, dispOffset int) int {
	if dispOffset <= 0 || raw == "" {
		return 0
	}
	dispPos := 0
	for i := 0; i < len(raw); {
		if dispPos >= dispOffset {
			return i
		}
		r, sz := utf8.DecodeRuneInString(raw[i:])
		step := sz
		rawStep := sz
		switch {
		case r == utf8.RuneError && sz == 1 && raw[i] >= utf8.RuneSelf:
			step = len("\uFFFD")
			rawStep = 1
		case r == '\t':
			step = 4
			rawStep = 1
		}
		if dispPos+step > dispOffset {
			if dispOffset-dispPos >= step/2 {
				return i + rawStep
			}
			return i
		}
		dispPos += step
		i += rawStep
	}
	return len(raw)
}

// DisplayText and RawOffset must agree on the width of every source unit,
// including runs of invalid UTF-8 (one replacement rune per invalid byte).
func DisplayText(raw string) string {
	if !utf8.ValidString(raw) {
		raw = string([]rune(raw))
	}
	return strings.ReplaceAll(raw, "\t", "    ")
}

type Selection struct {
	anchor, head Point
	dragging     bool
}

func (s *Selection) Begin(at Point) { *s = Selection{anchor: at, head: at, dragging: true} }
func (s *Selection) Move(at Point) {
	if s.dragging {
		s.head = at
	}
}
func (s *Selection) End()          { s.dragging = false }
func (s Selection) Dragging() bool { return s.dragging }
func (s Selection) Ordered() (start, end Point, ok bool) {
	if s.anchor == s.head {
		return Point{}, Point{}, false
	}
	if s.head.less(s.anchor) {
		return s.head, s.anchor, true
	}
	return s.anchor, s.head, true
}

// Text copies the original bytes, never the tabs expanded for display.
// A non-nil full slice selects full-preview mode instead of the diff rows.
func (sel Selection) Text(full []string, diff []Line) string {
	start, end, ok := sel.Ordered()
	if !ok {
		return ""
	}
	lineCount := len(diff)
	if full != nil {
		lineCount = len(full)
	}
	if lineCount == 0 || start.Line < 0 || start.Line >= lineCount {
		return ""
	}
	endLine := min(end.Line, lineCount-1)
	var out strings.Builder
	for lineIdx := start.Line; lineIdx <= endLine; lineIdx++ {
		raw := ""
		if full != nil {
			raw = full[lineIdx]
		} else {
			raw = diff[lineIdx].Text
		}
		from := 0
		if lineIdx == start.Line {
			from = RawOffset(raw, start.Offset)
		}
		to := len(raw)
		if lineIdx == endLine {
			to = RawOffset(raw, end.Offset)
		}
		if from > to {
			from = to
		}
		out.WriteString(raw[from:to])
		if lineIdx < endLine {
			out.WriteByte('\n')
		}
	}
	return out.String()
}
