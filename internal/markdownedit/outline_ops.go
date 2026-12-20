package markdownedit

import (
	"strings"
	"unicode/utf8"
)

const outlineUTF8BOM = "\xef\xbb\xbf"

// OutlineHeading describes a parsed Markdown heading within a document source.
type OutlineHeading struct {
	Start int // byte offset where the heading starts in source
	End   int // optional byte offset where the heading block ends in source
	Level int // 1..6
}

// OutlineDropPlacement specifies how a dragged outline section is placed
// relative to the target heading.
type OutlineDropPlacement uint8

const (
	DropBefore OutlineDropPlacement = iota
	DropAfter
	DropInto
)

// OutlinePlan describes an atomic, lossless outline move or subtree level
// shift as ascending, non-overlapping byte patches against the original source.
type OutlinePlan struct {
	Patches       []SourcePatch
	DestStart     int // byte offset in the resulting source where the moved/shifted root heading starts
	LevelDelta    int // heading level delta applied to the moved/shifted subtree
	SubtreeEndIdx int // exclusive heading index of the moved/shifted subtree in the original headings slice
}

// OutlineSubtreeRange returns the half-open heading index range [index, endIdx)
// covering heading index and all of its strictly deeper descendant headings.
func OutlineSubtreeRange(headings []OutlineHeading, index int) (int, int) {
	if index < 0 || index >= len(headings) {
		return 0, 0
	}
	rootLevel := headings[index].Level
	endIdx := index + 1
	for endIdx < len(headings) && headings[endIdx].Level > rootLevel {
		endIdx++
	}
	return index, endIdx
}

// OutlineSectionRange returns the byte interval [start, end) covering heading
// index and its subordinate body/subtree up to (but not including) the next
// heading with level <= headings[index].Level, or EOF.
//
// If the document begins with a UTF-8 BOM and headings[index].Start == 0,
// start advances past the 3-byte BOM so the BOM is never relocated into body text.
func OutlineSectionRange(source string, headings []OutlineHeading, index int) (int, int) {
	if index < 0 || index >= len(headings) || len(source) == 0 {
		return 0, 0
	}
	start := effectiveOutlineStart(source, headings[index].Start)
	if start < 0 || start > len(source) {
		return 0, 0
	}
	_, endIdx := OutlineSubtreeRange(headings, index)
	end := len(source)
	if endIdx < len(headings) {
		nextStart := effectiveOutlineStart(source, headings[endIdx].Start)
		end = max(start, min(len(source), nextStart))
	}
	return start, end
}

// CanShiftOutlineSubtree reports whether shifting heading index and all of its
// descendants by delta keeps every heading level within [1, 6].
func CanShiftOutlineSubtree(headings []OutlineHeading, index, delta int) bool {
	if index < 0 || index >= len(headings) || delta == 0 {
		return false
	}
	_, endIdx := OutlineSubtreeRange(headings, index)
	for i := index; i < endIdx; i++ {
		lvl := headings[i].Level
		if lvl < 1 || lvl > 6 {
			return false
		}
		next := lvl + delta
		if next < 1 || next > 6 {
			return false
		}
	}
	return true
}

// PlanOutlineSubtreeShift plans an atomic level shift (e.g. delta=-1 Promote,
// delta=+1 Demote) for heading index and its entire descendant subtree.
// It rejects atomically (ok=false) if any heading in the subtree would fall
// outside [H1, H6] or cannot be safely rewritten.
func PlanOutlineSubtreeShift(source, newline string, headings []OutlineHeading, index, delta int) (OutlinePlan, bool) {
	if !validateOutlineInputs(source, headings) || !CanShiftOutlineSubtree(headings, index, delta) {
		return OutlinePlan{}, false
	}
	nl := resolveOutlineNewline(source, newline)
	_, endIdx := OutlineSubtreeRange(headings, index)
	patches := make([]SourcePatch, 0, endIdx-index)
	for i := index; i < endIdx; i++ {
		hStart := effectiveOutlineStart(source, headings[i].Start)
		limit := len(source)
		if i+1 < len(headings) {
			limit = effectiveOutlineStart(source, headings[i+1].Start)
		}
		patch, ok := planHeadingLevelPatch(source, nl, hStart, limit, headings[i].Level, headings[i].Level+delta)
		if !ok {
			return OutlinePlan{}, false
		}
		patches = append(patches, patch)
	}
	return OutlinePlan{
		Patches:       patches,
		DestStart:     effectiveOutlineStart(source, headings[index].Start),
		LevelDelta:    delta,
		SubtreeEndIdx: endIdx,
	}, true
}

