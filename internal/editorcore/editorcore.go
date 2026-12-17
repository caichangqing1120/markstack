// Package editorcore hosts pure, UI-independent editing, counting, typography,
// front-matter, and smart-punctuation logic extracted from cmd/markstack.
package editorcore

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MicroGapEM is the zero-disk-mutation visual micro-spacing inserted between
// adjacent CJK ideographs and Latin/digit characters (0.12 em).
const MicroGapEM = 0.12

// WordStats breaks down document counts following Chinese editorial / Word conventions:
// CJK characters count individually, Latin/numeric tokens count per word, and
// punctuation is excluded from word counts.
type WordStats struct {
	TotalWords     int // CJKChars + LatinWords
	CJKChars       int
	LatinWords     int
	Chars          int // total runes
	CharsNoSpaces  int // non-whitespace runes
	Lines          int
	Paragraphs     int
	ReadingMinutes int
}

// IsCJKLetter reports whether r is a CJK ideograph / kana / hangul character counted individually.
func IsCJKLetter(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// IsWordLetter reports whether r is part of a non-CJK word token (Latin/other letter or digit).
func IsWordLetter(r rune) bool {
	return (unicode.IsLetter(r) || unicode.IsDigit(r)) && !IsCJKLetter(r)
}

// CountLineWords returns (totalWords, cjkChars) for a single line or fragment.
func CountLineWords(segment string) (words, cjk int) {
	total, cjkCount, _ := countSegment(segment)
	return total, cjkCount
}

func countSegment(segment string) (total, cjk, latin int) {
	inWord := false
	for i, r := range segment {
		switch {
		case IsCJKLetter(r):
			if inWord {
				latin++
				inWord = false
			}
			cjk++
		case IsWordLetter(r) || (inWord && unicode.IsMark(r)):
			inWord = true
		case inWord && (r == '\'' || r == '’' || r == '-'):
			nextIdx := i + utf8.RuneLen(r)
			if nextIdx < len(segment) {
				nextRune, _ := utf8.DecodeRuneInString(segment[nextIdx:])
				if IsWordLetter(nextRune) {
					continue
				}
			}
			latin++
			inWord = false
		default:
			if inWord {
				latin++
				inWord = false
			}
		}
	}
	if inWord {
		latin++
	}
	return cjk + latin, cjk, latin
}

// CountStats computes full bilingual editorial statistics for source.
func CountStats(source string) WordStats {
	total, cjk, latin := countSegment(source)
	chars, noSpaces := 0, 0
	for _, r := range source {
		chars++
		if !unicode.IsSpace(r) {
			noSpaces++
		}
	}
	lines := 1
	if source == "" {
		lines = 0
	} else {
		lines += strings.Count(source, "\n")
	}
	paragraphs := 0
	inPara := false
	for _, line := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			if !inPara {
				paragraphs++
				inPara = true
			}
		} else {
			inPara = false
		}
	}
	return WordStats{
		TotalWords:     total,
		CJKChars:       cjk,
		LatinWords:     latin,
		Chars:          chars,
		CharsNoSpaces:  noSpaces,
		Lines:          lines,
		Paragraphs:     paragraphs,
		ReadingMinutes: ReadingMinutes(cjk, latin),
	}
}

// ReadingDuration returns fractional minutes at 400 CJK chars/min and 230 Latin words/min.
func ReadingDuration(cjkChars, latinWords int) float64 {
	return float64(cjkChars)/400.0 + float64(latinWords)/230.0
}

// ReadingMinutes rounds the reading estimate up to the next whole minute.
func ReadingMinutes(cjkChars, latinWords int) int {
	if cjkChars <= 0 && latinWords <= 0 {
		return 0
	}
	mins := ReadingDuration(cjkChars, latinWords)
	return max(1, int(math.Ceil(mins)))
}

// IsLatinSpacingRune reports whether r triggers visual micro-spacing when adjacent to CJK.
func IsLatinSpacingRune(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= 0x00C0 && r <= 0x024F && unicode.IsLetter(r))
}

// NeedsCJKLatinGap reports whether prev and next form a CJK ↔ Latin/digit visual boundary.
func NeedsCJKLatinGap(prev, next rune) bool {
	if prev == 0 || next == 0 {
		return false
	}
	return (IsCJKLetter(prev) && IsLatinSpacingRune(next)) || (IsLatinSpacingRune(prev) && IsCJKLetter(next))
}

