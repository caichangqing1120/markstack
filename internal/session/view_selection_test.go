package session

import (
	"strings"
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
		// A retained consumer keeps metadata through native prefix retirement.
		if !ok || got.Head != i+1 || len(d.viewHistory.entries) > viewSelectionLimit {
			t.Fatalf("selection journal lost the current boundary or exceeded its bound: step=%d got=%+v ok=%v entries=%d", i, got, ok, len(d.viewHistory.entries))
		}
	}
	if got, ok := other.ViewSelection(); !ok || got != initial {
		t.Fatal("another document's history overwrote HTML metadata")
	}
}

func TestViewSelectionFingerprintFollowsTypingAndBranch(t *testing.T) {
	d := New().Current()
	remember := func() {
		t.Helper()
		d.RememberViewTarget(ViewTarget{Selection: editing.TextSelection(0, 0), Index: 2}, false)
		want := viewSourceHash(d.Text())
		if d.syncViewHistory() && (d.viewHistory.hashCursor != d.viewHistory.cursor || d.viewHistory.sourceHash != want) {
			t.Fatal("view fingerprint does not describe the current history frame")
		}
		for _, entry := range d.viewHistory.entries {
			if entry.source == want && entry.redo != nil && entry.redo.Index == 2 {
				return
			}
		}
		t.Fatal("no view target stored for the current text")
	}
	remember()
	for _, value := range []string{"a", "b", "中"} {
		d.Editor.Insert(value)
		remember()
	}
	d.Editor.SetMarkedText("pin", text.Range{})
	if _, ok := d.ViewTarget(false); ok {
		t.Fatal("preedit changed the committed target")
	}
	d.Editor.CancelComposition()
	remember()
	if !d.Editor.Undo() {
		t.Fatal("missing undo")
	}
	remember()
	d.Editor.Insert("xy文")
	remember()
	d.ResetCleanContent("replacement.md", "st字")
	remember()
}

func TestViewTargetKeepsBothSidesOfBoundary(t *testing.T) {
	d := New().Current()
	before := ViewTarget{Selection: editing.TextSelection(0, 0), Index: 0, Cell: -1, Virtual: &VirtualSelection{Kind: "paragraph"}, BackspaceUndo: true}
	d.RememberViewTarget(before, true)
	if err := d.ApplyPatches([]Patch{{Text: "abc"}}, text.Range{}, text.Range{Start: 3, End: 3}); err != nil {
		t.Fatal(err)
	}
	after := ViewTarget{Selection: editing.TextSelection(3, 3), Index: 1, Cell: -1, InputSelection: text.Range{Start: 3, End: 3}}
	d.RememberViewTarget(after, false)
	navigated := after
	navigated.Index = 4
	d.RememberViewTarget(navigated, true)
	if err := d.ApplyPatches([]Patch{{Start: 3, End: 3, Text: "def"}}, text.Range{Start: 3, End: 3}, text.Range{Start: 6, End: 6}); err != nil {
		t.Fatal(err)
	}
	d.Editor.Undo()
	if got, ok := d.ViewTarget(true); !ok || got.Index != 4 {
		t.Fatalf("undo lost before target: %+v %v", got, ok)
	}
	d.Editor.Undo()
	d.Editor.Redo()
	if got, ok := d.ViewTarget(false); !ok || got.Index != 1 {
		t.Fatalf("redo was overwritten by navigation: %+v %v", got, ok)
	}
	d.Editor.ClearHistory()
	if _, ok := d.ViewTarget(false); ok {
		t.Fatal("cleared native history retained view target")
	}
}

