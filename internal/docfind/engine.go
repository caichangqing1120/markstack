// Package docfind implements MarkStack's pure Go in-document find, scope
// reconciliation and regex replacement engine.
package docfind

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/grapheme"
)

// MaxDocumentMatches bounds the number of matches a single query may produce.
const MaxDocumentMatches = 10000

// ErrTooManyMatches is returned when a query exceeds MaxDocumentMatches.
var ErrTooManyMatches = errors.New("docfind: too many matches")

// Engine holds the low-level search state that is independent of the UI.
type Engine struct {
	Query         string
	Source        string
	Ends          []int
	Document      int
	ScopeDocument int

	AppliedRegex bool
	AppliedCase  bool
	AppliedScope bool
	AppliedWord  bool

	ScopeValid       bool
	WholeWord        bool
	Deferred         bool
	PositionDeferred bool
}

// CompileMatcher compiles query according to regex/case flags. Literal
// case-insensitive searches are compiled as a quoted regexp.
func CompileMatcher(query string, regex, caseSensitive bool) (*regexp.Regexp, error) {
	if !regex && caseSensitive {
		return nil, nil
	}
	pattern := query
	if !regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if !caseSensitive {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}

// Matcher is a compiled query reused across haystacks.
type Matcher struct {
	query     string
	regex     *regexp.Regexp
	wholeWord bool
}

// Compile compiles query once for repeated Ranges calls.
func Compile(query string, regex, caseSensitive, wholeWord bool) (Matcher, error) {
	if query == "" {
		return Matcher{}, nil
	}
	re, err := CompileMatcher(query, regex, caseSensitive)
	if err != nil {
		return Matcher{}, err
	}
	return Matcher{query: query, regex: re, wholeWord: wholeWord}, nil
}

// Ranges returns byte ranges for the compiled query in haystack.
func (m Matcher) Ranges(haystack string) ([][2]int, error) {
	if m.query == "" {
		return nil, nil
	}
	if m.regex != nil {
		indices := m.regex.FindAllStringIndex(haystack, MaxDocumentMatches+1)
		if len(indices) > MaxDocumentMatches {
			return nil, ErrTooManyMatches
		}
		ranges := make([][2]int, 0, len(indices))
		for _, pair := range indices {
			if pair[0] < pair[1] && (!m.wholeWord || WholeWordRange(haystack, pair[0], pair[1])) {
				ranges = append(ranges, [2]int{pair[0], pair[1]})
			}
		}
		return ranges, nil
	}
	var ranges [][2]int
	for offset := 0; offset <= len(haystack)-len(m.query); {
		n := strings.Index(haystack[offset:], m.query)
		if n < 0 {
			break
		}
		offset += n
		if !m.wholeWord || WholeWordRange(haystack, offset, offset+len(m.query)) {
			if len(ranges) >= MaxDocumentMatches {
				return nil, ErrTooManyMatches
			}
			ranges = append(ranges, [2]int{offset, offset + len(m.query)})
		}
		offset += len(m.query)
	}
	return ranges, nil
}

// FindRanges returns byte ranges for query in haystack. It returns
// ErrTooManyMatches when more than MaxDocumentMatches matches exist.
func FindRanges(haystack, query string, regex, caseSensitive, wholeWord bool) ([][2]int, error) {
	matcher, err := Compile(query, regex, caseSensitive, wholeWord)
	if err != nil {
		return nil, err
	}
	return matcher.Ranges(haystack)
}

// WholeWordRange reports whether [start,end) is bounded by non-word characters
// on both sides for Unicode letters, numbers, marks and underscore, and both
// ends fall on extended grapheme cluster boundaries (UAX #29, matching Viva).
func WholeWordRange(value string, start, end int) bool {
	if start < 0 || end <= start || end > len(value) || !grapheme.Boundary(value, start) || !grapheme.Boundary(value, end) {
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

// Span is a byte range in a document.
type Span struct {
	Start int
	End   int
}

func boundary(s []byte, p int) bool {
	return p >= 0 && p <= len(s) && (p == len(s) || utf8.RuneStart(s[p])) && !(p > 0 && p < len(s) && s[p-1] == '\r' && s[p] == '\n')
}

// ReconcileScope tracks a selection scope across a committed edit. Edits
// before the scope shift it; edits wholly inside adjust its end; edits
// crossing either edge invalidate the scope.
func ReconcileScope(before, after string, scope Span) (Span, bool) {
	if scope.Start < 0 || scope.End <= scope.Start || scope.End > len(before) {
		return scope, false
	}
	b, a := []byte(before), []byte(after)
	prefix := 0
	for prefix < len(b) && prefix < len(a) && b[prefix] == a[prefix] {
		prefix++
	}
	for prefix > 0 && (!boundary(b, prefix) || !boundary(a, prefix)) {
		prefix--
	}
	bEnd, aEnd := len(b), len(a)
	for bEnd > prefix && aEnd > prefix && b[bEnd-1] == a[aEnd-1] {
		bEnd--
		aEnd--
	}
	for bEnd < len(b) && aEnd < len(a) && (!boundary(b, bEnd) || !boundary(a, aEnd)) {
		bEnd++
		aEnd++
	}
	if prefix == bEnd && prefix == aEnd {
		return scope, true
	}
	pStart, pEnd, pText := prefix, bEnd, a[prefix:aEnd]
	delta := len(pText) - (pEnd - pStart)
	switch {
	case pEnd <= scope.Start:
		scope.Start, scope.End = scope.Start+delta, scope.End+delta
	case pStart >= scope.End:
	case pStart >= scope.Start && pEnd <= scope.End:
		scope.End += delta
	default:
		return scope, false
	}
	return scope, scope.End > scope.Start && scope.Start >= 0 && scope.End <= len(after)
}
