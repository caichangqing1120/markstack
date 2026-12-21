// Package reviewmatch implements the pure Go three-tier quote locator used by
// AI editorial review notes: verbatim, newline-normalized, and folded/anchored
// matching with ambiguity rejection.
package reviewmatch

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/editproposal"
)

// Note is the review note fields relevant to locating a quote.
type Note struct {
	Paragraph int
	Quote     string
}

// ByteSpan is a byte range in the committed document.
type ByteSpan struct {
	Start int
	End   int
}

const (
	MatchNone      = 0
	MatchUnique    = 1
	MatchAmbiguous = 2
)

// SplitParagraphs splits committed into blank-line-separated byte spans.
func SplitParagraphs(committed string) []ByteSpan {
	if committed == "" {
		return nil
	}
	var out []ByteSpan
	inPara := false
	paraStart := 0
	paraEnd := 0
	pos := 0
	for pos < len(committed) {
		lineStart := pos
		nl := strings.IndexByte(committed[pos:], '\n')
		var lineEnd, nextPos int
		if nl < 0 {
			lineEnd = len(committed)
			nextPos = len(committed)
		} else {
			lineEnd = pos + nl
			nextPos = lineEnd + 1
		}
		lineBody := strings.TrimSuffix(committed[lineStart:lineEnd], "\r")
		if strings.TrimSpace(lineBody) == "" {
			if inPara {
				out = append(out, ByteSpan{Start: paraStart, End: paraEnd})
				inPara = false
			}
		} else {
			if !inPara {
				paraStart = lineStart
				inPara = true
			}
			paraEnd = lineEnd
			if paraEnd > lineStart && committed[paraEnd-1] == '\r' {
				paraEnd--
			}
		}
		pos = nextPos
	}
	if inPara {
		out = append(out, ByteSpan{Start: paraStart, End: paraEnd})
	}
	return out
}

// ValidByteRange reports whether [start,end) is UTF-8 and CRLF safe.
func ValidByteRange(committed string, start, end int) bool {
	if start < 0 || end <= start || end > len(committed) {
		return false
	}
	if !utf8.RuneStart(committed[start]) {
		return false
	}
	if end < len(committed) && !utf8.RuneStart(committed[end]) {
		return false
	}
	if start > 0 && committed[start-1] == '\r' && committed[start] == '\n' {
		return false
	}
	if end > 0 && end < len(committed) && committed[end-1] == '\r' && committed[end] == '\n' {
		return false
	}
	return true
}

// FindUniqueSubstringInSpan finds a unique verbatim needle inside win.
func FindUniqueSubstringInSpan(committed string, win ByteSpan, needle string) (start, end, status int) {
	if needle == "" || win.Start < 0 || win.End > len(committed) || win.Start >= win.End {
		return 0, 0, MatchNone
	}
	seg := committed[win.Start:win.End]
	first := strings.Index(seg, needle)
	if first < 0 {
		return 0, 0, MatchNone
	}
	if nextFrom := first + max(1, len(needle)); nextFrom < len(seg) {
		if strings.Index(seg[nextFrom:], needle) >= 0 {
			return 0, 0, MatchAmbiguous
		}
	}
	absStart := win.Start + first
	absEnd := absStart + len(needle)
	if !ValidByteRange(committed, absStart, absEnd) {
		return 0, 0, MatchNone
	}
	return absStart, absEnd, MatchUnique
}

func buildNewlineNormalizedMap(src string) (norm string, origStart, origEnd []int) {
	var b strings.Builder
	b.Grow(len(src))
	origStart = make([]int, 0, len(src))
	origEnd = make([]int, 0, len(src))
	for i := 0; i < len(src); {
		if src[i] == '\r' && i+1 < len(src) && src[i+1] == '\n' {
			b.WriteByte('\n')
			origStart = append(origStart, i)
			origEnd = append(origEnd, i+2)
			i += 2
			continue
		}
		if src[i] == '\r' {
			b.WriteByte('\n')
			origStart = append(origStart, i)
			origEnd = append(origEnd, i+1)
			i++
			continue
		}
		b.WriteByte(src[i])
		origStart = append(origStart, i)
		origEnd = append(origEnd, i+1)
		i++
	}
	return b.String(), origStart, origEnd
}

