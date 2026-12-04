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
	ID          int
	BeforeStart int
	BeforeEnd   int
	AfterStart  int
	AfterEnd    int
	Lines       []DiffLine
	Decision    HunkDecision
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
// independent accept/reject hunks.
func BuildHunks(before, after string) []Hunk {
	normBefore := NormalizeNewlines(before, "\n")
	normAfter := NormalizeNewlines(after, "\n")
	if normBefore == normAfter {
		return nil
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
	raw := lineDiff(beforeLines, afterLines)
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
			ID:          len(hunks) + 1,
			BeforeStart: bIdx,
			AfterStart:  aIdx,
			Decision:    HunkAccepted,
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
	if newline != "\r\n" {
		newline = "\n"
	}
	normBefore := NormalizeNewlines(before, "\n")
	beforeLines := splitLinesRaw(normBefore)
	var out []string
	cursor := 0
	for _, h := range hunks {
		if h.BeforeStart > cursor && h.BeforeStart <= len(beforeLines) {
			out = append(out, beforeLines[cursor:h.BeforeStart]...)
		}
		if h.Decision == HunkRejected {
			end := min(h.BeforeEnd, len(beforeLines))
			start := min(h.BeforeStart, end)
			out = append(out, beforeLines[start:end]...)
		} else {
			for _, line := range h.Lines {
				if line.Kind == DiffAdded {
					out = append(out, line.Text)
				}
			}
		}
		cursor = min(max(cursor, h.BeforeEnd), len(beforeLines))
	}
	if cursor < len(beforeLines) {
		out = append(out, beforeLines[cursor:]...)
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, newline)
}
