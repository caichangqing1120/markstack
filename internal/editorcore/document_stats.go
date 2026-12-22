package editorcore

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	statsStride                 = 256
	LargeDocumentStatsThreshold = 256 << 10
)

type DocumentStats struct {
	Source                 string
	Characters, Lines, Cjk int
	WordCount              int
	OffsetsValid           bool
	WordsStale             bool
	DocInfoValid           bool
	docInfoNonSpace        int
	DocInfoParagraphs      int
	DocInfoProseWords      int
	offsets                []int
	LineStarts             []int
}

func (stats *DocumentStats) Update(source string) {
	if stats.Lines != 0 && stats.Source == source {
		return
	}
	stats.Source = source
	stats.Characters, stats.Lines, stats.Cjk, stats.WordCount = 0, 1, 0, 0
	stats.OffsetsValid = true
	stats.WordsStale = false
	stats.DocInfoValid = false
	stats.offsets = stats.offsets[:0]
	stats.LineStarts = append(stats.LineStarts[:0], 0)
	start := -1
	for offset, character := range source {
		if stats.Characters%statsStride == 0 {
			stats.offsets = append(stats.offsets, offset)
		}
		stats.Characters++
		if character == '\n' || character == '\r' && (offset+1 == len(source) || source[offset+1] != '\n') {
			stats.Lines++
			stats.LineStarts = append(stats.LineStarts, offset+1)
		}
		if CJKLetter(character) {
			if start >= 0 {
				stats.WordCount++
				start = -1
			}
			stats.Cjk++
			stats.WordCount++
		} else if WordLetter(character) || start >= 0 && unicode.IsMark(character) {
			if start < 0 {
				start = offset
			}
		} else if start >= 0 {
			if character == '\'' || character == '’' {
				next, _ := utf8.DecodeRuneInString(source[offset+utf8.RuneLen(character):])
				if WordLetter(next) && !CJKLetter(next) {
					continue
				}
			}
			stats.WordCount++
			start = -1
		}
	}
	if start >= 0 {
		stats.WordCount++
	}
}

func (stats *DocumentStats) ensureOffsets() {
	if stats.OffsetsValid && len(stats.offsets) > 0 {
		return
	}
	stats.offsets = stats.offsets[:0]
	count := 0
	for offset := range stats.Source {
		if count%statsStride == 0 {
			stats.offsets = append(stats.offsets, offset)
		}
		count++
	}
	stats.OffsetsValid = true
}

func (stats *DocumentStats) ApplyLocalLineEdit(before, nextSource string, editStart, oldEnd, newEnd int) bool {
	if stats.Lines == 0 || len(stats.LineStarts) == 0 || stats.Source == "" || len(nextSource) < LocalIncrementalThreshold || stats.Source != before {
		return false
	}
	if editStart < 0 || oldEnd < editStart || oldEnd > len(stats.Source) || newEnd < editStart || newEnd > len(nextSource) {
		return false
	}
	delta := newEnd - oldEnd
	if len(nextSource) != len(stats.Source)+delta || strings.ContainsAny(stats.Source[editStart:oldEnd], "\r\n") || strings.ContainsAny(nextSource[editStart:newEnd], "\r\n") {
		return false
	}
	// Removing text between a bare CR and LF joins two line endings.
	if editStart > 0 && before[editStart-1] == '\r' && oldEnd < len(before) && before[oldEnd] == '\n' {
		return false
	}
	line := stats.LineAt(editStart)
	if line < 0 || line >= len(stats.LineStarts) {
		return false
	}
	// The first ordinary rune on each side establishes the word boundary.
	// Apostrophes and combining marks may depend on the preceding letter.
	from, to := editStart, oldEnd
	for from > 0 {
		r, size := utf8.DecodeLastRuneInString(stats.Source[:from])
		from -= size
		if r != '\'' && r != '’' && !unicode.IsMark(r) {
			break
		}
	}
	for to < len(stats.Source) {
		r, size := utf8.DecodeRuneInString(stats.Source[to:])
		to += size
		if r != '\'' && r != '’' && !unicode.IsMark(r) {
			break
		}
	}
	var old, next DocumentStats
	old.Update(stats.Source[from:to])
	next.Update(nextSource[from : to+delta])
	for i := line + 1; i < len(stats.LineStarts); i++ {
		stats.LineStarts[i] += delta
	}
	stats.Characters += next.Characters - old.Characters
	stats.WordCount += next.WordCount - old.WordCount
	stats.Cjk += next.Cjk - old.Cjk
	stats.Source = nextSource
	stats.OffsetsValid = false
	stats.WordsStale = true
	stats.DocInfoValid = false
	return true
}

