package markdownsyntax

import (
	"regexp"
	"strings"
)

// FootnoteRef locates one `[^id]` reference or `[^id]:` definition in Markdown source.
type FootnoteItem struct {
	ID         string
	Number     int
	Start, End int
	Definition bool
	Text       string
}

var (
	footnoteDefPattern = regexp.MustCompile(`^[ \t]{0,3}\[\^([^\s\]]+)\]:[ \t]*(.*)$`)
	footnoteRefPattern = regexp.MustCompile(`\[\^([^\s\]]+)\]`)
)

// IsFootnoteReference matches one complete reference. A link whose label
// starts with a caret still has a destination outside the closing bracket.
func IsFootnoteReference(raw []byte) bool {
	return len(raw) >= 4 && raw[0] == '[' && raw[1] == '^' && len(footnoteRefPattern.Find(raw)) == len(raw)
}

// ParseFootnotes extracts footnote definitions and references outside fenced code blocks and inline code spans,
// assigning 1-based display numbers in order of first reference (falling back to definition order for unreferenced defs).
func ParseFootnotes(source string) (refs []FootnoteItem, defs []FootnoteItem) {
	return parseFootnotes(source, nil)
}

// FootnoteProblems reports unmatched references and duplicate definitions
// without changing the numbering and first-definition policy used by readers.
func FootnoteProblems(source string) []FootnoteItem {
	var issues []FootnoteItem
	parseFootnotes(source, &issues)
	return issues
}

func parseFootnotes(source string, issues *[]FootnoteItem) (refs []FootnoteItem, defs []FootnoteItem) {
	rawDefs := make(map[string]FootnoteItem)
	var defOrder []string
	var rawRefs []FootnoteItem

	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	offset := 0
	for offset <= len(source) {
		lineEnd := strings.IndexByte(source[offset:], '\n')
		var rawLine string
		nextOffset := len(source) + 1
		if lineEnd >= 0 {
			rawLine = source[offset : offset+lineEnd]
			nextOffset = offset + lineEnd + 1
		} else {
			rawLine = source[offset:]
		}
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimLeft(line, " \t")

		if !inFence {
			if ch, n, ok := openingFence(trimmed); ok {
				inFence, fenceChar, fenceLen = true, ch, n
				offset = nextOffset
				continue
			}
		} else {
			if isClosingFence(trimmed, fenceChar, fenceLen) {
				inFence = false
			}
			offset = nextOffset
			continue
		}

		if m := footnoteDefPattern.FindStringSubmatchIndex(line); m != nil {
			id := line[m[2]:m[3]]
			text := strings.TrimSpace(line[m[4]:m[5]])
			if _, exists := rawDefs[id]; !exists {
				defOrder = append(defOrder, id)
				rawDefs[id] = FootnoteItem{
					ID:         id,
					Start:      offset + m[0],
					End:        offset + len(line),
					Definition: true,
					Text:       text,
				}
			} else if issues != nil {
				*issues = append(*issues, FootnoteItem{ID: id, Start: offset + m[0], End: offset + len(line), Definition: true})
			}
		} else {
			codeSpans := inlineCodeRanges(line)
			for _, m := range footnoteRefPattern.FindAllStringSubmatchIndex(line, -1) {
				if inAnySpan(m[0], codeSpans) {
					continue
				}
				// Skip escaped `\[` or immediately following `:` definition token.
				if m[0] > 0 && line[m[0]-1] == '\\' {
					continue
				}
				id := line[m[2]:m[3]]
				rawRefs = append(rawRefs, FootnoteItem{
					ID:    id,
					Start: offset + m[0],
					End:   offset + m[1],
				})
			}
		}
		offset = nextOffset
	}

	numbers := make(map[string]int)
	nextNum := 1
	for _, ref := range rawRefs {
		if _, ok := rawDefs[ref.ID]; !ok {
			if issues != nil {
				*issues = append(*issues, ref)
			}
			continue
		}
		num, ok := numbers[ref.ID]
		if !ok {
			num = nextNum
			numbers[ref.ID] = num
			nextNum++
		}
		ref.Number = num
		ref.Text = rawDefs[ref.ID].Text
		refs = append(refs, ref)
	}
	for _, id := range defOrder {
		def := rawDefs[id]
		if num, ok := numbers[id]; ok {
			def.Number = num
		} else {
			def.Number = nextNum
			nextNum++
		}
		defs = append(defs, def)
	}
	return refs, defs
}

func openingFence(trimmed string) (byte, int, bool) {
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func isClosingFence(trimmed string, ch byte, minLen int) bool {
	if len(trimmed) < minLen || trimmed[0] != ch {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	return n >= minLen && strings.TrimSpace(trimmed[n:]) == ""
}

func inlineCodeRanges(line string) [][2]int {
	var spans [][2]int
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		ticks := 0
		for i+ticks < len(line) && line[i+ticks] == '`' {
			ticks++
		}
		end := -1
		for j := i + ticks; j < len(line); {
			if line[j] != '`' {
				j++
				continue
			}
			closeTicks := 0
			for j+closeTicks < len(line) && line[j+closeTicks] == '`' {
				closeTicks++
			}
			if closeTicks == ticks {
				end = j + closeTicks
				break
			}
			j += closeTicks
		}
		if end > 0 {
			spans = append(spans, [2]int{i, end})
			i = end
		} else {
			i += ticks
		}
	}
	return spans
}

func inAnySpan(pos int, spans [][2]int) bool {
	for _, s := range spans {
		if pos >= s[0] && pos < s[1] {
			return true
		}
	}
	return false
}
