package markdownmedia

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"
)

const widthTitle = "markstack-width="

type ImageReference struct {
	Start, End, LabelEnd, DestinationStart, DestinationEnd int
	Destination, Title, Alt                                string
	HTML                                                   bool
	RawHTML                                                string
}

type Patch struct {
	Start, End int
	Text       string
}

type imageOffsetParser struct{ parser.InlineParser }

func (capture imageOffsetParser) Parse(parent ast.Node, reader text.Reader, context parser.Context) ast.Node {
	_, before := reader.Position()
	node := capture.InlineParser.Parse(parent, reader, context)
	if image, ok := node.(*ast.Image); ok {
		_, after := reader.Position()
		image.SetAttributeString("markstack-offsets", [2]int{before.Start + 1, after.Start})
	}
	return node
}

var offsetImageParser = newOffsetImageParser()

func newOffsetImageParser() goldmark.Markdown {
	inline := parser.DefaultInlineParsers()
	for index, entry := range inline {
		if entry.Value == parser.NewLinkParser() {
			inline[index] = util.Prioritized(imageOffsetParser{parser.NewLinkParser()}, entry.Priority)
			break
		}
	}
	return goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(parser.DefaultBlockParsers()...),
		parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		parser.WithInlineParsers(inline...),
	)))
}

func ImageReferences(source []byte) []ImageReference {
	root := offsetImageParser.Parser().Parse(text.NewReader(source))
	var references []ImageReference
	var inertHTML []string
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch raw := node.(type) {
			case *ast.RawHTML:
				if raw.Segments.Len() > 0 {
					references = appendHTMLImageReferences(references, source, raw.Segments.At(0).Start, raw.Segments.At(raw.Segments.Len()-1).Stop, &inertHTML)
				}
			case *ast.HTMLBlock:
				if raw.Lines().Len() > 0 {
					references = appendHTMLImageReferences(references, source, raw.Lines().At(0).Start, raw.Lines().At(raw.Lines().Len()-1).Stop, &inertHTML)
				}
			}
		}
		image, imageOK := node.(*ast.Image)
		if !entering || !imageOK {
			return ast.WalkContinue, nil
		}
		attribute, _ := image.AttributeString("markstack-offsets")
		bounds, ok := attribute.([2]int)
		start, labelEnd, end := image.Pos(), bounds[0], bounds[1]
		if !ok || start < 0 || start >= labelEnd || labelEnd > end || end > len(source) {
			return ast.WalkContinue, nil
		}
		ref := ImageReference{Start: start, End: end, LabelEnd: labelEnd, Destination: string(image.Destination), Title: string(image.Title), Alt: html.UnescapeString(string(image.Text(source)))}
		if image.Reference == nil && labelEnd < end && source[labelEnd] == '(' {
			remaining := source[labelEnd+1 : end]
			trimmed := bytes.TrimLeft(remaining, " \t\r\n")
			offset := end - len(trimmed)
			if len(trimmed) > 0 && trimmed[0] == '<' {
				trimmed, offset = trimmed[1:], offset+1
			}
			if bytes.HasPrefix(trimmed, image.Destination) {
				ref.DestinationStart, ref.DestinationEnd = offset, offset+len(image.Destination)
			}
		}
		references = append(references, ref)
		return ast.WalkContinue, nil
	})
	sort.Slice(references, func(i, j int) bool { return references[i].Start < references[j].Start })
	return references
}

func (ref ImageReference) Rename(destination string) Patch {
	if ref.HTML {
		reader := html.NewTokenizer(strings.NewReader(ref.RawHTML))
		reader.Next()
		token := reader.Token()
		for index := range token.Attr {
			if token.Attr[index].Key == "src" {
				token.Attr[index].Val = destination
			}
		}
		return Patch{Start: ref.Start, End: ref.End, Text: token.String()}
	}
	if ref.DestinationEnd > ref.DestinationStart {
		if strings.ContainsAny(destination, " \t()") {
			// Replace the whole suffix so an already bracketed destination stays valid.
			return Patch{Start: ref.LabelEnd, End: ref.End, Text: imageSuffix(destination, ref.Title)}
		}
		return Patch{Start: ref.DestinationStart, End: ref.DestinationEnd, Text: destination}
	}
	return Patch{Start: ref.LabelEnd, End: ref.End, Text: imageSuffix(destination, ref.Title)}
}

func WidthPercent(title string) int {
	for _, percent := range []int{50, 75, 100} {
		marker := fmt.Sprintf("%s%d%%", widthTitle, percent)
		if title == marker || strings.HasSuffix(title, " "+marker) {
			return percent
		}
	}
	return 100
}

func (ref ImageReference) SetWidth(source string, percent int) Patch {
	if ref.HTML {
		attrs := ref.Attributes(source)
		attrs.WidthPx, attrs.WidthPercent = 0, percent
		patch, _ := ref.SetAttributes(source, attrs)
		return patch
	}
	title := ref.Title
	marker := ""
	for _, value := range []int{50, 75, 100} {
		candidate := fmt.Sprintf("%s%d%%", widthTitle, value)
		if title == candidate {
			marker = candidate
			title = ""
			break
		} else if trimmed, found := strings.CutSuffix(title, " "+candidate); found {
			marker, title = " "+candidate, trimmed
			break
		}
	}
	annotation := ""
	if percent != 100 {
		annotation = fmt.Sprintf("%s%d%%", widthTitle, percent)
		if title != "" {
			annotation = " " + annotation
		}
	}
	if ref.DestinationEnd > ref.DestinationStart {
		end := ref.DestinationEnd
		if end < ref.End && source[end] == '>' {
			end++
		}
		if ref.Title == "" {
			if annotation == "" {
				return Patch{Start: end, End: end}
			}
			return Patch{Start: end, End: end, Text: ` "` + annotation + `"`}
		}
		beforeClosing := end + len(strings.TrimRight(source[end:ref.End-1], " \t\r\n")) - 1
		if beforeClosing > end && strings.HasSuffix(source[end:beforeClosing], ref.Title) {
			if title == "" && annotation == "" {
				return Patch{Start: end, End: beforeClosing + 1}
			}
			return Patch{Start: beforeClosing - len(marker), End: beforeClosing, Text: annotation}
		}
		return Patch{Start: end, End: ref.End, Text: imageSuffix("", title+annotation)[1:]}
	}
	return Patch{Start: ref.LabelEnd, End: ref.End, Text: imageSuffix(ref.Destination, title+annotation)}
}

func imageSuffix(destination, title string) string {
	if strings.ContainsAny(destination, " \t()") {
		destination = "<" + destination + ">"
	}
	if title != "" {
		title = ` "` + strings.ReplaceAll(title, `"`, `\"`) + `"`
	}
	return "(" + destination + title + ")"
}
