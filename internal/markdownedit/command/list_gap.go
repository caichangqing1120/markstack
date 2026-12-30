package command

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

// Both deletion directions consume the same visible row. The target and
// caret refer to the source before the patch. A following block moves up
// by the size of the patch, a preceding one stays at its current position.
func collapseListRow(s *markdownedit.Snapshot, sel Selection, slot Slot, nl string, target, caret int) (Result, bool) {
	src, at := s.Source, slot.Start
	// Prefer the line ending(s) after this row, retaining any existing
	// whitespace before it. At EOF, remove its leading paragraph break.
	one, two := []byte(nl), []byte(nl+nl)
	start, end := at, at
	switch {
	case bytes.HasPrefix(src[at:], two):
		end += len(two)
	case bytes.HasPrefix(src[at:], one) && at+len(nl) < len(src):
		end += len(one)
	case (at == len(src) || bytes.Equal(src[at:], one)) && bytes.HasSuffix(src[:at], two):
		start -= len(two)
	case bytes.HasSuffix(src[:at], one) && (at == len(src) || bytes.HasPrefix(src[at:], one)):
		start -= len(one)
	default:
		return Result{}, false
	}
	before := s.Blocks[target]
	shift := 0
	if before.Start >= end {
		shift = start - end
	} else if before.End > start {
		return Result{}, false
	}
	caret += shift
	r := finishPatch(s, sel, nil, Patch{Start: start, End: end}, editing.TextSelection(caret, caret), false, nil)
	if r.Err != nil || r.Snapshot == nil || len(r.Snapshot.Blocks) != len(s.Blocks) {
		return Result{}, false
	}
	after := r.Snapshot.Blocks[target]
	if before.Start+shift != after.Start || before.Kind != after.Kind || before.Visible != after.Visible || !after.Editable || caret < after.Start || caret > after.End {
		return Result{}, false
	}
	return r, true
}

// FillBeforeParagraph preserves the block that follows an empty marker.
// Markdown allows a non-empty item to absorb the next line as a lazy
// continuation. Add the necessary blank line only on the first committed
// input, in the same patch. Never normalize the user's source on open.
func FillBeforeParagraph(src string, snap *markdownedit.Snapshot, item markdownedit.Block, text, nl string) (Result, bool) {
	at := item.Start
	if item.List == nil || item.Task || !item.Editable || item.Visible != "" || item.End != at || at <= 0 || at >= len(src) || text == "" || (nl != "\n" && nl != "\r\n") || !strings.HasPrefix(src[at:], nl) || strings.HasPrefix(src[at:], nl+nl) || strings.ContainsAny(text, "\r\n") {
		return Result{}, false
	}
	if snap == nil || !bytes.Equal(snap.Source, []byte(src)) {
		snap = markdownedit.ParseSnapshot([]byte(src))
	}
	i, b, ok := markdownedit.SnapshotEditedBlock(snap, Patch{Start: at, End: at})
	if !ok || b.List == nil || b.List.Line != item.List.Line || !b.Editable || b.Start != at || b.End != at || i+1 >= len(snap.Blocks) {
		return Result{}, false
	}
	next := snap.Blocks[i+1]
	if next.Kind != markdownedit.Paragraph || next.Start < at+len(nl) || len(bytes.Trim(snap.Source[at+len(nl):next.Start], " \t")) > 0 {
		return Result{}, false
	}
	sel := editing.TextSelection(at, at)
	if err := valid(snap.Source, sel, nl); err != nil {
		return failure(sel, err), true
	}
	if !utf8.ValidString(text) {
		return failure(sel, markdownedit.ErrReadOnlyBlock), true
	}
	value := text
	if src[at-1] != ' ' && src[at-1] != '\t' {
		value = " " + value
	}
	cursor := at + len(value)
	result := finishPatch(snap, sel, nil, Patch{Start: at, End: at, Text: value + nl}, editing.TextSelection(cursor, cursor), false, nil)
	if result.Err != nil {
		return result, true
	}
	after := result.Snapshot.Blocks
	if len(after) != len(snap.Blocks) || after[i].List == nil || !after[i].Editable || after[i].Visible != text || after[i+1].Kind != next.Kind || after[i+1].Start != next.Start+len(value)+len(nl) || after[i+1].Visible != next.Visible {
		return failure(sel, markdownedit.ErrReadOnlyBlock), true
	}
	return result, true
}
