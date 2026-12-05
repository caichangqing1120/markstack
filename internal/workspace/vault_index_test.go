package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVaultIndexIncrementalCacheHitsAndUpdates(t *testing.T) {
	root := t.TempDir()
	noteA := filepath.Join(root, "alpha.md")
	noteB := filepath.Join(root, "beta.md")
	if err := os.WriteFile(noteA, []byte("# Alpha Architecture\n\nDistributed consensus Raft log replication.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noteB, []byte("# Beta Storage\n\nB-Tree page cache and WAL recovery.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Cold run: populates .markstack/cache/index-v1.json
	res1, err := RetrieveRelevantNotes(context.Background(), root, "Raft consensus replication", "", 3)
	if err != nil || len(res1) == 0 || filepath.Base(res1[0].Path) != "alpha.md" {
		t.Fatalf("cold RetrieveRelevantNotes = %+v, err=%v", res1, err)
	}
	st1 := InspectVaultIndex(root)
	if !st1.DiskBacked || st1.CachedNotes != 2 || st1.LastMisses != 2 || st1.LastHits != 0 {
		t.Fatalf("unexpected cold index stats: %+v", st1)
	}

	// Warm run: 100% cache hits
	res2, err := RetrieveRelevantNotes(context.Background(), root, "WAL recovery B-Tree", "", 3)
	if err != nil || len(res2) == 0 || filepath.Base(res2[0].Path) != "beta.md" {
		t.Fatalf("warm RetrieveRelevantNotes = %+v, err=%v", res2, err)
	}
	st2 := InspectVaultIndex(root)
	if st2.LastHits != 2 || st2.LastMisses != 0 {
		t.Fatalf("expected 2 cache hits and 0 misses on warm query, got %+v", st2)
	}

	// Touch 1 file: incremental 1 hit + 1 miss
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(noteB, []byte("# Beta Storage v2\n\nLSM compaction and bloom filter.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(noteB, future, future)

	res3, err := RetrieveRelevantNotes(context.Background(), root, "LSM bloom filter", "", 3)
	if err != nil || len(res3) == 0 || filepath.Base(res3[0].Path) != "beta.md" {
		t.Fatalf("incremental RetrieveRelevantNotes = %+v, err=%v", res3, err)
	}
	st3 := InspectVaultIndex(root)
	if st3.LastHits != 1 || st3.LastMisses != 1 {
		t.Fatalf("expected 1 hit + 1 miss after single file edit, got %+v", st3)
	}
}
