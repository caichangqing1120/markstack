package markdownmedia

import "strings"

func DropPadding(source string, start, end int, newline string) (string, string) {
	prefix, suffix := "", ""
	if start > 0 {
		before := source[:start]
		switch {
		case strings.HasSuffix(before, "\n\n"), strings.HasSuffix(before, "\r\n\r\n"):
		case strings.HasSuffix(before, "\n"), strings.HasSuffix(before, "\r"):
			prefix = newline
		default:
			prefix = newline + newline
		}
	}
	if end < len(source) {
		after := source[end:]
		switch {
		case strings.HasPrefix(after, "\r\n\r\n"), strings.HasPrefix(after, "\n\n"):
		case strings.HasPrefix(after, "\r\n"), strings.HasPrefix(after, "\n"):
			suffix = newline
		default:
			suffix = newline + newline
		}
	}
	return prefix, suffix
}

func ImageMarkup(alt, destination string) string {
	if strings.ContainsAny(destination, " ()") {
		destination = "<" + destination + ">"
	}
	return "![" + alt + "](" + destination + ")"
}
