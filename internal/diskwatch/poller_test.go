package diskwatch

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"markstack/internal/workspace"
)

func writeFileAtomic(t *testing.T, path string, data []byte) {
	t.Helper()
	tmp, err := os.CreateTemp(filepath.Dir(path), ".atomic-*")
	if err != nil {
		t.Fatal(err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		t.Fatal(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		t.Fatal(err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		t.Fatal(err)
	}
}

func TestPollerIdleZeroWake100Cycles(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "idle.md")
	if err := os.WriteFile(p, []byte("# Idle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	baseline := workspace.ReadDiskRevision(p)

	var reads atomic.Int64
	var wakes atomic.Int64
	poller := NewPoller(Config{
		Interval:        time.Millisecond,
		WatcherInterval: 5 * time.Millisecond,
		ReadRevision: func(path string) workspace.DiskRevision {
			reads.Add(1)
			return workspace.ReadDiskRevision(path)
		},
		OnChange: func(ctx context.Context, changed []Observation) {
			wakes.Add(1)
		},
	})
	t.Cleanup(poller.Stop)

	poller.Sync([]Target{{DocID: 1, Path: p, Baseline: baseline}}, false)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if poller.Stats().PollCycles >= 100 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	stats := poller.Stats()
	if stats.PollCycles < 100 {
		t.Fatalf("expected >= 100 poll cycles, got %d", stats.PollCycles)
	}
	if reads.Load() < 100 {
		t.Fatalf("expected >= 100 background reads, got %d", reads.Load())
	}
	if wakes.Load() != 0 || stats.ChangeCallbacks != 0 {
		t.Fatalf("idle poller woke UI: wakes=%d callbacks=%d", wakes.Load(), stats.ChangeCallbacks)
	}
}

func TestPollerNotifiesOnceOnExternalChangeAndPreservesObservedAcrossSync(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "note.md")
	if err := os.WriteFile(p, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := workspace.ReadDiskRevision(p)

	// Observe only completed replacements. A background tick racing a rename
	// can see a transient file identity on Windows. Exercise the same callback
	// path explicitly so every Sync is followed by a known poll.
	var batches [][]Observation
	poller := NewPoller(Config{
		Interval: time.Hour,
		OnChange: func(_ context.Context, changed []Observation) {
			batches = append(batches, changed)
		},
	})
	t.Cleanup(poller.Stop)
	poll := func() { poller.pollOnce(t.Context()) }
	target := Target{DocID: 7, Path: p, Baseline: base}
	poller.Sync([]Target{target}, false)
	poll()
	if len(batches) != 0 {
		t.Fatalf("unexpected idle callback before edit: %d", len(batches))
	}

	writeFileAtomic(t, p, []byte("v2-longer"))
	v2Rev := workspace.ReadDiskRevision(p)
	poll()
	if len(batches) != 1 || len(batches[0]) != 1 {
		t.Fatalf("expected exactly one observation, got %+v", batches)
	}
	obs := batches[0][0]
	if obs.DocID != 7 || obs.Path != p || !obs.Baseline.Same(base) || !obs.Observed.Same(v2Rev) || obs.Observed.Same(base) {
		t.Fatalf("unexpected observation: %+v", obs)
	}
	poller.RecordObserved(7, p, base, obs.Observed)
	for range 10 {
		poller.Sync([]Target{target}, false)
		poll()
	}
	if len(batches) != 1 {
		t.Fatalf("expected exactly 1 callback after repeated Sync, got %d", len(batches))
	}

	target.Baseline = v2Rev
	poller.Sync([]Target{target}, false)
	poll()
	if len(batches) != 1 {
		t.Fatal("updating the baseline triggered a change")
	}
	writeFileAtomic(t, p, []byte("v3-even-longer"))
	poll()
	poll()
	if len(batches) != 2 || len(batches[1]) != 1 {
		t.Fatalf("expected one more observation, got %+v", batches)
	}
	obs = batches[1][0]
	if obs.DocID != 7 || obs.Path != p || !obs.Baseline.Same(v2Rev) || !obs.Observed.Same(workspace.ReadDiskRevision(p)) || obs.Observed.Same(v2Rev) {
		t.Fatalf("unexpected second observation: %+v", obs)
	}
}

func TestPollerRecordObservedSuppressesDuplicateCallback(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sync.md")
	if err := os.WriteFile(p, []byte("initial"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := workspace.ReadDiskRevision(p)

	// Hold the first background read until RecordObserved has completed.
	// A valid notification before that call would not be a duplicate.
	ready := make(chan struct{})
	release := sync.OnceFunc(func() { close(ready) })
	defer release()
	read := make(chan struct{}, 1)
	var callbacks atomic.Int64
	poller := NewPoller(Config{
		Interval: 2 * time.Millisecond,
		ReadRevision: func(name string) workspace.DiskRevision {
			<-ready
			rev := workspace.ReadDiskRevision(name)
			select {
			case read <- struct{}{}:
			default:
			}
			return rev
		},
		OnChange: func(ctx context.Context, changed []Observation) {
			callbacks.Add(1)
		},
	})
	t.Cleanup(poller.Stop)

	poller.Sync([]Target{{DocID: 3, Path: p, Baseline: base}}, false)
	if err := os.WriteFile(p, []byte("external-edit-conflict"), 0o600); err != nil {
		t.Fatal(err)
	}
	obs := workspace.ReadDiskRevision(p)
	poller.RecordObserved(3, p, base, obs)
	release()
	select {
	case <-read:
	case <-time.After(3 * time.Second):
		t.Fatal("background poll did not run")
	}
	// PollNow waits for the background read and callback to finish.

	if changed := poller.PollNow(); len(changed) != 0 {
		t.Fatalf("PollNow returned duplicate change after RecordObserved: %+v", changed)
	}
	poller.Stop()
	if callbacks.Load() != 0 {
		t.Fatalf("background poller emitted duplicate callback after RecordObserved: %d", callbacks.Load())
	}
}

func TestPollerTreeFallbackSeedsSilentlyAndNotifiesOnChange(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}

	treeChangedCh := make(chan uint64, 4)
	var treeCallbacks atomic.Int64
	poller := NewPoller(Config{
		Interval:          3 * time.Millisecond,
		WatcherInterval:   50 * time.Millisecond,
		ComputeTreeDigest: ComputeTreeDigest,
		OnTreeChange: func(ctx context.Context, root string, digest uint64) {
			treeCallbacks.Add(1)
			treeChangedCh <- digest
		},
	})
	t.Cleanup(poller.Stop)

	poller.SyncTreeFallback(dir, true)

	// Wait for seed + several idle cycles; no tree callback should fire.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && poller.Stats().PollCycles < 5 {
		time.Sleep(5 * time.Millisecond)
	}
	if treeCallbacks.Load() != 0 {
		t.Fatalf("initial tree seed triggered %d callbacks, want 0", treeCallbacks.Load())
	}

	// Add a file atomically -> triggers exactly one tree callback.
	writeFileAtomic(t, filepath.Join(dir, "b.md"), []byte("b"))
	select {
	case <-treeChangedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tree digest change callback")
	}

	time.Sleep(25 * time.Millisecond)
	if got := treeCallbacks.Load(); got != 1 {
		t.Fatalf("expected 1 tree callback after single file creation, got %d", got)
	}
}

func TestPollerStopGracefulExitAndConcurrentRaceSafety(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "race.md")
	if err := os.WriteFile(p, []byte("start"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := workspace.ReadDiskRevision(p)

	beforeG := runtime.NumGoroutine()

	for round := range 5 {
		poller := NewPoller(Config{
			Interval:        time.Millisecond,
			WatcherInterval: 3 * time.Millisecond,
			OnChange: func(ctx context.Context, changed []Observation) {
				// Simulate quick async enqueue checking ctx.
				_ = ctx.Err()
			},
		})

		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			for i := range 40 {
				poller.Sync([]Target{{DocID: 1, Path: p, Baseline: base}}, i%2 == 0)
			}
		}()
		go func() {
			defer wg.Done()
			for range 20 {
				_ = poller.PollNow()
			}
		}()
		go func() {
			defer wg.Done()
			for range 20 {
				poller.RecordObserved(1, p, base, base)
			}
		}()
		wg.Wait()

		stopDone := make(chan struct{})
		go func() {
			poller.Stop()
			poller.Stop() // idempotent
			close(stopDone)
		}()
		select {
		case <-stopDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("round %d: Stop() hung", round)
		}
	}

	// Give runtime a moment to reap finished goroutines.
	time.Sleep(20 * time.Millisecond)
	afterG := runtime.NumGoroutine()
	if afterG > beforeG+2 {
		t.Fatalf("goroutine leak suspected: before=%d after=%d", beforeG, afterG)
	}
}

func TestComputeTreeDigestSkipsHiddenAndNodeModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte("# Hi"), 0o600); err != nil {
		t.Fatal(err)
	}

	d1, err := ComputeTreeDigest(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	// Changes inside .git and node_modules must not perturb the digest.
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "node_modules", "pkg", "index.js"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	d2, err := ComputeTreeDigest(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 {
		t.Fatalf("hidden/ignored dirs changed digest: %d != %d", d1, d2)
	}

	// Visible file change must alter digest.
	if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte("# Hi updated"), 0o600); err != nil {
		t.Fatal(err)
	}
	d3, err := ComputeTreeDigest(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if d3 == d1 {
		t.Fatal("visible file update did not change digest")
	}

	// Canceled context returns context.Canceled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ComputeTreeDigest(ctx, dir); err == nil {
		t.Fatal("expected error for canceled context")
	}
}
