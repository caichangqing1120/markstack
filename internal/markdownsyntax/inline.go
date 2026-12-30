package markdownsyntax

import (
	"bytes"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type Style uint8

const (
	Highlight Style = iota
	Underline
	Subscript
	Superscript
	Keyboard
	ColorSpan
)

var styleTags = [...]string{"mark", "u", "sub", "sup", "kbd", "span"}

type Inline struct {
	ast.BaseInline
	Style           Style
	Open, Close     text.Segment
	ColorHex, BgHex string
}

var kindInline = ast.NewNodeKind("MarkStackInlineStyle")
var kindToken = ast.NewNodeKind("MarkStackInlineToken")

func (*Inline) Kind() ast.NodeKind                 { return kindInline }
func (node *Inline) Dump(source []byte, level int) { ast.DumpHelper(node, source, level, nil, nil) }

type token struct {
	ast.BaseInline
	segment            text.Segment
	style              Style
	shorthand, closing bool
	tagKind            string
	colorHex, bgHex    string
}

func (*token) Kind() ast.NodeKind                 { return kindToken }
func (node *token) Dump(source []byte, level int) { ast.DumpHelper(node, source, level, nil, nil) }

type Markdown struct{}

func (Markdown) Extend(markdown goldmark.Markdown) {
	markdown.Parser().AddOptions(
		nestedListOption{},
		parser.WithInlineParsers(util.Prioritized(inlineParser{}, 350), util.Prioritized(shortcodeParser{}, 360), util.Prioritized(headingAttrParser{}, 365)),
		parser.WithBlockParsers(
			util.Prioritized(dialectBlockParser{}, 785), util.Prioritized(calloutParser{}, 790),
			util.Prioritized(breakParagraph{parser.NewParagraphParser()}, 850),
		),
		parser.WithASTTransformers(util.Prioritized(dialectTabGroupTransformer{}, 95), util.Prioritized(inlinePairs{}, 100)),
	)
	markdown.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(syntaxRenderer{}, 500)))
}

type inlineParser struct{}

func (inlineParser) Trigger() []byte { return []byte{'<', '=', '~', '^', '*', '_'} }

func (inlineParser) Parse(parent ast.Node, reader text.Reader, context parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	if len(line) == 0 || segment.Padding != 0 {
		return nil
	}
	if line[0] == '*' || line[0] == '_' {
		return parseCJKDelimiter(parser.NewEmphasisParser(), parent, reader, context)
	}
	parsed := &token{}
	width := 0
	if line[0] == '<' {
		if n := InlineBreakWidth(string(line[:min(len(line), 6)])); n > 0 {
			reader.Advance(n)
			return &InlineBreak{Range: segment.WithStop(segment.Start + n)}
		}
		for style := Highlight; style <= Keyboard; style++ {
			name := styleTags[style]
			if hasExactTagPrefix(line, name, false) {
				parsed.style, width = style, len(name)+2
				break
			}
			if hasExactTagPrefix(line, name, true) {
				parsed.style, width, parsed.closing = style, len(name)+3, true
				break
			}
		}
		if width == 0 {
			if n, fg, bg, tagKind, ok := parseColorOpenTag(line); ok {
				parsed.style, width = ColorSpan, n
				parsed.colorHex, parsed.bgHex, parsed.tagKind = fg, bg, tagKind
			} else if hasExactTagPrefix(line, "span", true) {
				parsed.style, width, parsed.closing, parsed.tagKind = ColorSpan, 7, true, "span"
			} else if hasExactTagPrefix(line, "font", true) {
				parsed.style, width, parsed.closing, parsed.tagKind = ColorSpan, 7, true, "font"
			}
		}
	} else {
		marker := line[0]
		for width < len(line) && line[width] == marker {
			width++
		}
		if reader.PrecendingCharacter() == rune(marker) {
			return nil
		}
		if marker == '~' && width == 2 {
			return parseCJKDelimiter(extension.NewStrikethroughParser(), parent, reader, context)
		}
		parsed.shorthand = true
		switch {
		case marker == '=' && width == 2:
			parsed.style = Highlight
		case marker == '~' && width == 1:
			parsed.style = Subscript
		case marker == '^' && width == 1:
			parsed.style = Superscript
		default:
			reader.Advance(width)
			return ast.NewTextSegment(segment.WithStop(segment.Start + width))
		}
	}
	if width == 0 {
		return nil
	}
	parsed.segment = segment.WithStop(segment.Start + width)
	reader.Advance(width)
	return parsed
}

