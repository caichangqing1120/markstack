package main

import (
	"testing"

	"markstack/internal/historydiff"
)

func TestHistoryReopeningSameSnapshotStartsWithoutSelection(t *testing.T) {
	state := newModel()
	defer state.shutdownBackground()
	h := &state.panels.localHistory
	open := func() {
		*h = localHistoryModal{open: true, filePath: "note.md", previewID: "same", previewDoc: "word", showFull: true, previewLines: []string{"word"}}
	}
	open()
	h.selection.Begin(historydiff.Point{})
	h.selection.Move(historydiff.Point{Offset: 4})
	h.selection.End()
	if h.selectedText() != "word" {
		t.Fatal("test selection unavailable")
	}
	state.closeLocalHistory()
	open()
	if text := h.selectedText(); text != "" {
		t.Fatalf("previous selection was retained %q", text)
	}
}
