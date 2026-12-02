package session

import (
	"testing"

	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
)

func TestViewSelectionFollowsNativeHistoryAndBranches(t *testing.T) {
	d := New().Current()
	d.Editor.Insert("---\n\nbody")
	d.Editor.BreakUndoGroup()
	before, err := editing.GapCursor(d.Text(), 0, 3, editing.GapAfterBlock)
	if err != nil || !d.RememberViewSelection(before) {
		t.Fatalf("remember gap: %v", err)
	}
	if err := d.ApplyPatches([]Patch{{Start: 0, End: 3, Text: "***"}}, text.Range{Start: 3, End: 3}, text.Range{Start: 3, End: 0}); err != nil {
		t.Fatal(err)
	}
	after := editing.Selection{Anchor: 3, Head: 0, Card: 0, Affinity: editing.Upstream}
	if !d.RememberViewSelection(after) {
		t.Fatal("remember card")
	}
	for range 3 {
		d.Editor.Undo()
		if got, ok := d.ViewSelection(); !ok || got != before {
			t.Fatalf("native Undo lost gap: %+v, %v", got, ok)
		}
		d.Editor.Redo()
		if got, ok := d.ViewSelection(); !ok || got != after {
			t.Fatalf("native Redo lost card/direction: %+v, %v", got, ok)
		}
	}
	d.Editor.Undo()
	d.Editor.Insert("X") // a new source-mode branch, without ApplyPatches
	if _, ok := d.ViewSelection(); ok || d.Editor.CanRedo() {
		t.Fatal("restored metadata from a discarded branch")
	}
	d.Editor.Undo()
	if got, ok := d.ViewSelection(); !ok || got != before {
		t.Fatal("branch point lost its selection")
	}
	d.Editor.ClearHistory()
	if _, ok := d.ViewSelection(); ok {
		t.Fatal("cleared history retained old metadata")
	}
	d.Editor = text.NewEditor("different")
	if _, ok := d.ViewSelection(); ok {
		t.Fatal("replacement editor inherited metadata")
	}
}

func TestViewSelectionBoundedAndDocumentLocal(t *testing.T) {
	s := New()
	d := s.Current()
	other := s.NewRichHTML()
	initial := editing.TextSelection(0, 0)
	if !other.RememberViewSelection(initial) {
		t.Fatal("HTML editor did not enable shared history")
	}
	for i := range viewSelectionLimit + 20 {
		at := d.Editor.RuneCount()
		if err := d.ApplyPatches([]Patch{{Start: len(d.Text()), End: len(d.Text()), Text: "x"}}, text.Range{Start: at, End: at}, text.Range{Start: at + 1, End: at + 1}); err != nil {
			t.Fatal(err)
		}
		got, ok := d.ViewSelection()
		// The fixed Viva version invalidates its optional history producer at
		// native Undo trimming (256 units). View metadata must fail closed too.
		if i < 256 && (!ok || got.Head != i+1) || i >= 256 && ok || len(d.viewHistory.entries) > viewSelectionLimit {
			t.Fatalf("selection journal lost the current boundary or exceeded its bound: step=%d got=%+v ok=%v entries=%d", i, got, ok, len(d.viewHistory.entries))
		}
	}
	if got, ok := other.ViewSelection(); !ok || got != initial {
		t.Fatal("another document's history overwrote HTML metadata")
	}
}