// ParseWikilinkLineTrigger inspects ONLY the current line ending at caretByte (O(line length))
// instead of scanning the entire document from offset 0.
// Returns (query, startByte, caretByte, ok) where startByte points to the opening "[[".
func ParseWikilinkLineTrigger(source string, caretByte int) (query string, startByte, endByte int, ok bool) {
	if caretByte < 2 || caretByte > len(source) {
		return "", 0, 0, false
	}
	lineStart := caretByte
	for lineStart > 0 {
		ch := source[lineStart-1]
		if ch == '\n' || ch == '\r' {
			break
		}
		lineStart--
	}
	prefix := source[lineStart:caretByte]
	openIdx := strings.LastIndex(prefix, "[[")
	if openIdx < 0 {
		return "", 0, 0, false
	}
	inner := prefix[openIdx+2:]
	if strings.Contains(inner, "]]") || strings.ContainsRune(inner, '[') || strings.ContainsRune(inner, ']') {
		return "", 0, 0, false
	}
	// Avoid triggering inside an escaped \[[ sequence.
	if openIdx > 0 && prefix[openIdx-1] == '\\' {
		return "", 0, 0, false
	}
	return inner, lineStart + openIdx, caretByte, true
}

// FrontMatterField represents a single parsed key/value entry from YAML front matter.
type FrontMatterField struct {
	Key    string
	Value  string
	IsBool bool
	Bool   bool
	Line   int // 0-based line inside front matter body
}

// SplitFrontMatter extracts the YAML front matter body (without --- delimiters) and remaining document body.
func SplitFrontMatter(source string) (yamlBody, rest string, hasFM bool) {
	s := strings.TrimPrefix(source, "\xef\xbb\xbf")
	if !strings.HasPrefix(s, "---\n") && !strings.HasPrefix(s, "---\r\n") {
		return "", source, false
	}
	firstNL := strings.IndexByte(s, '\n')
	afterOpen := s[firstNL+1:]
	offset := 0
	for offset < len(afterOpen) {
		nl := strings.IndexByte(afterOpen[offset:], '\n')
		var line string
		var next int
		if nl < 0 {
			line = afterOpen[offset:]
			next = len(afterOpen)
		} else {
			line = afterOpen[offset : offset+nl]
			next = offset + nl + 1
		}
		trimmed := strings.TrimRight(line, "\r")
		if trimmed == "---" || trimmed == "..." {
			return afterOpen[:offset], afterOpen[next:], true
		}
		offset = next
	}
	return "", source, false
}

// ParseFrontMatterFields parses simple top-level key: value lines safely without panicking.
func ParseFrontMatterFields(yamlBody string) []FrontMatterField {
	if strings.TrimSpace(yamlBody) == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(yamlBody, "\r\n", "\n"), "\n")
	out := make([]FrontMatterField, 0, len(lines))
	for i, line := range lines {
		if line == "" || line[0] == ' ' || line[0] == '\t' || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		if key == "" {
			continue
		}
		val := strings.TrimSpace(line[colon+1:])
		f := FrontMatterField{Key: key, Value: val, Line: i}
		switch strings.ToLower(val) {
		case "true":
			f.IsBool, f.Bool = true, true
		case "false":
			f.IsBool, f.Bool = true, false
		}
		out = append(out, f)
	}
	return out
}

// SmartPunctResult describes a surgical typing-time smart-punctuation substitution.
type SmartPunctResult struct {
	DeleteBeforeBytes int    // bytes before insertion point to replace (e.g. 2 for ".."+".")
	Insert            string // replacement string
	Matched           bool
}

