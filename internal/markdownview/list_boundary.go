package markdownview

import (
	"strings"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
)

// An empty item cannot own the following unindented paragraph. Viva may
// include its text in the item's spans, producing hit positions outside the
// editor's empty input. Split only where the source parser proves two blocks.
// All returned extents remain byte offsets in the unmodified document.
func separateEmptyItems(doc *markdown.Document, src string) {
	var breaks []int
	var blocks []markdownedit.Block
	cursor := 0
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if b.Kind != markdown.Item || b.Quote != 0 {
			continue
		}
		line := src[b.Start:b.End]
		cut := strings.IndexByte(line, '\n')
		if cut < 0 {
			continue
		}
		token := strings.TrimSpace(line[:cut])
		if token != "-" && token != "+" && token != "*" && !(len(token) > 1 && len(token) <= 10 && (token[len(token)-1] == '.' || token[len(token)-1] == ')')) {
			continue
		}
		if blocks == nil {
			blocks = markdownedit.Parse([]byte(src))
		}
		for cursor < len(blocks) && blocks[cursor].End <= b.Start {
			cursor++
		}
		if cursor+1 >= len(blocks) {
			break
		}
		item, next := blocks[cursor], blocks[cursor+1]
		split := b.Start + cut + 1
		if item.List == nil || item.List.Line != b.Start || !item.Editable || item.Start != item.End || item.End > split || next.Start < split || next.Start >= b.End {
			continue
		}
		breaks = append(breaks, split)
	}
	if len(breaks) == 0 {
		return
	}
	var projected strings.Builder
	projected.Grow(len(src) + len(breaks))
	pos := 0
	for i, split := range breaks {
		projected.WriteString(src[pos:split])
		breaks[i] = projected.Len()
		projected.WriteByte('\n')
		pos = split
	}
	projected.WriteString(src[pos:])
	doc.Parse("")
	doc.Parse(projected.String())
	removed := 0
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		for removed < len(breaks) && breaks[removed] < b.Start {
			removed++
		}
		b.Start -= removed
		for removed < len(breaks) && breaks[removed] < b.End {
			removed++
		}
		b.End -= removed
	}
}