func (stats *DocumentStats) EnsureDocInfo(source string) (nonSpace, paragraphs int) {
	stats.Update(source)
	if stats.DocInfoValid && stats.Source == source {
		return stats.docInfoNonSpace, stats.DocInfoParagraphs
	}
	nonSpace, paragraphs = ComputeDocInfo(source)
	stats.docInfoNonSpace = nonSpace
	stats.DocInfoParagraphs = paragraphs
	stats.DocInfoProseWords = CountProseWords(source).Words
	stats.DocInfoValid = true
	return nonSpace, paragraphs
}

func (stats *DocumentStats) LineAt(offset int) int {
	return sort.Search(len(stats.LineStarts), func(index int) bool { return stats.LineStarts[index] > offset }) - 1
}

func (stats *DocumentStats) CaretLocation(offset int) (line, column int) {
	offset = max(0, min(offset, len(stats.Source)))
	line = stats.LineAt(offset)
	end := offset
	if end > 0 && end < len(stats.Source) && stats.Source[end-1] == '\r' && stats.Source[end] == '\n' {
		end--
	}
	return line + 1, utf8.RuneCountInString(stats.Source[stats.LineStarts[line]:end]) + 1
}

func (stats *DocumentStats) ByteAt(index int) int {
	index = max(0, index)
	if index >= stats.Characters {
		return len(stats.Source)
	}
	stats.ensureOffsets()
	base := stats.offsets[index/statsStride]
	remaining := index % statsStride
	for at := range stats.Source[base:] {
		if remaining == 0 {
			return base + at
		}
		remaining--
	}
	return len(stats.Source)
}

func (stats *DocumentStats) Selected(start, end int) int {
	return SelectedWords(stats.Source, start, end)
}

// SelectedWords counts words intersecting a byte range without building a
// second line and offset index for a temporary selection or projected block.
func SelectedWords(source string, start, end int) int {
	start = max(0, min(start, len(source)))
	end = max(0, min(end, len(source)))
	if start >= end {
		return 0
	}
	// Walk backward to a guaranteed non-word / post-CJK boundary so streaming scan
	// matches full-document word segmentation with zero allocations.
	scanFrom := start
	for scanFrom > 0 && !utf8.RuneStart(source[scanFrom]) {
		scanFrom--
	}
	for scanFrom > 0 {
		r, size := utf8.DecodeLastRuneInString(source[:scanFrom])
		if CJKLetter(r) || (!WordLetter(r) && !unicode.IsMark(r) && r != '\'' && r != '’') {
			break
		}
		scanFrom -= size
	}
	count := 0
	wordStart := -1
	lastEnd := 0
	for offset := scanFrom; offset < len(source); {
		if wordStart < 0 && offset >= end {
			break
		}
		character, size := utf8.DecodeRuneInString(source[offset:])
		if CJKLetter(character) {
			if wordStart >= 0 {
				if lastEnd > start && wordStart < end {
					count++
				}
				wordStart = -1
			}
			if offset+size > start && offset < end {
				count++
			}
		} else if WordLetter(character) || wordStart >= 0 && unicode.IsMark(character) {
			if wordStart < 0 {
				wordStart = offset
			}
			lastEnd = offset + size
		} else if wordStart >= 0 {
			if character == '\'' || character == '’' {
				next, _ := utf8.DecodeRuneInString(source[offset+size:])
				if WordLetter(next) && !CJKLetter(next) {
					offset += size
					continue
				}
			}
			if lastEnd > start && wordStart < end {
				count++
			}
			wordStart = -1
		}
		offset += size
	}
	if wordStart >= 0 && lastEnd > start && wordStart < end {
		count++
	}
	return count
}

const LocalIncrementalThreshold = 32 << 10
