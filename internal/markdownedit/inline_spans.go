package markdownedit

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

func withTrailingInlineSpaces(source []byte, block Block) Block {
	if !block.Editable {
		return block
	}
	end := trailingInlineSpaces(source, block.End)
	if end == block.End {
		return block
	}
	visibleEnd := len(block.Visible)
	if block.literalInline != nil {
		for at := block.End; at < end; at++ {
			visible := visibleEnd + at - block.End
			block.literalInline.units = append(block.literalInline.units, cellInlineUnit{
				start: at, end: at + 1, visibleStart: visible, visibleEnd: visible + 1,
			})
		}
	}
	if block.styled && len(block.parts) == 0 {
		block.parts = []inlinePart{{visibleStart: 0, visibleEnd: visibleEnd, sourceStart: block.textFrom, sourceEnd: block.textTo}}
	}
	if block.styled {
		block.parts = append(block.parts, inlinePart{visibleStart: visibleEnd, visibleEnd: visibleEnd + end - block.End, sourceStart: block.End, sourceEnd: end})
	}
	block.Visible += string(source[block.End:end])
	block.End = end
	return block
}
func (block Block) Styled() bool { return block.styled }
func isTextBlock(node ast.Node) bool {
	switch node.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return true
	default:
		return false
	}
}
func simple(source []byte, node ast.Node, kind Kind, fingerprint [32]byte) (block Block) {
	block = readOnly(source, node, kind, fingerprint)
	defer func() { block = literalInlineBlock(source, node, block) }()
	if kind == Heading {
		lineEnd := block.Start
		for lineEnd < len(source) && source[lineEnd] != '\n' {
			lineEnd++
		}
		if a, _, ok := markdownsyntax.CenterHeadingMarkerRange(source, block.Start, lineEnd); ok && (node.Lines().Len() == 0 || block.Start >= a) {
			block.Start, block.End, block.Visible, block.Editable = a, a, "", true
			return block
		}
	}
	if node.Lines().Len() != 1 {
		if kind == Quote || kind == Paragraph || kind == ListItem {
			return multilineBlock(source, node, kind, block)
		}
		return block
	}
	if kind == Heading {
		lineStart := bytes.LastIndexByte(source[:block.Start], '\n') + 1
		if lineStart == 0 && bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
			lineStart = 3
		}
		prefix := bytes.TrimSpace(source[lineStart:block.Start])
		if len(prefix) == 0 || len(prefix) > 6 || len(bytes.Trim(prefix, "#")) != 0 {
			return block
		}
	}
	if kind == Paragraph {
		child := node.FirstChild()
		if child != nil && child.NextSibling() == nil {
			var label ast.Node
			standaloneLink := false
			switch typed := child.(type) {
			case *ast.Emphasis:
				if typed.Level == 1 || typed.Level == 2 {
					label = typed.FirstChild()
				}
			case *ast.Link:
				label = typed.FirstChild()
				standaloneLink = true
			case *ast.CodeSpan:
				if exactCodeSpan(source, block, typed) {
					label = typed.FirstChild()
				}
			}
			if inline, ok := label.(*ast.Text); ok && inline.NextSibling() == nil && !inline.IsRaw() && !inline.SoftLineBreak() && !inline.HardLineBreak() && inline.Segment.Padding == 0 {
				segment := inline.Segment
				if segment.Start >= block.Start && segment.Stop <= block.End && segment.Start < segment.Stop && !bytes.ContainsAny(source[segment.Start:segment.Stop], "\\&\r\n") {
					block.Visible = string(source[segment.Start:segment.Stop])
					block.Editable, block.styled, block.standaloneLink = true, true, standaloneLink
					block.textFrom, block.textTo = segment.Start, segment.Stop
					return withTrailingInlineSpaces(source, block)
				}
			}
		}
	}
	start, end := -1, -1
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		var segment text.Segment
		switch inline := child.(type) {
		case *ast.Text:
			if inline.SoftLineBreak() || inline.HardLineBreak() || inline.IsRaw() {
				return block
			}
			segment = inline.Segment
			if segment.Start >= 0 && segment.Stop <= len(source) && bytes.ContainsAny(source[segment.Start:segment.Stop], "\\&\r\n") {
				return block
			}
		case *mathrender.Inline:
			segment = inline.Range
		case *ast.AutoLink:
			in := autoLinkSpan(source, inline)
			if in.Kind == "" || in.Span != in.Content {
				return block
			}
			segment = text.NewSegment(in.Content.Start, in.Content.End)
		default:
			if kind == Paragraph || kind == Heading || kind == Quote || kind == ListItem {
				if kind == ListItem && node.NextSibling() != nil {
					return block
				}
				if kind == Quote || kind == ListItem {
					plain := false
					for sibling := node.FirstChild(); sibling != nil; sibling = sibling.NextSibling() {
						if leaf, ok := sibling.(*ast.Text); ok && !leaf.IsRaw() && !leaf.SoftLineBreak() && !leaf.HardLineBreak() &&
							leaf.Segment.Start >= 0 && leaf.Segment.Stop <= len(source) && leaf.Segment.Start < leaf.Segment.Stop &&
							len(bytes.TrimSpace(source[leaf.Segment.Start:leaf.Segment.Stop])) > 0 {
							plain = true
							break
						}
					}
					// An explicit link can be the entire body of a list item or
					// quote. Its label offsets are checked by mixedInline below.
					_, onlyLink := node.FirstChild().(*ast.Link)
					if !plain && !(onlyLink && node.FirstChild().NextSibling() == nil) {
						return block
					}
				}
				mixed := mixedInline(source, node, block)
				if kind == Heading {
					for _, part := range mixed.parts {
						if !part.crossSafe && !part.link {
							return block
						}
					}
				}
				return withTrailingInlineSpaces(source, mixed)
			}
			return block
		}
		if segment.Padding != 0 || segment.Start < 0 || segment.Stop > len(source) || segment.Start >= segment.Stop {
			return block
		}
		if start < 0 {
			start = segment.Start
		} else if segment.Start < end || len(bytes.Trim(source[end:segment.Start], " \t")) != 0 {
			return block
		}
		end = segment.Stop
	}
	if start < 0 {
		return block
	}
	visible := source[start:end]
	block.Start, block.End = start, end
	block.Visible, block.Editable = string(visible), true
	return withTrailingInlineSpaces(source, block)
}
func literalInlineBlock(source []byte, node ast.Node, block Block) Block {
	if block.Editable || block.Start < 0 || block.End > len(source) || block.Start > block.End {
		return block
	}
	// A title made entirely of code has no prose anchor for the rendered
	// editor. Keep the existing source-only contract for that standalone span.
	if code, ok := node.FirstChild().(*ast.CodeSpan); ok && block.Kind == Heading && code.NextSibling() == nil {
		return block
	}
	raw := source[block.Start:block.End]
	if !bytes.ContainsAny(raw, "\\&") && !bytes.Contains(raw, []byte("<br")) &&
		!(block.Kind == Heading && bytes.IndexByte(raw, '`') >= 0 && atxHeadingContentStart(source, block.Start)) {
		return block
	}
	cell := Cell{Start: block.Start, End: block.End}
	if !projectInlineCell(source, node, &cell, nil, true) {
		return block
	}
	for _, unit := range cell.inline.units {
		if !unit.atomic && utf8.RuneCountInString(cell.Visible[unit.visibleStart:unit.visibleEnd]) > 1 {
			return block
		}
	}
	block.End -= len(lineEndingBefore(source, block.End))
	block.Visible, block.Editable, block.literalInline = cell.Visible, true, cell.inline
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		switch child.(type) {
		case *ast.Text, *extast.TaskCheckBox, *markdownsyntax.InlineBreak:
		default:
			block.literalStyled = true
		}
	}
	return withTrailingInlineSpaces(source, block)
}
func mixedInline(source []byte, node ast.Node, block Block) Block {
	var visible strings.Builder
	visible.Grow(block.End - block.Start)
	var parts []inlinePart
	var collect func(ast.Node) bool
	collect = func(current ast.Node) bool {
		switch typed := current.(type) {
		case *ast.Text:
			segment := typed.Segment
			if typed.IsRaw() || typed.SoftLineBreak() || typed.HardLineBreak() || segment.Padding != 0 || segment.Start < block.Start || segment.Stop > block.End || segment.Start >= segment.Stop || bytes.ContainsAny(source[segment.Start:segment.Stop], "\\&\r\n") {
				return false
			}
			start := visible.Len()
			visible.Write(source[segment.Start:segment.Stop])
			parts = append(parts, inlinePart{visibleStart: start, visibleEnd: visible.Len(), sourceStart: segment.Start, sourceEnd: segment.Stop})
			return true
		case *mathrender.Inline:
			segment := typed.Range
			if segment.Start < block.Start || segment.Stop > block.End {
				return false
			}
			start := visible.Len()
			visible.Write(segment.Value(source))
			parts = append(parts, inlinePart{visibleStart: start, visibleEnd: visible.Len(), sourceStart: segment.Start, sourceEnd: segment.Stop})
			return true
		case *extast.TaskCheckBox:
			return block.Task
		case *ast.Emphasis:
			if typed.Level != 1 && typed.Level != 2 {
				return false
			}
		case *ast.AutoLink:
			in := autoLinkSpan(source, typed)
			if in.Kind == "" || in.Span != in.Content || in.Span.Start < block.Start || in.Span.End > block.End {
				return false
			}
			start := visible.Len()
			visible.Write(source[in.Span.Start:in.Span.End])
			parts = append(parts, inlinePart{visibleStart: start, visibleEnd: visible.Len(), sourceStart: in.Span.Start, sourceEnd: in.Span.End})
			return true
		case *ast.Link:
		case *ast.CodeSpan:
			if !exactCodeSpan(source, block, typed) {
				return false
			}
			segment := typed.FirstChild().(*ast.Text).Segment
			start := visible.Len()
			visible.Write(source[segment.Start:segment.Stop])
			parts = append(parts, inlinePart{visibleStart: start, visibleEnd: visible.Len(), sourceStart: segment.Start, sourceEnd: segment.Stop})
			return true
		case *extast.Strikethrough, *markdownsyntax.Inline:
		default:
			return false
		}
		for child := current.FirstChild(); child != nil; child = child.NextSibling() {
			if !collect(child) {
				return false
			}
		}
		return true
	}
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		first := len(parts)
		if !collect(child) {
			return block
		}
		if len(parts) == first+1 {
			markInlineGroup(source, block, child, &parts[first])
			_, parts[first].link = child.(*ast.Link)
		}
	}
	if len(parts) == 0 || visible.Len() == 0 {
		return block
	}
	block.Visible, block.Editable, block.styled, block.parts = visible.String(), true, true, parts
	block.trailingLink = parts[len(parts)-1].link
	return block
}
func exactCodeSpan(source []byte, block Block, code *ast.CodeSpan) bool {
	child, ok := code.FirstChild().(*ast.Text)
	if !ok || child.NextSibling() != nil {
		return false
	}
	start, end := child.Segment.Start, child.Segment.Stop
	return start > block.Start && end < block.End && start < end && source[start-1] == '`' && source[end] == '`' && !bytes.ContainsAny(source[start:end], "`\r\n") && bytes.Equal(bytes.TrimSpace(source[start:end]), source[start:end])
}
func markInlineGroup(source []byte, block Block, node ast.Node, part *inlinePart) {
	part.rawStart, part.rawEnd = part.sourceStart, part.sourceEnd
	switch typed := node.(type) {
	case *ast.Text, *mathrender.Inline, *ast.AutoLink:
		part.crossSafe = true
		return
	case *ast.Emphasis:
		if _, ok := typed.FirstChild().(*ast.Text); !ok || typed.FirstChild().NextSibling() != nil {
			return
		}
		marker := typed.Level
		if marker != 1 && marker != 2 {
			return
		}
		part.rawStart, part.rawEnd = part.sourceStart-marker, part.sourceEnd+marker
		if part.rawStart < block.Start || part.rawEnd > block.End {
			return
		}
		open := source[part.rawStart:part.sourceStart]
		close := source[part.sourceEnd:part.rawEnd]
		part.crossSafe = bytes.Equal(open, close) && (bytes.Equal(open, []byte("*")) || bytes.Equal(open, []byte("**")) || bytes.Equal(open, []byte("_")) || bytes.Equal(open, []byte("__")))
	case *extast.Strikethrough:
		if _, ok := typed.FirstChild().(*ast.Text); !ok || typed.FirstChild().NextSibling() != nil {
			return
		}
		part.rawStart, part.rawEnd = part.sourceStart-2, part.sourceEnd+2
		part.crossSafe = part.rawStart >= block.Start && part.rawEnd <= block.End && bytes.Equal(source[part.rawStart:part.sourceStart], []byte("~~")) && bytes.Equal(source[part.sourceEnd:part.rawEnd], []byte("~~"))
	case *ast.CodeSpan:
		if block.Kind == Paragraph && exactCodeSpan(source, block, typed) {
			part.rawStart, part.rawEnd, part.crossSafe = part.sourceStart-1, part.sourceEnd+1, true
		}
	case *markdownsyntax.Inline:
		part.rawStart, part.rawEnd = typed.Open.Start, typed.Close.Stop
		part.crossSafe = part.rawStart >= block.Start && part.rawEnd <= block.End && typed.Open.Stop == part.sourceStart && typed.Close.Start == part.sourceEnd
	}
}
func readOnly(source []byte, node ast.Node, kind Kind, fingerprint [32]byte) Block {
	start, end := len(source), 0
	hasRawInlineHTML := false
	var visit func(ast.Node)
	visit = func(current ast.Node) {
		if _, raw := current.(*ast.RawHTML); raw {
			hasRawInlineHTML = true
		}
		if current.Type() == ast.TypeBlock {
			for index := 0; index < current.Lines().Len(); index++ {
				segment := current.Lines().At(index)
				start = min(start, segment.Start)
				end = max(end, segment.Stop)
			}
		}
		for child := current.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child)
		}
	}
	visit(node)
	if start >= end {
		start = max(0, min(node.Pos(), len(source)-1))
		end = min(len(source), start+1)
	}
	return Block{Kind: kind, Start: start, End: end, HasRawInlineHTML: hasRawInlineHTML, source: fingerprint}
}
