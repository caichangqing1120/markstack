package aicontext

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MaxHeadings = 80
	OutlineMax  = 4 << 10
	SectionMax  = 12 << 10
)

type Heading struct {
	Level int
	Start int
	End   int
	Title string
}

// BuildDocumentContext extracts a compact ATX heading outline and the active
// section containing cursor so scoped AI requests retain structural awareness.
func BuildDocumentContext(committed string, cursor int) string {
	if committed == "" {
		return ""
	}
	cursor = max(0, min(cursor, len(committed)))
	headings := ExtractHeadings(committed)
	if len(headings) == 0 {
		return ""
	}

	var outline strings.Builder
	for i, h := range headings {
		if i >= MaxHeadings {
			outline.WriteString("- …\n")
			break
		}
		line := fmt.Sprintf("%s%s %s\n", strings.Repeat("  ", max(0, h.Level-1)), strings.Repeat("#", h.Level), h.Title)
		if outline.Len()+len(line) > OutlineMax {
			outline.WriteString("- …\n")
			break
		}
		outline.WriteString(line)
	}

	activeIdx := -1
	for i, h := range headings {
		if h.Start <= cursor {
			activeIdx = i
		} else {
			break
		}
	}
	var section string
	if activeIdx >= 0 {
		secStart := headings[activeIdx].Start
		secEnd := len(committed)
		for j := activeIdx + 1; j < len(headings); j++ {
			if headings[j].Level <= headings[activeIdx].Level {
				secEnd = headings[j].Start
				break
			}
		}
		section = BoundedUTF8Slice(committed[secStart:secEnd], SectionMax)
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

func ExtractHeadings(source string) []Heading {
	var headings []Heading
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
					headings = append(headings, Heading{
						Level: level,
						Start: offset,
						End:   lineEnd,
						Title: title,
					})
				}
			}
		}
		offset = nextOffset
	}
	return headings
}

func BoundedUTF8Slice(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], "\r\n") + "\n[Section truncated]"
}
