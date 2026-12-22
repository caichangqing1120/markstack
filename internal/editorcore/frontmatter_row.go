package editorcore

import (
	"strings"
)

type FrontMatterRow struct {
	Key     string
	Scalar  string
	Pills   []string
	IsBool  bool
	BoolVal bool
}

func ParseFrontMatterRow(line string) (FrontMatterRow, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return FrontMatterRow{}, true
	}
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(trimmed, "-") {
		return FrontMatterRow{}, false
	}
	colon := strings.IndexByte(trimmed, ':')
	if colon <= 0 {
		return FrontMatterRow{}, false
	}
	key := strings.TrimSpace(trimmed[:colon])
	val := strings.TrimSpace(trimmed[colon+1:])
	if key == "" {
		return FrontMatterRow{}, false
	}
	if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
		inner := strings.TrimSpace(val[1 : len(val)-1])
		var pills []string
		if inner != "" {
			for part := range strings.SplitSeq(inner, ",") {
				item := strings.Trim(strings.TrimSpace(part), `"'`)
				if item != "" {
					pills = append(pills, item)
				}
			}
		}
		return FrontMatterRow{Key: key, Pills: pills}, true
	}
	if strings.EqualFold(key, "tags") || strings.EqualFold(key, "tag") || strings.EqualFold(key, "aliases") {
		var pills []string
		for part := range strings.FieldsFuncSeq(val, func(r rune) bool { return r == ',' || r == ' ' }) {
			item := strings.Trim(strings.TrimSpace(part), `"'`)
			if item != "" {
				pills = append(pills, item)
			}
		}
		if len(pills) > 0 {
			return FrontMatterRow{Key: key, Pills: pills}, true
		}
	}
	if _, value, ok := FrontMatterBoolLiteral(val); ok {
		return FrontMatterRow{Key: key, Scalar: val, IsBool: true, BoolVal: value}, true
	}
	return FrontMatterRow{Key: key, Scalar: strings.Trim(val, `"'`)}, true
}

func FrontMatterBoolLiteral(raw string) (end int, value, ok bool) {
	end = strings.IndexAny(raw, " \t\r\n")
	if end < 0 {
		end = len(raw)
	}
	if tail := strings.TrimSpace(raw[end:]); tail != "" && !strings.HasPrefix(tail, "#") {
		return 0, false, false
	}
	switch strings.ToLower(raw[:end]) {
	case "true":
		return end, true, true
	case "false":
		return end, false, true
	}
	return 0, false, false
}
