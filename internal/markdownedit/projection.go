package markdownedit

import (
	"bytes"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

// Projection contains source metadata for one preview revision. Blocks retain
// Parse's editability and fingerprint contract; Inlines use ParseInlines' exact
// delimiter capture. Neither contains pointers into Viva's reusable span storage.
type Projection struct {
	Blocks     []Block
	Inlines    []InlineSpan
	Technical  []TechnicalSpan
	CodeBodies []Span // Includes code inside lists and block quotes with a single outer editing block.
}

// TechnicalSpan describes a source replacement, before Viva creates its spans.
// A top-level card owns its descendants in the outer preview. Its body is parsed
// separately by the card, just as before; Inlines can still describe that body.
type TechnicalSpan struct {
	Span
	Card            Kind
	Name, Title     string
	Text            string
	ColorHex, BgHex string
	Style           uint8
	Display         *mathrender.Display
}

// ParseProjection parses the source once for both editor and technical preview.
// Local-link discovery deliberately retains its raw GFM grammar: for example a
// link in FrontMatter is clickable in source mode but is not an editing inline.
func ParseProjection(source []byte) Projection {
	return parseProjection(source, nil)
}

func parseProjection(source []byte, inspect func(ast.Node)) Projection {
	if len(source) == 0 {
		return Projection{}
	}
	reader, metadata, hasMetadata := projectionReader(source)
	collector := technicalCollector{source: source}
	if hasMetadata {
		collector.metadata(metadata)
	}
	var result Projection
	fingerprint := sourceFingerprint(source)
	if !utf8.Valid(source) {
		// Legacy technical preview accepts malformed input; editing stays read-only.
		root := parser.Parser().Parse(reader)
		collector.walk(root)
		result.Blocks = []Block{{Kind: Raw, Start: 0, End: len(source), source: fingerprint}}
	} else {
		root, captured := parseInlineTree(source)
		if inspect != nil {
			inspect(root)
		}
		result.Blocks = blocksFromAST(source, root, fingerprint, metadata, hasMetadata, captured)
		result.Inlines = collectSourceInlines(source, root, captured, func(node ast.Node) bool {
			switch node.(type) {
			case *ast.FencedCodeBlock, *ast.CodeBlock:
				lines := node.Lines()
				if lines.Len() > 0 {
					result.CodeBodies = append(result.CodeBodies, Span{Start: lines.At(0).Start, End: lines.At(lines.Len() - 1).Stop})
				}
			}
			return collector.observe(node)
		})
	}
	result.Technical = collector.ranges
	return result
}

// ParseTechnicalSpans collects technical preview spans (cards, math, inline
// markup, emoji shortcodes, Setext headings) through the canonical AST walk.
func ParseTechnicalSpans(source []byte, allowMetadata bool) []TechnicalSpan {
	if len(source) == 0 {
		return nil
	}
	reader := text.NewReader(source)
	collector := technicalCollector{source: source}
	if allowMetadata {
		if metadata, hasMetadata := markdownsyntax.Metadata(string(source)); hasMetadata {
			collector.metadata(metadata)
			reader.Advance(metadata.End)
		} else if bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
			reader.Advance(3)
		}
	} else if bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
		reader.Advance(3)
	}
	collector.walk(parser.Parser().Parse(reader))
	return collector.ranges
}

func projectionReader(source []byte) (text.Reader, markdownsyntax.FrontMatter, bool) {
	reader := text.NewReader(source)
	var metadata markdownsyntax.FrontMatter
	var hasMetadata bool
	trimmed := source
	if bytes.HasPrefix(trimmed, []byte("\xef\xbb\xbf")) {
		trimmed = trimmed[3:]
	}
	if bytes.HasPrefix(trimmed, []byte("---")) {
		metadata, hasMetadata = markdownsyntax.Metadata(string(source))
	}
	if hasMetadata {
		reader.Advance(metadata.End)
	} else if bytes.HasPrefix(source, []byte("\xef\xbb\xbf")) {
		reader.Advance(3)
	}
	return reader, metadata, hasMetadata
}

type technicalCollector struct {
	source []byte
	ranges []TechnicalSpan
}

func (c *technicalCollector) metadata(metadata markdownsyntax.FrontMatter) {
	// The outer card includes the BOM even though the editing block starts after it.
	c.ranges = append(c.ranges, TechnicalSpan{Span: Span{0, metadata.End}, Card: FrontMatter, Text: MetadataBody(string(c.source), metadata)})
}

// Keep unsupported HTML visible and inert. Preserve each line boundary so
// selecting part of a multi-paragraph raw block cannot select the whole block.
func (c *technicalCollector) literalHTML(start, end int) {
	for start < end {
		stop := end
		if n := bytes.IndexByte(c.source[start:end], '\n'); n >= 0 {
			stop = start + n
		}
		line := bytes.TrimSuffix(c.source[start:stop], []byte("\r"))
		if len(bytes.TrimSpace(line)) != 0 {
			c.ranges = append(c.ranges, TechnicalSpan{Span: Span{start, start + len(line)}, Card: Raw})
		}
		start = stop + 1
	}
}