// PlanOutlineMove plans an atomic, lossless move of heading fromIdx (and its
// entire descendant subtree) relative to targetIdx using DropBefore, DropAfter,
// or DropInto.
//
// Invariants enforced:
//   - Rejects moving a section onto itself or any of its descendants.
//   - Preserves leading UTF-8 BOM at byte 0 (never relocates BOM into body text).
//   - Prevents heading concatenation when moving sections to/from an EOF without
//     a trailing newline, using the document's newline style.
//   - Adjusts moved subtree heading levels atomically (DropBefore/DropAfter
//     align to targetIdx.Level; DropInto aligns to targetIdx.Level+1), rejecting
//     atomically (ok=false) if any moved descendant would exceed [H1, H6].
//   - Emits ascending, non-overlapping []SourcePatch leaving untouched middle
//     bytes completely unedited.
func PlanOutlineMove(source, newline string, headings []OutlineHeading, fromIdx, targetIdx int, placement OutlineDropPlacement) (OutlinePlan, bool) {
	if !validateOutlineInputs(source, headings) {
		return OutlinePlan{}, false
	}
	if fromIdx < 0 || fromIdx >= len(headings) || targetIdx < 0 || targetIdx >= len(headings) {
		return OutlinePlan{}, false
	}
	_, fromEndIdx := OutlineSubtreeRange(headings, fromIdx)
	if targetIdx >= fromIdx && targetIdx < fromEndIdx {
		return OutlinePlan{}, false
	}
	desiredLevel := headings[targetIdx].Level
	switch placement {
	case DropBefore, DropAfter:
		// Align to target's sibling level.
	case DropInto:
		desiredLevel = headings[targetIdx].Level + 1
	default:
		return OutlinePlan{}, false
	}
	levelDelta := desiredLevel - headings[fromIdx].Level
	if levelDelta != 0 && !CanShiftOutlineSubtree(headings, fromIdx, levelDelta) {
		return OutlinePlan{}, false
	}

	nl := resolveOutlineNewline(source, newline)
	fromStart, fromEnd := OutlineSectionRange(source, headings, fromIdx)
	targetStart, targetEnd := OutlineSectionRange(source, headings, targetIdx)
	if fromStart >= fromEnd || fromEnd > len(source) || targetStart > targetEnd || targetEnd > len(source) {
		return OutlinePlan{}, false
	}

	insertAt := targetStart
	if placement == DropAfter || placement == DropInto {
		insertAt = targetEnd
	}
	if !outlineBoundaryValid(source, fromStart) || !outlineBoundaryValid(source, fromEnd) || !outlineBoundaryValid(source, insertAt) {
		return OutlinePlan{}, false
	}

	// Position unchanged: either a no-op or a pure subtree level shift.
	if insertAt == fromStart || insertAt == fromEnd {
		if levelDelta == 0 {
			return OutlinePlan{}, false
		}
		return PlanOutlineSubtreeShift(source, nl, headings, fromIdx, levelDelta)
	}

	// Materialize the moved subtree text, applying any heading level delta inside it.
	moved, ok := materializeMovedSubtree(source, nl, headings, fromIdx, fromEndIdx, fromStart, fromEnd, levelDelta)
	if !ok {
		return OutlinePlan{}, false
	}

	if insertAt < fromStart {
		// Moving earlier: [insertAt..fromStart) is untouched middle.
		// New layout: prefix + moved + middle + tail.
		movedText := moved
		delStart := fromStart
		if trailingNewlineLen(movedText) == 0 {
			movedText += nl
			if fromEnd == len(source) {
				middle := source[insertAt:fromStart]
				if trimLen := trailingNewlineLen(middle); trimLen > 0 && fromStart-trimLen > insertAt {
					delStart = fromStart - trimLen
				}
			}
		}
		if !outlineBoundaryValid(source, delStart) || delStart <= insertAt {
			return OutlinePlan{}, false
		}
		patches := []SourcePatch{
			{Start: insertAt, End: insertAt, Text: movedText},
			{Start: delStart, End: fromEnd, Text: ""},
		}
		return OutlinePlan{
			Patches:       patches,
			DestStart:     insertAt,
			LevelDelta:    levelDelta,
			SubtreeEndIdx: fromEndIdx,
		}, true
	}

	// Moving later (insertAt > fromEnd): [fromEnd..insertAt) is untouched middle.
	// New layout: prefix + middle + moved + tail.
	middle := source[fromEnd:insertAt]
	tail := source[insertAt:]
	leadingNL := ""
	movedText := moved
	if trailingNewlineLen(middle) == 0 {
		leadingNL = nl
		if len(tail) == 0 {
			if trimLen := trailingNewlineLen(movedText); trimLen > 0 {
				movedText = movedText[:len(movedText)-trimLen]
			}
		}
	}
	if len(tail) > 0 && trailingNewlineLen(movedText) == 0 {
		movedText += nl
	}
	insertText := leadingNL + movedText
	patches := []SourcePatch{
		{Start: fromStart, End: fromEnd, Text: ""},
		{Start: insertAt, End: insertAt, Text: insertText},
	}
	destStart := insertAt - (fromEnd - fromStart) + len(leadingNL)
	return OutlinePlan{
		Patches:       patches,
		DestStart:     destStart,
		LevelDelta:    levelDelta,
		SubtreeEndIdx: fromEndIdx,
	}, true
}

