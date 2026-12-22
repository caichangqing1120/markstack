package main

import (
	"errors"
	"sort"
	"strings"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/docfind"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

// Rendered and hidden matches share the same source positions. A visible
// phrase crossing markers is retained even when it is not a source substring.
func documentFindRanges(state *model, query string) (func(string) ([][2]int, bool), bool) {
	matcher, err := docfind.Compile(query, state.find.regex, state.find.caseSensitive, state.find.engine.WholeWord)
	if err != nil {
		state.find.err = state.local("正则表达式无效: ", "Invalid regular expression: ") + err.Error()
		state.message = state.find.err
		state.find.mode = state.mode
		return nil, false
	}
	return func(haystack string) ([][2]int, bool) {
		ranges, err := matcher.Ranges(haystack)
		if errors.Is(err, docfind.ErrTooManyMatches) {
			state.message = state.find.rejectExcessiveMatches(state.local, state.mode)
			return nil, false
		}
		if err != nil {
			return nil, false
		}
		return ranges, true
	}, true
}

func syncMarkdownSourceFind(state *model, source string, findRanges func(string) ([][2]int, bool)) {
	state.parseEditableMarkdown(source)
	locator := markdownedit.NewLocator([]byte(source))
	type hit struct {
		start, end int
		visual     renderedMatch
	}
	var hits []hit
	covered := make(map[int]bool)
	add := func(start, end int, m renderedMatch) bool {
		if start < 0 || end <= start || end > len(source) || covered[start] {
			return true
		}
		if state.find.selectedOnly && (start < state.find.scope.Start || end > state.find.scope.End) {
			return true
		}
		if len(hits) >= maxDocumentMatches {
			state.message = state.find.rejectExcessiveMatches(state.local, state.mode)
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
				ranges, ok := findRanges(v)
				if !ok {
					return
				}
				for _, span := range ranges {
					if cellLocator != nil && len(cellLocator.Blocks) == 1 && cellLocator.Blocks[0].Visible == v {
						from := cellStart + cellLocator.VisibleToSource(0, span[0])
						to := cellStart + cellLocator.VisibleToSourceUpstream(0, span[1])
						if !add(from, to, renderedMatch{block: i, start: flat + span[0], end: flat + span[1], cell: c, cellStart: span[0]}) {
							return
						}
					}
				}
				flat += len(v) + 1
			}
			continue
		}
		value := markdownview.Plain(&state.parsed, i)
		ranges, ok := findRanges(value)
		if !ok {
			return
		}
		rawCursor := r.Start
		for _, span := range ranges {
			start, end := -1, -1
			if owner >= 0 && (locator.Blocks[owner].Visible == value || strings.TrimSuffix(locator.Blocks[owner].Visible, "\n") == value) {
				start, end = locator.VisibleToSource(owner, span[0]), locator.VisibleToSourceUpstream(owner, span[1])
			} else if r.Start >= 0 && r.End <= len(source) {
				raw := source[rawCursor:r.End]
				subRanges, ok := findRanges(raw)
				if !ok {
					return
				}
				if len(subRanges) > 0 {
					start, end = rawCursor+subRanges[0][0], rawCursor+subRanges[0][1]
					rawCursor = end
				}
			}
			if !add(start, end, renderedMatch{block: i, start: span[0], end: span[1]}) {
				return
			}
		}
	}
	sourceRanges, ok := findRanges(source)
	if !ok {
		return
	}
	for _, span := range sourceRanges {
		if !add(span[0], span[1], renderedMatch{block: -1}) {
			return
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].start < hits[j].start })
	for _, h := range hits {
		state.find.matches = append(state.find.matches, h.start)
		state.find.engine.Ends = append(state.find.engine.Ends, h.end)
		state.find.visual = append(state.find.visual, h.visual)
	}
}
