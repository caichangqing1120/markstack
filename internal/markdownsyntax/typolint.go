package markdownsyntax

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TypographyIssue describes a single CJK/Latin typography lint finding.
type TypographyIssue struct {
	Line    int    `json:"line"`
	Kind    string `json:"kind"` // "pangu_spacing", "repeated_word", "mixed_punct"
	Summary string `json:"summary"`
}

// TypographyReport holds all detected typography issues and the lossless auto-refined text.
type TypographyReport struct {
	Issues    []TypographyIssue `json:"issues"`
	FixedText string            `json:"fixedText"`
	Changed   bool              `json:"changed"`
}

var repeatedCJKPairs = []string{"的的", "了了", "是是", "在在", "和和", "与与", "把把", "被被"}

// LintTypography performs offline CJK/Latin typography refinement (Pangu spacing,
// repeated particles/words, and CJK-adjacent half-width punctuation) while leaving
// YAML Frontmatter, fenced code blocks, inline code, LaTeX math, URLs, and link targets untouched.
func LintTypography(raw string) TypographyReport {
	hasBOM := strings.HasPrefix(raw, "\xef\xbb\xbf")
	body := strings.TrimPrefix(raw, "\xef\xbb\xbf")
	crlf := strings.Contains(body, "\r\n")
	norm := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	var issues []TypographyIssue
	outLines := make([]string, len(lines))
	inFrontmatter := false
	frontmatterDone := false
	inFence := false
	inMathBlock := false

	for idx, line := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(line)
		if idx == 0 && trimmed == "---" {
			inFrontmatter = true
			outLines[idx] = line
			continue
		}
		if inFrontmatter && !frontmatterDone {
			if trimmed == "---" || trimmed == "..." {
				inFrontmatter = false
				frontmatterDone = true
			}
			outLines[idx] = line
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			outLines[idx] = line
			continue
		}
		if trimmed == "$$" {
			inMathBlock = !inMathBlock
			outLines[idx] = line
			continue
		}
		// Skip table separator rows
		if inFence || inMathBlock || isMarkdownTableSeparator(trimmed) {
			outLines[idx] = line
			continue
		}

		fixedLine, lineIssues := refineMarkdownLine(line, lineNo)
		outLines[idx] = fixedLine
		issues = append(issues, lineIssues...)
	}

	sep := "\n"
	if crlf {
		sep = "\r\n"
	}
	fixed := strings.Join(outLines, sep)
	if hasBOM {
		fixed = "\xef\xbb\xbf" + fixed
	}
	return TypographyReport{
		Issues:    issues,
		FixedText: fixed,
		Changed:   fixed != raw,
	}
}

