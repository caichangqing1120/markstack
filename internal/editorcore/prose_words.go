package editorcore

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ProseStats holds net prose counts after stripping Markdown structural and
// inline syntax (Front Matter, HTML comments, fenced code language identifiers,
// link/image URL targets, and formatting markers).
type ProseStats struct {
	Words      int
	CJKChars   int
	LatinWords int
	Characters int
}

// CountProseWords counts net prose words in markdown by excluding YAML Front Matter,
// HTML comments, fenced code block markers and language identifiers, link/image
// destinations and reference definitions, autolinks/bare URLs, inline HTML tags,
// and Markdown formatting syntax.
func CountProseWords(markdown string) ProseStats {
	if markdown == "" {
		return ProseStats{}
	}
	_, body, _ := SplitFrontMatter(markdown)
	body = strings.TrimPrefix(body, "\xef\xbb\xbf")
	if body == "" {
		return ProseStats{}
	}

	cleaned := stripMarkdownForProse(body)
	total, cjk, latin := countSegment(cleaned)
	chars := 0
	for _, r := range cleaned {
		if !unicode.IsSpace(r) {
			chars++
		}
	}
	return ProseStats{
		Words:      total,
		CJKChars:   cjk,
		LatinWords: latin,
		Characters: chars,
	}
}

func stripMarkdownForProse(body string) string {
	norm := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	var out strings.Builder
	out.Grow(len(norm))

	var fenceChar byte
	fenceLen := 0
	inHTMLComment := false

	for idx, rawLine := range lines {
		if idx > 0 {
			out.WriteByte('\n')
		}
		if fenceLen > 0 {
			if isClosingFence(rawLine, fenceChar, fenceLen) {
				fenceChar, fenceLen = 0, 0
				continue
			}
			// Keep fenced block body text without Markdown inline stripping.
			out.WriteString(rawLine)
			continue
		}

		// Handle multi-line HTML comments outside fenced code blocks.
		line := rawLine
		if inHTMLComment {
			end := strings.Index(line, "-->")
			if end < 0 {
				continue
			}
			line = line[end+3:]
			inHTMLComment = false
		}
		line, inHTMLComment = stripHTMLCommentsLine(line)

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		// Detect opening fenced code block (strip fence + language identifier/info string).
		if ch, n, ok := openingFence(line); ok {
			fenceChar, fenceLen = ch, n
			continue
		}

		// Skip thematic breaks, table separator rows, and reference link definitions.
		if isThematicBreak(trimmed) || isTableSeparatorLine(trimmed) || isReferenceLinkDefLine(line) {
			continue
		}

		// Strip Markdown block-level prefixes (blockquotes, ATX headings, lists, task boxes, footnote defs).
		proseLine := stripBlockPrefixes(line)
		// Strip inline Markdown syntax, link/image destinations, HTML tags, URLs.
		proseLine = stripInlineSyntax(proseLine)
		out.WriteString(proseLine)
	}
	return out.String()
}

func openingFence(line string) (byte, int, bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return 0, 0, false
	}
	ch := line[i]
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	n := j - i
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.ContainsRune(line[j:], '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func isClosingFence(line string, ch byte, minLen int) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || line[i] != ch {
		return false
	}
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	if j-i < minLen {
		return false
	}
	return strings.TrimSpace(line[j:]) == ""
}

func stripHTMLCommentsLine(line string) (string, bool) {
	if !strings.Contains(line, "<!--") {
		return line, false
	}
	var out strings.Builder
	out.Grow(len(line))
	for len(line) > 0 {
		start := strings.Index(line, "<!--")
		if start < 0 {
			out.WriteString(line)
			return out.String(), false
		}
		out.WriteString(line[:start])
		rest := line[start+4:]
		end := strings.Index(rest, "-->")
		if end < 0 {
			return out.String(), true
		}
		line = rest[end+3:]
	}
	return out.String(), false
}

func isThematicBreak(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	var ch rune
	count := 0
	for _, r := range trimmed {
		if r == ' ' || r == '\t' {
			continue
		}
		if r != '-' && r != '*' && r != '_' {
			return false
		}
		if ch == 0 {
			ch = r
		} else if r != ch {
			return false
		}
		count++
	}
	return count >= 3
}

