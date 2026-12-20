package workspace

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestH61VaultDaemonDelayedDocFreqAndIncrementalCOW(t *testing.T) {
	root := t.TempDir()
	const noteCount = 2000
	for i := range noteCount {
		dir := filepath.Join(root, fmt.Sprintf("d%02d", i/100))
		if i%100 == 0 {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		p := filepath.Join(dir, fmt.Sprintf("note-%04d.md", i))
		body := fmt.Sprintf("# Note %04d\n\ncommon_token shard_%02d unique_%04d\n", i, i%20, i)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var sawTransitional atomic.Bool
	var transitionalHadDocFreq atomic.Bool

	d := &VaultDaemon{
		root:                    root,
		notes:                   make(map[string]*VaultNoteEntry),
		docFreq:                 make(map[string]int),
		dirtySet:                make(map[string]struct{}, 32),
		dirtySignal:             make(chan struct{}, 1),
		readyCh:                 make(chan struct{}),
		publishIntervalOverride: time.Millisecond,
		opts: VaultIndexOptions{
			DisableWatcher: true,
			BatchSize:      64,
		},
	}
	d.opts.OnUpdate = func() {
		snap := d.Snapshot()
		if snap != nil && !snap.Ready {
			sawTransitional.Store(true)
			if snap.DocFreq != nil {
				transitionalHadDocFreq.Store(true)
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	d.snap.Store(&VaultSnapshot{Notes: map[string]*VaultNoteEntry{}, DocFreq: nil, AvgChunkLen: 1})
	d.wg.Add(1)
	go d.backgroundLoop(ctx)
	defer d.Close()

	waitCtx, waitCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer waitCancel()
	if err := d.WaitReady(waitCtx); err != nil {
		t.Fatalf("WaitReady failed: %v", err)
	}

	if transitionalHadDocFreq.Load() {
		t.Fatal("transitional !Ready snapshot exposed non-nil DocFreq during initial scan")
	}
	if clones := d.docFreqClones.Load(); clones > 1 {
		t.Fatalf("initial 2,000-note scan cloned docFreq %d times, want <= 1", clones)
	}

	snap := d.Snapshot()
	if snap == nil || !snap.Ready {
		t.Fatalf("expected Ready snapshot after initial scan, got %+v", snap)
	}
	if len(snap.Notes) != noteCount || len(snap.SortedRels) != noteCount {
		t.Fatalf("indexed notes=%d sortedRels=%d, want %d", len(snap.Notes), len(snap.SortedRels), noteCount)
	}
	if snap.DocFreq["common_token"] != noteCount {
		t.Fatalf("DocFreq[common_token] = %d, want %d", snap.DocFreq["common_token"], noteCount)
	}

	// Verify BM25 retrieval matches a fresh full corpus rebuild.
	ref := &VaultDaemon{notes: maps.Clone(snap.Notes)}
	ref.rebuildCorpusStatsLocked()
	refSnap := ref.Snapshot()
	if !maps.Equal(snap.DocFreq, refSnap.DocFreq) {
		t.Fatalf("final DocFreq mismatch vs full rebuild: got %d entries, want %d", len(snap.DocFreq), len(refSnap.DocFreq))
	}
	gotBM25 := snap.SearchSectionsBM25("unique_1234", "", 5)
	wantBM25 := refSnap.SearchSectionsBM25("unique_1234", "", 5)
	if len(gotBM25) == 0 || len(gotBM25) != len(wantBM25) || gotBM25[0].Relative != wantBM25[0].Relative {
		t.Fatalf("BM25 mismatch: got=%+v want=%+v", gotBM25, wantBM25)
	}

	// Modify a note without changing its section token set: docFreq must NOT be cloned.
	clonesBeforeNoTokenChange := d.docFreqClones.Load()
	targetRel := "d00/note-0001.md"
	targetAbs := filepath.Join(root, filepath.FromSlash(targetRel))
	oldEntry := snap.Notes[targetRel]
	if oldEntry == nil {
		t.Fatalf("missing %s in snapshot", targetRel)
	}
	// Repeat existing tokens and add punctuation only (same section token keys).
	noNewTokenBody := "# Note 0001\n\ncommon_token, common_token! shard_01 unique_0001.\n"
	if err := os.WriteFile(targetAbs, []byte(noNewTokenBody), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(targetAbs, future, future); err != nil {
		t.Fatal(err)
	}
	d.MarkDirty(targetRel)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur := d.Snapshot().Notes[targetRel]
		if cur != nil && cur.Size == int64(len(noNewTokenBody)) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if cur := d.Snapshot().Notes[targetRel]; cur == nil || cur.Size != int64(len(noNewTokenBody)) {
		t.Fatalf("expected updated note size %d, got %+v", len(noNewTokenBody), cur)
	}
	if clonesAfter := d.docFreqClones.Load(); clonesAfter != clonesBeforeNoTokenChange {
		t.Fatalf("modifying note with unchanged section tokens cloned docFreq: before=%d after=%d", clonesBeforeNoTokenChange, clonesAfter)
	}

	// Burst-modify 6 files with new tokens inside the 120ms debounce window:
	// changes must coalesce into fewer clones than individual edits, and prior snapshot must remain immutable.
	oldSnap := d.Snapshot()
	oldSnapDF := oldSnap.DocFreq["burst_new_tok_0"]
	clonesBeforeBurst := d.docFreqClones.Load()
	future2 := time.Now().Add(4 * time.Second)
	for i := range 6 {
		rel := fmt.Sprintf("d00/note-%04d.md", 10+i)
		abs := filepath.Join(root, filepath.FromSlash(rel))
		body := fmt.Sprintf("# Note %04d\n\ncommon_token burst_new_tok_%d\n", 10+i, i)
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(abs, future2, future2)
		d.MarkDirty(rel)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if d.Snapshot().DocFreq["burst_new_tok_5"] == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if d.Snapshot().DocFreq["burst_new_tok_5"] != 1 {
		t.Fatalf("burst token update not reflected in DocFreq")
	}
	if oldSnap.DocFreq["burst_new_tok_0"] != oldSnapDF {
		t.Fatalf("previous snapshot DocFreq was mutated in place")
	}
	if deltaClones := d.docFreqClones.Load() - clonesBeforeBurst; deltaClones > 2 {
		t.Fatalf("120ms debounce failed to coalesce 6 burst edits: docFreq clones delta=%d, want <= 2", deltaClones)
	}
}

func TestBuildVaultGraphContextSnapshotReuseAndCancel(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"hub.md":   "---\ntags: [arch]\n---\n# Hub\n\nLinks [[alpha]] and [Beta](beta.md).\n",
		"alpha.md": "# Alpha\n\nLinks [[hub]].\n",
		"beta.md":  "---\ntags: [arch]\n---\n# Beta\n",
		"alone.md": "# Alone\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Pre-canceled context returns context.Canceled immediately.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BuildVaultGraphContext(canceledCtx, root, "", 0, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled BuildVaultGraphContext err = %v, want context.Canceled", err)
	}

	// Disk graph baseline before starting VaultDaemon.
	diskGraph, err := BuildVaultGraphContext(context.Background(), root, filepath.Join(root, "hub.md"), 0, true)
	if err != nil {
		t.Fatalf("disk BuildVaultGraphContext: %v", err)
	}

	// Start VaultDaemon and verify BuildVaultGraphContext consumes the ready snapshot with zero additional FS calls.
	daemon, err := AcquireVaultDaemon(root)
	if err != nil {
		t.Fatalf("AcquireVaultDaemon: %v", err)
	}
	defer ReleaseVaultDaemon(root)
	if err := daemon.WaitReady(context.Background()); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}

	w0, s0, r0 := daemon.FSCallCounts()
	snapGraph, err := BuildVaultGraphContext(context.Background(), root, filepath.Join(root, "hub.md"), 0, true)
	if err != nil {
		t.Fatalf("snapshot BuildVaultGraphContext: %v", err)
	}
	w1, s1, r1 := daemon.FSCallCounts()
	if w1 != w0 || s1 != s0 || r1 != r0 {
		t.Fatalf("snapshot graph build triggered daemon FS calls: (%d,%d,%d) -> (%d,%d,%d)", w0, s0, r0, w1, s1, r1)
	}
	if len(snapGraph.Nodes) != len(diskGraph.Nodes) || len(snapGraph.Edges) != len(diskGraph.Edges) || snapGraph.OrphanCount != diskGraph.OrphanCount {
		t.Fatalf("snapshot graph mismatch vs disk: snap=(%d nodes,%d edges,%d orphans) disk=(%d,%d,%d)",
			len(snapGraph.Nodes), len(snapGraph.Edges), snapGraph.OrphanCount,
			len(diskGraph.Nodes), len(diskGraph.Edges), diskGraph.OrphanCount)
	}
}

func TestBacklinksUsesVaultDaemonSnapshotForLinksAndWikiLinks(t *testing.T) {
	root := t.TempDir()
	target := referenceFixture(t, root, "docs/target.md", "# Target\n")
	referenceFixture(t, root, "notes/inline.md", "See [Target](../docs/target.md) and [[target]].\n")
	referenceFixture(t, root, "notes/ref.md", "Ref [T][r]\n\n[r]: <../docs/target.md>\n")
	referenceFixture(t, root, "notes/plain.md", "# Plain note with no links at all\n")

	want, wantInc, err := Backlinks(context.Background(), root, target)
	if err != nil || wantInc || len(want) != 3 {
		t.Fatalf("disk Backlinks = %+v inc=%v err=%v", want, wantInc, err)
	}

	daemon, err := AcquireVaultDaemon(root)
	if err != nil {
		t.Fatalf("AcquireVaultDaemon: %v", err)
	}
	defer ReleaseVaultDaemon(root)
	if err := daemon.WaitReady(context.Background()); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}

	got, gotInc, err := Backlinks(context.Background(), root, target)
	if err != nil || gotInc || len(got) != len(want) {
		t.Fatalf("snapshot Backlinks = %+v inc=%v err=%v; want %+v", got, gotInc, err, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("backlink[%d] mismatch:\n got: %+v\nwant: %+v", i, got[i], want[i])
		}
	}
}
