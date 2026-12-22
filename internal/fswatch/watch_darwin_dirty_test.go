//go:build darwin

package fswatch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func countOpenFDs(t *testing.T) int {
	t.Helper()
	for attempt := 0; attempt < 5; attempt++ {
		entries, err := os.ReadDir("/dev/fd")
		if err != nil {
			t.Fatalf("read /dev/fd: %v", err)
		}
		valid := 0
		for _, entry := range entries {
			if _, err := os.Stat(filepath.Join("/dev/fd", entry.Name())); err == nil {
				valid++
			}
		}
		// /dev/fd is a live view. A descriptor can disappear between ReadDir
		// and Stat while the runner or test harness closes it. Count only
		// descriptors that still exist instead of turning that race into a test failure.
		if valid > 0 || attempt == 4 {
			return valid
		}
		runtime.Gosched()
	}
	return 0
}

func TestH64DarwinKqueueReconcileIntervalPolicy(t *testing.T) {
	if got := darwinReconcileInterval(0, false); got != 30*time.Second {
		t.Fatalf("default under-limit reconcile interval = %v, want 30s", got)
	}
	if got := darwinReconcileInterval(5*time.Second, false); got != 30*time.Second {
		t.Fatalf("5s under-limit reconcile interval = %v, want 30s", got)
	}
	if got := darwinReconcileInterval(5*time.Second, true); got != 5*time.Second {
		t.Fatalf("5s at-limit reconcile interval = %v, want 5s", got)
	}
	if got := darwinReconcileInterval(30*time.Second, true); got != 5*time.Second {
		t.Fatalf("30s at-limit reconcile interval = %v, want 5s", got)
	}
	if got := darwinReconcileInterval(200*time.Millisecond, false); got != 200*time.Millisecond {
		t.Fatalf("explicit short test interval = %v, want 200ms", got)
	}
}

