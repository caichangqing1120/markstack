package editproposal

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type DiffSpan struct {
	Start   int
	End     int
	Changed bool
}

type HunkDecision uint8

const (
	HunkAccepted HunkDecision = iota
	HunkRejected
)

type Hunk struct {
	ID           int
	BeforeStart  int
	BeforeEnd    int
	AfterStart   int
	AfterEnd     int
	Lines        []DiffLine
	Decision     HunkDecision
	SentenceMode bool
}

type diffToken struct {
	text  string
	start int
	end   int
}

const inlineDiffMaxTokens = 256

// ComputeInlineDiffSpans computes word- and rune-level changed spans for a pair
// of removed/added lines, supporting mixed ASCII words and CJK characters.
func ComputeInlineDiffSpans(before, after string) (beforeSpans, afterSpans []DiffSpan) {
	if before == "" && after == "" {
		return nil, nil
	}
	if before == after {
		return []DiffSpan{{Start: 0, End: len(before)}}, []DiffSpan{{Start: 0, End: len(after)}}
	}
	left := tokenizeInlineDiff(before)
	right := tokenizeInlineDiff(after)
	if len(left) == 0 {
		return nil, []DiffSpan{{Start: 0, End: len(after), Changed: true}}
	}
	if len(right) == 0 {
		return []DiffSpan{{Start: 0, End: len(before), Changed: true}}, nil
	}
	if len(left) > inlineDiffMaxTokens || len(right) > inlineDiffMaxTokens {
		return fallbackInlineSpans(before, after)
	}

	stride := len(right) + 1
	lcs := make([]uint16, (len(left)+1)*stride)
	for i := len(left) - 1; i >= 0; i-- {
		for j := len(right) - 1; j >= 0; j-- {
			off := i*stride + j
			if left[i].text == right[j].text {
				lcs[off] = 1 + lcs[off+stride+1]
			} else {
				lcs[off] = max(lcs[off+stride], lcs[off+1])
			}
		}
	}

	leftChanged := make([]bool, len(left))
	rightChanged := make([]bool, len(right))
	i, j := 0, 0
	for i < len(left) && j < len(right) {
		switch {
		case left[i].text == right[j].text:
			i++
			j++
		case lcs[(i+1)*stride+j] >= lcs[i*stride+j+1]:
			leftChanged[i] = true
			i++
		default:
			rightChanged[j] = true
			j++
		}
	}
	for ; i < len(left); i++ {
		leftChanged[i] = true
	}
	for ; j < len(right); j++ {
		rightChanged[j] = true
	}

	return coalesceDiffSpans(left, leftChanged), coalesceDiffSpans(right, rightChanged)
}

func tokenizeInlineDiff(value string) []diffToken {
	var tokens []diffToken
	for i := 0; i < len(value); {
		r, w := utf8.DecodeRuneInString(value[i:])
		start := i
		switch {
		case r == ' ' || r == '\t':
			i += w
			for i < len(value) {
				nr, nw := utf8.DecodeRuneInString(value[i:])
				if nr != ' ' && nr != '\t' {
					break
				}
				i += nw
			}
		case isASCIIWordRune(r):
			i += w
			for i < len(value) {
				nr, nw := utf8.DecodeRuneInString(value[i:])
				if !isASCIIWordRune(nr) {
					break
				}
				i += nw
			}
		default:
			i += w
		}
		tokens = append(tokens, diffToken{text: value[start:i], start: start, end: i})
	}
	return tokens
}

func isASCIIWordRune(r rune) bool {
	return r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}

func coalesceDiffSpans(tokens []diffToken, changed []bool) []DiffSpan {
	if len(tokens) == 0 {
		return nil
	}
	var out []DiffSpan
	for idx, tok := range tokens {
		c := changed[idx]
		if n := len(out); n > 0 && out[n-1].Changed == c && out[n-1].End == tok.start {
			out[n-1].End = tok.end
			continue
		}
		out = append(out, DiffSpan{Start: tok.start, End: tok.end, Changed: c})
	}
	return out
}

