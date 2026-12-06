package main

import (
	"testing"

	"markstack/internal/markdownmedia"
)

func TestWritingGoalProgressAndPresets(t *testing.T) {
	if p := writingGoalProgress(500, 2000); p != 0.25 {
		t.Fatalf("got progress %v, want 0.25", p)
	}
	if p := writingGoalProgress(2500, 2000); p != 1 {
		t.Fatalf("got clamped progress %v, want 1", p)
	}
	state, driver := testDriver(t)
	state.newDocument()
	clickID(t, driver, statusStatsID)
	if !state.chrome.statsOpen {
		t.Fatal("expected stats popover to open")
	}
	clickID(t, driver, writingGoalChipIDs.At(2)) // 1000
	if state.preferences.WritingGoalWords != 1000 {
		t.Fatalf("WritingGoalWords = %d, want 1000", state.preferences.WritingGoalWords)
	}
}

func TestMediaManagerToggleSelectAllOrphans(t *testing.T) {
	state, _ := testDriver(t)
	state.media.manager.result = markdownmedia.AuditResult{
		Orphans: []markdownmedia.AuditedImage{
			{Relative: "assets/a.png"},
			{Relative: "assets/b.png"},
		},
	}
	state.media.toggleSelectAllOrphans()
	if len(state.media.manager.selected) != 2 || !state.media.allTrashableOrphansSelected() {
		t.Fatalf("expected both orphans selected, got %+v", state.media.manager.selected)
	}
	state.media.toggleSelectAllOrphans()
	if len(state.media.manager.selected) != 0 || state.media.allTrashableOrphansSelected() {
		t.Fatalf("expected deselected orphans, got %+v", state.media.manager.selected)
	}
}