// IsSmartPunctBlockedInLine reports whether typing at the end of lineBefore is
// inside an inline backtick code span, an inline HTML tag / URI autolink (<...>),
// a Markdown inline link/image destination or title (](...)), or a link reference
// definition line ([ref]: ...).
func IsSmartPunctBlockedInLine(lineBefore string) bool {
	if isLinkReferenceDefPrefix(lineBefore) {
		return true
	}
	codeTicks := 0
	inAngle := false
	var angleQuote byte
	linkParenDepth := 0
	var linkQuote byte
	linkAngle := false
	for i := 0; i < len(lineBefore); {
		b := lineBefore[i]
		if codeTicks == 0 && !inAngle {
			if b == '\\' && i+1 < len(lineBefore) {
				i += 2
				continue
			}
			if linkParenDepth > 0 {
				if linkAngle {
					if b == '>' {
						linkAngle = false
					}
					i++
					continue
				}
				if linkQuote != 0 {
					if b == linkQuote {
						linkQuote = 0
					}
					i++
					continue
				}
				switch b {
				case '<':
					linkAngle = true
				case '"', '\'':
					if i > 0 && (lineBefore[i-1] == ' ' || lineBefore[i-1] == '\t') {
						linkQuote = b
					}
				case '(':
					linkParenDepth++
				case ')':
					linkParenDepth--
				}
				i++
				continue
			}
			if b == ']' && i+1 < len(lineBefore) && lineBefore[i+1] == '(' {
				linkParenDepth = 1
				linkQuote = 0
				linkAngle = false
				i += 2
				continue
			}
		}
		if !inAngle && b == '`' {
			j := i
			for j < len(lineBefore) && lineBefore[j] == '`' {
				j++
			}
			run := j - i
			if codeTicks == 0 {
				codeTicks = run
			} else if run == codeTicks {
				codeTicks = 0
			}
			i = j
			continue
		}
		if codeTicks > 0 {
			i++
			continue
		}
		if !inAngle {
			if b == '<' && i+1 < len(lineBefore) {
				next := lineBefore[i+1]
				if (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || next == '/' || next == '!' || next == '?' {
					inAngle = true
					angleQuote = 0
				}
			}
		} else {
			if angleQuote != 0 {
				if b == angleQuote {
					angleQuote = 0
				}
			} else if b == '"' || b == '\'' {
				angleQuote = b
			} else if b == '>' {
				inAngle = false
			}
		}
		i++
	}
	return codeTicks > 0 || inAngle || linkParenDepth > 0
}

func isLinkReferenceDefPrefix(lineBefore string) bool {
	i := 0
	for i < len(lineBefore) && i < 3 && lineBefore[i] == ' ' {
		i++
	}
	if i+2 >= len(lineBefore) || lineBefore[i] != '[' || lineBefore[i+1] == '^' {
		return false
	}
	for j := i + 1; j < len(lineBefore); j++ {
		if lineBefore[j] == '\\' && j+1 < len(lineBefore) {
			j++
			continue
		}
		if lineBefore[j] == '[' {
			return false
		}
		if lineBefore[j] == ']' {
			return j > i+1 && j+1 < len(lineBefore) && lineBefore[j+1] == ':'
		}
	}
	return false
}

func isTableSeparatorOrRulePrefix(lineBefore string) bool {
	if lineBefore == "" {
		return false
	}
	for _, r := range lineBefore {
		switch r {
		case ' ', '\t', '|', '-', ':', '>', '–':
		default:
			return false
		}
	}
	return true
}

// TransformSmartPunct evaluates whether typing typedText immediately after lineBefore
// should convert quotes, ellipses, or dashes. It never rewrites existing text in bulk
// and skips inline code spans, link destinations/titles, autolinks/HTML tags, and
// GFM pipe-table separator / thematic-break prefixes.
func TransformSmartPunct(lineBefore, typedText string, preferCJK bool) SmartPunctResult {
	if len(typedText) != 1 || IsSmartPunctBlockedInLine(lineBefore) {
		return SmartPunctResult{}
	}
	cjkContext := isCJKContext(lineBefore, preferCJK)
	switch typedText {
	case `"`:
		if shouldOpenQuote(lineBefore) {
			return SmartPunctResult{Insert: "“", Matched: true}
		}
		return SmartPunctResult{Insert: "”", Matched: true}
	case `'`:
		if shouldOpenQuote(lineBefore) {
			return SmartPunctResult{Insert: "‘", Matched: true}
		}
		return SmartPunctResult{Insert: "’", Matched: true}
	case `.`:
		if strings.HasSuffix(lineBefore, "..") && !strings.HasSuffix(lineBefore, "...") {
			if cjkContext {
				return SmartPunctResult{DeleteBeforeBytes: 2, Insert: "……", Matched: true}
			}
			return SmartPunctResult{DeleteBeforeBytes: 2, Insert: "…", Matched: true}
		}
	case `-`:
		if !cjkContext && !isTableSeparatorOrRulePrefix(lineBefore) {
			if strings.HasSuffix(lineBefore, "–") {
				return SmartPunctResult{DeleteBeforeBytes: len("–"), Insert: "—", Matched: true}
			}
			if strings.HasSuffix(lineBefore, "-") && !strings.HasSuffix(lineBefore, "--") {
				return SmartPunctResult{DeleteBeforeBytes: 1, Insert: "–", Matched: true}
			}
		}
	}
	return SmartPunctResult{}
}

func shouldOpenQuote(before string) bool {
	if before == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(before)
	return unicode.IsSpace(r) || strings.ContainsRune("([{（「《【—–/：，。、；！？:", r)
}

func isCJKContext(before string, preferCJK bool) bool {
	checked := 0
	for len(before) > 0 && checked < 16 {
		r, size := utf8.DecodeLastRuneInString(before)
		before = before[:len(before)-size]
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		checked++
		if IsCJKLetter(r) {
			return true
		}
		if IsLatinSpacingRune(r) {
			return false
		}
	}
	return preferCJK
}

// DetectDocumentLanguage returns "zh" when CJK characters make up a meaningful share
// of letter content, otherwise "en".
func DetectDocumentLanguage(source string) string {
	cjk, latin := 0, 0
	for _, r := range source {
		if IsCJKLetter(r) {
			cjk++
		} else if IsLatinSpacingRune(r) {
			latin++
		}
		if cjk+latin >= 2000 {
			break
		}
	}
	if cjk > 0 && (latin == 0 || cjk*4 >= latin) {
		return "zh"
	}
	return "en"
}
