package main

import (
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"markstack/internal/session"
)

// outlineSectionRange returns the byte interval [start, end) covering heading
// entry index and its subordinate body up to (but not including) the next
// heading with level <= entries[index].Level, or EOF.
func outlineSectionRange(source string, entries []outlineEntry, index int) (int, int) {
	if index < 0 || index >= len(entries) || len(source) == 0 {
		return 0, 0
	}
	start := max(0, min(len(source), entries[index].start))
	level := entries[index].Level
	end := len(source)
	for i := index + 1; i < len(entries); i++ {
		if entries[i].Level <= level {
			end = max(start, min(len(source), entries[i].start))
			break
		}
	}
	return start, end
}

func siblingSectionNeighbor(entries []outlineEntry, index, delta int) (int, bool) {
	if index < 0 || index >= len(entries) {
		return -1, false
	}
	targetLevel := entries[index].Level
	if delta < 0 {
		for i := index - 1; i >= 0; i-- {
			if entries[i].Level < targetLevel {
				return -1, false
			}
			if entries[i].Level == targetLevel {
				return i, true
			}
		}
		return -1, false
	}
	for i := index + 1; i < len(entries); i++ {
		if entries[i].Level < targetLevel {
			return -1, false
		}
		if entries[i].Level == targetLevel {
			return i, true
		}
	}
	return -1, false
}

// moveOutlineSection swaps heading section `index` with its adjacent sibling
// section (`delta == -1` up, `delta == 1` down) using Document.ApplyPatches
// so newlines, BOM, and single-step Undo remain intact.
func (state *model) moveOutlineSection(index, delta int) bool {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || len(state.outlines) == 0 {
		return false
	}
	if state.documentComposing(current) {
		return false
	}
	neighbor, ok := siblingSectionNeighbor(state.outlines, index, delta)
	if !ok {
		return false
	}
	source := current.Text()
	aIdx, bIdx := index, neighbor
	if bIdx < aIdx {
		aIdx, bIdx = bIdx, aIdx
	}
	aStart, aEnd := outlineSectionRange(source, state.outlines, aIdx)
	bStart, bEnd := outlineSectionRange(source, state.outlines, bIdx)
	if aStart >= aEnd || bStart < aEnd || bEnd > len(source) || bStart >= bEnd {
		return false
	}
	nl := current.Newline()
	secA := source[aStart:aEnd]
	gap := source[aEnd:bStart]
	secB := source[bStart:bEnd]
	if !stringsHasSuffixNewline(secB) && bEnd == len(source) && stringsHasSuffixNewline(secA) {
		secB += nl
		secA = stringsTrimSingleSuffixNewline(secA, nl)
	}
	swapped := secB + gap + secA
	beforeRune := utf8.RuneCountInString(source[:aStart])
	beforeRange := text.Range{Start: beforeRune, End: beforeRune}
	destStart := aStart
	if delta > 0 {
		destStart = aStart + len(secB) + len(gap)
	}
	afterSrc := source[:aStart] + swapped + source[bEnd:]
	afterRune := utf8.RuneCountInString(afterSrc[:min(len(afterSrc), destStart)])
	afterRange := text.Range{Start: afterRune, End: afterRune}
	if err := current.ApplyPatches([]session.Patch{{Start: aStart, End: bEnd, Text: swapped}}, beforeRange, afterRange); err != nil {
		state.message = err.Error()
		return false
	}
	state.resetDocumentView()
	current.Editor.MoveTo(afterRune, false)
	state.pendingSourceAnchor = afterRune
	state.outlinePanel.index(current.ID, current.Text())
	return true
}

func stringsHasSuffixNewline(s string) bool {
	return len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r')
}

func stringsTrimSingleSuffixNewline(s, nl string) string {
	if nl != "" && len(s) >= len(nl) && s[len(s)-len(nl):] == nl {
		return s[:len(s)-len(nl)]
	}
	if len(s) > 0 && s[len(s)-1] == '\n' {
		return s[:len(s)-1]
	}
	return s
}
