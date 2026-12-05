package aiclient

import "strings"

type MessageBlockKind uint8

const (
	BlockText MessageBlockKind = iota
	BlockCode
)

type MessageBlock struct {
	Kind     MessageBlockKind
	Language string
	Text     string
}

// ParseMessageBlocks splits an assistant Markdown message into alternating prose
// and fenced code blocks. Unclosed streaming fences remain a code block so live
// replies render without layout flicker while tokens arrive.
func ParseMessageBlocks(markdown string) []MessageBlock {
	normalized := strings.ReplaceAll(markdown, "\r\n", "\n")
	if normalized == "" {
		return nil
	}
	lines := strings.Split(normalized, "\n")
	var blocks []MessageBlock
	var textBuf []string
	var codeBuf []string
	inCode := false
	codeLang := ""
	fenceLen := 0
	var fenceChar byte

	flushText := func() {
		if len(textBuf) == 0 {
			return
		}
		joined := strings.Trim(strings.Join(textBuf, "\n"), "\n")
		textBuf = nil
		if joined != "" {
			blocks = append(blocks, MessageBlock{Kind: BlockText, Text: joined})
		}
	}

	flushCode := func() {
		blocks = append(blocks, MessageBlock{
			Kind:     BlockCode,
			Language: codeLang,
			Text:     strings.Join(codeBuf, "\n"),
		})
		codeBuf = nil
		codeLang = ""
		inCode = false
		fenceLen = 0
		fenceChar = 0
	}

	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if !inCode {
			if ch, n, rest, ok := parseFenceOpen(trimmed); ok {
				flushText()
				inCode = true
				fenceChar = ch
				fenceLen = n
				codeLang = firstToken(rest)
				continue
			}
			textBuf = append(textBuf, line)
			continue
		}
		if isFenceClose(trimmed, fenceChar, fenceLen) {
			flushCode()
			continue
		}
		codeBuf = append(codeBuf, line)
	}

	if inCode {
		flushCode()
	} else {
		flushText()
	}
	return blocks
}

func parseFenceOpen(trimmed string) (byte, int, string, bool) {
	if len(trimmed) < 3 {
		return 0, 0, "", false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	rest := strings.TrimSpace(trimmed[n:])
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, "", false
	}
	return ch, n, rest, true
}

func isFenceClose(trimmed string, ch byte, minLen int) bool {
	if len(trimmed) < minLen || trimmed[0] != ch {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	return n >= minLen && strings.TrimSpace(trimmed[n:]) == ""
}

func firstToken(s string) string {
	for _, field := range strings.Fields(s) {
		return field
	}
	return ""
}
