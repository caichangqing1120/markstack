package markdownview

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/workspace"
)

func ProjectLinks(links *workspace.LinkIndex, document *markdown.Document) {
	if len(links.Links) == 0 {
		return
	}
	marker := "https://markstack.invalid/0/"
	for strings.Contains(links.Source, marker) {
		marker += "0"
	}
	var source strings.Builder
	position := 0
	for index, link := range links.Links {
		if link.Closing < position || link.End > len(links.Source) || !strings.HasPrefix(links.Source[link.Closing:link.End], "](") || strings.ContainsAny(links.Source[link.Closing:link.End], "\r\n") {
			continue
		}
		source.WriteString(links.Source[position : link.Closing+2])
		source.WriteString(marker)
		source.WriteString(strconv.Itoa(index))
		source.WriteByte(')')
		position = link.End
	}
	if position == 0 {
		return
	}
	source.WriteString(links.Source[position:])
	var projected markdown.Document
	projection := MaskCenteredHeadingMarkers(source.String())
	projected.Parse(projection)
	RestoreHeadingLeadingSpaces(&projected, projection)
	if len(projected.Blocks) != len(document.Blocks) {
		return
	}
	merge := func(original, changed []markdown.Span) {
		if len(original) != len(changed) {
			return
		}
		for index := range original {
			if original[index].Text != changed[index].Text || original[index].Style != changed[index].Style || original[index].Image != changed[index].Image {
				return
			}
		}
		for index, span := range changed {
			if token, ok := strings.CutPrefix(span.Link, marker); ok && original[index].Link == "" {
				if target, err := strconv.Atoi(token); err == nil && target >= 0 && target < len(links.Links) {
					original[index].Link = links.Links[target].Destination
				}
			}
		}
	}
	for index := range document.Blocks {
		original, changed := &document.Blocks[index], &projected.Blocks[index]
		if original.Kind != changed.Kind {
			continue
		}
		if original.Kind == markdown.Table {
			cells, projectedCells := document.Cells(original), projected.Cells(changed)
			if len(cells) == len(projectedCells) {
				for index, cell := range cells {
					merge(document.CellSpans(cell), projected.CellSpans(projectedCells[index]))
				}
			}
		} else {
			merge(document.Spans(original), projected.Spans(changed))
		}
	}
}
