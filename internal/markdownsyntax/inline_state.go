package markdownsyntax

import "strings"

// InlineState reports which Markdown inline formatting spans enclose a byte offset.
type InlineState struct {
	Bold      bool
	Italic    bool
	Underline bool
	Strike    bool
	Code      bool
	Highlight bool
}

// DetectInlineState inspects the line containing byteOffset and detects enclosing
// paired inline delimiters (**bold**, *italic*, ~~strike~~, `code`, ==highlight==, <u>...</u>).
func DetectInlineState(source string, byteOffset int) InlineState {
	if source == "" {
		return InlineState{}
	}
	if byteOffset < 0 {
		byteOffset = 0
	}
	if byteOffset > len(source) {
		byteOffset = len(source)
	}

	lineStart := strings.LastIndexByte(source[:byteOffset], '\n') + 1
	lineEnd := len(source)
	if nl := strings.IndexByte(source[byteOffset:], '\n'); nl >= 0 {
		lineEnd = byteOffset + nl
	}
	if lineEnd > lineStart && source[lineEnd-1] == '\r' {
		lineEnd--
	}
	if byteOffset > lineEnd {
		byteOffset = lineEnd
	}
	line := source[lineStart:lineEnd]
	pos := byteOffset - lineStart

	var out InlineState
	codeRanges := findCodeSpans(line)
	for _, r := range codeRanges {
		if pos >= r[0] && pos <= r[1] {
			out.Code = true
			return out
		}
	}

	masked := maskLineForScan(line, codeRanges)
	if hasEnclosingDouble(masked, pos, "**") || hasEnclosingDouble(masked, pos, "__") {
		out.Bold = true
	}
	if hasEnclosingSingle(masked, pos, '*') || hasEnclosingSingle(masked, pos, '_') {
		out.Italic = true
	}
	if hasEnclosingDouble(masked, pos, "~~") {
		out.Strike = true
	}
	if hasEnclosingDouble(masked, pos, "==") {
		out.Highlight = true
	}
	if hasEnclosingTag(masked, pos, "<u>", "</u>") {
		out.Underline = true
	}
	return out
}

func findCodeSpans(line string) [][2]int {
	var ranges [][2]int
	i := 0
	for i < len(line) {
		if line[i] == '\\' && i+1 < len(line) {
			i += 2
			continue
		}
		if line[i] != '`' {
			i++
			continue
		}
		tickLen := 0
		for i+tickLen < len(line) && line[i+tickLen] == '`' {
			tickLen++
		}
		contentStart := i + tickLen
		closeIdx := -1
		j := contentStart
		for j < len(line) {
			if line[j] == '`' {
				run := 0
				for j+run < len(line) && line[j+run] == '`' {
					run++
				}
				if run == tickLen {
					closeIdx = j
					break
				}
				j += run
				continue
			}
			j++
		}
		if closeIdx >= 0 {
			ranges = append(ranges, [2]int{contentStart, closeIdx})
			i = closeIdx + tickLen
		} else {
			i = contentStart
		}
	}
	return ranges
}

// maskLineForScan blanks escaped chars and inline code contents while keeping byte indices aligned.
func maskLineForScan(line string, codeRanges [][2]int) string {
	buf := []byte(line)
	for i := 0; i+1 < len(buf); i++ {
		if buf[i] == '\\' {
			buf[i] = ' '
			buf[i+1] = ' '
			i++
		}
	}
	for _, r := range codeRanges {
		for k := r[0]; k < r[1] && k < len(buf); k++ {
			buf[k] = ' '
		}
	}
	return string(buf)
}

func hasEnclosingDouble(line string, pos int, delim string) bool {
	if len(delim) != 2 {
		return false
	}
	ch := delim[0]
	openIdx := -1
	for i := 0; i+1 < len(line); i++ {
		if line[i] != ch || line[i+1] != ch {
			continue
		}
		// Skip triple runs when checking strictly "**"/"__" unless paired carefully:
		// triple "***foo***" toggles both ** and *.
		if openIdx < 0 {
			// Opening double delimiter cannot be followed solely by whitespace before content.
			if i+2 < len(line) && line[i+2] != ' ' && line[i+2] != '\t' {
				openIdx = i
				i++
			}
		} else {
			contentStart := openIdx + 2
			contentEnd := i
			if contentEnd > contentStart && line[i-1] != ' ' && line[i-1] != '\t' {
				if pos >= contentStart && pos <= contentEnd {
					return true
				}
				openIdx = -1
				i++
			}
		}
	}
	return false
}

func hasEnclosingSingle(line string, pos int, ch byte) bool {
	openIdx := -1
	for i := 0; i < len(line); i++ {
		if line[i] != ch {
			continue
		}
		run := 1
		for i+run < len(line) && line[i+run] == ch {
			run++
		}
		// Double delimiter alone ("**") is bold, not italic; triple ("***") is bold+italic.
		if run == 2 {
			i++
			continue
		}
		if run >= 3 {
			// Skip the inner double part, treat remainder as single italic toggle
			if openIdx < 0 {
				if i+run < len(line) && line[i+run] != ' ' && line[i+run] != '\t' {
					openIdx = i + run - 1
				}
			} else if pos >= openIdx+1 && pos <= i {
				return true
			} else {
				openIdx = -1
			}
			i += run - 1
			continue
		}
		if openIdx < 0 {
			if i+1 < len(line) && line[i+1] != ' ' && line[i+1] != '\t' {
				openIdx = i
			}
		} else {
			contentStart := openIdx + 1
			if i > contentStart && line[i-1] != ' ' && line[i-1] != '\t' {
				if pos >= contentStart && pos <= i {
					return true
				}
				openIdx = -1
			}
		}
	}
	return false
}

func hasEnclosingTag(line string, pos int, openTag, closeTag string) bool {
	lower := strings.ToLower(line)
	searchFrom := 0
	for searchFrom < len(lower) {
		openIdx := strings.Index(lower[searchFrom:], openTag)
		if openIdx < 0 {
			return false
		}
		openIdx += searchFrom
		contentStart := openIdx + len(openTag)
		closeIdx := strings.Index(lower[contentStart:], closeTag)
		if closeIdx < 0 {
			return false
		}
		closeIdx += contentStart
		if pos >= contentStart && pos <= closeIdx {
			return true
		}
		searchFrom = closeIdx + len(closeTag)
	}
	return false
}