// OutlineMovePermutation returns the index mapping newIdx -> oldIdx describing
// the heading order after PlanOutlineMove succeeds (assuming heading count is
// preserved). Returns nil if arguments are out of range or invalid.
func OutlineMovePermutation(headings []OutlineHeading, fromIdx, targetIdx int, placement OutlineDropPlacement) []int {
	n := len(headings)
	if fromIdx < 0 || fromIdx >= n || targetIdx < 0 || targetIdx >= n {
		return nil
	}
	_, fromEndIdx := OutlineSubtreeRange(headings, fromIdx)
	if targetIdx >= fromIdx && targetIdx < fromEndIdx {
		return nil
	}
	_, targetEndIdx := OutlineSubtreeRange(headings, targetIdx)
	destSlot := targetIdx
	if placement == DropAfter || placement == DropInto {
		destSlot = targetEndIdx
	}
	perm := make([]int, 0, n)
	switch {
	case destSlot < fromIdx:
		for i := 0; i < destSlot; i++ {
			perm = append(perm, i)
		}
		for i := fromIdx; i < fromEndIdx; i++ {
			perm = append(perm, i)
		}
		for i := destSlot; i < fromIdx; i++ {
			perm = append(perm, i)
		}
		for i := fromEndIdx; i < n; i++ {
			perm = append(perm, i)
		}
	case destSlot > fromEndIdx:
		for i := 0; i < fromIdx; i++ {
			perm = append(perm, i)
		}
		for i := fromEndIdx; i < destSlot; i++ {
			perm = append(perm, i)
		}
		for i := fromIdx; i < fromEndIdx; i++ {
			perm = append(perm, i)
		}
		for i := destSlot; i < n; i++ {
			perm = append(perm, i)
		}
	default:
		for i := 0; i < n; i++ {
			perm = append(perm, i)
		}
	}
	return perm
}

// ApplyOutlinePatches applies ascending, non-overlapping SourcePatches to source.
// Provided primarily for pure-Go verification and testing.
func ApplyOutlinePatches(source string, patches []SourcePatch) (string, bool) {
	if len(patches) == 0 {
		return source, true
	}
	var out strings.Builder
	cursor := 0
	prevStart := -1
	for _, p := range patches {
		if p.Start < cursor || p.End < p.Start || p.End > len(source) || p.Start <= prevStart {
			return "", false
		}
		if !outlineBoundaryValid(source, p.Start) || !outlineBoundaryValid(source, p.End) || !utf8.ValidString(p.Text) {
			return "", false
		}
		out.WriteString(source[cursor:p.Start])
		out.WriteString(p.Text)
		cursor = p.End
		prevStart = p.Start
	}
	out.WriteString(source[cursor:])
	return out.String(), true
}

func materializeMovedSubtree(source, nl string, headings []OutlineHeading, fromIdx, fromEndIdx, fromStart, fromEnd, levelDelta int) (string, bool) {
	raw := source[fromStart:fromEnd]
	if levelDelta == 0 {
		return raw, true
	}
	var b strings.Builder
	b.Grow(len(raw) + (fromEndIdx-fromIdx)*4)
	cursor := fromStart
	for i := fromIdx; i < fromEndIdx; i++ {
		hStart := effectiveOutlineStart(source, headings[i].Start)
		limit := fromEnd
		if i+1 < fromEndIdx {
			limit = effectiveOutlineStart(source, headings[i+1].Start)
		}
		patch, ok := planHeadingLevelPatch(source, nl, hStart, limit, headings[i].Level, headings[i].Level+levelDelta)
		if !ok || patch.Start < cursor || patch.End > fromEnd {
			return "", false
		}
		b.WriteString(source[cursor:patch.Start])
		b.WriteString(patch.Text)
		cursor = patch.End
	}
	b.WriteString(source[cursor:fromEnd])
	return b.String(), true
}

