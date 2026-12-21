package workspace

import (
	"net/url"
	"strings"
	"unicode"

	"markstack/internal/markdownsyntax"
)

func extractAuditHeadings(src string) []auditHeading {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var out []auditHeading
	inFrontmatter := false
	frontmatterDone := false
	inFence := false
	var fenceChar byte
	fenceLen := 0
	inMath := false

	for i, line := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(line)
		if i == 0 && trimmed == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter && !frontmatterDone {
			if trimmed == "---" || trimmed == "..." {
				inFrontmatter = false
				frontmatterDone = true
			}
			continue
		}
		if ch, n, ok := auditFenceMarker(line); ok {
			if !inFence {
				inFence, fenceChar, fenceLen = true, ch, n
			} else if ch == fenceChar && n >= fenceLen && strings.TrimSpace(strings.TrimLeft(trimmed, string(ch))) == "" {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		if trimmed == "$$" {
			inMath = !inMath
			continue
		}
		if inMath {
			continue
		}

		// ATX heading: up to 3 leading spaces, 1..6 '#', then space/tab or EOL.
		ls := strings.TrimLeft(line, " ")
		if len(line)-len(ls) <= 3 && strings.HasPrefix(ls, "#") {
			hashes := 0
			for hashes < len(ls) && hashes < 7 && ls[hashes] == '#' {
				hashes++
			}
			if hashes >= 1 && hashes <= 6 && (hashes == len(ls) || ls[hashes] == ' ' || ls[hashes] == '\t') {
				title := strings.TrimSpace(ls[hashes:])
				title = strings.TrimRight(title, " \t")
				// Strip optional closing ATX hashes preceded by space.
				if stripped := strings.TrimRight(title, "#"); len(stripped) < len(title) && (stripped == "" || strings.HasSuffix(stripped, " ") || strings.HasSuffix(stripped, "\t")) {
					title = strings.TrimSpace(stripped)
				}
				if title != "" {
					slug := markdownsyntax.HeadingSlug(title)
					out = append(out, auditHeading{slug: slug, title: title, line: lineNo})
				}
				continue
			}
		}

		// Setext heading: non-empty line followed by === or --- underline.
		if trimmed != "" && i+1 < len(lines) {
			nextTrim := strings.TrimSpace(lines[i+1])
			if isAuditSetextUnderline(nextTrim) && !strings.HasPrefix(trimmed, ">") && !strings.HasPrefix(trimmed, "-") && !strings.HasPrefix(trimmed, "*") {
				slug := markdownsyntax.HeadingSlug(trimmed)
				out = append(out, auditHeading{slug: slug, title: trimmed, line: lineNo})
			}
		}
	}
	return out
}
func auditFenceMarker(line string) (byte, int, bool) {
	ls := strings.TrimLeft(line, " ")
	if len(line)-len(ls) > 3 || len(ls) < 3 {
		return 0, 0, false
	}
	ch := ls[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(ls) && ls[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}
func isAuditSetextUnderline(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	ch := trimmed[0]
	if ch != '=' && ch != '-' {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}
func scanAuditMarkdownLinks(src string) []auditLinkRef {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var out []auditLinkRef
	inFrontmatter := false
	frontmatterDone := false
	inFence := false
	var fenceChar byte
	fenceLen := 0
	inMath := false

	for idx, line := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(line)
		if idx == 0 && trimmed == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter && !frontmatterDone {
			if trimmed == "---" || trimmed == "..." {
				inFrontmatter = false
				frontmatterDone = true
			}
			continue
		}
		if ch, n, ok := auditFenceMarker(line); ok {
			if !inFence {
				inFence, fenceChar, fenceLen = true, ch, n
			} else if ch == fenceChar && n >= fenceLen && strings.TrimSpace(strings.TrimLeft(trimmed, string(ch))) == "" {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		if trimmed == "$$" {
			inMath = !inMath
			continue
		}
		if inMath {
			continue
		}

		for i := 0; i < len(line); i++ {
			if line[i] == '`' {
				endTick := strings.IndexByte(line[i+1:], '`')
				if endTick >= 0 {
					i += endTick + 1
					continue
				}
			}
			if line[i] == '[' && (i == 0 || line[i-1] != '[') {
				if i+1 < len(line) && line[i+1] == '[' {
					continue
				}
				closeBracket := strings.IndexByte(line[i+1:], ']')
				if closeBracket < 0 {
					continue
				}
				parenPos := i + 1 + closeBracket + 1
				if parenPos >= len(line) || line[parenPos] != '(' {
					continue
				}
				closeParen := strings.IndexByte(line[parenPos+1:], ')')
				if closeParen < 0 {
					continue
				}
				rawTarget := strings.TrimSpace(line[parenPos+1 : parenPos+1+closeParen])
				i = parenPos + 1 + closeParen
				if rawTarget == "" {
					continue
				}
				if strings.HasPrefix(rawTarget, "<") {
					if endAngle := strings.IndexByte(rawTarget, '>'); endAngle > 1 {
						rawTarget = rawTarget[1:endAngle]
					}
				} else if sp := strings.IndexAny(rawTarget, " \t\"'"); sp > 0 {
					rawTarget = rawTarget[:sp]
				}
				rawTarget = strings.TrimSpace(rawTarget)
				if rawTarget == "" || isExternalOrSchemeTarget(rawTarget) {
					continue
				}
				origDest := rawTarget
				filePart := rawTarget
				fragPart := ""
				if hash := strings.IndexByte(rawTarget, '#'); hash >= 0 {
					filePart = rawTarget[:hash]
					fragPart = rawTarget[hash+1:]
				}
				if q := strings.IndexByte(filePart, '?'); q >= 0 {
					filePart = filePart[:q]
				}
				if decoded, err := url.PathUnescape(filePart); err == nil {
					filePart = decoded
				}
				if decoded, err := url.PathUnescape(fragPart); err == nil {
					fragPart = decoded
				}
				if filePart == "" && fragPart == "" {
					continue
				}
				out = append(out, auditLinkRef{
					rawDest:  origDest,
					filePart: filePart,
					fragment: fragPart,
					line:     lineNo,
				})
			}
		}
	}
	return out
}
func extractAuditTermPair(summary string) (original, replacement string) {
	// Summary format from markdownsyntax.typolint: 术语规范：orig → rep (or orig => rep)
	rest := summary
	if _, after, ok := strings.Cut(summary, "："); ok {
		rest = after
	} else if _, after, ok := strings.Cut(summary, ":"); ok {
		rest = after
	}
	for _, sep := range []string{"→", "=>", "->"} {
		if a, b, ok := strings.Cut(rest, sep); ok {
			return strings.TrimSpace(a), strings.TrimSpace(b)
		}
	}
	return "", ""
}
func collectAuditCasingTokens(chapter, src string, groups map[string][]auditTokenOcc) {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	inFrontmatter := false
	frontmatterDone := false
	inFence := false
	var fenceChar byte
	fenceLen := 0
	inMath := false

	for idx, line := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(line)
		if idx == 0 && trimmed == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter && !frontmatterDone {
			if trimmed == "---" || trimmed == "..." {
				inFrontmatter = false
				frontmatterDone = true
			}
			continue
		}
		if ch, n, ok := auditFenceMarker(line); ok {
			if !inFence {
				inFence, fenceChar, fenceLen = true, ch, n
			} else if ch == fenceChar && n >= fenceLen && strings.TrimSpace(strings.TrimLeft(trimmed, string(ch))) == "" {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		if trimmed == "$$" {
			inMath = !inMath
			continue
		}
		if inMath {
			continue
		}

		scanAuditLineTokens(chapter, lineNo, line, groups)
	}
}
func scanAuditLineTokens(chapter string, lineNo int, line string, groups map[string][]auditTokenOcc) {
	n := len(line)
	for i := 0; i < n; {
		switch {
		case line[i] == '`':
			if end := strings.IndexByte(line[i+1:], '`'); end >= 0 {
				i += end + 2
				continue
			}
			i++
		case line[i] == '$':
			if end := strings.IndexByte(line[i+1:], '$'); end > 0 {
				i += end + 2
				continue
			}
			i++
		case strings.HasPrefix(line[i:], "[["):
			if end := strings.Index(line[i+2:], "]]"); end >= 0 {
				i += end + 4
				continue
			}
			i += 2
		case strings.HasPrefix(line[i:], "]("):
			if end := strings.IndexByte(line[i+2:], ')'); end >= 0 {
				i += end + 3
				continue
			}
			i += 2
		case line[i] == '<':
			if end := strings.IndexByte(line[i+1:], '>'); end >= 0 {
				i += end + 2
				continue
			}
			i++
		case strings.HasPrefix(line[i:], "http://") || strings.HasPrefix(line[i:], "https://"):
			for i < n && !unicode.IsSpace(rune(line[i])) && line[i] != ')' && line[i] != ']' {
				i++
			}
		case isASCIIAlpha(line[i]):
			start := i
			for i < n && (isASCIIAlpha(line[i]) || isASCIIDigit(line[i])) {
				i++
			}
			// Skip identifier parts glued to '_' / '/' / '.' / '@' / ':' (e.g. paths, snake_case, emails, domains).
			if (start > 0 && isCodeGlueByte(line[start-1])) || (i < n && isCodeGlueByte(line[i])) {
				continue
			}
			tok := line[start:i]
			if len(tok) < 3 || countASCIIAlpha(tok) < 2 {
				continue
			}
			lower := strings.ToLower(tok)
			groups[lower] = append(groups[lower], auditTokenOcc{
				chapter: chapter,
				line:    lineNo,
				form:    tok,
			})
		default:
			i++
		}
	}
}
func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}
func isCodeGlueByte(b byte) bool {
	return b == '_' || b == '/' || b == '\\' || b == '@' || b == ':'
}
func countASCIIAlpha(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if isASCIIAlpha(s[i]) {
			n++
		}
	}
	return n
}
func isAllLowerASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			return false
		}
	}
	return true
}
func isAllUpperASCII(s string) bool {
	hasUpper := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'a' && s[i] <= 'z' {
			return false
		}
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasUpper = true
		}
	}
	return hasUpper
}
func isTitleCaseASCII(s string) bool {
	if len(s) == 0 || !(s[0] >= 'A' && s[0] <= 'Z') {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			return false
		}
	}
	return true
}

