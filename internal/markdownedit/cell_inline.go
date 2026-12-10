package markdownedit

import (
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
	"strings"
	"unicode/utf8"
)

type cellInlineUnit struct {
	start, end, visibleStart, visibleEnd int
	code                                 bool
	atomic                               bool
}
type cellInlineProjection struct{ units []cellInlineUnit }

// Keep parser-proven inline cells editable without flattening their markers.
// Raw HTML other than a line break remains opaque. Formula/image objects expose
// only their two outer boundaries; their source spelling is never editable text.
func projectInlineCell(source []byte, node ast.Node, cell *Cell, captured map[ast.Node]InlineSpan, softBreaks bool) bool {
	var visible strings.Builder
	p := &cellInlineProjection{}
	add := func(start, end int, value string, code bool) {
		at := visible.Len()
		visible.WriteString(value)
		p.units = append(p.units, cellInlineUnit{start: start, end: end, visibleStart: at, visibleEnd: visible.Len(), code: code})
	}
	var walk func(ast.Node, bool) bool
	walk = func(n ast.Node, code bool) bool {
		switch v := n.(type) {
		case *ast.Text:
			seg := v.Segment
			if seg.Start < cell.Start || seg.Stop > cell.End || seg.Padding != 0 || v.SoftLineBreak() && !softBreaks || v.HardLineBreak() {
				return false
			}
			for at := seg.Start; at < seg.Stop; {
				size, value := cellUnit(string(source[at:seg.Stop]))
				if code && !strings.HasPrefix(string(source[at:seg.Stop]), "\\|") {
					_, size = utf8.DecodeRune(source[at:seg.Stop])
					value = string(source[at : at+size])
				}
				add(at, at+size, value, code)
				at += size
			}
			if v.SoftLineBreak() {
				end := strings.IndexByte(string(source[seg.Stop:cell.End]), '\n')
				if end < 0 {
					return false
				}
				start := seg.Stop + end
				end = start + 1
				if start > seg.Stop && source[start-1] == '\r' {
					start--
				}
				add(start, end, "\n", false)
			}
			return true
		case *extast.TaskCheckBox:
			return true
		case *ast.Emphasis, *ast.Link, *extast.Strikethrough, *markdownsyntax.Inline:
		case *ast.CodeSpan:
			code = true
		case *mathrender.Inline:
			if v.Range.Start < cell.Start || v.Range.Stop > cell.End {
				return false
			}
			add(v.Range.Start, v.Range.Stop, string(v.Range.Value(source)), false)
			p.units[len(p.units)-1].atomic = true
			return true
		case *ast.Image:
			span, ok := captured[n]
			if !ok || span.Span.Start < cell.Start || span.Span.End > cell.End {
				return false
			}
			label := string(source[span.Content.Start:span.Content.End])
			if !strings.HasPrefix(string(source[span.MarkerClose.Start:span.MarkerClose.End]), "](") {
				label = string(source[span.Span.Start:span.Span.End])
			}
			if label == "" {
				label = "\ufffc"
			}
			add(span.Span.Start, span.Span.End, label, false)
			p.units[len(p.units)-1].atomic = true
			return true
		case *ast.RawHTML:
			if v.Segments.Len() != 1 {
				return false
			}
			seg := v.Segments.At(0)
			raw := string(seg.Value(source))
			if raw != "<br>" && raw != "<br/>" && raw != "<br />" {
				return false
			}
			add(seg.Start, seg.Stop, "\n", false)
			return true
		default:
			return false
		}
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			if !walk(child, code) {
				return false
			}
		}
		return true
	}
	for n := node.FirstChild(); n != nil; n = n.NextSibling() {
		if !walk(n, false) {
			return false
		}
	}
	if len(p.units) == 0 {
		return false
	}
	cell.Visible, cell.inline = visible.String(), p
	return true
}

// CellTextBoundary rejects positions inside an embedded object as well as
// positions inside a UTF-8 character. Native pointer/key placement snaps to an
// object's complete visible extent before attempting an edit.
func CellTextBoundary(cell Cell, offset int) bool {
	if offset < 0 || offset > len(cell.Visible) || !utf8.ValidString(cell.Visible[:offset]) {
		return false
	}
	if cell.inline != nil {
		for _, unit := range cell.inline.units {
			if unit.atomic && offset > unit.visibleStart && offset < unit.visibleEnd {
				return false
			}
		}
	}
	return true
}

func CellSnapTextOffset(cell Cell, offset int, forward bool) int {
	offset = max(0, min(offset, len(cell.Visible)))
	for !utf8.ValidString(cell.Visible[:offset]) {
		offset--
	}
	if cell.inline != nil {
		for _, unit := range cell.inline.units {
			if unit.atomic && offset > unit.visibleStart && offset < unit.visibleEnd {
				if forward {
					return unit.visibleEnd
				}
				return unit.visibleStart
			}
		}
	}
	return offset
}

func CellAtomicTextRange(cell Cell, offset int, backward bool) (start, end int, ok bool) {
	if cell.inline != nil {
		for _, unit := range cell.inline.units {
			if unit.atomic && (backward && offset == unit.visibleEnd || !backward && offset == unit.visibleStart) {
				return unit.visibleStart, unit.visibleEnd, true
			}
		}
	}
	return 0, 0, false
}

func CellHasInline(cell Cell) bool { return cell.inline != nil }
func CellCodeAt(cell Cell, offset int) bool {
	if cell.inline == nil {
		return false
	}
	for _, u := range cell.inline.units {
		if offset >= u.visibleStart && offset <= u.visibleEnd {
			return u.code
		}
	}
	return false
}

func replaceLiteralInline(source []byte, block Block, value string) ([]byte, error) {
	if sourceFingerprint(source) != block.source || block.Start < 0 || block.End > len(source) {
		return nil, ErrStaleBlock
	}
	if !block.Editable || !utf8.ValidString(value) {
		return nil, ErrReadOnlyBlock
	}
	start, end, newEnd := visibleDiff(block.Visible, value)
	if start == end && start == newEnd {
		return source, nil
	}
	cell := Cell{Start: block.Start, End: block.End, Visible: block.Visible, inline: block.literalInline}
	if !CellTextBoundary(cell, start) || !CellTextBoundary(cell, end) || strings.ContainsAny(value[start:newEnd], "\r\n") || strings.ContainsAny(block.Visible[start:end], "\r\n") {
		return nil, ErrReadOnlyBlock
	}
	from, to, _ := CellEditRange(string(source), cell, start, end)
	inserted := value[start:newEnd]
	next := make([]byte, 0, len(source)-(to-from)+len(inserted))
	next = append(next, source[:from]...)
	next = append(next, inserted...)
	next = append(next, source[to:]...)
	for _, candidate := range Parse(next) {
		if candidate.Kind == block.Kind && candidate.Start == block.Start && candidate.End == block.End+len(inserted)-(to-from) && candidate.Visible == value && candidate.Editable && candidate.Task == block.Task && candidate.Checked == block.Checked {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}