func planHeadingLevelPatch(source, nl string, start, limit, oldLevel, newLevel int) (SourcePatch, bool) {
	if start < 0 || limit < start || limit > len(source) || oldLevel < 1 || oldLevel > 6 || newLevel < 1 || newLevel > 6 {
		return SourcePatch{}, false
	}
	// Try ATX heading first: up to 3 leading spaces + 1..6 '#' + space/tab/EOL/EOF.
	i := start
	spaces := 0
	for i < limit && spaces < 3 && source[i] == ' ' {
		i++
		spaces++
	}
	if i < limit && source[i] == '#' {
		hashStart := i
		for i < limit && source[i] == '#' && i-hashStart < 7 {
			i++
		}
		hashCount := i - hashStart
		if hashCount >= 1 && hashCount <= 6 &&
			(i == limit || source[i] == ' ' || source[i] == '\t' || source[i] == '\r' || source[i] == '\n') {
			return SourcePatch{
				Start: hashStart,
				End:   i,
				Text:  strings.Repeat("#", newLevel),
			}, true
		}
	}

	// Otherwise try Setext heading (level 1 '=' or level 2 '-'), converting to ATX.
	if oldLevel != 1 && oldLevel != 2 {
		return SourcePatch{}, false
	}
	expectedChar := byte('=')
	if oldLevel == 2 {
		expectedChar = '-'
	}
	pos := start
	var titleLines []string
	indent := ""
	firstLine := true
	for pos < limit {
		lineStart := pos
		lineContentEnd, lineEnd := scanLine(source, pos, limit)
		line := source[lineStart:lineContentEnd]
		if !firstLine && isSetextUnderline(line, expectedChar) {
			title := strings.TrimSpace(strings.Join(titleLines, " "))
			if strings.HasSuffix(title, "#") {
				prevIdx := len(title) - 2
				if prevIdx < 0 || title[prevIdx] == ' ' || title[prevIdx] == '\t' {
					title = title[:len(title)-1] + `\#`
				}
			}
			lineEnding := source[lineContentEnd:lineEnd]
			var out strings.Builder
			out.WriteString(indent)
			out.WriteString(strings.Repeat("#", newLevel))
			if title != "" {
				out.WriteByte(' ')
				out.WriteString(title)
			}
			out.WriteString(lineEnding)
			return SourcePatch{
				Start: start,
				End:   lineEnd,
				Text:  out.String(),
			}, true
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			return SourcePatch{}, false
		}
		if firstLine {
			sp := 0
			for sp < len(line) && sp < 3 && line[sp] == ' ' {
				sp++
			}
			indent = line[:sp]
			firstLine = false
		}
		titleLines = append(titleLines, trimmed)
		pos = lineEnd
	}
	_ = nl
	return SourcePatch{}, false
}

func scanLine(source string, start, limit int) (contentEnd, lineEnd int) {
	i := start
	for i < limit && source[i] != '\n' && source[i] != '\r' {
		i++
	}
	contentEnd = i
	if i < limit {
		if source[i] == '\r' {
			i++
			if i < limit && source[i] == '\n' {
				i++
			}
		} else if source[i] == '\n' {
			i++
		}
	}
	return contentEnd, i
}

func isSetextUnderline(line string, marker byte) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	count := 0
	for i < len(line) && line[i] == marker {
		i++
		count++
	}
	if count == 0 {
		return false
	}
	for i < len(line) {
		if line[i] != ' ' && line[i] != '\t' {
			return false
		}
		i++
	}
	return true
}

func validateOutlineInputs(source string, headings []OutlineHeading) bool {
	if len(headings) == 0 || len(source) == 0 || !utf8.ValidString(source) {
		return false
	}
	hasBOM := strings.HasPrefix(source, outlineUTF8BOM)
	prev := -1
	for _, h := range headings {
		if h.Level < 1 || h.Level > 6 {
			return false
		}
		if hasBOM && h.Start > 0 && h.Start < len(outlineUTF8BOM) {
			return false
		}
		eff := effectiveOutlineStart(source, h.Start)
		if eff < 0 || eff >= len(source) || eff <= prev || !outlineBoundaryValid(source, eff) {
			return false
		}
		prev = eff
	}
	return true
}

func effectiveOutlineStart(source string, start int) int {
	if start == 0 && strings.HasPrefix(source, outlineUTF8BOM) {
		return len(outlineUTF8BOM)
	}
	return start
}

func resolveOutlineNewline(source, newline string) string {
	if newline == "\r\n" || newline == "\n" {
		return newline
	}
	if strings.Contains(source, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func trailingNewlineLen(s string) int {
	if strings.HasSuffix(s, "\r\n") {
		return 2
	}
	if strings.HasSuffix(s, "\n") || strings.HasSuffix(s, "\r") {
		return 1
	}
	return 0
}

func outlineBoundaryValid(source string, offset int) bool {
	return offset >= 0 && offset <= len(source) &&
		(offset == len(source) || utf8.RuneStart(source[offset])) &&
		!(offset > 0 && offset < len(source) && source[offset-1] == '\r' && source[offset] == '\n')
}
