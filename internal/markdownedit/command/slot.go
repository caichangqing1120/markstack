package command

import (
	"bytes"
	"errors"
	"strings"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

// Slot is the bounded source descriptor of an empty paragraph or a newly
// created list item. It carries no editor, history stack or document snapshot.
type Slot struct {
	Kind              markdownedit.Kind
	Start, End        int
	Suffix, Insert    string
	Depth             int
	AfterListDeletion bool // A removed marker leaves one visible row, even in a loose list.
}

func (s Slot) valid(src []byte) bool {
	return s.Start >= 0 && s.End >= s.Start && s.End <= len(src) && len(s.Suffix) <= s.End-s.Start && strings.HasSuffix(string(src[s.Start:s.End]), s.Suffix)
}

func SplitSlot(src []byte, sel Selection, slot Slot, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if !slot.valid(src) {
		return failure(sel, errors.New("stale empty slot"))
	}
	if slot.End-slot.Start != len(slot.Suffix) || sel.Anchor != slot.Start || sel.Head != slot.Start {
		return Split(src, sel, newline)
	}
	if slot.Kind == markdownedit.Quote {
		return Split(src, sel, newline)
	}
	if slot.Kind == markdownedit.Paragraph {
		next := replacement(src, slot.Start, slot.Start, newline)
		slot.Start += len(newline)
		slot.End += len(newline)
		slot.Insert = newline
		slot.Depth++
		r := finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(slot.Start, slot.Start), false)
		r.Slot = &slot
		return r
	}
	return Split(src, sel, newline)
}

// MergeBackwardSlot returns a history intent, not an inverse text patch. The UI
// must verify its revision-bound history record before consuming native Undo;
// this keeps Backspace on an empty slot identical to undoing its creation.
func MergeBackwardSlot(src []byte, sel Selection, slot Slot, newline string) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if !slot.valid(src) {
		return failure(sel, errors.New("stale empty slot"))
	}
	if slot.End-slot.Start == len(slot.Suffix) && sel.Anchor == slot.Start && sel.Head == slot.Start {
		return Result{Sel: sel, UndoSlot: true}
	}
	return MergeBackward(src, sel, newline)
}

// CollapseEmptySlot removes an edited/emptied paragraph slot gap and returns
// the caret to the end of the preceding editable block. Non-editable preceding
// blocks (cards, fenced code, tables, raw HTML) are left untouched.
func CollapseEmptySlot(src []byte, sel Selection, slot Slot, newline string) Result {
	return CollapseEmptySlotIn(src, sel, slot, newline, nil)
}

