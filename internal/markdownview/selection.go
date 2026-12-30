package markdownview

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
)

// SelectionRange keeps directed screen endpoints separate from the validated
// source patch. Offsets count visible UTF-8 bytes within each row.
type SelectionRange struct {
	First, Last, From, To        int
	Anchor, AnchorOffset, Extent int
	Virtual                      *VirtualBlock
}

type ProjectedSelection struct {
	Selection               markdownedit.Selection
	Start, End              int
	Prefix, Suffix, Visible string
	Editable                bool
}

// SelectionSpans resolves an indented row from its marker. The spaces before
// the marker are a gap which BlockAt would otherwise assign to the parent.
func SelectionSpans(document *markdown.Document, locator *markdownedit.Locator) []markdownedit.Span {
	spans := make([]markdownedit.Span, len(document.Blocks))
	cursor := 0
	for i, r := range document.Blocks {
		start := r.Start
		if r.Kind == markdown.Item {
			for cursor < len(locator.Blocks) && locator.Blocks[cursor].End < start {
				cursor++
			}
			if cursor < len(locator.Blocks) {
				m := locator.Blocks[cursor].List
				if m != nil && m.Line == start && m.Start < r.End {
					start = m.Start
				}
			}
		}
		spans[i] = markdownedit.Span{Start: start, End: r.End}
	}
	return spans
}

func (r SelectionRange) Project(document *markdown.Document, locator *markdownedit.Locator, spans []markdownedit.Span, source string, blocks []markdownedit.Block, mapping []int) (result ProjectedSelection) {
	point := func(index, offset int, upstream bool) int {
		if index < 0 || index >= len(document.Blocks) {
			return 0
		}
		span := spans[index]
		b := locator.BlockAt(span.Start)
		if b >= 0 {
			if upstream {
				return locator.VisibleToSourceUpstream(b, offset)
			}
			return locator.VisibleToSource(b, offset)
		}
		return span.Start
	}
	from := point(r.First, r.From, false)
	to := point(r.Last, r.To, true)

	if r.Anchor <= r.Extent {
		result.Selection = markdownedit.Selection{Anchor: from, Head: to, Card: -1}
	} else {
		result.Selection = markdownedit.Selection{Anchor: to, Head: from, Card: -1}
	}

	if r.Virtual != nil {
		result.Selection.Anchor = r.Virtual.Start
	}

	if r.First < 0 || r.Last < r.First || r.Last >= len(document.Blocks) {
		result.Start, result.End, result.Prefix, result.Suffix, result.Visible, result.Editable = 0, 0, "", "", "", false
		return
	}
	hiddenEdge := !validVisibleOffset(document, r.First, r.From) ||
		!validVisibleOffset(document, r.Last, r.To) ||
		r.Virtual == nil && !validVisibleOffset(document, r.Anchor, r.AnchorOffset)
	if hiddenEdge {
		result.Start, result.End, result.Prefix, result.Suffix, result.Editable = 0, 0, "", "", false
	} else {
		result.Start, result.End, result.Prefix, result.Suffix, result.Editable = SelectionSourceRange([]byte(source), blocks, mapping, r.First, r.Last, r.From, r.To)
	}
	if anchor := r.Virtual; anchor != nil && result.Editable {
		if r.Extent >= r.Anchor {
			if anchor.Start < 0 || anchor.Start > result.Start || strings.Trim(source[anchor.Start:result.Start], " \t\r\n") != "" {
				result.Editable = false
			} else {
				result.Start, result.Prefix = anchor.Start, ""
			}
		} else if anchor.Start < result.End || anchor.Start > len(source) || strings.Trim(source[result.End:anchor.Start], " \t\r\n") != "" {
			result.Editable = false
		} else {
			result.End, result.Suffix = anchor.Start, ""
		}
	}
	var visible strings.Builder
	if r.Virtual != nil && r.Extent >= r.Anchor {
		visible.WriteByte('\n')
	}
	for row := r.First; row <= r.Last; row++ {
		if row > r.First {
			visible.WriteByte('\n')
		}
		value := Plain(document, row)
		start, end := 0, len(value)
		if row == r.First {
			start = r.From
		}
		if row == r.Last {
			end = r.To
		}
		start, end = min(max(start, 0), len(value)), min(max(end, 0), len(value))
		if end < start {
			end = start
		}
		visible.WriteString(value[start:end])
	}
	if r.Virtual != nil && r.Extent < r.Anchor {
		visible.WriteByte('\n')
	}
	result.Visible = visible.String()
	return result
}