func fallbackInlineSpans(before, after string) (beforeSpans, afterSpans []DiffSpan) {
	prefix := 0
	for prefix < len(before) && prefix < len(after) && before[prefix] == after[prefix] {
		prefix++
	}
	for prefix > 0 && (!utf8.RuneStart(before[prefix]) || !utf8.RuneStart(after[prefix])) {
		prefix--
	}
	bEnd, aEnd := len(before), len(after)
	for bEnd > prefix && aEnd > prefix && before[bEnd-1] == after[aEnd-1] {
		bEnd--
		aEnd--
	}
	for bEnd < len(before) && aEnd < len(after) && (!utf8.RuneStart(before[bEnd]) || !utf8.RuneStart(after[aEnd])) {
		bEnd++
		aEnd++
	}
	if prefix > 0 {
		beforeSpans = append(beforeSpans, DiffSpan{Start: 0, End: prefix})
		afterSpans = append(afterSpans, DiffSpan{Start: 0, End: prefix})
	}
	if prefix < bEnd {
		beforeSpans = append(beforeSpans, DiffSpan{Start: prefix, End: bEnd, Changed: true})
	}
	if prefix < aEnd {
		afterSpans = append(afterSpans, DiffSpan{Start: prefix, End: aEnd, Changed: true})
	}
	if bEnd < len(before) {
		beforeSpans = append(beforeSpans, DiffSpan{Start: bEnd, End: len(before)})
	}
	if aEnd < len(after) {
		afterSpans = append(afterSpans, DiffSpan{Start: aEnd, End: len(after)})
	}
	return beforeSpans, afterSpans
}

// BuildHunks groups contiguous changed runs between before and after into
// independent accept/reject hunks. Single-line multi-sentence prose is split at
// sentence boundaries so writers can accept/reject individual clauses.
func BuildHunks(before, after string) []Hunk {
	normBefore := NormalizeNewlines(before, "\n")
	normAfter := NormalizeNewlines(after, "\n")
	if normBefore == normAfter {
		return nil
	}
	if !strings.Contains(normBefore, "\n") && !strings.Contains(normAfter, "\n") {
		if sentenceHunks := buildSentenceHunks(normBefore, normAfter); len(sentenceHunks) > 1 {
			return sentenceHunks
		}
	}
	beforeLines := splitLinesRaw(normBefore)
	afterLines := splitLinesRaw(normAfter)
	if len(beforeLines)+len(afterLines) > 2*diffLineLimit {
		return []Hunk{{
			ID:          1,
			BeforeStart: 0,
			BeforeEnd:   len(beforeLines),
			AfterStart:  0,
			AfterEnd:    len(afterLines),
			Lines:       BuildLineDiffRaw(beforeLines, afterLines),
			Decision:    HunkAccepted,
		}}
	}
	return buildSegmentHunks(beforeLines, afterLines, false)
}

func buildSegmentHunks(beforeSegs, afterSegs []string, sentenceMode bool) []Hunk {
	raw := lineDiff(beforeSegs, afterSegs)
	var hunks []Hunk
	bIdx, aIdx := 0, 0
	for pos := 0; pos < len(raw); {
		if raw[pos].Kind == DiffContext {
			bIdx++
			aIdx++
			pos++
			continue
		}
		h := Hunk{
			ID:           len(hunks) + 1,
			BeforeStart:  bIdx,
			AfterStart:   aIdx,
			Decision:     HunkAccepted,
			SentenceMode: sentenceMode,
		}
		for pos < len(raw) && raw[pos].Kind != DiffContext {
			h.Lines = append(h.Lines, raw[pos])
			if raw[pos].Kind == DiffRemoved {
				bIdx++
			} else {
				aIdx++
			}
			pos++
		}
		h.BeforeEnd = bIdx
		h.AfterEnd = aIdx
		hunks = append(hunks, h)
	}
	return hunks
}