func isMarkdownTableSeparator(trimmed string) bool {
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

type protectedSpan struct{ start, end int }

func findProtectedInlineSpans(line string) []protectedSpan {
	var spans []protectedSpan
	n := len(line)
	for i := 0; i < n; {
		switch {
		case line[i] == '`':
			end := strings.IndexByte(line[i+1:], '`')
			if end >= 0 {
				spans = append(spans, protectedSpan{i, i + 1 + end + 1})
				i += 1 + end + 1
				continue
			}
		case line[i] == '$':
			end := strings.IndexByte(line[i+1:], '$')
			if end > 0 {
				spans = append(spans, protectedSpan{i, i + 1 + end + 1})
				i += 1 + end + 1
				continue
			}
		case strings.HasPrefix(line[i:], "[["):
			end := strings.Index(line[i+2:], "]]")
			if end >= 0 {
				spans = append(spans, protectedSpan{i, i + 2 + end + 2})
				i += 2 + end + 2
				continue
			}
		case strings.HasPrefix(line[i:], "]("):
			end := strings.IndexByte(line[i+2:], ')')
			if end >= 0 {
				spans = append(spans, protectedSpan{i + 1, i + 2 + end + 1})
				i += 2 + end + 1
				continue
			}
		case strings.HasPrefix(line[i:], "http://") || strings.HasPrefix(line[i:], "https://"):
			j := i
			for j < n && !unicode.IsSpace(rune(line[j])) && !strings.ContainsRune(")>;\"'，。！？", rune(line[j])) {
				j++
			}
			spans = append(spans, protectedSpan{i, j})
			i = j
			continue
		}
		i++
	}
	return spans
}

func refineMarkdownLine(line string, lineNo int) (string, []TypographyIssue) {
	spans := findProtectedInlineSpans(line)
	var out strings.Builder
	var issues []TypographyIssue
	pos := 0
	for _, sp := range spans {
		if sp.start > pos {
			fixedSeg, segIssues := refinePlainSegment(line[pos:sp.start], lineNo)
			out.WriteString(fixedSeg)
			issues = append(issues, segIssues...)
		}
		out.WriteString(line[sp.start:sp.end])
		pos = sp.end
	}
	if pos < len(line) {
		fixedSeg, segIssues := refinePlainSegment(line[pos:], lineNo)
		out.WriteString(fixedSeg)
		issues = append(issues, segIssues...)
	}
	return out.String(), issues
}

func isCJKIdeograph(r rune) bool {
	return (r >= 0x4e00 && r <= 0x9fff) || (r >= 0x3400 && r <= 0x4dbf)
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// NeedsTypographySpace applies the same spacing rule within and across inline styles.
func NeedsTypographySpace(left, right rune) bool {
	return isCJKIdeograph(left) && isASCIIAlnum(right) || isASCIIAlnum(left) && isCJKIdeograph(right)
}

func refinePlainSegment(seg string, lineNo int) (string, []TypographyIssue) {
	var issues []TypographyIssue
	s := seg

	// 1. Repeated CJK particles & English words
	for _, dup := range repeatedCJKPairs {
		if strings.Contains(s, dup) {
			r, _ := utf8.DecodeRuneInString(dup)
			s = strings.ReplaceAll(s, dup, string(r))
			issues = append(issues, TypographyIssue{Line: lineNo, Kind: "repeated_word", Summary: "重复助词：" + dup})
		}
	}
	s, engDup := dedupeAdjacentEnglishWords(s)
	if engDup != "" {
		issues = append(issues, TypographyIssue{Line: lineNo, Kind: "repeated_word", Summary: "重复英文单词：" + engDup})
	}

	// 2. Half-width punctuation in CJK prose (e.g. 你好,世界! or 渲染UI,响应!)
	runes := []rune(s)
	mixedFixed := false
	for i := 0; i < len(runes); i++ {
		prevCJK := i > 0 && isCJKIdeograph(runes[i-1])
		prevAlpha := i > 0 && unicode.IsLetter(runes[i-1])
		nextCJK := i+1 < len(runes) && isCJKIdeograph(runes[i+1])
		switch runes[i] {
		case ',':
			if nextCJK && (prevCJK || prevAlpha) {
				runes[i] = '，'
				mixedFixed = true
			}
		case '!':
			if prevCJK || (prevAlpha && nextCJK) {
				runes[i] = '！'
				mixedFixed = true
			}
		case '?':
			if prevCJK || (prevAlpha && nextCJK) {
				runes[i] = '？'
				mixedFixed = true
			}
		case ';':
			if nextCJK && (prevCJK || prevAlpha) {
				runes[i] = '；'
				mixedFixed = true
			}
		}
	}
	if mixedFixed {
		issues = append(issues, TypographyIssue{Line: lineNo, Kind: "mixed_punct", Summary: "中文语境混用半角标点"})
	}

	// 2b. Repeated single punctuation (e.g. ，， 。。 ！！ ？？ 、、 ；； ：：), keeping legitimate …… / —— / ...
	dedupRunes := make([]rune, 0, len(runes))
	repeatedPunct := false
	for i, r := range runes {
		if i > 0 && r == runes[i-1] && strings.ContainsRune("，。、；：！？,", r) {
			repeatedPunct = true
			continue
		}
		dedupRunes = append(dedupRunes, r)
	}
	if repeatedPunct {
		runes = dedupRunes
		issues = append(issues, TypographyIssue{Line: lineNo, Kind: "repeated_punct", Summary: "重复标点符号"})
	}

	// 3. CJK-ASCII Pangu spacing
	var pangu strings.Builder
	panguAdded := false
	for i, r := range runes {
		if i > 0 {
			prev := runes[i-1]
			if NeedsTypographySpace(prev, r) {
				pangu.WriteByte(' ')
				panguAdded = true
			}
		}
		pangu.WriteRune(r)
	}
	if panguAdded {
		issues = append(issues, TypographyIssue{Line: lineNo, Kind: "pangu_spacing", Summary: "中英文/数字之间补充盘古间距"})
	}
	return pangu.String(), issues
}

func dedupeAdjacentEnglishWords(s string) (string, string) {
	fields := strings.Split(s, " ")
	if len(fields) < 2 {
		return s, ""
	}
	var out []string
	found := ""
	for i := 0; i < len(fields); i++ {
		w := fields[i]
		if len(out) > 0 && isPureAlphaWord(w) && strings.EqualFold(out[len(out)-1], w) {
			if found == "" {
				found = w + " " + w
			}
			continue
		}
		out = append(out, w)
	}
	if found == "" {
		return s, ""
	}
	return strings.Join(out, " "), found
}

func isPureAlphaWord(w string) bool {
	if len(w) < 2 {
		return false
	}
	for _, r := range w {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}
