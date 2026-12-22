package markdownedit

import (
	"bytes"
	"regexp"
	"strings"
)

var m2Inline = regexp.MustCompile("\\*\\*([^*\\r\\n]+)\\*\\*|`([^`\\r\\n]+)`|~~([^~\\r\\n]+)~~|==([^=\\r\\n]+)==|\\$([^$\\r\\n]+)\\$|\\*([^*\\r\\n]+)\\*")

func LiteralMarkdown(value string) string {
	var result strings.Builder
	for _, character := range value {
		switch character {
		case '(':
			result.WriteString("&#40;")
			continue
		case ')':
			result.WriteString("&#41;")
			continue
		case '[':
			result.WriteString("&#91;")
			continue
		case ']':
			result.WriteString("&#93;")
			continue
		}
		if strings.ContainsRune("\\`*_{}#+-.!<>|~&$^=:", character) {
			result.WriteByte('\\')
		}
		result.WriteRune(character)
	}
	return result.String()
}

func VisibleLiteralMarkdown(value string) string {
	var result strings.Builder
	for index := 0; index < len(value); index++ {
		if value[index] == '\\' && index+1 < len(value) {
			index++
		} else if index+5 <= len(value) {
			var literal byte
			switch value[index : index+5] {
			case "&#40;":
				literal = '('
			case "&#41;":
				literal = ')'
			case "&#91;":
				literal = '['
			case "&#93;":
				literal = ']'
			}
			if literal != 0 {
				result.WriteByte(literal)
				index += 4
				continue
			}
		}
		result.WriteByte(value[index])
	}
	return result.String()
}

func SpaceTrigger(value string) Kind {
	switch value {
	case "- ", "* ", "1. ", "- [ ] ":
		return ListItem
	case "> ":
		return Quote
	}
	if prefix, ok := strings.CutSuffix(value, " "); ok && len(prefix) >= 1 && len(prefix) <= 6 && strings.Trim(prefix, "#") == "" {
		return Heading
	}
	return ""
}

func MatchTypedInline(value string, caretByte int) (start, end int, isMath, ok bool) {
	if caretByte <= 0 || caretByte > len(value) {
		return 0, 0, false, false
	}
	prefix := value[:caretByte]
	matches := m2Inline.FindAllStringSubmatchIndex(prefix, -1)
	if len(matches) == 0 {
		return 0, 0, false, false
	}
	m := matches[len(matches)-1]
	if m[1] != caretByte {
		return 0, 0, false, false
	}
	ms, me := m[0], m[1]
	// Groups: 1=**bold**, 2=`code`, 3=~~strike~~, 4===highlight==, 5=$math$, 6=*italic*
	switch {
	case m[10] >= 0: // $math$
		if ms > 0 && prefix[ms-1] == '$' {
			return 0, 0, false, false
		}
		inner := prefix[m[10]:m[11]]
		if inner == "" || inner[0] == ' ' || inner[0] == '\t' || inner[len(inner)-1] == ' ' || inner[len(inner)-1] == '\t' {
			return 0, 0, false, false
		}
		return ms, me, true, true
	case m[12] >= 0: // *italic*
		if ms > 0 && prefix[ms-1] == '*' {
			return 0, 0, false, false
		}
		inner := prefix[m[12]:m[13]]
		if inner == "" || inner[0] == ' ' || inner[0] == '\t' || inner[len(inner)-1] == ' ' || inner[len(inner)-1] == '\t' {
			return 0, 0, false, false
		}
		return ms, me, false, true
	case m[6] >= 0: // ~~strike~~
		if ms > 0 && prefix[ms-1] == '~' {
			return 0, 0, false, false
		}
		inner := prefix[m[6]:m[7]]
		if inner == "" || inner[0] == ' ' || inner[0] == '\t' || inner[len(inner)-1] == ' ' || inner[len(inner)-1] == '\t' {
			return 0, 0, false, false
		}
		return ms, me, false, true
	case m[8] >= 0: // ==highlight==
		if ms > 0 && prefix[ms-1] == '=' {
			return 0, 0, false, false
		}
		inner := prefix[m[8]:m[9]]
		if inner == "" || inner[0] == ' ' || inner[0] == '\t' || inner[len(inner)-1] == ' ' || inner[len(inner)-1] == '\t' {
			return 0, 0, false, false
		}
		return ms, me, false, true
	default: // **bold** or `code`
		return ms, me, false, true
	}
}

func BlockHasInlineSyntax(source string, blockStart int) bool {
	loc := NewLocator([]byte(source))
	bi := loc.BlockAt(blockStart)
	if bi < 0 || bi >= len(loc.Blocks) {
		return false
	}
	for _, inl := range loc.Blocks[bi].Inlines {
		if inl.Kind != "block-marker" {
			return true
		}
	}
	return false
}

func CopyFencedCode(source []byte, code CodeBody, selected string) (string, bool) {
	lineEnd := code.Start - 1
	newline := "\n"
	if source[lineEnd] != '\n' {
		return "", false
	}
	if lineEnd > 0 && source[lineEnd-1] == '\r' {
		lineEnd--
		newline = "\r\n"
	}
	lineStart := bytes.LastIndexByte(source[:lineEnd], '\n') + 1
	if lineStart >= lineEnd || source[lineStart] != '`' && source[lineStart] != '~' {
		return "", false
	}
	marker := source[lineStart]
	longest, run := 2, 0
	for index := 0; index < len(selected); index++ {
		if selected[index] == marker {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat(string(marker), longest+1)
	body := strings.ReplaceAll(selected, "\n", newline)
	fragment := fence + code.Info + newline + body + newline + fence
	parsed := Parse([]byte(fragment + newline))
	if len(parsed) != 1 || parsed[0].Kind != FencedCode || !parsed[0].Code.Editable ||
		parsed[0].Code.Info != code.Info || parsed[0].Code.Visible != selected {
		return "", false
	}
	return fragment, true
}

// MatchesTypedInline reports a completed inline marker in the active line.
func MatchesTypedInline(value string) bool { return m2Inline.MatchString(value) }
