package command

import (
	"errors"
	"strings"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

// Slot is the bounded source descriptor of an empty paragraph or a newly
// created list item. It carries no editor, history stack or document snapshot.
type Slot struct {
	Kind           markdownedit.Kind
	Start, End     int
	Suffix, Insert string
	Depth          int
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