// hasInternalUpper reports whether s has an uppercase letter after index 0
// while also containing at least one lowercase letter (e.g., GitHub, macOS, JavaScript, MarkStack).
func hasInternalUpper(s string) bool {
	hasLower := false
	hasLaterUpper := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'a' && s[i] <= 'z' {
			hasLower = true
		} else if i > 0 && s[i] >= 'A' && s[i] <= 'Z' {
			hasLaterUpper = true
		}
	}
	return hasLower && hasLaterUpper
}

// hasMeaningfulCasingDrift filters out normal sentence-initial capitalization
// (e.g., "System" vs "system", "Chapter" vs "chapter") while flagging genuine
// brand/technical casing drift (e.g., "GitHub" vs "Github", "JSON" vs "Json",
// "macOS" vs "MacOS").
func hasMeaningfulCasingDrift(forms []string) bool {
	hasCamel := false
	hasUpper := false
	hasTitle := false
	for _, f := range forms {
		switch {
		case hasInternalUpper(f):
			hasCamel = true
		case isAllUpperASCII(f):
			hasUpper = true
		case isTitleCaseASCII(f):
			hasTitle = true
		}
	}
	if hasCamel {
		return true
	}
	if hasUpper && hasTitle {
		return true
	}
	return false
}
func pickCanonicalCasingForm(forms []string, counts map[string]int) string {
	best := forms[0]
	bestCount := counts[best]
	bestRank := casingFormRank(best)
	for _, f := range forms[1:] {
		c := counts[f]
		r := casingFormRank(f)
		if c > bestCount || (c == bestCount && r > bestRank) {
			best = f
			bestCount = c
			bestRank = r
		}
	}
	return best
}
func casingFormRank(form string) int {
	switch {
	case hasInternalUpper(form):
		return 3
	case isAllUpperASCII(form):
		return 2
	case isTitleCaseASCII(form):
		return 1
	default:
		return 0
	}
}