// FindNewlineFoldedInSpan matches quote after normalizing newlines.
func FindNewlineFoldedInSpan(committed string, win ByteSpan, quote string) (start, end, status int) {
	if quote == "" || win.Start < 0 || win.End > len(committed) || win.Start >= win.End {
		return 0, 0, MatchNone
	}
	normQuote := strings.ReplaceAll(strings.ReplaceAll(quote, "\r\n", "\n"), "\r", "\n")
	if normQuote == "" {
		return 0, 0, MatchNone
	}
	normSeg, origStart, origEnd := buildNewlineNormalizedMap(committed[win.Start:win.End])
	first := strings.Index(normSeg, normQuote)
	if first < 0 {
		return 0, 0, MatchNone
	}
	if nextFrom := first + max(1, len(normQuote)); nextFrom < len(normSeg) {
		if strings.Index(normSeg[nextFrom:], normQuote) >= 0 {
			return 0, 0, MatchAmbiguous
		}
	}
	absStart := win.Start + origStart[first]
	absEnd := win.Start + origEnd[first+len(normQuote)-1]
	if !ValidByteRange(committed, absStart, absEnd) {
		return 0, 0, MatchNone
	}
	return absStart, absEnd, MatchUnique
}

func foldRune(r rune) rune {
	switch r {
	case '“', '”', '「', '」', '＂':
		return '"'
	case '‘', '’', '『', '』', '＇':
		return '\''
	default:
		return r
	}
}

// FoldText folds whitespace runs and curly quotes while mapping folded bytes
// back to original byte ranges.
func FoldText(src string) (folded string, origStart, origEnd []int) {
	var b strings.Builder
	b.Grow(len(src))
	origStart = make([]int, 0, len(src))
	origEnd = make([]int, 0, len(src))
	var buf [utf8.UTFMax]byte
	i := 0
	for i < len(src) {
		r, w := utf8.DecodeRuneInString(src[i:])
		if unicode.IsSpace(r) {
			wsStart := i
			for i < len(src) {
				nr, nw := utf8.DecodeRuneInString(src[i:])
				if !unicode.IsSpace(nr) {
					break
				}
				i += nw
			}
			if b.Len() > 0 && i < len(src) {
				b.WriteByte(' ')
				origStart = append(origStart, wsStart)
				origEnd = append(origEnd, i)
			}
			continue
		}
		fr := foldRune(r)
		n := utf8.EncodeRune(buf[:], fr)
		b.Write(buf[:n])
		for k := 0; k < n; k++ {
			origStart = append(origStart, i)
			origEnd = append(origEnd, i+w)
		}
		i += w
	}
	s := b.String()
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
		origStart = origStart[:len(s)]
		origEnd = origEnd[:len(s)]
	}
	return s, origStart, origEnd
}

func firstNRunesPrefix(s string, n int) string {
	if n <= 0 || s == "" {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}

func lastNRunesSuffix(s string, n int) string {
	if n <= 0 || s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[len(runes)-n:])
}

// FindFoldedOrAnchoredInSpan matches whitespace/quote-folded text, then dual
// 12-rune head+tail anchors for longer quotes.
func FindFoldedOrAnchoredInSpan(committed string, win ByteSpan, quote string) (start, end, status int) {
	if quote == "" || win.Start < 0 || win.End > len(committed) || win.Start >= win.End {
		return 0, 0, MatchNone
	}
	foldedQuote, _, _ := FoldText(quote)
	if foldedQuote == "" {
		return 0, 0, MatchNone
	}
	foldedSeg, origStart, origEnd := FoldText(committed[win.Start:win.End])
	if foldedSeg == "" {
		return 0, 0, MatchNone
	}
	if first := strings.Index(foldedSeg, foldedQuote); first >= 0 {
		if nextFrom := first + max(1, len(foldedQuote)); nextFrom < len(foldedSeg) {
			if strings.Index(foldedSeg[nextFrom:], foldedQuote) >= 0 {
				return 0, 0, MatchAmbiguous
			}
		}
		absStart := win.Start + origStart[first]
		absEnd := win.Start + origEnd[first+len(foldedQuote)-1]
		if !ValidByteRange(committed, absStart, absEnd) {
			return 0, 0, MatchNone
		}
		return absStart, absEnd, MatchUnique
	}
	if utf8.RuneCountInString(foldedQuote) < 24 {
		return 0, 0, MatchNone
	}
	headAnchor := firstNRunesPrefix(foldedQuote, 12)
	tailAnchor := lastNRunesSuffix(foldedQuote, 12)
	if headAnchor == "" || tailAnchor == "" {
		return 0, 0, MatchNone
	}
	var headPositions []int
	for off := 0; off < len(foldedSeg); {
		idx := strings.Index(foldedSeg[off:], headAnchor)
		if idx < 0 {
			break
		}
		headPositions = append(headPositions, off+idx)
		off += idx + 1
	}
	if len(headPositions) == 0 {
		return 0, 0, MatchNone
	}
	var tailPositions []int
	for off := 0; off < len(foldedSeg); {
		idx := strings.Index(foldedSeg[off:], tailAnchor)
		if idx < 0 {
			break
		}
		tailPositions = append(tailPositions, off+idx)
		off += idx + 1
	}
	if len(tailPositions) == 0 {
		return 0, 0, MatchNone
	}
	minSpan := max(len(headAnchor)+len(tailAnchor), len(foldedQuote)*55/100)
	maxSpan := max(len(foldedQuote)*165/100, len(foldedQuote)+64)
	type anchorPair struct{ absStart, absEnd int }
	var candidates []anchorPair
	for _, h := range headPositions {
		for _, t := range tailPositions {
			if t < h+len(headAnchor) {
				continue
			}
			endIdx := t + len(tailAnchor)
			spanLen := endIdx - h
			if spanLen < minSpan || spanLen > maxSpan {
				continue
			}
			absStart := win.Start + origStart[h]
			absEnd := win.Start + origEnd[endIdx-1]
			if !ValidByteRange(committed, absStart, absEnd) {
				continue
			}
			candidates = append(candidates, anchorPair{absStart: absStart, absEnd: absEnd})
			if len(candidates) > 1 {
				return 0, 0, MatchAmbiguous
			}
		}
	}
	if len(candidates) == 1 {
		return candidates[0].absStart, candidates[0].absEnd, MatchUnique
	}
	return 0, 0, MatchNone
}

