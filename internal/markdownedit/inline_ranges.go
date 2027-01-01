package markdownedit

import (
	"bytes"
	"sort"
	"sync"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	gmparser "github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

// ParseInlines returns source-only metadata for inline commands. It parses once,
// using the same grammar as Parse, without changing source bytes. ParseProjection
// reuses its delimiter capture and collector when blocks and preview metadata
// are also needed, avoiding a separate ParseInlines parse for that revision.
//
// Inlines are ordered by source start, enclosing span first at equal starts.
// Containment describes nesting; all ranges are half-open UTF-8 byte offsets.
// Content includes any spaces/newlines inside delimiters, even when a code
// span's displayed text trims or normalizes them. Link/image MarkerClose includes
// the closing label bracket and destination/reference syntax, but no definition.
func ParseInlines(source []byte) []InlineSpan {
	if len(source) == 0 || !utf8.Valid(source) {
		return nil
	}
	root, captured := parseInlineTree(source)
	return sourceInlines(source, root, captured)
}

// LocateInlines derives caret positions and exact delimiters from the same
// parse. The locator owns its input so a shifted fragment stays independent.
func LocateInlines(source string) (*Locator, []InlineSpan) {
	return LocateInlinesWithBlocks(source, nil)
}

// LocateInlinesWithBlocks visits the editable blocks before converting them
// to caret projections. The visitor may copy display values but must not
// mutate or retain the borrowed blocks. Both views share one Markdown parse.
func LocateInlinesWithBlocks(source string, visit func([]Block)) (*Locator, []InlineSpan) {
	if source == "" || !utf8.ValidString(source) {
		if visit != nil {
			visit(Parse([]byte(source)))
		}
		return NewLocator([]byte(source)), nil
	}
	raw := []byte(source)
	root, projection := parseInlineBlocks(raw)
	if visit != nil {
		visit(projection.Blocks)
	}
	return buildLocator(raw, root, projection.Blocks), projection.Inlines
}

// parseInlineBlocks is for validated UTF-8. Callers that need editable
// block data must take it before handing the blocks to buildLocator.
func parseInlineBlocks(source []byte) (ast.Node, Projection) {
	root, captured := parseInlineTree(source)
	_, metadata, hasMetadata := projectionReader(source)
	return root, Projection{
		Blocks:  blocksFromAST(source, root, sourceFingerprint(source), metadata, hasMetadata, captured),
		Inlines: sourceInlines(source, root, captured),
	}
}

func parseInlineTree(source []byte) (ast.Node, map[ast.Node]InlineSpan) {
	var context *inlineRangeContext
	root := parseHeadingSource(source, func(reader text.Reader) ast.Node {
		context = &inlineRangeContext{Context: gmparser.NewContext(), captured: make(map[ast.Node]InlineSpan)}
		return inlineRangesParser().Parse(reader, gmparser.WithContext(context))
	})
	return root, context.captured
}

// Keep capture state on this parse only. Registering another global goldmark
// ContextKey would enlarge the context store of every legacy/render parse too.
type inlineRangeContext struct {
	gmparser.Context
	captured map[ast.Node]InlineSpan
}

// Capture reader positions before goldmark trims code whitespace or discards
// link syntax. In particular, child text cannot locate empty image labels,
// nested destinations, titles with ')', or reference-link suffixes accurately.
// The block-only Parse path does not pay for this capture state.
var inlineRangesParser = sync.OnceValue(func() gmparser.Parser {
	inline := gmparser.DefaultInlineParsers()
	for i := range inline {
		switch inline[i].Value {
		case gmparser.NewLinkParser(), gmparser.NewCodeSpanParser():
			inline[i].Value = inlineRangeParser{inline[i].Value.(gmparser.InlineParser)}
		}
	}
	return goldmark.New(
		goldmark.WithParser(gmparser.NewParser(
			gmparser.WithBlockParsers(gmparser.DefaultBlockParsers()...),
			emptyChildOption(),
			gmparser.WithInlineParsers(inline...),
			gmparser.WithParagraphTransformers(gmparser.DefaultParagraphTransformers()...),
		)),
		goldmark.WithExtensions(extension.GFM, mathrender.Markdown{}, markdownsyntax.Markdown{}),
	).Parser()
})

type inlineRangeParser struct{ gmparser.InlineParser }

func (p inlineRangeParser) CloseBlock(parent ast.Node, reader text.Reader, context gmparser.Context) {
	if closer, ok := p.InlineParser.(gmparser.CloseBlocker); ok {
		closer.CloseBlock(parent, reader, context)
	}
}

func (p inlineRangeParser) Parse(parent ast.Node, reader text.Reader, context gmparser.Context) ast.Node {
	_, before := reader.Position()
	node := p.InlineParser.Parse(parent, reader, context)
	_, after := reader.Position()
	var in InlineSpan
	switch n := node.(type) {
	case *ast.Link:
		in = inlineSourceSpan("link", n.Pos(), n.Pos()+1, before.Start, after.Start)
		in.Destination = string(n.Destination)
	case *ast.Image:
		in = inlineSourceSpan("image", n.Pos(), n.Pos()+2, before.Start, after.Start)
	case *ast.CodeSpan:
		input := reader.Source()
		width := 0
		for before.Start+width < len(input) && input[before.Start+width] == '`' {
			width++
		}
		in = inlineSourceSpan("code", before.Start, before.Start+width, after.Start-width, after.Start)
	default:
		return node
	}
	context.(*inlineRangeContext).captured[node] = in
	return node
}

func inlineSourceSpan(kind string, start, contentStart, contentEnd, end int) InlineSpan {
	return InlineSpan{Kind: kind, Span: Span{start, end}, MarkerOpen: Span{start, contentStart}, Content: Span{contentStart, contentEnd}, MarkerClose: Span{contentEnd, end}}
}

// AutoLink stores its label outside the child list. GFM's linkifier can
// report Pos before one consumed prefix character. Keep that character in
// the preceding text and use the same verified range for editing and paint.
func autoLinkSpan(source []byte, n *ast.AutoLink) InlineSpan {
	start, label := n.Pos(), n.Label(source)
	if start < 0 || start >= len(source) || len(label) == 0 {
		return InlineSpan{}
	}
	body := start
	if source[start] == '<' {
		body++
	} else if bytes.ContainsRune([]byte(" *_~("), rune(source[start])) {
		start++
		body = start
	}
	end := body + len(label)
	if end > len(source) || !bytes.Equal(source[body:end], label) {
		return InlineSpan{}
	}
	if body == start {
		in := inlineSourceSpan("link", start, body, end, end)
		in.Destination = string(n.URL(source))
		if n.AutoLinkType == ast.AutoLinkEmail {
			in.Destination = "mailto:" + in.Destination
		}
		return in
	}
	if end < len(source) && source[end] == '>' {
		return inlineSourceSpan("link", start, body, end, end+1)
	}
	return InlineSpan{}
}

// sourceInlines visits the parsed tree once in postorder. Returning the entire
// source extent of a child (including its markers) keeps outer emphasis ranges
// correct around links, images, formulas, custom styles and nested emphasis.
func sourceInlines(source []byte, root ast.Node, captured map[ast.Node]InlineSpan) []InlineSpan {
	return collectSourceInlines(source, root, captured, nil)
}

// observe visits projection nodes alongside the inline range collector. A false
// result suppresses projection observations below an atomic card, while inline
// ranges inside that card are still collected for its own editor.
func collectSourceInlines(source []byte, root ast.Node, captured map[ast.Node]InlineSpan, observe func(ast.Node) bool) []InlineSpan {
	var ranges []InlineSpan
	var visit func(ast.Node, bool) Span
	visit = func(node ast.Node, observing bool) Span {
		if observing && observe != nil {
			observing = observe(node)
		}
		content := Span{len(source), -1}
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			r := visit(child, observing)
			if r.Start <= r.End {
				content.Start, content.End = min(content.Start, r.Start), max(content.End, r.End)
			}
		}
		var in InlineSpan
		if tracked, ok := captured[node]; ok {
			in = tracked
		} else {
			switch n := node.(type) {
			case *ast.Text:
				return Span{n.Segment.Start, n.Segment.Stop}
			case *markdownsyntax.InlineBreak:
				return Span{n.Range.Start, n.Range.Stop}
			case *markdownsyntax.EmojiShortcode:
				return Span{n.Range.Start, n.Range.Stop}
			case *ast.RawHTML:
				if n.Segments.Len() > 0 {
					return Span{n.Segments.At(0).Start, n.Segments.At(n.Segments.Len() - 1).Stop}
				}
			case *ast.AutoLink:
				in = autoLinkSpan(source, n)
			case *markdownsyntax.Inline:
				kind := [...]string{"highlight", "underline", "subscript", "superscript", "keyboard", "colorspan"}[n.Style]
				in = inlineSourceSpan(kind, n.Open.Start, n.Open.Stop, n.Close.Start, n.Close.Stop)
				in.ColorHex, in.BgHex = n.ColorHex, n.BgHex
			case *mathrender.Inline:
				w := n.DelimiterWidth(source)
				in = inlineSourceSpan("math", n.Range.Start, n.Range.Start+w, n.Range.Stop-w, n.Range.Stop)
			case *ast.Emphasis:
				kind := "emphasis"
				if n.Level == 2 {
					kind = "strong"
				}
				in = delimitedSourceSpan(source, kind, content, n.Level, "*_")
			case *extast.Strikethrough:
				in = delimitedSourceSpan(source, "strike", content, 2, "~")
			}
		}
		if in.Kind == "" || in.Span.Start < 0 || in.Span.Start > in.Content.Start || in.Content.Start > in.Content.End || in.Content.End > in.Span.End || in.Span.End > len(source) {
			return content
		}
		ranges = append(ranges, in)
		return in.Span
	}
	visit(root, true)
	sort.SliceStable(ranges, func(i, j int) bool {
		if ranges[i].Span.Start == ranges[j].Span.Start {
			return ranges[i].Span.End > ranges[j].Span.End
		}
		return ranges[i].Span.Start < ranges[j].Span.Start
	})
	return ranges
}

func delimitedSourceSpan(source []byte, kind string, content Span, width int, markers string) InlineSpan {
	start, end := content.Start-width, content.End+width
	if width < 1 || start < 0 || content.End < content.Start || end > len(source) {
		return InlineSpan{}
	}
	open, close := source[start:content.Start], source[content.End:end]
	if !bytes.ContainsRune([]byte(markers), rune(open[0])) || !bytes.Equal(open, bytes.Repeat(open[:1], width)) || !bytes.Equal(open, close) {
		return InlineSpan{}
	}
	return inlineSourceSpan(kind, start, content.Start, content.End, end)
}