func (c *technicalCollector) observe(node ast.Node) bool {
	switch typed := node.(type) {
	case *markdownsyntax.Callout:
		if node.Parent().Kind() == ast.KindDocument {
			c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Start, typed.End}, Card: Callout,
				Name: typed.Alert.Name, Title: typed.Title, Text: CalloutBody(string(c.source), typed)})
			return false
		}
	case *markdownsyntax.DialectBlock:
		if node.Parent().Kind() == ast.KindDocument {
			if typed.MergedFollowup {
				return false
			}
			switch typed.Dialect {
			case markdownsyntax.DialectCallout:
				c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Start, typed.End}, Card: Callout,
					Name: typed.Alert.Name, Title: typed.Title, Text: typed.BodyText})
			case markdownsyntax.DialectDetails:
				openFlag := "0"
				if typed.OpenByDefault {
					openFlag = "1"
				}
				c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Start, typed.End}, Card: DetailsCard,
					Name: openFlag, Title: typed.Title, Text: typed.BodyText})
			case markdownsyntax.DialectCodeGroup:
				c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Start, typed.End}, Card: CodeGroupCard,
					Text: markdownsyntax.EncodeCodeGroupTabs(typed.Tabs)})
			case markdownsyntax.DialectTab:
				if len(typed.Tabs) >= 2 && typed.GroupEnd > typed.Start {
					c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Start, typed.GroupEnd}, Card: CodeGroupCard,
						Text: markdownsyntax.EncodeCodeGroupTabs(typed.Tabs)})
				} else {
					c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Start, typed.End}, Card: CodeGroupCard,
						Text: markdownsyntax.EncodeCodeGroupTabs([]markdownsyntax.CodeGroupTab{{Label: typed.Title, BodyMarkdown: typed.BodyText}})})
				}
			case markdownsyntax.DialectTransparent:
				c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Start, typed.End}, Card: AlignedHTMLCard,
					Name: "left", Text: typed.BodyText})
			}
			return false
		}
	case *markdownsyntax.InlineBreak:
		if node.Parent().Kind() != ast.KindImage {
			c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Range.Start, typed.Range.Stop}, Text: "\n"})
		}
	case *markdownsyntax.EmojiShortcode:
		if node.Parent().Kind() != ast.KindImage {
			rep := typed.Emoji
			if typed.Hidden {
				rep = "\x00"
			}
			c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Range.Start, typed.Range.Stop}, Text: rep})
		}
	case *markdownsyntax.Inline:
		if node.Parent().Kind() != ast.KindImage {
			flag := uint8(1 << typed.Style)
			c.ranges = append(c.ranges,
				TechnicalSpan{Span: Span{typed.Open.Start, typed.Open.Stop}, Style: flag, ColorHex: typed.ColorHex, BgHex: typed.BgHex},
				TechnicalSpan{Span: Span{typed.Close.Start, typed.Close.Stop}, Style: flag},
			)
		}
	case *ast.Heading:
		if node.Parent() != nil && node.Parent().Kind() == ast.KindDocument && typed.Lines().Len() > 0 {
			b := readOnly(c.source, typed, Heading, [32]byte{})
			if sStart, sEnd, proj, ok := markdownsyntax.SetextHeadingSpan(c.source, b.Start, b.End, typed.Level); ok {
				c.ranges = append(c.ranges, TechnicalSpan{Span: Span{sStart, sEnd}, Card: AlignedHTMLCard, Name: "left", Text: proj})
				return false
			}
		}
	case *ast.RawHTML:
		for i := 0; i < typed.Segments.Len(); i++ {
			segment := typed.Segments.At(i)
			c.literalHTML(segment.Start, segment.Stop)
		}
	case *ast.HTMLBlock:
		if node.Parent() != nil && node.Parent().Kind() == ast.KindDocument {
			b := readOnly(c.source, typed, Raw, [32]byte{})
			end := b.End
			if typed.HasClosure() {
				end = max(end, typed.ClosureLine.Stop)
			}
			if b.Start >= 0 && end > b.Start && end <= len(c.source) {
				raw := string(c.source[b.Start:end])
				if summary, body, defOpen, ok := markdownsyntax.ParseDetailsBlock(raw); ok {
					openFlag := "0"
					if defOpen {
						openFlag = "1"
					}
					c.ranges = append(c.ranges, TechnicalSpan{Span: Span{b.Start, end}, Card: DetailsCard, Name: openFlag, Title: summary, Text: body})
					return false
				}
				if markdownsyntax.IsSafeHTMLTableBlock(raw) {
					c.ranges = append(c.ranges, TechnicalSpan{Span: Span{b.Start, end}, Card: HTMLTableCard, Text: raw})
					return false
				}
				if align, body, ok := markdownsyntax.ParseAlignedHTMLBlock(raw); ok {
					c.ranges = append(c.ranges, TechnicalSpan{Span: Span{b.Start, end}, Card: AlignedHTMLCard, Name: align, Text: body})
					return false
				}
				c.literalHTML(b.Start, end)
			}
		}
	case *ast.Paragraph:
		if node.Parent() != nil && node.Parent().Kind() == ast.KindDocument {
			b := readOnly(c.source, typed, Paragraph, [32]byte{})
			if b.Start >= 0 && b.End > b.Start && b.End <= len(c.source) {
				raw := string(c.source[b.Start:b.End])
				if target, section, ok := markdownsyntax.ParseSingleLineTransclusion(raw); ok {
					c.ranges = append(c.ranges, TechnicalSpan{Span: Span{b.Start, b.End}, Card: TransclusionCard, Name: target, Title: section, Text: raw})
					return false
				}
			}
		}
	case *mathrender.Inline:
		if node.Parent().Kind() != ast.KindImage {
			c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Range.Start, typed.Range.Stop}})
		}
	case *mathrender.Display:
		c.ranges = append(c.ranges, TechnicalSpan{Span: Span{typed.Start, typed.End}, Display: typed})
	}
	return true
}

func (c *technicalCollector) walk(root ast.Node) {
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && !c.observe(node) {
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
}
