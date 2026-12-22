package markdownview

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ApplyTypingShift keeps an indexed outline valid across one single-line edit
// that cannot change heading structure. Anything else falls back to a full
// reindex on the next paint, which also re-anchors duplicate heading slugs.
func (panel *Outline) ApplyTypingShift(before, after string, start, end int, editedHeading bool) bool {
	if editedHeading || panel.Source != before || start < 0 || end < start || end > len(before) {
		return false
	}
	insertedLen := len(after) - (len(before) - (end - start))
	if insertedLen < 0 || start+insertedLen > len(after) {
		return false
	}
	inserted, removed := after[start:start+insertedLen], before[start:end]
	lineDelta := strings.Count(inserted, "\n") - strings.Count(removed, "\n")
	if lineDelta != 0 {
		return false
	}
	// Block markers and table pipes can change how this line parses, which may
	// add, remove or retitle headings. Those edits reindex on the next paint.
	if strings.ContainsRune(inserted, '|') || strings.ContainsRune(removed, '|') {
		return false
	}
	if start == strings.LastIndexByte(before[:start], '\n')+1 && inserted != "" {
		switch first := inserted[0]; {
		case first >= '0' && first <= '9':
			return false
		case strings.IndexByte("#>-*+=`~$:<![", first) >= 0:
			return false
		}
	}
	return panel.ShiftAfterEdit(after, end, len(after)-len(before), utf8.RuneCountInString(inserted)-utf8.RuneCountInString(removed))
}

func (panel *Outline) ShiftAfterEdit(nextSource string, editEndByte, byteDelta, runeDelta int) bool {
	if panel.Source == "" || editEndByte < 0 || editEndByte > len(panel.Source) {
		return false
	}
	if len(nextSource) != len(panel.Source)+byteDelta {
		return false
	}
	for i := range panel.Entries {
		start, end := panel.Entries[i].Start, panel.Entries[i].End
		if start < editEndByte && editEndByte < end {
			return false
		}
	}
	for i := range panel.Entries {
		if panel.Entries[i].Start >= editEndByte {
			panel.Entries[i].Start += byteDelta
			panel.Entries[i].Rune += runeDelta
			panel.Entries[i].End += byteDelta
		}
	}
	panel.Source = nextSource
	panel.Revision++
	panel.parsedCurrent = false
	panel.IndexDirty = true
	return true
}

var outlineProsePrefix = regexp.MustCompile(`^[ \t]*(?:>[ \t]*)*(?:(?:[-*+]|[0-9]{1,9}[.)])[ \t]+(?:\[[ xX]\][ \t]+)?)?`)

// A change inside a prose line can move all later headings without changing
// the outline. Re-parse whenever a heading, delimiter or line break may change.
func (panel *Outline) ShiftBodyText(next string, start, end, after int) bool {
	before := panel.Source
	if len(panel.Entries) == 0 ||
		start <= 0 || start > end || end > len(before) || after < start || after > len(next) || len(next)-len(before) != after-end {
		return false
	}
	// An accepted edit of ordinary prose leaves the surrounding line's
	// Markdown delimiters untouched. Fall back for structural changes.
	plain := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r) || r >= utf8.RuneSelf && unicode.IsPunct(r)
	}
	previous, _ := utf8.DecodeLastRuneInString(before[:start])
	line := strings.LastIndexAny(before[:start], "\r\n") + 1
	prefix := outlineProsePrefix.FindString(before[line:])
	first, _ := utf8.DecodeRuneInString(before[line+len(prefix):])
	if start <= line+len(prefix) || !plain(previous) || !plain(first) {
		return false
	}
	for _, part := range []string{before[start:end], next[start:after]} {
		for _, r := range part {
			if !plain(r) && r != ' ' {
				return false
			}
		}
	}
	i := sort.Search(len(panel.Entries), func(i int) bool { return panel.Entries[i].Start > start })
	if i > 0 && panel.Entries[i-1].End >= start || i < len(panel.Entries) && panel.Entries[i].Start <= end {
		return false
	}
	runes := utf8.RuneCountInString(next[start:after]) - utf8.RuneCountInString(before[start:end])
	return panel.ShiftAfterEdit(next, end, after-end, runes)
}
