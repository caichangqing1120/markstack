package chromestate

import (
	"slices"
	"strings"
	"unicode"
)

func PaletteScore(query []rune, value string) int {
	if len(query) == 0 {
		return 0
	}
	matched, score, previous, index := 0, 0, -2, 0
	boundary := true
	for _, char := range value {
		if unicode.ToLower(char) == query[matched] {
			score += 10
			if boundary {
				score += 8
			}
			if index == previous+1 {
				score += 6
			}
			previous = index
			matched++
			if matched == len(query) {
				return max(1, score-min(index, 24))
			}
		}
		boundary = !unicode.IsLetter(char) && !unicode.IsDigit(char)
		index++
	}
	return 0
}

// PaletteFields contains only searchable text. The caller retains the actions,
// display state, and ordering of the original entries.
type PaletteFields struct {
	Chinese, English, Badge, Detail, Aliases string
}

// PaletteResults preserves the original fuzzy ranking and appends phonetic
// matches in stable order. A spelling match never changes the default action
// when a result would already have been available.
func PaletteResults(query string, count int, fields func(int) PaletteFields, phonetic func(string, string) bool) []int {
	results := make([]int, 0, count)
	if query == "" {
		for i := range count {
			results = append(results, i)
		}
		return results
	}
	type match struct{ index, score int }
	var matches []match
	characters := []rune(query)
	for i := range count {
		entry := fields(i)
		if entry.English == entry.Chinese {
			entry.English = ""
		}
		score := max(
			PaletteScore(characters, entry.Chinese), PaletteScore(characters, entry.English),
			PaletteScore(characters, entry.Badge), PaletteScore(characters, entry.Detail)/2,
			PaletteScore(characters, entry.Aliases),
		)
		if score > 0 || entry.matchesPhonetic(query, phonetic) {
			matches = append(matches, match{i, score})
		}
	}
	slices.SortStableFunc(matches, func(left, right match) int { return right.score - left.score })
	for _, item := range matches {
		results = append(results, item.index)
	}
	return results
}

func (entry PaletteFields) matchesPhonetic(query string, phonetic func(string, string) bool) bool {
	if phonetic == nil {
		return false
	}
	// File paths repeat the title. A separate directory component is still searchable.
	path := strings.TrimSuffix(entry.Detail, "/"+entry.Chinese)
	if path == entry.Chinese {
		path = ""
	}
	for _, field := range [...]string{entry.Chinese, entry.English, entry.Aliases, entry.Badge, path} {
		if field != "" && phonetic(field, query) {
			return true
		}
	}
	return false
}
