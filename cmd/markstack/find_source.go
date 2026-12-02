package main

import (
	"sort"
	"strings"

	"github.com/vivaui/viva/markdown"
	"markstack/internal/markdownedit"
)

// Rendered and hidden matches share the same source positions. A visible
// phrase crossing markers is retained even when it is not a source substring.
func (state *model) syncMarkdownSourceFind(source, query string) {
	state.parseEditableMarkdown(source)
	locator := markdownedit.NewLocator([]byte(source))
	type hit struct {
		start, end int
		visual     renderedMatch
	}
	var hits []hit
	covered := make(map[int]bool)
	add := func(start, end int, m renderedMatch) bool {
		if start < 0 || end < start || end > len(source) || covered[start] {
			return true
		}
		if len(hits) >= maxDocumentMatches {
			state.rejectExcessiveFindMatches()
			return false
		}
		covered[start] = true
		hits = append(hits, hit{start, end, m})
		return true
	}
	for i, r := range state.parsed.Blocks {
		owner := locator.BlockAt(r.Start)
		if r.Kind == markdown.Table {
			flat := 0
			for c, cell := range state.parsed.Cells(&state.parsed.Blocks[i]) {
				var value strings.Builder
				for _, s := range state.parsed.CellSpans(cell) {
					value.WriteString(s.Text)
				}
				v := value.String()
				var cellLocator *markdownedit.Locator
				cellStart := 0
				if owner >= 0 && c < len(locator.Blocks[owner].Cells) {
					sc := locator.Blocks[owner].Cells[c]
					cellStart = sc.Start
					cellLocator = markdownedit.NewLocator([]byte(source[sc.Start:sc.End]))
				}
				for offset := 0; offset <= len(v)-len(query); {
					n := strings.Index(v[offset:], query)
					if n < 0 {
						break
					}
					offset += n
					if cellLocator != nil && len(cellLocator.Blocks) == 1 && cellLocator.Blocks[0].Visible == v {
						from := cellStart + cellLocator.VisibleToSource(0, offset)
						to := cellStart + cellLocator.VisibleToSourceUpstream(0, offset+len(query))
						if !add(from, to, renderedMatch{block: i, start: flat + offset, end: flat + offset + len(query), cell: c, cellStart: offset}) {
							return
						}
					}

					offset += len(query)
				}
				flat += len(v) + 1
			}
			continue
		}
		value := renderedPlain(&state.parsed, i)
		rawCursor := r.Start
		for offset := 0; offset <= len(value)-len(query); {
			n := strings.Index(value[offset:], query)
			if n < 0 {
				break
			}
			offset += n
			start, end := -1, -1
			if owner >= 0 && (locator.Blocks[owner].Visible == value || strings.TrimSuffix(locator.Blocks[owner].Visible, "\n") == value) {
				start, end = locator.VisibleToSource(owner, offset), locator.VisibleToSourceUpstream(owner, offset+len(query))
			} else if r.Start >= 0 && r.End <= len(source) {
				raw := source[rawCursor:r.End]
				p := strings.Index(raw, query)
				if p >= 0 {
					start, end = rawCursor+p, rawCursor+p+len(query)
					rawCursor = end
				}
			}
			if !add(start, end, renderedMatch{block: i, start: offset, end: offset + len(query)}) {
				return
			}
			offset += len(query)
		}
	}
	for offset := 0; offset <= len(source)-len(query); {
		p := strings.Index(source[offset:], query)
		if p < 0 {
			break
		}
		offset += p
		if !add(offset, offset+len(query), renderedMatch{block: -1}) {
			return
		}
		offset += len(query)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].start < hits[j].start })
	for _, h := range hits {
		state.findMatches = append(state.findMatches, h.start)
		state.findEnds = append(state.findEnds, h.end)
		state.findVisual = append(state.findVisual, h.visual)
	}
}
