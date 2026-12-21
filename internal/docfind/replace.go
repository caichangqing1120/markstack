package docfind

import (
	"regexp"
	"strings"
)

// NormalizeNewlines converts CRLF/CR to LF and then to newline when it is CRLF.
func NormalizeNewlines(value, newline string) string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	if newline == "\r\n" {
		normalized = strings.ReplaceAll(normalized, "\n", "\r\n")
	}
	return normalized
}

// ExpandRegexReplacement expands $1/${name} capture references against the
// matched text. A nil regexp or template without '$' returns template.
func ExpandRegexReplacement(re *regexp.Regexp, matchedText, template string) string {
	if re == nil || strings.IndexByte(template, '$') < 0 {
		return template
	}
	sub := re.FindStringSubmatchIndex(matchedText)
	if len(sub) == 0 {
		return template
	}
	return string(re.ExpandString(nil, template, matchedText, sub))
}

// ReplaceRange replaces source[start:end] with replacement expanded for re,
// normalizing replacement newlines to the document newline.
func ReplaceRange(source string, start, end int, replacement, newline string, re *regexp.Regexp) (string, error) {
	if start < 0 || end < start || end > len(source) {
		return "", ErrInvalidRange
	}
	expanded := ExpandRegexReplacement(re, source[start:end], NormalizeNewlines(replacement, newline))
	return source[:start] + expanded + source[end:], nil
}

// ReplaceAll replaces every non-overlapping match with expanded replacement,
// normalizing replacement newlines to the document newline.
func ReplaceAll(source string, starts, ends []int, replacement, newline string, re *regexp.Regexp) (string, error) {
	normalized := NormalizeNewlines(replacement, newline)
	var out strings.Builder
	previous := 0
	for i, start := range starts {
		if i >= len(ends) {
			break
		}
		end := ends[i]
		if start < previous || end < start || end > len(source) {
			return "", ErrInvalidRange
		}
		out.WriteString(source[previous:start])
		out.WriteString(ExpandRegexReplacement(re, source[start:end], normalized))
		previous = end
	}
	out.WriteString(source[previous:])
	return out.String(), nil
}

// ErrInvalidRange is returned for malformed replacement ranges.
var ErrInvalidRange = errInvalidRange{}

type errInvalidRange struct{}

func (errInvalidRange) Error() string { return "docfind: invalid replacement range" }
