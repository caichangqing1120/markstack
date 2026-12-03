package markdownedit

import (
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"markstack/internal/markdownsyntax"
	"strings"
	"unicode/utf8"
)

type cellInlineUnit struct {
	start, end, visibleStart, visibleEnd int
	code                                 bool
}
type cellInlineProjection struct{ units []cellInlineUnit }

// Keep parser-proven inline cells editable without flattening their markers.
// Raw HTML other than a line break and embedded atomic nodes remain opaque.
func projectInlineCell(source []byte, node ast.Node, cell *Cell) bool {
	var visible strings.Builder
	p := &cellInlineProjection{}
	add := func(start, end int, value string, code bool) {
		at := visible.Len()
		visible.WriteString(value)
		p.units = append(p.units, cellInlineUnit{start, end, at, visible.Len(), code})
	}
	var walk func(ast.Node, bool) bool
	walk = func(n ast.Node, code bool) bool {
		switch v := n.(type) {
		case *ast.Text:
			seg := v.Segment
			if seg.Start < cell.Start || seg.Stop > cell.End || seg.Padding != 0 || v.SoftLineBreak() || v.HardLineBreak() {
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
			return true
		case *ast.Emphasis, *ast.Link, *extast.Strikethrough, *markdownsyntax.Inline:
		case *ast.CodeSpan:
			code = true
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
