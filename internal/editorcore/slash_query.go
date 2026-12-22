package editorcore

import (
	"strings"
	"unicode/utf8"
)

func SlashTriggerPunct(r rune) bool {
	switch r {
	case '。', '，', '：', '；', '！', '？', '、', '（', '【', '「', '『', '《':
		return true
	default:
		return false
	}
}

func InsideBacktickCode(raw string, pos int) bool {
	if pos < 0 {
		return false
	}
	if pos > len(raw) {
		pos = len(raw)
	}
	openTicks := 0
	for i := 0; i < pos; {
		if raw[i] == '\\' && openTicks == 0 {
			i += 2
			continue
		}
		if raw[i] != '`' {
			i++
			continue
		}
		run := 0
		for i+run < len(raw) && raw[i+run] == '`' {
			run++
		}
		end := i + run
		if openTicks == 0 {
			if end > pos {
				return false
			}
			openTicks = run
		} else if run == openTicks {
			openTicks = 0
		}
		i = end
	}
	return openTicks > 0
}

func SlashQuery(val string) (beforePrefix, query string, ok bool) {
	idx := strings.LastIndexByte(val, '/')
	if idx < 0 {
		return "", "", false
	}
	after := val[idx+1:]
	if strings.ContainsAny(after, " \t\r\n/") {
		return "", "", false
	}
	if idx == 0 {
		return "", after, true
	}
	prev, size := utf8.DecodeLastRuneInString(val[:idx])
	if prev == ' ' {
		return val[:idx-size], after, true
	}
	if SlashTriggerPunct(prev) {
		return val[:idx], after, true
	}
	return "", "", false
}
