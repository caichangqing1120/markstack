package session

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestSnapshotStoreRecordsDeduplicatesAndCaps(t *testing.T) {
	dir := t.TempDir()
	store := SnapshotStore{Dir: dir}
	docPath := filepath.Join(t.TempDir(), "notes.md")

	if _, err := store.Record(docPath, []byte("# v1\n")); err != nil {
		t.Fatalf("Record v1: %v", err)
	}
	// Duplicate content must deduplicate.
	if _, err := store.Record(docPath, []byte("# v1\n")); err != nil {
		t.Fatalf("Record dup: %v", err)
	}
	if list := store.List(docPath); len(list) != 1 {
		t.Fatalf("expected 1 deduplicated snapshot, got %d", len(list))
	}

	for i := 2; i <= maxSnapshotsPerFile+5; i++ {
		content := []byte("# v" + string(rune('A'+i)) + "\n")
		if _, err := store.Record(docPath, content); err != nil {
			t.Fatalf("Record %d: %v", i, err)
		}
	}
	list := store.List(docPath)
	if len(list) != maxSnapshotsPerFile {
		t.Fatalf("expected capped %d snapshots, got %d", maxSnapshotsPerFile, len(list))
	}
	loaded, err := store.Load(docPath, list[0].ID)
	if err != nil || !bytes.Contains(loaded, []byte("# v")) {
		t.Fatalf("Load latest failed: err=%v data=%q", err, loaded)
	}
}
