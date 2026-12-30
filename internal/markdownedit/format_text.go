package markdownedit

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"markstack/internal/editing"
)

func FormatLineEnd(source string, offset int) int {
	end := SourceLineEnd(source, offset)
	if end > 0 && source[end-1] == '\r' {
		end--
	}
	return end
}

func FormatCaretRange(source string, at int) editing.RuneRange {
	position := utf8.RuneCountInString(source[:max(0, min(at, len(source)))])
	return editing.RuneRange{Start: position, End: position}
}

var markdownBlockPrefix = regexp.MustCompile(`^(?:#{1,6}(?:[ \t]+|$)|>[ \t]?|(?:[-+*]|[0-9]{1,9}[.)])[ \t]+(?:\[[ xX]\][ \t]+)?)`)

func SplitFormatPrefix(line string) (indent, prefix, body string) {
	body = strings.TrimLeft(line, " \t")
	indent = line[:len(line)-len(body)]
	prefix = markdownBlockPrefix.FindString(body)
	body = body[len(prefix):]
	return
}

func FormatHeadingLevel(prefix string) int {
	return len(prefix) - len(strings.TrimLeft(prefix, "#"))
}

func FormatStringPatch(before, after string) SourcePatch {
	start, oldEnd, newEnd := 0, len(before), len(after)
	for start < oldEnd && start < newEnd {
		original, size := utf8.DecodeRuneInString(before[start:])
		next, _ := utf8.DecodeRuneInString(after[start:])
		if original != next {
			break
		}
		start += size
	}
	for oldEnd > start && newEnd > start {
		original, size := utf8.DecodeLastRuneInString(before[:oldEnd])
		next, _ := utf8.DecodeLastRuneInString(after[:newEnd])
		if original != next {
			break
		}
		oldEnd, newEnd = oldEnd-size, newEnd-size
	}
	return SourcePatch{Start: start, End: oldEnd, Text: after[start:newEnd]}
}

var clearMarkup = []*regexp.Regexp{
	regexp.MustCompile(`(^|[^!\\])\[([^\]\r\n]+)\]\([^\s()]+\)`),
	regexp.MustCompile(`(^|[^\\])(?:\*\*\*|___)([^\r\n]+?)(?:\*\*\*|___)`),
	regexp.MustCompile(`(^|[^\\])\*\*([^\r\n]+?)\*\*`), regexp.MustCompile(`(^|[^\\])__([^\r\n]+?)__`),
	regexp.MustCompile(`(^|[^\\])\*([^*\r\n]+)\*`), regexp.MustCompile(`(^|[^\\\w])_([^_\r\n]+)_`),
	regexp.MustCompile(`(^|[^\\])~~([^\r\n]+?)~~`), regexp.MustCompile(`(^|[^\\])==([^\r\n]+?)==`),
	regexp.MustCompile(`(^|[^\\])<u>([^\r\n]+?)</u>`), regexp.MustCompile(`(^|[^\\])<sub>([^\r\n]+?)</sub>`),
	regexp.MustCompile(`(^|[^\\])<sup>([^\r\n]+?)</sup>`),
	regexp.MustCompile(`(^|[^~\\])~([^~\s]+)~($|[^~])`),
	regexp.MustCompile(`(^|[^\^\\])\^([^\^\s]+)\^($|[^\^])`),
}

var clearCodeSpans = regexp.MustCompile("`+")

var clearLinkTail = regexp.MustCompile(`^\]\((?:[^\s()\\]|\\.)+\)`)

func EnclosingInlineFormat(source string, start, end int) (int, int) {
	for {
		before := start
		if start > 0 && source[start-1] == '[' && (start < 2 || !strings.ContainsRune(`!\`, rune(source[start-2]))) {
			if tail := clearLinkTail.FindString(source[end:]); tail != "" {
				start, end = start-1, end+len(tail)
			}
		}
		for _, pair := range [][2]string{{"***", "***"}, {"___", "___"}, {"**", "**"}, {"__", "__"}, {"~~", "~~"}, {"==", "=="}, {"<u>", "</u>"}, {"<sup>", "</sup>"}, {"<sub>", "</sub>"}, {"`", "`"}, {"*", "*"}, {"_", "_"}, {"~", "~"}, {"^", "^"}} {
			from, to := start-len(pair[0]), end+len(pair[1])
			if from >= 0 && to <= len(source) && source[from:start] == pair[0] && source[end:to] == pair[1] && (from == 0 || source[from-1] != '\\') {
				start, end = from, to
				break
			}
		}
		if start == before {
			return start, end
		}
	}
}

func ClearFormatText(value string) string {
	var result strings.Builder
	var restore []string
	marker := "\x00"
	for strings.Contains(value, marker) {
		marker += "\x00"
	}
	last := 0
	ranges := clearCodeSpans.FindAllStringIndex(value, -1)
	for index := 0; index < len(ranges); index++ {
		open := ranges[index]
		if open[0] > 0 && value[open[0]-1] == '\\' {
			continue
		}
		for closing := index + 1; closing < len(ranges); closing++ {
			close := ranges[closing]
			code := value[open[1]:close[0]]
			if strings.ContainsAny(code, "\r\n") {
				break
			}
			if open[1]-open[0] == close[1]-close[0] {
				token := marker + strconv.Itoa(index) + marker
				result.WriteString(value[last:open[0]])
				result.WriteString(token)
				if strings.HasPrefix(code, " ") && strings.HasSuffix(code, " ") && strings.TrimSpace(code) != "" {
					code = code[1 : len(code)-1]
				}
				restore = append(restore, token, code)
				last, index = close[1], closing
				break
			}
		}
	}
	result.WriteString(value[last:])
	return strings.NewReplacer(restore...).Replace(clearFormatMarkup(result.String()))
}

func clearFormatMarkup(value string) string {
	for {
		before := value
		for _, pattern := range clearMarkup {
			value = pattern.ReplaceAllString(value, "${1}${2}${3}")
		}
		if value == before {
			return value
		}
	}
}

func SourceLineEnd(source string, offset int) int {
	offset = max(0, min(offset, len(source)))
	if next := strings.IndexByte(source[offset:], '\n'); next >= 0 {
		return offset + next
	}
	return len(source)
}

func FormatCodeOffset(source string, code CodeBody, caret int) int {
	position := code.Start
	for caret > 0 && position < code.End {
		if strings.HasPrefix(source[position:], "\r\n") {
			position += 2
		} else {
			_, size := utf8.DecodeRuneInString(source[position:code.End])
			position += size
		}
		caret--
	}
	return position
}

func FormatInsertion(source string, first, last int, newline string) (start, end int, before, after string) {
	if strings.TrimSpace(source[first:last]) == "" {
		if first > 0 {
			previousEnd := first - 1
			previousStart := FormatLineStart(source, previousEnd)
			if strings.TrimSpace(source[previousStart:previousEnd]) != "" {
				before = newline
			}
		}
		return first, last, before, FormatBlockSuffix(source[last:], newline)
	}
	return last, last, newline + newline, FormatBlockSuffix(source[last:], newline)
}

func FormatBlockSuffix(rest, newline string) string {
	if rest == "" {
		return ""
	}
	if strings.HasPrefix(rest, newline) {
		after, _ := strings.CutPrefix(rest, newline)
		if strings.TrimSpace(after) == "" || strings.TrimSpace(after[:FormatLineEnd(after, 0)]) == "" {
			return ""
		}
		return newline
	}
	return newline + newline
}