func buildSentenceHunks(before, after string) []Hunk {
	bSegs := splitSentencesExact(before)
	aSegs := splitSentencesExact(after)
	if len(bSegs) < 2 && len(aSegs) < 2 {
		return nil
	}
	if len(bSegs)+len(aSegs) > 2*diffLineLimit {
		return nil
	}
	return buildSegmentHunks(bSegs, aSegs, true)
}

// splitSentencesExact splits a single line into sentence segments whose
// concatenation equals s byte-for-byte.
func splitSentencesExact(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		i += w
		isCJKSentenceEnd := r == '。' || r == '！' || r == '？' || r == '；'
		isASCIISentenceEnd := (r == '.' || r == '!' || r == '?' || r == ';') && i < len(s) && s[i] == ' '
		if !isCJKSentenceEnd && !isASCIISentenceEnd {
			continue
		}
		for i < len(s) {
			nr, nw := utf8.DecodeRuneInString(s[i:])
			if nr == ' ' || nr == '\t' || nr == '"' || nr == '\'' || nr == '”' || nr == '’' || nr == '）' || nr == ')' {
				i += nw
			} else {
				break
			}
		}
		out = append(out, s[start:i])
		start = i
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func BuildLineDiffRaw(beforeLines, afterLines []string) []DiffLine {
	return lineDiff(beforeLines, afterLines)
}

func splitLinesRaw(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, "\n")
}

// ApplyHunks reconstructs the document text from before, applying only hunks
// marked HunkAccepted while preserving before lines for HunkRejected hunks.
func ApplyHunks(before string, hunks []Hunk, newline string) string {
	if len(hunks) > 0 && hunks[0].SentenceMode {
		return applySegmentHunks(splitSentencesExact(NormalizeNewlines(before, "\n")), hunks, "")
	}
	if newline != "\r\n" {
		newline = "\n"
	}
	normBefore := NormalizeNewlines(before, "\n")
	return applySegmentHunks(splitLinesRaw(normBefore), hunks, newline)
}

func applySegmentHunks(beforeSegs []string, hunks []Hunk, sep string) string {
	var out []string
	cursor := 0
	for _, h := range hunks {
		if h.BeforeStart > cursor && h.BeforeStart <= len(beforeSegs) {
			out = append(out, beforeSegs[cursor:h.BeforeStart]...)
		}
		if h.Decision == HunkRejected {
			end := min(h.BeforeEnd, len(beforeSegs))
			start := min(h.BeforeStart, end)
			out = append(out, beforeSegs[start:end]...)
		} else {
			for _, line := range h.Lines {
				if line.Kind == DiffAdded {
					out = append(out, line.Text)
				}
			}
		}
		cursor = min(max(cursor, h.BeforeEnd), len(beforeSegs))
	}
	if cursor < len(beforeSegs) {
		out = append(out, beforeSegs[cursor:]...)
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, sep)
}

// StageSingleHunk resolves a single hunk immediately:
//   - If accept is true, newBefore applies ONLY hunkIndex (keeping other hunks unapplied)
//     while newAfter keeps all other hunks' proposed text on top of the accepted hunk.
//   - If accept is false, newBefore equals before (normalized to newline) while newAfter
//     reverts hunkIndex back to before so only undecided hunks remain.
func StageSingleHunk(before string, hunks []Hunk, hunkIndex int, accept bool, newline string) (newBefore, newAfter string) {
	if hunkIndex < 0 || hunkIndex >= len(hunks) {
		return before, before
	}
	beforePlan := make([]Hunk, len(hunks))
	afterPlan := make([]Hunk, len(hunks))
	for i := range hunks {
		beforePlan[i] = hunks[i]
		afterPlan[i] = hunks[i]
		if i == hunkIndex {
			if accept {
				beforePlan[i].Decision = HunkAccepted
				afterPlan[i].Decision = HunkAccepted
			} else {
				beforePlan[i].Decision = HunkRejected
				afterPlan[i].Decision = HunkRejected
			}
		} else {
			beforePlan[i].Decision = HunkRejected
			afterPlan[i].Decision = HunkAccepted
		}
	}
	return ApplyHunks(before, beforePlan, newline), ApplyHunks(before, afterPlan, newline)
}