func TestH64DarwinKqueueDirtyDirPartialScanAndNoLeaks(t *testing.T) {
	root := t.TempDir()
	staging := t.TempDir()
	for i := range 50 {
		sub := filepath.Join(root, fmt.Sprintf("dir-%02d", i))
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		for j := range 5 {
			p := filepath.Join(sub, fmt.Sprintf("note-%02d.md", j))
			if err := os.WriteFile(p, []byte("initial"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	beforeFDs := countOpenFDs(t)
	beforeG := runtime.NumGoroutine()

	w, err := New(root, Options{
		Debounce:     40 * time.Millisecond,
		PollInterval: 5 * time.Second, // extended to 30s since 51 dirs < 2048
	})
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = w.Close()
		}
	}()

	readyCtx, readyCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer readyCancel()
	if err := w.WaitReady(readyCtx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}

	baseScans := w.ScanCount()
	if baseScans != 1 {
		t.Fatalf("expected initial ScanCount=1, got %d", baseScans)
	}
	baseDirty := w.DirtyDirScanCount()

	// 1. Single-file atomic replacement inside 1 of 50 subdirectories:
	// must NOT trigger any full-tree scan and must scan only the 1 dirty directory.
	tmpFile := filepath.Join(staging, "atomic-note.md")
	if err := os.WriteFile(tmpFile, []byte("updated via atomic rename"), 0o644); err != nil {
		t.Fatal(err)
	}
	targetRel := "dir-27/note-02.md"
	targetAbs := filepath.Join(root, filepath.FromSlash(targetRel))
	if err := os.Rename(tmpFile, targetAbs); err != nil {
		t.Fatal(err)
	}

	waitForEvent(t, w, 2*time.Second, func(batch []Event) bool {
		for _, ev := range batch {
			if ev.RelSlash == targetRel {
				return true
			}
		}
		return false
	})

	if deltaScans := w.ScanCount() - baseScans; deltaScans != 0 {
		t.Fatalf("single-file save triggered full-tree scan: delta=%d (total=%d), want 0", deltaScans, w.ScanCount())
	}
	if deltaDirty := w.DirtyDirScanCount() - baseDirty; deltaDirty != 1 {
		t.Fatalf("single-file save scanned %d dirty dirs, want 1", deltaDirty)
	}

	// 2. Create deep nested subdirectories and write a file inside:
	// must capture immediately and attach kqueue watches to new directories with 0 full-tree scans.
	deepDir := filepath.Join(root, "dir-10", "deep", "nested", "leaf")
	if err := os.MkdirAll(deepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	deepRel := "dir-10/deep/nested/leaf/captured.md"
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(deepRel)), []byte("# Deep Note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, w, 2*time.Second, func(batch []Event) bool {
		for _, ev := range batch {
			if ev.RelSlash == deepRel {
				return true
			}
		}
		return false
	})
	if deltaScans := w.ScanCount() - baseScans; deltaScans != 0 {
		t.Fatalf("deep subdir creation triggered full-tree scan: delta=%d, want 0", deltaScans)
	}

	// Subsequent file creation in the newly attached deep leaf directory must also be caught via kqueue.
	secondRel := "dir-10/deep/nested/leaf/second.md"
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(secondRel)), []byte("# Second\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, w, 2*time.Second, func(batch []Event) bool {
		for _, ev := range batch {
			if ev.RelSlash == secondRel {
				return true
			}
		}
		return false
	})
	if deltaScans := w.ScanCount() - baseScans; deltaScans != 0 {
		t.Fatalf("subsequent write in deep subdir triggered full-tree scan: delta=%d, want 0", deltaScans)
	}

	// 3. Close watcher and verify zero FD and goroutine leaks.
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	closed = true

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && runtime.NumGoroutine() > beforeG+1 {
		time.Sleep(20 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > beforeG+2 {
		t.Fatalf("goroutine leak after Close: before=%d after=%d", beforeG, got)
	}
	afterFDs := countOpenFDs(t)
	if afterFDs > beforeFDs+2 {
		t.Fatalf("FD leak after Close: before=%d after=%d", beforeFDs, afterFDs)
	}
}

func TestH64DarwinDirtyDirOverflowDegradesToFullRescan(t *testing.T) {
	root := t.TempDir()
	note := filepath.Join(root, "note.md")
	if err := os.WriteFile(note, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	kq, err := New(root, Options{Debounce: 40 * time.Millisecond, PollInterval: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_ = kq.Close()

	// Exercise the fullRescan overflow degradation path directly in runDarwinScanLoop.
	raw := make(chan Event, 32)
	dirtyDirs := make(chan string, 2)
	fullRescan := make(chan struct{}, 1)
	scanDone := make(chan struct{})
	w := &Watcher{
		root:  root,
		opts:  Options{Debounce: 40 * time.Millisecond, PollInterval: 30 * time.Second, MaxBatch: 64, MaxEntries: 1000},
		ready: make(chan struct{}),
	}
	dk := &darwinKqueue{
		kq:      -1,
		closed:  true, // prevent kqueue syscalls in this unit test
		watched: make(map[string]int),
		fdToDir: make(map[int]string),
	}
	w.wg.Add(1)
	go w.runDarwinScanLoop(ctx, dk, raw, dirtyDirs, fullRescan, scanDone)
	if err := w.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}

	beforeScans := w.ScanCount()
	fullRescan <- struct{}{}

	select {
	case ev := <-raw:
		if !ev.Overflow {
			t.Fatalf("expected Overflow event on fullRescan trigger, got %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Overflow event on fullRescan")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && w.ScanCount() <= beforeScans {
		time.Sleep(10 * time.Millisecond)
	}
	if w.ScanCount() != beforeScans+1 {
		t.Fatalf("expected exactly 1 overflow full-tree rescan: before=%d after=%d", beforeScans, w.ScanCount())
	}

	cancel()
	w.wg.Wait()
}
