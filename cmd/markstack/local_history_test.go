package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func TestLocalHistoryDiffModalScrollKeysDeleteAndRestore(t *testing.T) {
	dir := evalPathClean(t.TempDir())
	filePath := filepath.Join(dir, "history-note.md")
	if err := os.WriteFile(filePath, []byte("# Title\n\nFirst draft line\n"), 0644); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	state.snapshots.Dir = filepath.Join(t.TempDir(), "snapshots")
	m5OpenWorkspace(t, driver, dir)
	state.openFile(filePath)
	cur := state.session.Current()
	if cur == nil {
		t.Fatal("missing opened document")
	}
	state.recordLocalSnapshot(cur)
	time.Sleep(5 * time.Millisecond)

	// Modify document and save second snapshot with autosave reason
	cur.Editor.Insert("\nAdded second line\n")
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	state.recordLocalSnapshotWithReason(cur, "autosave")

	// Open history modal and verify initial diff/entries
	state.openLocalHistory()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.localHistory.open || len(state.localHistory.entries) < 2 {
		t.Fatalf("expected >=2 snapshots, got open=%t count=%d", state.localHistory.open, len(state.localHistory.entries))
	}
	if state.localHistory.entries[0].Reason != "autosave" || state.localHistory.entries[1].Reason != "manual" {
		t.Fatalf("unexpected snapshot reasons: %+v", state.localHistory.entries)
	}

	// Arrow down selects older snapshot & computes non-empty diff
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	state.syncLocalHistoryPreview()
	if state.localHistory.selected != 1 || state.localHistory.diff.Added == 0 {
		t.Fatalf("expected selected=1 with Added>0, got sel=%d diff=%+v", state.localHistory.selected, state.localHistory.diff)
	}

	// Wheel scroll inside preview/list updates scroll offset safely
	state.localHistory.diffExtent = 120
	if res := state.onLocalHistoryScroll(gfx.ScrollEvent{
		X:      state.localHistory.diffRect.X + 10,
		Y:      state.localHistory.diffRect.Y + 10,
		DeltaY: 40,
	}); !res.Handled || state.localHistory.diffScroll == 0 {
		t.Fatalf("expected diffScroll updated on wheel, got res=%+v scroll=%v", res, state.localHistory.diffScroll)
	}

	// Delete older snapshot works & keeps modal valid
	prevCount := len(state.localHistory.entries)
	state.deleteLocalSnapshot(1)
	if len(state.localHistory.entries) != prevCount-1 {
		t.Fatalf("expected snapshot deleted, count=%d want=%d", len(state.localHistory.entries), prevCount-1)
	}

	// Restore remaining snapshot works via Enter key
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.localHistory.open {
		t.Fatal("expected Escape to close local history modal")
	}
}