// CollapseEmptySlotIn uses the projection already verified by the command
// which left this empty row. Undo or an external change can replace it.
func CollapseEmptySlotIn(src []byte, sel Selection, slot Slot, newline string, snapshot *markdownedit.Snapshot) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if !slot.valid(src) {
		return failure(sel, errors.New("stale empty slot"))
	}
	if slot.Kind != markdownedit.Paragraph || slot.End-slot.Start != len(slot.Suffix) || sel.Anchor != slot.Start || sel.Head != slot.Start {
		return Result{Sel: sel}
	}
	if snapshot == nil || !bytes.Equal(src, snapshot.Source) {
		snapshot = markdownedit.ParseSnapshot(src)
	}
	stepBlank := func() Result {
		if slot.Start < len(newline) || string(src[slot.Start-len(newline):slot.Start]) != newline {
			return Result{Sel: sel}
		}
		next := replacement(src, slot.Start-len(newline), slot.Start, "")
		updated := slot
		updated.Start -= len(newline)
		updated.End -= len(newline)
		if updated.Depth > 0 {
			updated.Depth--
		}
		r := finish(snapshot, sel, next, editing.TextSelection(updated.Start, updated.Start), false)
		r.Slot = &updated
		return r
	}
	if slot.Depth > 0 && slot.Start >= len(newline) && string(src[slot.Start-len(newline):slot.Start]) == newline {
		return stepBlank()
	}
	blocks := snapshot.Blocks
	prevIdx := -1
	for i := range blocks {
		if blocks[i].End <= slot.Start {
			prevIdx = i
		} else {
			break
		}
	}
	if prevIdx < 0 {
		return Result{Sel: sel}
	}
	prev := blocks[prevIdx]
	if r, ok := collapseAfterImage(src, sel, slot, newline, prev); ok {
		return r
	}
	if !prev.Editable || prev.IsCard() {
		return Result{Sel: sel}
	}
	gapStart, caretAt := prev.End, prev.End
	if tail, ok := centeredTail(src, prev); ok {
		caretAt = tail.start
		gapStart = tail.end
	} else {
		for gapStart > 0 && (src[gapStart-1] == '\n' || src[gapStart-1] == '\r') {
			gapStart--
		}
		caretAt = gapStart
	}
	if gapStart > slot.Start {
		return Result{Sel: sel}
	}
	newlines := 0
	for _, b := range src[gapStart:slot.Start] {
		switch b {
		case '\n':
			newlines++
		case ' ', '\t', '\r':
		default:
			return Result{Sel: sel}
		}
	}
	if newlines == 0 {
		return Result{Sel: sel}
	}
	if slot.AfterListDeletion && slot.Depth == 0 && newlines >= 2 {
		// Spacing already in the source is invisible on the canvas. Only
		// consume the separators belonging to this one visible row.
		if r, ok := collapseListRow(snapshot, sel, slot, newline, prevIdx, caretAt); ok {
			return r
		}
	}
	if newlines > 2 {
		if r := stepBlank(); len(r.Patches) > 0 || r.Err != nil {
			return r
		}
	}
	// When the next list starts directly below the empty row, remove just
	// that row. Keep the paragraph separator even for markers that can
	// interrupt prose without a blank line.
	if newlines == 2 && slot.Suffix == newline && prevIdx+1 < len(blocks) {
		if m := blocks[prevIdx+1].List; m != nil && m.Line == slot.End {
			next := replacement(src, slot.Start, slot.End, "")
			return finish(snapshot, sel, next, editing.TextSelection(caretAt, caretAt), false)
		}
	}
	next := replacement(src, gapStart, slot.Start, "")
	after := markdownedit.NewLocator(next)
	if prevIdx >= len(after.Blocks) || after.Blocks[prevIdx].Kind != prev.Kind || after.Blocks[prevIdx].Visible != prev.Visible {
		if slot.Depth == 0 && newlines == 2 && len(slot.Suffix) > 0 && strings.Trim(slot.Suffix, "\r\n") == "" {
			collapsed := replacement(src, slot.Start, slot.End, "")
			checked := markdownedit.NewLocator(collapsed)
			if prevIdx < len(checked.Blocks) && checked.Blocks[prevIdx].Kind == prev.Kind && checked.Blocks[prevIdx].Visible == prev.Visible {
				return finish(snapshot, sel, collapsed, editing.TextSelection(caretAt, caretAt), false)
			}
		}
		if r := stepBlank(); len(r.Patches) > 0 || r.Err != nil {
			return r
		}
		return Result{Sel: sel}
	}
	return finish(snapshot, sel, next, editing.TextSelection(caretAt, caretAt), false)
}

// CollapseEmptySlotForward removes an empty paragraph slot and moves the caret
// to the start of the following editable block. Non-editable following blocks
// are left untouched for the UI layer's two-step selection.
func CollapseEmptySlotForward(src []byte, sel Selection, slot Slot, newline string) Result {
	return CollapseEmptySlotForwardIn(src, sel, slot, newline, nil)
}

