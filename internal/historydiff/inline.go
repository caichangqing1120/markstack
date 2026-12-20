package historydiff

import (
	"unicode"
	"unicode/utf8"
)

const (
	// maxInlineDiffLineBytes caps per-line word-level diff computation so very long
	// minified/generated lines fall back to O(1) line-level highlighting.
	maxInlineDiffLineBytes = 4096

	// maxInlineDiffDPCells caps the LCS DP table so worst-case lines stay sub-millisecond.
	maxInlineDiffDPCells = 65536
)

// InlineSpan describes a byte range [Start, End) in Line.Text and whether that
// range represents an inline change compared to its paired counterpart line.
type InlineSpan struct {
	Start   int
	End     int
	Changed bool
}

type inlineToken struct {
	start int
	end   int
	text  string
}

// ComputeInlineSpans computes word/CJK-token-level inline diff spans for a paired
// old/new line. Lines exceeding 4096 bytes skip inline diffing and return nil, nil
// so callers fall back to line-level highlighting in O(1) time.
func ComputeInlineSpans(oldText, newText string) (oldSpans, newSpans []InlineSpan) {
	if oldText == "" || newText == "" || oldText == newText {
		return nil, nil
	}
	if len(oldText) > maxInlineDiffLineBytes || len(newText) > maxInlineDiffLineBytes {
		return nil, nil
	}

	oldToks := tokenizeInline(oldText)
	newToks := tokenizeInline(newText)
	if len(oldToks) == 0 || len(newToks) == 0 {
		return nil, nil
	}

	// Trim identical prefix tokens.
	prefix := 0
	for prefix < len(oldToks) && prefix < len(newToks) && oldToks[prefix].text == newToks[prefix].text {
		prefix++
	}
	// Trim identical suffix tokens.
	oldEnd, newEnd := len(oldToks), len(newToks)
	for oldEnd > prefix && newEnd > prefix && oldToks[oldEnd-1].text == newToks[newEnd-1].text {
		oldEnd--
		newEnd--
	}

	oldChanged := make([]bool, len(oldToks))
	newChanged := make([]bool, len(newToks))

	midOld := oldToks[prefix:oldEnd]
	midNew := newToks[prefix:newEnd]
	n, m := len(midOld), len(midNew)

	switch {
	case n == 0 && m == 0:
		return nil, nil
	case n == 0:
		for j := prefix; j < newEnd; j++ {
			newChanged[j] = true
		}
	case m == 0:
		for i := prefix; i < oldEnd; i++ {
			oldChanged[i] = true
		}
	case n*m > maxInlineDiffDPCells:
		// Guard against quadratic blowup on maximally diverging long lines while
		// still preserving exact prefix/suffix unchanged spans.
		for i := prefix; i < oldEnd; i++ {
			oldChanged[i] = true
		}
		for j := prefix; j < newEnd; j++ {
			newChanged[j] = true
		}
	default:
		// Flat DP table for LCS over the middle slice.
		cols := m + 1
		dp := make([]int, (n+1)*cols)
		for i := n - 1; i >= 0; i-- {
			row := i * cols
			nextRow := (i + 1) * cols
			for j := m - 1; j >= 0; j-- {
				if midOld[i].text == midNew[j].text {
					dp[row+j] = dp[nextRow+j+1] + 1
				} else if dp[nextRow+j] >= dp[row+j+1] {
					dp[row+j] = dp[nextRow+j]
				} else {
					dp[row+j] = dp[row+j+1]
				}
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			if midOld[i].text == midNew[j].text {
				i++
				j++
			} else if dp[(i+1)*cols+j] >= dp[i*cols+j+1] {
				oldChanged[prefix+i] = true
				i++
			} else {
				newChanged[prefix+j] = true
				j++
			}
		}
		for i < n {
			oldChanged[prefix+i] = true
			i++
		}
		for j < m {
			newChanged[prefix+j] = true
			j++
		}
	}

	return buildInlineSpans(oldToks, oldChanged), buildInlineSpans(newToks, newChanged)
}

func buildInlineSpans(toks []inlineToken, changed []bool) []InlineSpan {
	if len(toks) == 0 {
		return nil
	}
	spans := make([]InlineSpan, 0, len(toks))
	hasChange := false
	for i, tok := range toks {
		ch := changed[i]
		if ch {
			hasChange = true
		}
		if len(spans) > 0 && spans[len(spans)-1].Changed == ch && spans[len(spans)-1].End == tok.start {
			spans[len(spans)-1].End = tok.end
			continue
		}
		spans = append(spans, InlineSpan{Start: tok.start, End: tok.end, Changed: ch})
	}
	if !hasChange {
		return nil
	}
	return spans
}

func tokenizeInline(s string) []inlineToken {
	tokens := make([]inlineToken, 0, len(s)/2+1)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case isInlineCJK(r):
			tokens = append(tokens, inlineToken{start: i, end: i + size, text: s[i : i+size]})
			i += size
		case isInlineWordRune(r):
			j := i + size
			for j < len(s) {
				nr, nsz := utf8.DecodeRuneInString(s[j:])
				if !isInlineWordRune(nr) {
					break
				}
				j += nsz
			}
			tokens = append(tokens, inlineToken{start: i, end: j, text: s[i:j]})
			i = j
		case r == ' ' || r == '\t':
			j := i + size
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			tokens = append(tokens, inlineToken{start: i, end: j, text: s[i:j]})
			i = j
		default:
			tokens = append(tokens, inlineToken{start: i, end: i + size, text: s[i : i+size]})
			i += size
		}
	}
	return tokens
}

func isInlineCJK(r rune) bool {
	return r >= 0x2e80 && unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Bopomofo)
}

func isInlineWordRune(r rune) bool {
	if r < utf8.RuneSelf {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
	}
	return (unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)) && !isInlineCJK(r)
}

// populateInlineDiff attaches word-level InlineSpans to paired Removed/Added hunks.
func populateInlineDiff(lines []Line) {
	n := len(lines)
	for i := 0; i < n; {
		if lines[i].Kind != Removed {
			i++
			continue
		}
		remStart := i
		for i < n && lines[i].Kind == Removed {
			i++
		}
		remEnd := i
		addStart := i
		for i < n && lines[i].Kind == Added {
			i++
		}
		addEnd := i
		pairs := min(remEnd-remStart, addEnd-addStart)
		for k := 0; k < pairs; k++ {
			oldSpans, newSpans := ComputeInlineSpans(lines[remStart+k].Text, lines[addStart+k].Text)
			lines[remStart+k].Inline = oldSpans
			lines[addStart+k].Inline = newSpans
		}
	}
}
