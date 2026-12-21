package markdownsyntax

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TypographyIssue describes a single CJK/Latin typography lint finding.
type TypographyIssue struct {
	Line    int    `json:"line"`
	Kind    string `json:"kind"` // "pangu_spacing", "repeated_word", "mixed_punct", "repeated_punct", "quote_style", "terminology"
	Summary string `json:"summary"`
}

// TypographyTerm represents a single terminology normalization rule (Original => Replacement).
type TypographyTerm struct {
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
}

// TypographyLintOptions configures offline CJK/Latin typography linting.
// Zero value keeps Pangu physical spacing off (PanguSpacing: false) and leaves
// quotation marks untouched (QuoteStyle: "" / "keep").
type TypographyLintOptions struct {
	PanguSpacing bool             `json:"panguSpacing,omitempty"`
	QuoteStyle   string           `json:"quoteStyle,omitempty"` // "", "keep", "corner", "curly"
	Terms        []TypographyTerm `json:"terms,omitempty"`
}

// TypographyReport holds all detected typography issues and the lossless auto-refined text.
type TypographyReport struct {
	Issues    []TypographyIssue `json:"issues"`
	FixedText string            `json:"fixedText"`
	Changed   bool              `json:"changed"`
}

var repeatedCJKPairs = []string{"的的", "了了", "是是", "在在", "和和", "与与", "把把", "被被"}

// LintTypography performs offline CJK/Latin typography refinement (including Pangu spacing,
// repeated particles/words, and CJK-adjacent half-width punctuation) while leaving
// YAML Frontmatter, fenced code blocks, inline code, LaTeX math, URLs, and link targets untouched.
// Retained for backward compatibility; user-facing entry points use LintTypographyWithOptions.
func LintTypography(raw string) TypographyReport {
	return LintTypographyWithOptions(raw, TypographyLintOptions{PanguSpacing: true})
}