func CollapseEmptySlotForwardIn(src []byte, sel Selection, slot Slot, newline string, snapshot *markdownedit.Snapshot) Result {
	if err := valid(src, sel, newline); err != nil {
		return failure(sel, err)
	}
	if !slot.valid(src) {
		return failure(sel, errors.New("stale empty slot"))
	}
	if slot.Kind != markdownedit.Paragraph || slot.End-slot.Start != len(slot.Suffix) || sel.Anchor != slot.Start || sel.Head != slot.Start {
		return Result{Sel: sel}
	}
	if slot.AfterListDeletion && slot.Depth == 0 {
		if snapshot == nil || !bytes.Equal(snapshot.Source, src) {
			snapshot = markdownedit.ParseSnapshot(src)
		}
		for index, next := range snapshot.Blocks {
			if next.End <= slot.Start {
				continue
			}
			if next.Start < slot.Start || !next.Editable || next.IsCard() {
				return Result{Sel: sel}
			}
			if r, ok := collapseListRow(snapshot, sel, slot, newline, index, next.CaretSourceOffset(0)); ok {
				return r
			}
			return Result{Sel: sel}
		}
		return Result{Sel: sel}
	}
	l := markdownedit.NewLocator(src)
	prevIdx, nextIdx := -1, -1
	for i := range l.Blocks {
		if l.Blocks[i].End <= slot.Start {
			prevIdx = i
		} else if nextIdx < 0 && l.Blocks[i].Start >= slot.Start {
			nextIdx = i
			break
		}
	}
	if nextIdx < 0 {
		return Result{Sel: sel}
	}
	nextBlock := l.Blocks[nextIdx]
	nextBlockStart := l.Spans[nextIdx].Start
	if !nextBlock.Editable || nextBlock.IsCard() {
		return Result{Sel: sel}
	}
	gapStart := slot.Start
	if prevIdx >= 0 {
		prev := l.Blocks[prevIdx]
		gapStart = prev.End
		if tail, ok := centeredTail(src, prev); ok {
			gapStart = tail.end
		} else {
			for gapStart > 0 && (src[gapStart-1] == '\n' || src[gapStart-1] == '\r') {
				gapStart--
			}
		}
	}
	newlines := 0
	for _, b := range src[slot.Start:nextBlockStart] {
		switch b {
		case '\n':
			newlines++
		case ' ', '\t', '\r':
		default:
			return Result{Sel: sel}
		}
	}
	if newlines == 0 {
		return Result{Sel: sel}
	}
	// If there is depth or more than one newline separating the empty slot from
	// the next block, remove one blank step at a time.
	if slot.Depth > 0 && strings.HasPrefix(string(src[slot.Start:nextBlockStart]), newline) {
		next := replacement(src, slot.Start, slot.Start+len(newline), "")
		updated := slot
		if updated.End >= updated.Start+len(newline) && strings.HasPrefix(updated.Suffix, newline) {
			updated.Suffix = updated.Suffix[len(newline):]
			updated.End -= len(newline)
		}
		updated.Depth--
		r := finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(slot.Start, slot.Start), false)
		r.Slot = &updated
		return r
	}
	// Collapse the empty gap above nextBlock: keep a clean separator after prev
	// when prev exists, or remove leading blank lines at document start.
	removeStart, removeEnd := slot.Start, nextBlockStart
	if prevIdx >= 0 {
		totalNewlines := strings.Count(string(src[gapStart:nextBlockStart]), "\n")
		if totalNewlines <= 2 {
			return Result{Sel: sel}
		}
		keepSep := newline + newline
		// Remove extra newlines so gapStart..nextBlockStart keeps one paragraph break.
		if slot.Start >= gapStart+len(keepSep) {
			removeStart = slot.Start
		} else {
			removeStart = gapStart + len(keepSep)
		}
		if removeEnd <= removeStart {
			if slot.End > slot.Start {
				removeStart, removeEnd = slot.Start, slot.End
			} else {
				return Result{Sel: sel}
			}
		}
	}
	next := replacement(src, removeStart, removeEnd, "")
	after := markdownedit.NewLocator(next)
	expectedIdx := nextIdx
	if expectedIdx >= len(after.Blocks) {
		return Result{Sel: sel}
	}
	if prevIdx >= 0 && (prevIdx >= len(after.Blocks) || after.Blocks[prevIdx].Kind != l.Blocks[prevIdx].Kind || after.Blocks[prevIdx].Visible != l.Blocks[prevIdx].Visible) {
		return Result{Sel: sel}
	}
	if after.Blocks[expectedIdx].Kind != nextBlock.Kind || after.Blocks[expectedIdx].Visible != nextBlock.Visible {
		return Result{Sel: sel}
	}
	caretAt := after.VisibleToSource(expectedIdx, 0)
	return finish(markdownedit.ParseSnapshot(src), sel, next, editing.TextSelection(caretAt, caretAt), false)
}
