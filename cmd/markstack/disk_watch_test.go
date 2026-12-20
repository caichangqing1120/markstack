package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/diskwatch"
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

// TestDiskWatchIdleZeroWakeAndZeroMainThreadLstat verifies H54:
// With a saved document open and no external edits, 100+ background poll cycles
// trigger 0 UI paint() wakeups and 0 UI-thread Lstat calls, while a real
// external modification wakes the UI once and displays the change banner.
func TestDiskWatchIdleZeroWakeAndZeroMainThreadLstat(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "idle-h54.md")
	if err := os.WriteFile(path, []byte("# Idle H54\n\nBody text.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)

	var paintCount atomic.Int64
	var uiThreadID atomic.Uint64
	var mainThreadReads atomic.Int64
	var backgroundReads atomic.Int64

	var canvas gfx.Canvas
	cfg := newConfig(state)
	origPaint := cfg.Paint
	cfg.Paint = func(c *gfx.Canvas, size gfx.Size) {
		uiThreadID.Store(currentUIThreadID())
		paintCount.Add(1)
		origPaint(c, size)
	}
	driver, err := app.NewDriver(cfg, &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	if err := driver.QueueOpenFiles([]string{path}, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, openFileID)

	watch := &state.persistence.diskWatch
	if watch.timer != nil {
		t.Fatal("idle saved document armed a periodic UI timer; expected nil")
	}
	if watch.poller == nil {
		t.Fatal("syncDiskWatch did not initialize background diskwatch.Poller")
	}

	// Replace the default 2s poller with a 1ms test poller bound to the exact
	// same UI dispatch path so we can deterministically run 100+ poll cycles.
	watch.poller.Stop()
	watch.syncedTargets = nil
	testPoller := diskwatch.NewPoller(diskwatch.Config{
		Interval:        time.Millisecond,
		WatcherInterval: 5 * time.Millisecond,
		ReadRevision: func(p string) workspace.DiskRevision {
			if tid := uiThreadID.Load(); tid != 0 && currentUIThreadID() == tid {
				mainThreadReads.Add(1)
			} else {
				backgroundReads.Add(1)
			}
			return workspace.ReadDiskRevision(p)
		},
		OnChange: func(ctx context.Context, changed []diskwatch.Observation) {
			_ = state.dispatchUIAsync(ctx, func() {
				watch.applyObservations(state, changed)
			})
		},
	})
	watch.poller = testPoller
	state.syncDiskWatch()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Drain any already-queued wakeups and snapshot idle paint baseline.
	for {
		select {
		case <-driver.Wakes():
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		default:
			goto baselineReady
		}
	}
baselineReady:
	basePaints := paintCount.Load()

	// Wait for >= 100 idle background poll cycles.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if testPoller.Stats().PollCycles >= 100 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	stats := testPoller.Stats()
	if stats.PollCycles < 100 {
		t.Fatalf("expected >= 100 idle poll cycles, got %d", stats.PollCycles)
	}

	// Assert zero idle wakeups on driver.Wakes(), zero paint delta, zero main-thread Lstat.
	select {
	case <-driver.Wakes():
		t.Fatal("idle poller produced an unexpected UI wakeup on driver.Wakes()")
	default:
	}
	if delta := paintCount.Load() - basePaints; delta != 0 {
		t.Fatalf("idle paint() count delta = %d, want 0", delta)
	}
	if mainThreadReads.Load() != 0 {
		t.Fatalf("main-thread ReadDiskRevision calls = %d, want 0", mainThreadReads.Load())
	}
	if backgroundReads.Load() < 100 {
		t.Fatalf("expected >= 100 background ReadDiskRevision calls, got %d", backgroundReads.Load())
	}
	if stats.ChangeCallbacks != 0 {
		t.Fatalf("idle ChangeCallbacks = %d, want 0", stats.ChangeCallbacks)
	}
	if watch.timer != nil {
		t.Fatal("idle polling armed a periodic UI timer")
	}

	// Now externally modify the file atomically and verify exactly 1 wakeup displays diskReloadID.
	writeFileAtomic(t, path, []byte("# Idle H54\n\nUpdated externally!\n"))
	m5Wait(t, driver, func() bool { return m3HasHit(driver, diskReloadID) })
	if got := testPoller.Stats().ChangeCallbacks; got != 1 {
		t.Fatalf("ChangeCallbacks after single external edit = %d, want 1", got)
	}
}

func TestDiskWatchBackgroundAutoReloadPreservesSelection(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "auto.md")
	if err := os.WriteFile(path, []byte("hello world"), 0o600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	state.preferences.ExternalChangePolicy = "auto_reload"
	m5OpenFile(t, driver, path)
	doc := state.session.Current()
	doc.Editor.MoveTo(5, false)

	watch := &state.persistence.diskWatch
	watch.poller.Stop()
	watch.syncedTargets = nil
	fastPoller := diskwatch.NewPoller(diskwatch.Config{
		Interval: 2 * time.Millisecond,
		OnChange: func(ctx context.Context, changed []diskwatch.Observation) {
			_ = state.dispatchUIAsync(ctx, func() {
				watch.applyObservations(state, changed)
			})
		},
	})
	watch.poller = fastPoller
	state.syncDiskWatch()

	writeFileAtomic(t, path, []byte("hello reloaded world"))
	m5Wait(t, driver, func() bool { return doc.Text() == "hello reloaded world" })
	if doc.Dirty() {
		t.Fatal("auto-reloaded document should remain clean")
	}
	if got := doc.Editor.Caret(); got != 5 {
		t.Fatalf("auto_reload caret = %d, want 5", got)
	}
	if got := fastPoller.Stats().ChangeCallbacks; got != 1 {
		t.Fatalf("ChangeCallbacks = %d, want 1", got)
	}
}

func TestDiskWatchStopExitsCleanlyWithoutLeak(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "stop.md")
	if err := os.WriteFile(path, []byte("# Stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	beforeG := runtime.NumGoroutine()
	for range 3 {
		state := newModel()
		if !state.openFile(path) {
			t.Fatal("openFile failed")
		}
		state.syncDiskWatch()
		if state.persistence.diskWatch.poller == nil {
			t.Fatal("expected poller to be active for saved document")
		}
		state.persistence.stopDiskWatch()
		state.persistence.stopDiskWatch() // idempotent
		if state.persistence.diskWatch.poller != nil || state.persistence.diskWatch.timer != nil || len(state.persistence.diskWatch.entries) != 0 {
			t.Fatal("stopDiskWatch left active poller, timer, or entries")
		}
		state.shutdownBackground()
	}
	time.Sleep(25 * time.Millisecond)
	afterG := runtime.NumGoroutine()
	if afterG > beforeG+3 {
		t.Fatalf("goroutine leak after stopDiskWatch cycles: before=%d after=%d", beforeG, afterG)
	}
}

func TestFileTreeIndexCacheDelegationAndReset(t *testing.T) {
	root := evalPathClean(t.TempDir())
	notesDir := filepath.Join(root, "notes")
	emptyDir := filepath.Join(root, "empty")
	if err := os.MkdirAll(notesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(notesDir, "chapter.md")
	if err := os.WriteFile(notePath, []byte("# Chapter 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	if changed, err := state.session.RequestWorkspace(root); err != nil || !changed {
		t.Fatalf("RequestWorkspace: changed=%v err=%v", changed, err)
	}
	shown := state.visibleNodes("")
	if len(shown) == 0 {
		t.Fatal("expected non-empty visibleNodes")
	}
	if got := state.tree.folderDocumentCount(notesDir); got.Count != 1 || !got.Complete {
		t.Fatalf("folderDocumentCount(notes) = %+v, want {1, true}", got)
	}
	if got := state.tree.folderDocumentCount(emptyDir); got.Count != 0 || !got.Complete {
		t.Fatalf("folderDocumentCount(empty) = %+v, want {0, true}", got)
	}

	state.tree.selection = notePath
	state.beginFileAction(fileActionRename)
	if state.tree.fileAction != fileActionRename || state.tree.fileActionTarget != notePath {
		t.Fatalf("beginFileAction rename target = (%v, %q), want (%v, %q)", state.tree.fileAction, state.tree.fileActionTarget, fileActionRename, notePath)
	}
	state.cancelFileAction()

	state.tree.resetTreeCache()
	if state.tree.cachedVisible != nil || state.tree.cacheNodesPtr != nil || state.tree.cacheValid {
		t.Fatal("resetTreeCache did not clear cached tree references")
	}
}
