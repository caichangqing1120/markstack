package aicontext

import (
	"strings"
	"unicode/utf8"
)

// UnwrapMarkdownFence strips a single outer ```markdown / ```md fence when
// the entire AI reply is wrapped in one (even if nested code fences like
// ```mermaid appear inside in balanced pairs).
func UnwrapMarkdownFence(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "```") {
		return raw
	}
	nl := strings.IndexByte(trimmed, '\n')
	if nl < 0 {
		return raw
	}
	firstLine := strings.TrimSuffix(trimmed[:nl], "\r")
	fenceLen := 0
	for fenceLen < len(firstLine) && firstLine[fenceLen] == '`' {
		fenceLen++
	}
	if fenceLen < 3 {
		return raw
	}
	info := strings.ToLower(strings.TrimSpace(firstLine[fenceLen:]))
	if info != "markdown" && info != "md" {
		return raw
	}
	rest := trimmed[nl+1:]
	lines := strings.Split(rest, "\n")
	if len(lines) == 0 {
		return raw
	}
	last := strings.TrimSpace(strings.TrimSuffix(lines[len(lines)-1], "\r"))
	if len(last) < fenceLen || strings.Trim(last, "`") != "" {
		return raw
	}
	bodyLines := lines[:len(lines)-1]
	inNested := false
	nestedLen := 0
	for _, line := range bodyLines {
		t := strings.TrimLeft(strings.TrimSuffix(line, "\r"), " \t")
		if !strings.HasPrefix(t, "```") {
			continue
		}
		n := 0
		for n < len(t) && t[n] == '`' {
			n++
		}
		tail := strings.TrimSpace(t[n:])
		if !inNested {
			if tail == "" && n >= fenceLen {
				// Outer fence closed before the last line (trailing prose follows).
				return raw
			}
			inNested = true
			nestedLen = n
		} else if tail == "" && n >= nestedLen {
			inNested = false
			nestedLen = 0
		}
	}
	if inNested {
		return raw
	}
	return strings.Join(bodyLines, "\n")
}

func ChatBoundedText(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	for !utf8.RuneStart(value[limit]) {
		limit--
	}
	return strings.Clone(value[:limit])
}