func validVisibleOffset(document *markdown.Document, index, offset int) bool {
	if index < 0 || index >= len(document.Blocks) || offset < 0 {
		return false
	}
	visible := Plain(document, index)
	return offset <= len(visible) && utf8.ValidString(visible[:offset])
}

func SelectionSourceRange(source []byte, blocks []markdownedit.Block, mapping []int, first, last, firstOffset, lastOffset int) (int, int, string, string, bool) {
	if first < 0 || last < first || last >= len(mapping) || mapping[first] < 0 {
		return 0, 0, "", "", false
	}
	for row := first; row <= last; row++ {
		index := mapping[row]
		if index < 0 || index >= len(blocks) || index != mapping[first]+row-first || blocks[index].IsCard() {
			return 0, 0, "", "", false
		}
	}
	start, startErr := markdownedit.CrossBlockEdgeAt(source, blocks[mapping[first]], firstOffset, false)
	end, endErr := markdownedit.CrossBlockEdgeAt(source, blocks[mapping[last]], lastOffset, true)
	if startErr != nil || endErr != nil || start.Offset > end.Offset {
		return 0, 0, "", "", false
	}
	selection := markdownedit.TextSelection(start.Offset, end.Offset)
	from, to := selection.Range()
	return from, to, start.Retain, end.Retain, true
}

// CopyMarkdown validates both range edges before preserving list syntax.
func (r SelectionRange) CopyMarkdown(document *markdown.Document, source []byte, selectedStart, selectedEnd int, selectedPrefix, selectedSuffix string) (string, bool) {
	if r.First < 0 || r.Last < r.First || r.Last >= len(document.Blocks) {
		return "", false
	}
	blocks := markdownedit.Parse(source)
	mapping := Mapping(document, blocks)
	for row := r.First; row <= r.Last; row++ {
		index := mapping[row]
		if index < 0 || index != mapping[r.First]+row-r.First ||
			!blocks[index].Editable || blocks[index].IsCard() || Plain(document, row) != blocks[index].Visible {
			return "", false
		}
	}
	first := blocks[mapping[r.First]]
	last := blocks[mapping[r.Last]]
	if r.First == r.Last {
		fragment, err := markdownedit.CopyMarkdownRange(source, first, r.From, r.To)
		return fragment, err == nil
	}
	if first.List != nil && r.From != 0 {
		return "", false
	}
	start, startErr := markdownedit.CrossBlockEdgeAt(source, first, r.From, false)
	end, endErr := markdownedit.CrossBlockEdgeAt(source, last, r.To, true)
	if startErr != nil || endErr != nil || start.Retain != "" || end.Retain != "" ||
		selectedStart != start.Offset || selectedEnd != end.Offset || selectedPrefix != "" || selectedSuffix != "" ||
		start.Offset < 0 || end.Offset > len(source) || start.Offset >= end.Offset {
		return "", false
	}
	markdownStart := start.Offset
	if r.From == 0 {
		line := bytes.LastIndexByte(source[:first.Start], '\n') + 1
		if first.List != nil {
			line = first.List.Line
		}
		if line < first.Start && !(line == 0 && bytes.Equal(source[:first.Start], []byte("\xef\xbb\xbf"))) {
			whole, err := markdownedit.CopyMarkdownRange(source, first, 0, len(first.Visible))
			if err != nil || !strings.HasSuffix(whole, string(source[first.Start:first.End])) ||
				first.End-len(whole) < line {
				return "", false
			}
			markdownStart = first.End - len(whole)
		}
	}
	if r.To == 0 {
		line := bytes.LastIndexByte(source[:last.Start], '\n') + 1
		if last.List != nil {
			line = last.List.Line
		}
		if line < last.Start {
			return "", false
		}
	}
	if markdownStart >= end.Offset {
		return "", false
	}
	if first.List != nil && first.List.Start > first.List.Line && r.From == 0 {
		return markdownedit.NestedListSelection(source, blocks, mapping, r.First, r.Last, r.To, markdownStart, end.Offset)
	}
	return string(source[markdownStart:end.Offset]), true
}