// ParagraphWindowsForNote returns the target paragraph window and its
// neighborhood [P-1..P+1].
func ParagraphWindowsForNote(paragraphs []ByteSpan, paragraph int) (exactWin, neighborWin ByteSpan, hasPara bool) {
	if paragraph < 1 || paragraph > len(paragraphs) {
		return ByteSpan{}, ByteSpan{}, false
	}
	idx := paragraph - 1
	exactWin = paragraphs[idx]
	lo := max(0, idx-1)
	hi := min(len(paragraphs)-1, idx+1)
	neighborWin = ByteSpan{Start: paragraphs[lo].Start, End: paragraphs[hi].End}
	return exactWin, neighborWin, true
}

// ResolveQuoteRange resolves an AI review quote to an exact UTF-8/CRLF-safe
// byte range through three tiers, rejecting ambiguous matches.
func ResolveQuoteRange(committed, newline string, note Note) (start, end int, ok bool) {
	if note.Quote == "" || committed == "" {
		return 0, 0, false
	}
	fullWin := ByteSpan{Start: 0, End: len(committed)}
	paragraphs := SplitParagraphs(committed)
	exactWin, neighborWin, hasPara := ParagraphWindowsForNote(paragraphs, note.Paragraph)

	searchScoped := func(fn func(ByteSpan) (int, int, int)) (int, int, int) {
		if hasPara {
			if s, e, st := fn(exactWin); st != MatchNone {
				return s, e, st
			}
			if neighborWin != exactWin {
				if s, e, st := fn(neighborWin); st != MatchNone {
					return s, e, st
				}
			}
		}
		return fn(fullWin)
	}

	if s, e, st := searchScoped(func(win ByteSpan) (int, int, int) {
		return FindUniqueSubstringInSpan(committed, win, note.Quote)
	}); st == MatchUnique {
		return s, e, true
	} else if st == MatchAmbiguous {
		return 0, 0, false
	}

	normQuote := editproposal.NormalizeNewlines(note.Quote, newline)
	if normQuote != note.Quote {
		if s, e, st := searchScoped(func(win ByteSpan) (int, int, int) {
			return FindUniqueSubstringInSpan(committed, win, normQuote)
		}); st == MatchUnique {
			return s, e, true
		} else if st == MatchAmbiguous {
			return 0, 0, false
		}
	}
	if strings.ContainsAny(note.Quote, "\r\n") {
		if s, e, st := searchScoped(func(win ByteSpan) (int, int, int) {
			return FindNewlineFoldedInSpan(committed, win, note.Quote)
		}); st == MatchUnique {
			return s, e, true
		} else if st == MatchAmbiguous {
			return 0, 0, false
		}
	}

	if s, e, st := searchScoped(func(win ByteSpan) (int, int, int) {
		return FindFoldedOrAnchoredInSpan(committed, win, note.Quote)
	}); st == MatchUnique {
		return s, e, true
	}
	return 0, 0, false
}
