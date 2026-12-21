package editorcore

import "strings"

func NormalizeMarkdownNewlines(value, newline string) string {
	normalized := strings.ReplaceAll(value, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if newline != "" && newline != "\n" {
		normalized = strings.ReplaceAll(normalized, "\n", newline)
	}
	return normalized
}

func SmartPunctBlockedInSource(source string, lineStart, caretByte int) bool {
	if lineStart < 0 || caretByte < lineStart || caretByte > len(source) {
		return false
	}
	// Frontmatter guard (YAML --- / TOML +++ at byte 0).
	if strings.HasPrefix(source, "---\n") || strings.HasPrefix(source, "---\r\n") ||
		strings.HasPrefix(source, "+++\n") || strings.HasPrefix(source, "+++\r\n") {
		delim := source[:3]
		pos := strings.IndexByte(source, '\n') + 1
		closed := false
		for pos <= len(source) {
			nl := strings.IndexByte(source[pos:], '\n')
			var lineEnd, nextPos int
			if nl < 0 {
				lineEnd, nextPos = len(source), len(source)+1
			} else {
				lineEnd, nextPos = pos+nl, pos+nl+1
			}
			line := strings.TrimRight(source[pos:lineEnd], "\r \t")
			if line == delim || (delim == "---" && line == "...") {
				if caretByte <= lineEnd {
					return true
				}
				closed = true
				break
			}
			pos = nextPos
		}
		if !closed {
			return true
		}
	}
	// Fenced code block guard up to current line.
	var fenceChar byte
	fenceLen := 0
	for pos := 0; pos < lineStart; {
		nl := strings.IndexByte(source[pos:lineStart], '\n')
		var lineEnd int
		if nl < 0 {
			lineEnd = lineStart
		} else {
			lineEnd = pos + nl
		}
		line := strings.TrimRight(source[pos:lineEnd], "\r")
		if ch, n, rest := ParseFenceRun(line); n >= 3 {
			if fenceLen == 0 {
				if ch == '`' && strings.ContainsRune(rest, '`') {
					// Not a valid backtick fence opener per CommonMark.
				} else {
					fenceChar, fenceLen = ch, n
				}
			} else if ch == fenceChar && n >= fenceLen && strings.Trim(rest, " \t") == "" {
				fenceChar, fenceLen = 0, 0
			}
		}
		if nl < 0 {
			break
		}
		pos = lineEnd + 1
	}
	if fenceLen > 0 {
		return true
	}
	lineBefore := source[lineStart:caretByte]
	if _, n, _ := ParseFenceRun(lineBefore); n >= 3 {
		return true
	}
	return IsSmartPunctBlockedInLine(lineBefore)
}

func ParseFenceRun(line string) (byte, int, string) {
	spaces := 0
	for spaces < len(line) && spaces < 3 && line[spaces] == ' ' {
		spaces++
	}
	if spaces >= len(line) || (line[spaces] != '`' && line[spaces] != '~') {
		return 0, 0, ""
	}
	ch := line[spaces]
	i := spaces
	for i < len(line) && line[i] == ch {
		i++
	}
	return ch, i - spaces, line[i:]
}

func SmartPunctBlockedInLine(lineBefore string) bool {
	return IsSmartPunctBlockedInLine(lineBefore)
}
