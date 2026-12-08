package session

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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
	entries, err := os.ReadDir(store.bucketDir(docPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			t.Fatalf("leftover temp file in snapshot bucket: %s", entry.Name())
		}
		if runtime.GOOS != "windows" {
			info, err := entry.Info()
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("snapshot file %s perm=%v err=%v, want 0600", entry.Name(), info, err)
			}
		}
	}
}

func TestSnapshotStoreMigrateBucketMoveAndMerge(t *testing.T) {
	store := SnapshotStore{Dir: t.TempDir()}
	ws := t.TempDir()
	oldPath := filepath.Join(ws, "note.md")
	newPath := filepath.Join(ws, "Note.md")

	// Missing source and same-path migrations are safe no-ops.
	if err := store.MigrateBucket(oldPath, newPath); err != nil {
		t.Fatalf("missing bucket migrate: %v", err)
	}
	if err := store.MigrateBucket(oldPath, oldPath); err != nil {
		t.Fatalf("same-path migrate: %v", err)
	}

	e1, err := store.Record(oldPath, []byte("# first\n"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	e2, err := store.Record(oldPath, []byte("# second\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MigrateBucket(oldPath, newPath); err != nil {
		t.Fatalf("MigrateBucket rename failed: %v", err)
	}
	if got := store.List(oldPath); len(got) != 0 {
		t.Fatalf("old bucket still has %d entries", len(got))
	}
	migrated := store.List(newPath)
	if len(migrated) != 2 || migrated[0].ID != e2.ID || migrated[1].ID != e1.ID {
		t.Fatalf("migrated entries = %+v", migrated)
	}
	if data, err := store.Load(newPath, e1.ID); err != nil || string(data) != "# first\n" {
		t.Fatalf("loaded migrated snapshot = %q, err = %v", data, err)
	}

	// Merging into an already-populated destination bucket preserves both sets up to maxSnapshotsPerFile.
	otherPath := filepath.Join(ws, "other.md")
	for i := range maxSnapshotsPerFile {
		time.Sleep(time.Millisecond)
		if _, err := store.Record(otherPath, []byte("# other-"+string(rune('a'+i))+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.MigrateBucket(otherPath, newPath); err != nil {
		t.Fatalf("MigrateBucket merge failed: %v", err)
	}
	if got := store.List(oldPath); len(got) != 0 {
		t.Fatalf("old bucket not empty: %d", len(got))
	}
	if got := store.List(otherPath); len(got) != 0 {
		t.Fatalf("merged source bucket still has %d entries", len(got))
	}
	merged := store.List(newPath)
	if len(merged) != maxSnapshotsPerFile {
		t.Fatalf("merged bucket len = %d, want capped %d", len(merged), maxSnapshotsPerFile)
	}
}
