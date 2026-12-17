package main

import (
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/workspace"
)

// The offsets refer to original UTF-8 bytes. A space at either edge belongs
// to the adjacent prose, never inside the formatting delimiters.
type writingRun struct {
	markdownedit.Span
	spaceBefore, spaceAfter bool
}

type writingExclusion struct {
	markdownedit.Span
	first, last rune
}

func forEachWritingRun(source string, visit func(writingRun)) {
	raw := []byte(source)
	projection := markdownedit.ParseProjection(raw)
	var skip []writingExclusion
	for _, in := range projection.Inlines {
		content := source[in.Content.Start:in.Content.End]
		first, _ := utf8.DecodeRuneInString(content)
		last, _ := utf8.DecodeLastRuneInString(content)
		switch in.Kind {
		case "link", "code":
			skip = append(skip, writingExclusion{in.Span, first, last})
		case "strong", "emphasis", "strike", "highlight":
			if source[in.Span.Start] != '<' {
				skip = append(skip, writingExclusion{in.MarkerOpen, first, 0}, writingExclusion{in.MarkerClose, 0, last})
				continue
			}
			fallthrough
		default:
			skip = append(skip, writingExclusion{Span: in.Span})
		}
	}
	for _, link := range workspace.ParseWikiLinks(raw) {
		skip = append(skip, writingExclusion{Span: markdownedit.Span{Start: link.Start, End: link.End}})
	}
	for _, block := range projection.Blocks {
		if block.HasRawInlineHTML || block.Kind == markdownedit.Table {
			skip = appendWritingHTML(skip, source, block.Start, block.End)
		}
	}
	sort.Slice(skip, func(i, j int) bool {
		if skip[i].Start == skip[j].Start {
			return skip[i].End > skip[j].End
		}
		return skip[i].Start < skip[j].Start
	})

	emit := func(start, end int) {
		var previous rune
		for len(skip) > 0 && skip[0].Start < end {
			excluded := skip[0]
			skip = skip[1:]
			if excluded.End <= start {
				continue
			}
			if start < excluded.Start {
				visit(proseRun(source, start, excluded.Start, previous, excluded.first))
			}
			start, previous = excluded.End, excluded.last
		}
		if start < end {
			visit(proseRun(source, start, end, previous, 0))
		}
	}
	for _, block := range projection.Blocks {
		switch block.Kind {
		case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
			emit(block.Start, block.End)
		case markdownedit.Table:
			for _, cell := range block.Cells {
				if cell.Start < cell.End {
					emit(cell.Start, cell.End)
				}
			}
		}
	}
}

func proseRun(source string, start, end int, previous, next rune) writingRun {
	first, _ := utf8.DecodeRuneInString(source[start:end])
	last, _ := utf8.DecodeLastRuneInString(source[start:end])
	return writingRun{
		Span:        markdownedit.Span{Start: start, End: end},
		spaceBefore: markdownsyntax.NeedsTypographySpace(previous, first),
		spaceAfter:  markdownsyntax.NeedsTypographySpace(last, next),
	}
}

// Raw inline tags can contain quoted '>' and nested elements. Use the HTML
// tokenizer's original byte lengths so attributes and comments stay intact.
func appendWritingHTML(skip []writingExclusion, source string, start, end int) []writingExclusion {
	if !strings.Contains(source[start:end], "<") {
		return skip
	}
	reader := html.NewTokenizer(strings.NewReader(source[start:end]))
	var stack []string
	at, from := start, start
	for {
		kind := reader.Next()
		if kind == html.ErrorToken {
			break
		}
		if len(stack) == 0 {
			from = at
		}
		at += len(reader.Raw())
		switch kind {
		case html.TextToken:
			continue
		case html.StartTagToken:
			name := reader.Token().Data
			switch name {
			case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
			default:
				stack = append(stack, name)
			}
		case html.EndTagToken:
			if len(stack) > 0 && stack[len(stack)-1] == reader.Token().Data {
				stack = stack[:len(stack)-1]
			}
		}
		if len(stack) == 0 {
			skip = append(skip, writingExclusion{Span: markdownedit.Span{Start: from, End: at}})
		}
	}
	if len(stack) > 0 {
		skip = append(skip, writingExclusion{Span: markdownedit.Span{Start: from, End: end}})
	}
	return skip
}