func isTableSeparatorLine(trimmed string) bool {
	if !strings.ContainsRune(trimmed, '|') || !strings.ContainsRune(trimmed, '-') {
		return false
	}
	for _, r := range trimmed {
		if r != '|' && r != '-' && r != ':' && r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}

func isReferenceLinkDefLine(line string) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i+2 >= len(line) || line[i] != '[' || line[i+1] == '^' {
		return false
	}
	closeIdx := strings.Index(line[i+1:], "]:")
	if closeIdx <= 0 {
		return false
	}
	rest := strings.TrimSpace(line[i+1+closeIdx+2:])
	return rest != ""
}

func stripBlockPrefixes(line string) string {
	s := line
	// Strip leading blockquote markers (>).
	for {
		trimmed := strings.TrimLeft(s, " \t")
		if !strings.HasPrefix(trimmed, ">") {
			break
		}
		s = strings.TrimPrefix(trimmed[1:], " ")
	}
	s = strings.TrimLeft(s, " \t")

	// Footnote definition prefix: [^id]:
	if strings.HasPrefix(s, "[^") {
		if end := strings.Index(s[2:], "]:"); end > 0 {
			s = strings.TrimLeft(s[2+end+2:], " \t")
		}
	}

	// ATX heading prefix: #{1,6} followed by space/tab or end of line.
	if strings.HasPrefix(s, "#") {
		hashes := 0
		for hashes < len(s) && hashes < 6 && s[hashes] == '#' {
			hashes++
		}
		if hashes == len(s) {
			return ""
		}
		if s[hashes] == ' ' || s[hashes] == '\t' {
			s = strings.TrimLeft(s[hashes:], " \t")
			// Strip optional closing ATX hashes.
			if trimmedRight := strings.TrimRight(s, " \t"); strings.HasSuffix(trimmedRight, "#") {
				withoutHashes := strings.TrimRight(trimmedRight, "#")
				if withoutHashes == "" || strings.HasSuffix(withoutHashes, " ") || strings.HasSuffix(withoutHashes, "\t") {
					s = strings.TrimRight(withoutHashes, " \t")
				}
			}
			// Strip optional MarkStack heading alignment marker {.center}.
			s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "{.center}"))
			return s
		}
	}

	// Unordered list marker (- / * / + followed by space/tab).
	if len(s) >= 2 && (s[0] == '-' || s[0] == '*' || s[0] == '+') && (s[1] == ' ' || s[1] == '\t') {
		s = strings.TrimLeft(s[2:], " \t")
		s = stripTaskCheckbox(s)
		return s
	}

	// Ordered list marker (1. / 1) followed by space/tab).
	digits := 0
	for digits < len(s) && digits < 9 && s[digits] >= '0' && s[digits] <= '9' {
		digits++
	}
	if digits > 0 && digits+1 < len(s) && (s[digits] == '.' || s[digits] == ')') && (s[digits+1] == ' ' || s[digits+1] == '\t') {
		s = strings.TrimLeft(s[digits+2:], " \t")
		s = stripTaskCheckbox(s)
		return s
	}

	return s
}

func stripTaskCheckbox(s string) string {
	if len(s) >= 4 && s[0] == '[' && (s[1] == ' ' || s[1] == 'x' || s[1] == 'X') && s[2] == ']' && (s[3] == ' ' || s[3] == '\t') {
		return strings.TrimLeft(s[4:], " \t")
	}
	return s
}

