//go:build litheplugin && cgo

package main

import (
	"testing"

	"markstack/internal/editorhost/protocol"
)

func TestFormulaPointerPreservesGeometryUntilRelease(t *testing.T) {
	const value = "$x^2$"
	line := richLine{
		block: protocol.Block{Text: value, Styles: []protocol.Style{{Kind: "math", Start: 1, End: 4}}},
		text:  value, focused: true, dragging: true, activeFormula: -1, caret: 4,
	}
	if got := line.editingFormula(); got != -1 {
		t.Fatalf("unfolded before release at %d", got)
	}
	line.dragging = false
	if got := line.editingFormula(); got != 1 {
		t.Fatalf("failed to unfold on release: %d", got)
	}
	line.dragging = true
	line.activeFormula = 1
	line.caret = 5
	if got := line.editingFormula(); got != 1 {
		t.Fatalf("collapsed during selection: %d", got)
	}
	line.dragging = false
	if got := line.editingFormula(); got != -1 {
		t.Fatalf("did not collapse on exit: %d", got)
	}
}