func TestTypingPatchNativeGroupSurvivesViewCapacity(t *testing.T) {
	d := New().Current()
	for i := range 1100 {
		before := ViewTarget{Selection: editing.TextSelection(i, i), Index: 0, Cell: -1, Virtual: &VirtualSelection{Kind: "paragraph", End: i}}
		d.RememberViewTarget(before, true)
		if err := d.ApplyTypingPatch(Patch{Start: i, End: i, Text: "x"}); err != nil {
			t.Fatal(err)
		}
		after := before
		after.Selection = editing.TextSelection(i+1, i+1)
		d.RememberViewTarget(after, false)
	}
	if !d.Editor.Undo() || d.Text() != "" || d.Editor.CanUndo() {
		t.Fatal("view capacity split a native typing unit")
	}
	if !d.Editor.Redo() || len(d.Text()) != 1100 {
		t.Fatal("native group redo lost characters")
	}
	if len(d.viewHistory.entries) > viewSelectionLimit {
		t.Fatal("unbounded metadata")
	}
}

func TestViewTargetEditorIdentityAndAmbiguousFingerprint(t *testing.T) {
	d := New().Current()
	if err := d.ApplyPatches([]Patch{{Text: "abc"}}, text.Range{}, text.Range{Start: 3, End: 3}); err != nil {
		t.Fatal(err)
	}
	d.RememberViewTarget(ViewTarget{Selection: editing.TextSelection(3, 3), Index: 9, Cell: -1}, false)
	d.Editor = text.NewEditor("abc")
	if _, ok := d.ViewTarget(false); ok {
		t.Fatal("replacement editor inherited a prior view")
	}
	if err := d.ApplyPatches([]Patch{{Start: 3, End: 3, Text: "X"}}, text.Range{Start: 3, End: 3}, text.Range{Start: 4, End: 4}); err != nil {
		t.Fatal(err)
	}
	d.Editor.Undo()
	if _, ok := d.ViewTarget(false); ok {
		t.Fatal("new source history resurrected an old editor's target")
	}
}

func TestViewTargetRejectsSameBytesFromDifferentNativeSelection(t *testing.T) {
	d := New().Current()
	if err := d.ApplyPatches([]Patch{{Text: "abc"}}, text.Range{}, text.Range{Start: 3, End: 3}); err != nil {
		t.Fatal(err)
	}
	target := ViewTarget{Selection: editing.TextSelection(1, 1), Index: 7, Cell: -1}
	d.RememberViewTarget(target, true)
	if err := d.ApplyPatches([]Patch{{Start: 1, End: 1, Text: "Q"}}, text.Range{Start: 1, End: 1}, text.Range{Start: 2, End: 2}); err != nil {
		t.Fatal(err)
	}
	d.Editor.Undo()
	if got, ok := d.ViewTarget(true); !ok || got.Index != 7 {
		t.Fatal("lost the proven UI before target")
	}
	// Source mode creates another branch and returns to identical bytes with a
	// different directed native selection. Old view coordinates cannot prove it.
	d.Editor.SetSelection(text.Range{Start: 0, End: 1})
	d.Editor.Insert("X")
	d.Editor.Undo()
	if d.Text() != "abc" {
		t.Fatal("bad branch fixture")
	}
	if got, ok := d.ViewTarget(true); ok {
		t.Fatalf("same bytes revived stale view selection: %+v", got)
	}
}

func TestViewTargetBlankSuffixUsesSourceCoordinates(t *testing.T) {
	d := New().Current()
	body := strings.Repeat("\n", 1<<20)
	d.Replace(body)
	before := ViewTarget{Selection: editing.TextSelection(0, 0), Index: 0, Cell: -1, Virtual: &VirtualSelection{Kind: "paragraph", End: len(body), SuffixBytes: len(body)}}
	d.RememberViewTarget(before, true)
	if err := d.ApplyTypingPatch(Patch{Text: "文"}); err != nil {
		t.Fatal(err)
	}
	if !d.Editor.Undo() || d.Text() != body {
		t.Fatal("large blank source did not undo exactly")
	}
	got, ok := d.ViewTarget(true)
	if !ok || got.Virtual == nil || got.Virtual.SuffixBytes != len(body) || got.Virtual.End != len(body) {
		t.Fatal("blank-slot source coordinates were lost")
	}
}
