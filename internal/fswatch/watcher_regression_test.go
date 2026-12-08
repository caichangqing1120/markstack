package fswatch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShouldSkipDirCaseInsensitiveCompleteList(t *testing.T) {
	dirs := []string{
		"node_modules", "vendor", "dist", "build", "target", "coverage", "out",
		"__pycache__", "venv", "pods", "deriveddata", "_build", "bower_components",
	}
	for _, d := range dirs {
		for _, v := range []string{d, strings.ToUpper(d), strings.ToUpper(d[:1]) + d[1:]} {
			if !ShouldSkipDir(v) {
				t.Errorf("fswatch.ShouldSkipDir(%q) = false, want true", v)
			}
		}
	}
	for _, hidden := range []string{".git", ".markstack", ".venv"} {
		if !ShouldSkipDir(hidden) {
			t.Errorf("fswatch.ShouldSkipDir(%q) = false, want true", hidden)
		}
	}
	for _, keep := range []string{"notes", "docs", "assets", "build_notes"} {
		if ShouldSkipDir(keep) {
			t.Errorf("fswatch.ShouldSkipDir(%q) = true, want false", keep)
		}
	}
}

func TestKernelWakeMinGapAndPollLoopBackpressure(t *testing.T) {
	if got := kernelWakeMinGap(120*time.Millisecond, 5*time.Second, 200*time.Millisecond); got != 4*time.Second {
		t.Fatalf("kernelWakeMinGap(200ms scan, 5s interval) = %v, want 4s", got)
	}
	if got := kernelWakeMinGap(120*time.Millisecond, 5*time.Second, 2*time.Second); got != 10*time.Second {
		t.Fatalf("kernelWakeMinGap(2s scan, 5s interval) = %v, want 10s cap", got)
	}
	if got := kernelWakeMinGap(120*time.Millisecond, 5*time.Second, 1*time.Millisecond); got != 120*time.Millisecond {
		t.Fatalf("kernelWakeMinGap(1ms scan, 5s interval) = %v, want 120ms debounce floor", got)
	}
	if got := kernelWakeMinGap(60*time.Millisecond, 200*time.Millisecond, 120*time.Millisecond); got != 600*time.Millisecond {
		t.Fatalf("kernelWakeMinGap(120ms scan, 200ms interval) = %v, want 600ms sub-second cap", got)
	}

	root := t.TempDir()
	note := filepath.Join(root, "note.md")
	if err := os.WriteFile(note, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &Watcher{
		root:  root,
		opts:  Options{Debounce: 250 * time.Millisecond, PollInterval: 10 * time.Second, MaxBatch: 64, MaxEntries: 1000},
		ready: make(chan struct{}),
	}
	raw := make(chan Event, 32)
	wake := make(chan struct{}, 1)
	w.wg.Add(1)
	go w.runPollLoop(ctx, raw, wake, w.opts.PollInterval)

	if err := w.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Hammer wake continuously for 150ms right after initial scan (< 250ms debounce floor).
	if err := os.WriteFile(note, []byte("v2-updated"), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 30 {
		select {
		case wake <- struct{}{}:
		default:
		}
		time.Sleep(4 * time.Millisecond)
	}
	if got := w.ScanCount(); got > 2 {
		t.Fatalf("kernel wake burst bypassed throttle: ScanCount=%d, want <=2", got)
	}

	// Deferred wake timer must still fire once cooldown expires and deliver the event.
	select {
	case ev := <-raw:
		if ev.RelSlash != "note.md" && !ev.Overflow {
			t.Fatalf("unexpected raw event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("deferred kernel wake did not deliver file modification (ScanCount=%d)", w.ScanCount())
	}
	cancel()
	w.wg.Wait()
}

func TestDropWatchMappingHandlesINIgnoredAndReplacement(t *testing.T) {
	idToDir := map[int]string{
		1: "/vault/a",
		2: "/vault/b",
	}
	dirToID := map[string]int{
		"/vault/a": 1,
		"/vault/b": 2,
	}

	dir, removed := dropWatchMapping(idToDir, dirToID, 1)
	if !removed || dir != "/vault/a" {
		t.Fatalf("dropWatchMapping(1) = (%q, %v), want (/vault/a, true)", dir, removed)
	}
	if _, ok := idToDir[1]; ok {
		t.Fatal("wd 1 still present in idToDir")
	}
	if _, ok := dirToID["/vault/a"]; ok {
		t.Fatal("/vault/a still present in dirToID")
	}

	// Simulate directory recreated and re-watched under wd=3 before stale IN_IGNORED arrives for wd=2.
	idToDir[3] = "/vault/b"
	dirToID["/vault/b"] = 3
	_, removed = dropWatchMapping(idToDir, dirToID, 2)
	if !removed {
		t.Fatal("expected stale wd 2 removed from idToDir")
	}
	if _, ok := idToDir[2]; ok {
		t.Fatal("stale wd 2 still present in idToDir")
	}
	if cur := dirToID["/vault/b"]; cur != 3 {
		t.Fatalf("stale IN_IGNORED clobbered newer watch descriptor: got %d, want 3", cur)
	}
}

func TestWatcherDetectsFileCreatedInNewSubdirDuringSyncGap(t *testing.T) {
	root := t.TempDir()
	w, err := New(root, Options{
		Debounce:     40 * time.Millisecond,
		PollInterval: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := w.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}

	// Create newsub/ within minKqueueSyncGap (500ms) of initial syncDirs(), let the initial
	// debounce scan observe newsub/ while still empty, then create newsub/inside.md before
	// syncGap expires. Without waking on added > 0 in syncDirs(), inside.md would wait for PollInterval (10s).
	time.Sleep(20 * time.Millisecond)
	subDir := filepath.Join(root, "newsub")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(180 * time.Millisecond)
	inside := filepath.Join(subDir, "inside.md")
	if err := os.WriteFile(inside, []byte("# Inside\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case batch, ok := <-w.Events():
			if !ok {
				t.Fatal("watcher events channel closed unexpectedly")
			}
			for _, ev := range batch {
				if ev.RelSlash == "newsub/inside.md" || ev.Overflow {
					return
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for newsub/inside.md before PollInterval (backend=%s, scans=%d)", w.Backend(), w.ScanCount())
		}
	}
}
