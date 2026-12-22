package markdownview

import (
	"slices"
	"strings"
)

// outlineSectionRange returns the byte interval [start, end) covering heading
// entry index and its subordinate body up to (but not including) the next
// heading with level <= entries[index].Level, or EOF.
func outlineSectionRange(source string, entries []Entry, index int) (int, int) {
	if index < 0 || index >= len(entries) || len(source) == 0 {
		return 0, 0
	}
	// Walking only descendants avoids rebuilding a full heading array for
	// each collapsed section on every frame.
	start := entries[index].Start
	if start == 0 && strings.HasPrefix(source, "\ufeff") {
		start = len("\ufeff")
	}
	if start < 0 || start > len(source) {
		return 0, 0
	}
	for _, next := range entries[index+1:] {
		if next.Level <= entries[index].Level {
			return start, max(start, min(len(source), next.Start))
		}
	}
	return start, len(source)
}

func SiblingSectionNeighbor(entries []Entry, index, delta int) (int, bool) {
	if index < 0 || index >= len(entries) {
		return -1, false
	}
	targetLevel := entries[index].Level
	if delta < 0 {
		for i := index - 1; i >= 0; i-- {
			if entries[i].Level < targetLevel {
				return -1, false
			}
			if entries[i].Level == targetLevel {
				return i, true
			}
		}
		return -1, false
	}
	for i := index + 1; i < len(entries); i++ {
		if entries[i].Level < targetLevel {
			return -1, false
		}
		if entries[i].Level == targetLevel {
			return i, true
		}
	}
	return -1, false
}

type Section struct {
	Heading, Body, End int
}

// Expired journals cannot rebase byte positions. Keep only headings with one
// identical title and level on each side, even when sections were reordered.
func MatchSectionFolds(before, after string, folded []int) []int {
	if len(folded) == 0 {
		return nil
	}
	type key struct {
		title string
		level int
	}
	index := func(value string) map[key]int {
		positions := map[key]int{}
		for _, entry := range OutlineOf(value) {
			if entry.Title == "" {
				continue
			}
			id := key{entry.Title, entry.Level}
			if _, seen := positions[id]; seen {
				positions[id] = -1
			} else {
				positions[id] = entry.Start
			}
		}
		return positions
	}
	old, next := index(before), index(after)
	var result []int
	for id, start := range old {
		if _, fold := slices.BinarySearch(folded, start); !fold {
			continue
		}
		if at, ok := next[id]; ok && at >= 0 {
			result = append(result, at)
		}
	}
	slices.Sort(result)
	return result
}

func (panel *Outline) Section(index int) Section {
	if index < 0 || index >= len(panel.Entries) {
		return Section{}
	}
	heading, end := outlineSectionRange(panel.Source, panel.Entries, index)
	start := max(heading, min(panel.Entries[index].End, end))
	for start > heading && (panel.Source[start-1] == '\n' || panel.Source[start-1] == '\r') {
		start--
	}
	if pos := strings.IndexAny(panel.Source[start:end], "\r\n"); pos >= 0 {
		start += pos + 1
		if start < end && panel.Source[start-1] == '\r' && panel.Source[start] == '\n' {
			start++
		}
	} else {
		start = end
	}
	return Section{Heading: heading, Body: start, End: end}
}

func (span Section) Intersects(a, b, size int) bool {
	if span.End <= span.Body {
		return false
	}
	if a > b {
		a, b = b, a
	}
	return b >= span.Body && (a < span.End || a == size && span.End == size)
}
