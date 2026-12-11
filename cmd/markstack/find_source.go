package main

import (
	"regexp"
	"sort"
	"strings"

	"github.com/vivaui/viva/markdown"
	"markstack/internal/markdownedit"
)

// Rendered and hidden matches share the same source positions. A visible
// phrase crossing markers is retained even when it is not a source substring.
func documentFindRanges(state *model, query string) (func(string) ([][2]int, bool), bool) {
	var matcher *regexp.Regexp
	if state.find.regex || !state.find.caseSensitive {
		pattern := query
		if !state.find.regex {
			pattern = regexp.QuoteMeta(pattern)
		}
		if !state.find.caseSensitive {
			pattern = "(?i)" + pattern
		}
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			state.find.err = state.local("正则表达式无效: ", "Invalid regular expression: ") + err.Error()
			state.message = state.find.err
			state.find.mode = state.mode
			return nil, false
		}
		matcher = compiled
	}
	return func(haystack string) ([][2]int, bool) {
		if matcher != nil {
			indices := matcher.FindAllStringIndex(haystack, maxDocumentMatches+1)
			if len(indices) > maxDocumentMatches {
				rejectExcessiveFindMatches(state)
				return nil, false
			}
			ranges := make([][2]int, 0, len(indices))
			for _, pair := range indices {
				if pair[0] < pair[1] && (!state.find.wholeWord || wholeWordFindRange(haystack, pair[0], pair[1])) {
					ranges = append(ranges, [2]int{pair[0], pair[1]})
				}
			}
			return ranges, true
		}
		var ranges [][2]int
		for offset := 0; offset <= len(haystack)-len(query); {
			n := strings.Index(haystack[offset:], query)
			if n < 0 {
				break
			}
			offset += n
			if !state.find.wholeWord || wholeWordFindRange(haystack, offset, offset+len(query)) {
				if len(ranges) >= maxDocumentMatches {
					rejectExcessiveFindMatches(state)
					return nil, false
				}
				ranges = append(ranges, [2]int{offset, offset + len(query)})
			}
			offset += len(query)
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
			rejectExcessiveFindMatches(state)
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
		value := renderedPlain(&state.parsed, i)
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
		state.find.ends = append(state.find.ends, h.end)
		state.find.visual = append(state.find.visual, h.visual)
	}
}
