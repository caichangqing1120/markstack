package editorcore

import "unicode/utf8"

func RuneOffsetByteBoundary(value string, runeOffset int) (int, bool) {
	if runeOffset < 0 {
		return 0, false
	}
	bytePos := 0
	for count := 0; count < runeOffset; count++ {
		if bytePos >= len(value) {
			return 0, false
		}
		_, size := utf8.DecodeRuneInString(value[bytePos:])
		bytePos += size
	}
	if bytePos > len(value) || (bytePos < len(value) && !utf8.RuneStart(value[bytePos])) {
		return 0, false
	}
	return bytePos, true
}

func LineRangeByteBounds(s string, firstLine, lastLine int) (int, int) {
	line := 0
	start := 0
	startSet := firstLine <= 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			line++
			if !startSet && line >= firstLine {
				start = i + 1
				startSet = true
			}
			if line > lastLine {
				return start, i
			}
		}
	}
	if !startSet {
		return len(s), len(s)
	}
	return start, len(s)
}