type inlinePairs struct{}

func (inlinePairs) Transform(root *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	_ = ast.Walk(root, func(parent ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			return ast.WalkContinue, nil
		}
		var pending [10]*token
		var colors []*token
		colorOverflow := 0
		for child := parent.FirstChild(); child != nil; {
			next := child.NextSibling()
			if mark, ok := child.(*token); ok {
				key := int(mark.style)
				if mark.shorthand && mark.style != Highlight {
					key = 6 + int(mark.style)
				}
				open := pending[key]
				if mark.style == ColorSpan {
					open = nil
					if !mark.closing {
						if len(colors) < 64 && colorOverflow == 0 {
							colors = append(colors, mark)
						} else {
							colorOverflow++
						}
					} else if colorOverflow > 0 {
						colorOverflow--
					} else if len(colors) > 0 && colors[len(colors)-1].tagKind == mark.tagKind {
						open = colors[len(colors)-1]
						colors = colors[:len(colors)-1]
					}
				}
				if open != nil && (mark.closing || mark.shorthand) && validPair(source, open, mark) {
					span := &Inline{Style: mark.style, Open: open.segment, Close: mark.segment, ColorHex: open.colorHex, BgHex: open.bgHex}
					parent.InsertBefore(parent, open, span)
					for inner := open.NextSibling(); inner != mark; {
						following := inner.NextSibling()
						if literal, ok := inner.(*token); ok {
							span.AppendChild(span, ast.NewTextSegment(literal.segment))
							parent.RemoveChild(parent, literal)
						} else {
							span.AppendChild(span, inner)
						}
						inner = following
					}
					parent.RemoveChild(parent, open)
					parent.RemoveChild(parent, mark)
					for index, other := range pending {
						if other != nil && other.segment.Start >= open.segment.Start {
							pending[index] = nil
						}
					}
					// An enclosing non-color style may consume an unmatched color
					// opener. Detached tokens can never pair with a later sibling.
					for len(colors) > 0 && colors[len(colors)-1].Parent() != parent {
						colors = colors[:len(colors)-1]
					}
				} else if !mark.closing && mark.style != ColorSpan {
					pending[key] = mark
				}
			}
			child = next
		}
		for child := parent.FirstChild(); child != nil; {
			next := child.NextSibling()
			if literal, ok := child.(*token); ok {
				parent.ReplaceChild(parent, child, ast.NewTextSegment(literal.segment))
			}
			child = next
		}
		return ast.WalkContinue, nil
	})
}

func validPair(source []byte, open, close *token) bool {
	if open.segment.Stop >= close.segment.Start {
		return false
	}
	body := source[open.segment.Stop:close.segment.Start]
	if bytes.ContainsAny(body, "\r\n") {
		return false
	}
	if !open.shorthand {
		return true
	}
	if len(bytes.TrimSpace(body)) != len(body) {
		return false
	}
	return open.style == Highlight || bytes.IndexFunc(body, unicode.IsSpace) < 0
}

type syntaxRenderer struct{}

func (syntaxRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindInline, renderInline)
	reg.Register(kindInlineBreak, renderInlineBreak)
	reg.Register(kindCallout, renderCallout)
	reg.Register(kindDialectBlock, renderDialectBlock)
	reg.Register(kindEmojiShortcode, renderEmojiShortcode)
}

func renderInline(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	in := node.(*Inline)
	if in.Style == ColorSpan {
		if entering {
			var styles []string
			if in.ColorHex != "" {
				styles = append(styles, "color:"+in.ColorHex)
			}
			if in.BgHex != "" {
				styles = append(styles, "background-color:"+in.BgHex)
			}
			_, _ = writer.WriteString(`<span style="` + strings.Join(styles, ";") + `">`)
		} else {
			_, _ = writer.WriteString("</span>")
		}
		return ast.WalkContinue, nil
	}
	tag := styleTags[in.Style]
	if entering {
		_, _ = writer.WriteString("<" + tag + ">")
	} else {
		_, _ = writer.WriteString("</" + tag + ">")
	}
	return ast.WalkContinue, nil
}

func hasExactTagPrefix(line []byte, name string, closing bool) bool {
	need := len(name) + 2
	if closing {
		need++
	}
	if len(line) < need || line[0] != '<' || line[need-1] != '>' {
		return false
	}
	start := 1
	if closing {
		if line[1] != '/' {
			return false
		}
		start = 2
	}
	return strings.EqualFold(string(line[start:need-1]), name)
}
