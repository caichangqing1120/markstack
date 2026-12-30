package markdownedit

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

// multilineBlock admits multiline Paragraphs and Quotes (plain or inline-styled)
// when soft line breaks stay outside inline style spans and contain no hard
// breaks, escapes, HTML entities, or raw HTML.
func multilineBlock(source []byte, node ast.Node, kind Kind, block Block) Block {
	lines := node.Lines()
	if lines.Len() <= 1 {
		return block
	}
	if kind == Quote {
		// Ensure every source line transition carries a literal '>' continuation prefix.
		for idx := 0; idx < lines.Len(); idx++ {
			seg := lines.At(idx)
			if seg.Start < block.Start || seg.Stop > block.End {
				return block
			}
		}
	}
	visible := make([]byte, 0, block.End-block.Start)
	var parts []inlinePart
	lineIdx := 0

	var collect func(ast.Node, int) bool
	collect = func(current ast.Node, inlineDepth int) bool {
		switch typed := current.(type) {
		case *ast.Text:
			if typed.IsRaw() || (typed.HardLineBreak() && kind != ListItem) || typed.Segment.Padding != 0 {
				return false
			}
			segment := typed.Segment
			if segment.Start < block.Start || segment.Stop > block.End || segment.Start > segment.Stop ||
				bytes.ContainsAny(source[segment.Start:segment.Stop], "\\&\r\n") {
				return false
			}
			if segment.Start < segment.Stop {
				start := len(visible)
				visible = append(visible, source[segment.Start:segment.Stop]...)
				parts = append(parts, inlinePart{
					visibleStart: start,
					visibleEnd:   len(visible),
					sourceStart:  segment.Start,
					sourceEnd:    segment.Stop,
					rawStart:     segment.Start,
					rawEnd:       segment.Stop,
					crossSafe:    inlineDepth == 0,
				})
			}
			if typed.SoftLineBreak() || typed.HardLineBreak() {
				if kind == ListItem && !typed.HardLineBreak() {
					return false
				}
				if inlineDepth > 0 || lineIdx+1 >= lines.Len() {
					return false
				}
				nextSeg := lines.At(lineIdx + 1)
				if nextSeg.Start <= segment.Stop || nextSeg.Start > block.End {
					return false
				}
				between := source[segment.Stop:nextSeg.Start]
				if kind == ListItem && (!bytes.HasPrefix(between, []byte("  ")) || len(bytes.Trim(between, " \r\n")) != 0) {
					return false
				}
				if !bytes.ContainsRune(between, '\n') {
					return false
				}
				if kind == Quote && !bytes.ContainsRune(between, '>') {
					return false
				}
				lineIdx++
				visible = append(visible, '\n')
			}
			return true
		case *mathrender.Inline:
			segment := typed.Range
			if segment.Start < block.Start || segment.Stop > block.End {
				return false
			}
			start := len(visible)
			visible = append(visible, segment.Value(source)...)
			parts = append(parts, inlinePart{
				visibleStart: start,
				visibleEnd:   len(visible),
				sourceStart:  segment.Start,
				sourceEnd:    segment.Stop,
				rawStart:     segment.Start,
				rawEnd:       segment.Stop,
				crossSafe:    true,
			})
			return true
		case *ast.Emphasis:
			if typed.Level != 1 && typed.Level != 2 {
				return false
			}
		case *ast.Link:
		case *ast.CodeSpan:
			if !exactCodeSpan(source, block, typed) {
				return false
			}
			segment := typed.FirstChild().(*ast.Text).Segment
			start := len(visible)
			visible = append(visible, source[segment.Start:segment.Stop]...)
			parts = append(parts, inlinePart{
				visibleStart: start,
				visibleEnd:   len(visible),
				sourceStart:  segment.Start,
				sourceEnd:    segment.Stop,
				rawStart:     segment.Start,
				rawEnd:       segment.Stop,
			})
			return true
		case *extast.Strikethrough, *markdownsyntax.Inline:
		default:
			return false
		}
		for child := current.FirstChild(); child != nil; child = child.NextSibling() {
			if !collect(child, inlineDepth+1) {
				return false
			}
		}
		return true
	}

	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		first := len(parts)
		if !collect(child, 0) {
			return block
		}
		if len(parts) == first+1 {
			markInlineGroup(source, block, child, &parts[first])
			_, parts[first].link = child.(*ast.Link)
		}
	}
	if len(parts) == 0 || len(visible) == 0 || lineIdx != lines.Len()-1 {
		return block
	}
	block.Visible, block.Editable, block.styled, block.parts = string(visible), true, true, parts
	block.trailingLink = parts[len(parts)-1].link
	return block
}

func replaceMultilineBlock(source []byte, block Block, value string) ([]byte, error) {
	if sourceFingerprint(source) != block.source {
		return nil, ErrStaleBlock
	}
	if !block.Editable || len(block.parts) == 0 {
		return nil, ErrReadOnlyBlock
	}
	from, to, end := visibleDiff(block.Visible, value)
	if strings.ContainsAny(value[from:end], "\r\n") || strings.ContainsAny(block.Visible[from:to], "\r\n") {
		return nil, ErrReadOnlyBlock
	}
	start, stop := -1, -1
	for _, part := range block.parts {
		if part.link && from == to && from == part.visibleEnd {
			continue
		}
		if from >= part.visibleStart && to <= part.visibleEnd {
			if part.link && from == part.visibleStart && to == part.visibleEnd &&
				strings.TrimSpace(value[from:end]) == "" {
				return nil, ErrReadOnlyBlock
			}
			start = part.sourceStart + from - part.visibleStart
			stop = part.sourceStart + to - part.visibleStart
			break
		}
	}
	if start < block.Start || stop > block.End || start > stop {
		return nil, ErrReadOnlyBlock
	}
	next := make([]byte, 0, len(source)-(stop-start)+(end-from))
	next = append(next, source[:start]...)
	next = append(next, value[from:end]...)
	next = append(next, source[stop:]...)
	for _, candidate := range Parse(next) {
		if candidate.Kind == block.Kind && candidate.Start == block.Start && candidate.Editable && candidate.Visible == value {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}
