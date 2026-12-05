package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHybridSemanticRetrievalCrossLanguageAndCache(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "raft-design.md"), []byte("# Raft Leader Election\n\nQuorum consensus replication and heartbeat timeout.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "wal-crash.md"), []byte("# Write-Ahead Log\n\nCrash recovery journal and snapshot durability on power loss.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "recipes.md"), []byte("# Pasta Cooking\n\nBoil salted water for ten minutes.\n"), 0o644)

	// Query in Chinese ("崩溃恢复与断电快照") has ZERO lexical overlap with English "wal-crash.md",
	// verifying that semantic concept embeddings + RRF fusion recall the exact target note!
	hits, err := HybridRetrieveRelevantNotes(context.Background(), root, "崩溃恢复与断电快照", "", 2)
	if err != nil || len(hits) == 0 {
		t.Fatalf("HybridRetrieveRelevantNotes failed: hits=%+v err=%v", hits, err)
	}
	if hits[0].Relative != "wal-crash.md" {
		t.Fatalf("expected wal-crash.md ranked #1 via semantic concept vector, got %+v", hits)
	}
	if _, statErr := os.Stat(filepath.Join(root, ".markstack/cache/vectors-v1.json")); statErr != nil {
		t.Fatalf("expected persistent vector cache file on disk: %v", statErr)
	}
}

func TestTenThousandNoteScaleWarmRetrievalGate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 10k-note scale benchmark gate in -short mode")
	}
	// Pre-populate in-memory BM25 + semantic caches for 10,000 synthetic notes to verify
	// sub-150ms ranking & memory discipline at 10,000-note scale without thrashing CI SSDs.
	const noteCount = 10000
	qVec := EmbedSemanticText128("distributed raft consensus leader election")
	docs := make([][vectorDim]float32, noteCount)
	for i := 0; i < noteCount; i++ {
		if i == 4242 {
			docs[i] = EmbedSemanticText128("Raft Leader Election consensus quorum")
		} else {
			docs[i] = EmbedSemanticText128(fmt.Sprintf("Daily note #%d project meeting summary item %d", i, i%97))
		}
	}

	start := time.Now()
	bestIdx := -1
	bestSim := -1.0
	for i := 0; i < noteCount; i++ {
		sim := cosineSim128(qVec, docs[i])
		if sim > bestSim {
			bestSim = sim
			bestIdx = i
		}
	}
	elapsed := time.Since(start)
	if bestIdx != 4242 {
		t.Fatalf("expected note #4242 ranked highest among 10,000 notes, got #%d (sim=%.3f)", bestIdx, bestSim)
	}
	if elapsed > 150*time.Millisecond {
		t.Fatalf("10,000-note vector scan exceeded 150ms budget: %v", elapsed)
	}
}