func stripInlineSyntax(line string) string {
	var out strings.Builder
	out.Grow(len(line))
	n := len(line)
	for i := 0; i < n; {
		b := line[i]
		// Backslash escapes: emit the escaped character without the backslash.
		if b == '\\' && i+1 < n && isASCIIPunct(line[i+1]) {
			out.WriteByte(line[i+1])
			i += 2
			continue
		}

		// Inline code span: strip backtick delimiters, keep inner content.
		if b == '`' {
			j := i
			for j < n && line[j] == '`' {
				j++
			}
			delim := line[i:j]
			if closeIdx := strings.Index(line[j:], delim); closeIdx >= 0 {
				out.WriteString(line[j : j+closeIdx])
				i = j + closeIdx + len(delim)
				continue
			}
			i = j
			continue
		}

		// Wikilink: [[target|alias]] -> alias, [[target]] -> target.
		if b == '[' && i+1 < n && line[i+1] == '[' {
			if closeIdx := strings.Index(line[i+2:], "]]"); closeIdx >= 0 {
				inner := line[i+2 : i+2+closeIdx]
				if pipe := strings.LastIndexByte(inner, '|'); pipe >= 0 {
					inner = inner[pipe+1:]
				}
				out.WriteString(inner)
				i = i + 2 + closeIdx + 2
				continue
			}
		}

		// Inline footnote reference: [^id] -> strip.
		if b == '[' && i+1 < n && line[i+1] == '^' {
			if closeIdx := strings.IndexByte(line[i+2:], ']'); closeIdx > 0 {
				i = i + 2 + closeIdx + 1
				continue
			}
		}

		// Image ![alt](url) or link [text](url) / [text][ref].
		isImage := b == '!' && i+1 < n && line[i+1] == '['
		if b == '[' || isImage {
			openBracket := i
			if isImage {
				openBracket = i + 1
			}
			if closeBracket, ok := findMatchingBracket(line, openBracket); ok {
				label := line[openBracket+1 : closeBracket]
				after := closeBracket + 1
				if after < n && line[after] == '(' {
					if closeParen, ok := findLinkDestEnd(line, after); ok {
						out.WriteString(stripInlineSyntax(label))
						i = closeParen + 1
						continue
					}
				} else if after < n && line[after] == '[' {
					if closeRef := strings.IndexByte(line[after+1:], ']'); closeRef >= 0 {
						out.WriteString(stripInlineSyntax(label))
						i = after + 1 + closeRef + 1
						continue
					}
				}
			}
		}

		// Angle-bracket autolinks (<https://...>, <mailto:...>) and inline HTML tags (<...>).
		if b == '<' && i+1 < n {
			if end := findAngleTagEnd(line, i); end > i {
				// Replace <br> / block-like tags with a space so adjacent words do not merge.
				out.WriteByte(' ')
				i = end + 1
				continue
			}
		}

		// Bare http(s):// URLs outside links.
		if (b == 'h' || b == 'H') && (hasFoldPrefix(line[i:], "http://") || hasFoldPrefix(line[i:], "https://")) {
			j := i
			for j < n {
				r, sz := utf8.DecodeRuneInString(line[j:])
				if unicode.IsSpace(r) || strings.ContainsRune(")>;\"'，。！？、）】》", r) {
					break
				}
				j += sz
			}
			i = j
			continue
		}

		// Table cell pipes act as word separators.
		if b == '|' {
			out.WriteByte(' ')
			i++
			continue
		}

		// Markdown inline formatting delimiters: **, __, ~~, ==, *, _
		if b == '*' || b == '~' || b == '=' {
			i++
			continue
		}
		if b == '_' {
			// Preserve intra-word underscores like foo_bar, strip emphasis delimiters at boundaries.
			prevWord := i > 0 && isASCIIWordByte(line[i-1])
			nextWord := i+1 < n && isASCIIWordByte(line[i+1])
			if prevWord && nextWord {
				out.WriteByte('_')
			}
			i++
			continue
		}

		_, size := utf8.DecodeRuneInString(line[i:])
		out.WriteString(line[i : i+size])
		i += size
	}
	return out.String()
}

func findMatchingBracket(s string, open int) (int, bool) {
	depth := 0
	for i := open; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

func findLinkDestEnd(s string, openParen int) (int, bool) {
	depth := 0
	var quote byte
	for i := openParen; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			if i > openParen && (s[i-1] == ' ' || s[i-1] == '\t') {
				quote = c
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

func findAngleTagEnd(s string, open int) int {
	if open+1 >= len(s) {
		return -1
	}
	next := s[open+1]
	isTag := (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || next == '/' || next == '!' || next == '?'
	if !isTag {
		return -1
	}
	var quote byte
	for i := open + 1; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '>' {
			return i
		}
		if c == '<' {
			return -1
		}
	}
	return -1
}

func hasFoldPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func isASCIIPunct(b byte) bool {
	return b >= 33 && b <= 126 && !isASCIIWordByte(b)
}

func isASCIIWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}
