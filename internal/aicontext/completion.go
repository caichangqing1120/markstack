package aicontext

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func CleanGhostSuggestion(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	if idx := strings.IndexByte(raw, '\n'); idx >= 0 {
		raw = raw[:idx]
	}
	raw = strings.TrimRight(raw, " \t")
	if utf8.RuneCountInString(raw) > 96 {
		runes := []rune(raw)
		raw = string(runes[:96])
	}
	return raw
}

func NextGhostChunk(s string) (chunk, rest string) {
	if s == "" {
		return "", ""
	}
	i := 0
	for i < len(s) {
		r, w := utf8.DecodeRuneInString(s[i:])
		if r == ' ' || r == '\t' {
			i += w
		} else {
			break
		}
	}
	if i >= len(s) {
		return s, ""
	}
	r, w := utf8.DecodeRuneInString(s[i:])
	if r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
		i += w
		for i < len(s) {
			nr, nw := utf8.DecodeRuneInString(s[i:])
			if nr <= unicode.MaxASCII && (unicode.IsLetter(nr) || unicode.IsDigit(nr) || nr == '-' || nr == '\'') {
				i += nw
			} else {
				break
			}
		}
	} else {
		// Advance up to 2 CJK runes or 1 punctuation mark for ergonomic phrase acceptance.
		i += w
		if unicode.Is(unicode.Han, r) && i < len(s) {
			nr, nw := utf8.DecodeRuneInString(s[i:])
			if unicode.Is(unicode.Han, nr) {
				i += nw
			}
		}
	}
	return s[:i], s[i:]
}

func NextGhostSentence(value string) (chunk, rest string) {
	for offset, r := range value {
		if !strings.ContainsRune("。！？.!?…", r) {
			continue
		}
		end := offset + utf8.RuneLen(r)
		if r == '.' && end < len(value) {
			next, _ := utf8.DecodeRuneInString(value[end:])
			if !unicode.IsSpace(next) && !strings.ContainsRune("”’\"')]}>", next) {
				continue
			}
		}
		if r == '.' {
			start := strings.LastIndexAny(value[:offset], " \t\r\n") + 1
			word := strings.ToLower(value[start:end])
			if word == "e.g." || word == "i.e." || word == "mr." || word == "dr." {
				continue
			}
		}
		if r == '…' {
			for end < len(value) {
				next, width := utf8.DecodeRuneInString(value[end:])
				if next != '…' {
					break
				}
				end += width
			}
		}
		for end < len(value) {
			next, width := utf8.DecodeRuneInString(value[end:])
			if !strings.ContainsRune("”’」』）》】\"'", next) {
				break
			}
			end += width
		}
		return value[:end], value[end:]
	}
	return value, ""
}

func TrimGhostOverlap(prefix, suffix, suggestion string) string {
	usable := func(value string) bool {
		if utf8.RuneCountInString(value) >= 3 {
			return true
		}
		if utf8.RuneCountInString(value) >= 2 {
			for _, r := range value {
				if r > unicode.MaxASCII {
					return true
				}
			}
		}
		for _, r := range value {
			if !unicode.IsPunct(r) && !unicode.IsSpace(r) {
				return false
			}
		}
		return value != ""
	}
	for count := min(len(prefix), len(suggestion)); count > 0; count-- {
		if !utf8.ValidString(suggestion[:count]) || !utf8.ValidString(prefix[len(prefix)-count:]) {
			continue
		}
		if strings.HasSuffix(prefix, suggestion[:count]) && usable(suggestion[:count]) {
			start := len(prefix) - count
			if start > 0 {
				before, _ := utf8.DecodeLastRuneInString(prefix[:start])
				first, _ := utf8.DecodeRuneInString(suggestion)
				if before <= unicode.MaxASCII && first <= unicode.MaxASCII && (unicode.IsLetter(before) || unicode.IsDigit(before)) && (unicode.IsLetter(first) || unicode.IsDigit(first)) {
					continue
				}
			}
			suggestion = suggestion[count:]
			break
		}
	}
	rawSuffix := suffix
	suffix = strings.TrimLeft(suffix, " \t\r\n")
	for count := min(len(suffix), len(suggestion)); count > 0; count-- {
		if !utf8.ValidString(suffix[:count]) || !utf8.ValidString(suggestion[len(suggestion)-count:]) {
			continue
		}
		if strings.HasSuffix(suggestion, suffix[:count]) && usable(suffix[:count]) {
			suggestion = suggestion[:len(suggestion)-count]
			break
		}
	}
	keepTrailingSpace := false
	if rawSuffix != "" && strings.HasSuffix(suggestion, " ") {
		if first, _ := utf8.DecodeRuneInString(rawSuffix); !unicode.IsSpace(first) {
			keepTrailingSpace = true
		}
	}
	cleaned := CleanGhostSuggestion(suggestion)
	if keepTrailingSpace && cleaned != "" {
		cleaned += " "
	}
	return cleaned
}