// LintTypographyWithOptions performs offline CJK/Latin typography refinement controlled by opts
// while preserving UTF-8 BOM, CRLF/LF line endings, and protected technical spans.
func LintTypographyWithOptions(raw string, opts TypographyLintOptions) TypographyReport {
	hasBOM := strings.HasPrefix(raw, "\xef\xbb\xbf")
	body := strings.TrimPrefix(raw, "\xef\xbb\xbf")
	crlf := strings.Contains(body, "\r\n")
	norm := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	termIndex := indexTypographyTerms(opts.Terms)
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

		fixedLine, lineIssues := refineMarkdownLineWithOptions(line, lineNo, opts, termIndex)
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

func refineMarkdownLineWithOptions(line string, lineNo int, opts TypographyLintOptions, termIndex map[byte][]TypographyTerm) (string, []TypographyIssue) {
	spans := findProtectedInlineSpans(line)
	type segment struct {
		text      string
		protected bool
	}
	var segs []segment
	pos := 0
	for _, sp := range spans {
		if sp.start > pos {
			segs = append(segs, segment{text: line[pos:sp.start]})
		}
		segs = append(segs, segment{text: line[sp.start:sp.end], protected: true})
		pos = sp.end
	}
	if pos < len(line) {
		segs = append(segs, segment{text: line[pos:]})
	}

	var issues []TypographyIssue
	plainOpts := opts
	plainOpts.QuoteStyle = "" // handled across all prose segments of the line below
	for i := range segs {
		if segs[i].protected {
			continue
		}
		fixedSeg, segIssues := refinePlainSegmentWithOptions(segs[i].text, lineNo, plainOpts, termIndex)
		segs[i].text = fixedSeg
		issues = append(issues, segIssues...)
	}

	// Normalize balanced quotation mark pairs across all prose segments of the line,
	// so quotes spanning inline code/links/math stay paired while protected spans remain untouched.
	if opts.QuoteStyle == "corner" || opts.QuoteStyle == "curly" {
		plainTexts := make([]string, 0, len(segs))
		plainIdx := make([]int, 0, len(segs))
		for i, seg := range segs {
			if !seg.protected {
				plainTexts = append(plainTexts, seg.text)
				plainIdx = append(plainIdx, i)
			}
		}
		if updated, changed := NormalizePairedQuotesAcrossRuns(plainTexts, opts.QuoteStyle); changed {
			for j, idx := range plainIdx {
				segs[idx].text = updated[j]
			}
			issues = append(issues, TypographyIssue{Line: lineNo, Kind: "quote_style", Summary: "成对引号风格统一"})
		}
	}

	var out strings.Builder
	out.Grow(len(line))
	for _, seg := range segs {
		out.WriteString(seg.text)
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

func indexTypographyTerms(terms []TypographyTerm) map[byte][]TypographyTerm {
	if len(terms) == 0 {
		return nil
	}
	idx := make(map[byte][]TypographyTerm, len(terms))
	for _, t := range terms {
		if t.Original == "" || t.Replacement == "" || t.Original == t.Replacement {
			continue
		}
		idx[t.Original[0]] = append(idx[t.Original[0]], t)
	}
	return idx
}

func typographyTermBoundary(s string, start, end int) bool {
	word := func(r rune) bool { return r == '_' || unicode.Is(unicode.Latin, r) || unicode.IsDigit(r) }
	first, _ := utf8.DecodeRuneInString(s[start:end])
	last, _ := utf8.DecodeLastRuneInString(s[start:end])
	prev, _ := utf8.DecodeLastRuneInString(s[:start])
	next, _ := utf8.DecodeRuneInString(s[end:])
	return !(word(first) && word(prev) || word(last) && word(next))
}

func applyTypographyTerms(s string, lineNo int, termIndex map[byte][]TypographyTerm) (string, []TypographyIssue) {
	if len(termIndex) == 0 || s == "" {
		return s, nil
	}
	var out strings.Builder
	var issues []TypographyIssue
	changed := false
	for i := 0; i < len(s); {
		var best TypographyTerm
		for _, term := range termIndex[s[i]] {
			if len(term.Original) > len(best.Original) && strings.HasPrefix(s[i:], term.Original) && typographyTermBoundary(s, i, i+len(term.Original)) {
				best = term
			}
		}
		if best.Original != "" {
			if !changed {
				out.Grow(len(s))
				out.WriteString(s[:i])
				changed = true
			}
			out.WriteString(best.Replacement)
			issues = append(issues, TypographyIssue{
				Line:    lineNo,
				Kind:    "terminology",
				Summary: "术语规范：" + best.Original + " → " + best.Replacement,
			})
			i += len(best.Original)
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		if changed {
			out.WriteString(s[i : i+sz])
		}
		i += sz
	}
	if !changed {
		return s, nil
	}
	return out.String(), issues
}

// NormalizePairedQuotes converts balanced quotation mark pairs according to style:
//   - "corner": “…” → 「…」 and ‘…’ → 『…』
//   - "curly":  「…」 → “…” and 『…』 → ‘…’
//
// Unbalanced quotes of a given kind are left untouched so prose is never corrupted.
func NormalizePairedQuotes(seg string, style string) (string, bool) {
	updated, changed := NormalizePairedQuotesAcrossRuns([]string{seg}, style)
	if !changed {
		return seg, false
	}
	return updated[0], true
}

// NormalizePairedQuotesAcrossRuns converts balanced quotation mark pairs across a
// sequence of prose runs belonging to the same paragraph/line, skipping protected
// inline spans while preserving balance across runs.
func NormalizePairedQuotesAcrossRuns(runs []string, style string) ([]string, bool) {
	var dOpen, dClose, dRepOpen, dRepClose rune
	var sOpen, sClose, sRepOpen, sRepClose rune
	switch style {
	case "corner":
		dOpen, dClose, dRepOpen, dRepClose = '“', '”', '「', '」'
		sOpen, sClose, sRepOpen, sRepClose = '‘', '’', '『', '』'
	case "curly":
		dOpen, dClose, dRepOpen, dRepClose = '「', '」', '“', '”'
		sOpen, sClose, sRepOpen, sRepClose = '『', '』', '‘', '’'
	default:
		return runs, false
	}
	runeRuns := make([][]rune, len(runs))
	for i, run := range runs {
		runeRuns[i] = []rune(run)
	}
	dPairs, dOK := collectBalancedQuotePairsMulti(runeRuns, dOpen, dClose)
	sPairs, sOK := collectBalancedQuotePairsMulti(runeRuns, sOpen, sClose)
	changed := false
	if dOK && len(dPairs) > 0 {
		for _, pair := range dPairs {
			runeRuns[pair.openRun][pair.openIdx] = dRepOpen
			runeRuns[pair.closeRun][pair.closeIdx] = dRepClose
		}
		changed = true
	}
	if sOK && len(sPairs) > 0 {
		for _, pair := range sPairs {
			runeRuns[pair.openRun][pair.openIdx] = sRepOpen
			runeRuns[pair.closeRun][pair.closeIdx] = sRepClose
		}
		changed = true
	}
	if !changed {
		return runs, false
	}
	out := make([]string, len(runeRuns))
	for i, rr := range runeRuns {
		out[i] = string(rr)
	}
	return out, true
}

type multiQuotePair struct {
	openRun, openIdx   int
	closeRun, closeIdx int
}

func collectBalancedQuotePairsMulti(runeRuns [][]rune, open, close rune) ([]multiQuotePair, bool) {
	type pos struct{ run, idx int }
	var stack []pos
	var pairs []multiQuotePair
	for runIdx, runes := range runeRuns {
		for i, r := range runes {
			switch r {
			case open:
				stack = append(stack, pos{runIdx, i})
			case close:
				if len(stack) == 0 {
					return nil, false
				}
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				pairs = append(pairs, multiQuotePair{openRun: top.run, openIdx: top.idx, closeRun: runIdx, closeIdx: i})
			}
		}
	}
	if len(stack) != 0 {
		return nil, false
	}
	return pairs, true
}

func refinePlainSegmentWithOptions(seg string, lineNo int, opts TypographyLintOptions, termIndex map[byte][]TypographyTerm) (string, []TypographyIssue) {
	var issues []TypographyIssue
	s := seg

	// 0. Terminology normalization (longest match at word boundaries)
	if len(termIndex) > 0 {
		var termIssues []TypographyIssue
		s, termIssues = applyTypographyTerms(s, lineNo, termIndex)
		issues = append(issues, termIssues...)
	}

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

	// 2c. Paired quotation mark normalization (opt-in via QuoteStyle: "corner" | "curly")
	if opts.QuoteStyle == "corner" || opts.QuoteStyle == "curly" {
		if normalized, ok := NormalizePairedQuotes(string(runes), opts.QuoteStyle); ok {
			runes = []rune(normalized)
			issues = append(issues, TypographyIssue{Line: lineNo, Kind: "quote_style", Summary: "成对引号风格统一"})
		}
	}

	// 3. CJK-ASCII Pangu spacing (opt-in via opts.PanguSpacing)
	if !opts.PanguSpacing {
		return string(runes), issues
	}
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
