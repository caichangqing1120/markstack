package command

import (
	"fmt"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"strings"
)

// FenceTrigger is shared with rendered staging, including the existing keyboard
// alternatives. Ordinary source text is never silently escaped.
func FenceTrigger(value string) (string, bool) {
	value = strings.TrimRight(value, " \t")
	if value == "$$" {
		return value, true
	}
	for _, prefix := range []string{"···", "、、、", "｀｀｀"} {
		if strings.HasPrefix(value, prefix) {
			value = "```" + strings.TrimPrefix(value, prefix)
			break
		}
	}
	if len(value) < 3 || value[0] != '`' && value[0] != '~' {
		return "", false
	}
	width := 0
	for width < len(value) && value[width] == value[0] {
		width++
	}
	if width < 3 {
		return "", false
	}
	for _, r := range value[width:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_+.#-", r)) {
			return "", false
		}
	}
	return value, true
}
func closingFence(open string) string {
	if open == "$$" {
		return open
	}
	width := 0
	for width < len(open) && open[width] == open[0] {
		width++
	}
	return open[:width]
}
func closePastedFences(value, nl string) string {
	open := ""
	for _, line := range strings.Split(value, nl) {
		line = strings.TrimSpace(line)
		if open != "" {
			close := closingFence(open)
			if close == "$$" {
				if line == close {
					open = ""
				}
			} else {
				width := 0
				for width < len(line) && line[width] == close[0] {
					width++
				}
				if width >= len(close) && strings.TrimSpace(line[width:]) == "" {
					open = ""
				}
			}
			continue
		}
		if f, ok := FenceTrigger(line); ok {
			open = f
		}
	}
	if open != "" {
		if !strings.HasSuffix(value, nl) {
			value += nl
		}
		value += closingFence(open)
	}
	return value
}

// CompleteFence consumes a staged literal trigger. Only this command creates
// the source fence and places the caret in its body.
func CompleteFence(src []byte, sel Selection, start, end int, value, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	fence, ok := FenceTrigger(value)
	if !ok || start < 0 || end < start || end > len(src) {
		return failure(sel, fmt.Errorf("invalid fence trigger"))
	}
	body := fence + newline + newline + closingFence(fence)
	at := start + len(fence) + len(newline)
	return finish(markdownedit.ParseSnapshot(src), sel, replacement(src, start, end, body), editing.TextSelection(at, at), false)
}
