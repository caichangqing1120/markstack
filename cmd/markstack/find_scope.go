package main

import (
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"markstack/internal/markdownedit/command"
)

// A range follows a committed edit before it or wholly inside it. An edit
// crossing either edge destroys that proof; it never becomes a document scope.
func reconcileFindScope(before, after string, scope text.Span) (text.Span, bool) {
	if scope.Start < 0 || scope.End <= scope.Start || scope.End > len(before) {
		return scope, false
	}
	patches := command.Diff([]byte(before), []byte(after))
	if len(patches) == 0 {
		return scope, true
	}
	p := patches[0]
	delta := len(p.Text) - (p.End - p.Start)
	switch {
	case p.End <= scope.Start:
		scope.Start, scope.End = scope.Start+delta, scope.End+delta
	case p.Start >= scope.End:
	case p.Start >= scope.Start && p.End <= scope.End:
		scope.End += delta
	default:
		return scope, false
	}
	return scope, scope.End > scope.Start && scope.Start >= 0 && scope.End <= len(after)
}

func wholeWordFindRange(value string, start, end int) bool {
	if start < 0 || end <= start || end > len(value) || gfx.GraphemeStart(value, start) != start || gfx.GraphemeStart(value, end) != end {
		return false
	}
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_' }
	first, _ := utf8.DecodeRuneInString(value[start:end])
	last, _ := utf8.DecodeLastRuneInString(value[start:end])
	if start > 0 {
		previous, _ := utf8.DecodeLastRuneInString(value[:start])
		if word(first) && word(previous) {
			return false
		}
	}
	if end < len(value) {
		next, _ := utf8.DecodeRuneInString(value[end:])
		if word(last) && word(next) {
			return false
		}
	}
	return true
}
