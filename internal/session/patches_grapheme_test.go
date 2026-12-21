package session

import (
	"testing"

	"markstack/internal/editing"
)

func TestApplyTypingDeleteStaysWithinPatchForIndicConjunct(t *testing.T) {
	prefix := "块甲\n"
	conjunct := "\u0915\u094D\u0915X"
	suffix := "\n块乙\r\n"
	original := prefix + conjunct + suffix
	d := New().Current()
	d.Replace(original)
	d.Editor.ClearHistory()

	start := len(prefix)
	end := start + len("\u0915\u094D")
	// The patch removes only क and ्. The following क begins a new cluster
	// together with those code points, so it is not a single native grapheme.
	if err := d.ApplyTypingPatch(Patch{Start: start, End: end, Text: ""}, TypingDelete); err != nil {
		t.Fatal(err)
	}
	want := prefix + "\u0915X" + suffix
	if got := d.Text(); got != want {
		t.Fatalf("typing delete crossed patch range: got %q, want %q", got, want)
	}
	if got := d.Text()[:start]; got != prefix {
		t.Fatalf("bytes before patch changed: %q", got)
	}
	if got := d.Text()[len(prefix)+len("\u0915X"):]; got != suffix {
		t.Fatalf("bytes after patch changed: %q", got)
	}
	if !d.Editor.CanUndo() {
		t.Fatal("typing delete recorded no undo step")
	}
	d.Editor.Undo()
	if got := d.Text(); got != original {
		t.Fatalf("undo = %q, want %q", got, original)
	}
	d.Editor.Redo()
	if got := d.Text(); got != want {
		t.Fatalf("redo = %q, want %q", got, want)
	}
}

func TestValidateAcceptsIndicConjunctClusterBoundaries(t *testing.T) {
	source := "\u0915\u094D\u0915X"
	if err := editing.TextSelection(0, len("\u0915\u094D\u0915")).Validate(source); err != nil {
		t.Fatalf("cluster boundary rejected: %v", err)
	}
	if err := editing.TextSelection(0, len("\u0915\u094D")).Validate(source); err == nil {
		t.Fatal("selection inside Indic conjunct cluster accepted")
	}
}
