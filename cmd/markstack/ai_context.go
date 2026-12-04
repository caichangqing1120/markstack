package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	aiContextMaxHeadings = 80
	aiContextOutlineMax  = 4 << 10
	aiContextSectionMax  = 12 << 10
)

type aiDocHeading struct {
	level int
	start int
	end   int
	title string
}

// buildAIDocumentContext extracts a compact ATX heading outline and the active
// section containing cursor so scoped AI requests retain structural awareness.
func buildAIDocumentContext(committed string, cursor int) string {
	if committed == "" {
		return ""
	}
	cursor = max(0, min(cursor, len(committed)))
	headings := extractAIHeadings(committed)
	if len(headings) == 0 {
		return ""
	}

	var outline strings.Builder
	for i, h := range headings {
		if i >= aiContextMaxHeadings {
			outline.WriteString("- …\n")
			break
		}
		line := fmt.Sprintf("%s%s %s\n", strings.Repeat("  ", max(0, h.level-1)), strings.Repeat("#", h.level), h.title)
		if outline.Len()+len(line) > aiContextOutlineMax {
			outline.WriteString("- …\n")
			break
		}
		outline.WriteString(line)
	}

	activeIdx := -1
	for i, h := range headings {
		if h.start <= cursor {
			activeIdx = i
		} else {
			break
		}
	}
	var section string
	if activeIdx >= 0 {
		secStart := headings[activeIdx].start
		secEnd := len(committed)
		for j := activeIdx + 1; j < len(headings); j++ {
			if headings[j].level <= headings[activeIdx].level {
				secEnd = headings[j].start
				break
			}
		}
		section = boundedUTF8Slice(committed[secStart:secEnd], aiContextSectionMax)
	}

	var out strings.Builder
	out.WriteString("Outline:\n")
	out.WriteString(strings.TrimRight(outline.String(), "\r\n"))
	if strings.TrimSpace(section) != "" {
		out.WriteString("\n\nActive section:\n")
		out.WriteString(strings.TrimRight(section, "\r\n"))
	}
	return out.String()
}

func extractAIHeadings(source string) []aiDocHeading {
	var headings []aiDocHeading
	var fenceChar byte
	fenceLen := 0
	offset := 0
	for offset < len(source) {
		nl := strings.IndexByte(source[offset:], '\n')
		lineEnd := len(source)
		nextOffset := len(source)
		if nl >= 0 {
			lineEnd = offset + nl
			nextOffset = lineEnd + 1
		}
		line := strings.TrimSuffix(source[offset:lineEnd], "\r")
		trimmed := strings.TrimLeft(line, " \t")
		if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			ch := trimmed[0]
			n := 0
			for n < len(trimmed) && trimmed[n] == ch {
				n++
			}
			rest := strings.TrimSpace(trimmed[n:])
			if fenceLen == 0 {
				if ch == '~' || !strings.ContainsRune(trimmed[n:], '`') {
					fenceChar, fenceLen = ch, n
				}
			} else if ch == fenceChar && n >= fenceLen && rest == "" {
				fenceChar, fenceLen = 0, 0
			}
			offset = nextOffset
			continue
		}
		if fenceLen == 0 && strings.HasPrefix(trimmed, "#") {
			level := 0
			for level < len(trimmed) && trimmed[level] == '#' {
				level++
			}
			if level >= 1 && level <= 6 && (level == len(trimmed) || trimmed[level] == ' ' || trimmed[level] == '\t') {
				title := strings.TrimSpace(trimmed[level:])
				title = strings.TrimSpace(strings.TrimRight(title, "# \t"))
				if title != "" {
					headings = append(headings, aiDocHeading{
						level: level,
						start: offset,
						end:   lineEnd,
						title: title,
					})
				}
			}
		}
		offset = nextOffset
	}
	return headings
}

func boundedUTF8Slice(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], "\r\n") + "\n[Section truncated]"
}
