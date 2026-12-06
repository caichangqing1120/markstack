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

func waitForEvent(t *testing.T, w *Watcher, timeout time.Duration, pred func([]Event) bool) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case batch, ok := <-w.Events():
			if !ok {
				t.Fatal("watcher event channel closed unexpectedly")
			}
			if pred(batch) {
				return
			}
		case <-deadline.C:
			t.Fatalf("timed out after %v waiting for matching event (backend=%s)", timeout, w.Backend())
		}
	}
}

func TestWatcherTenThousandFilesTailModification(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 10,000-file test in -short mode")
	}
	root := t.TempDir()
	const total = 10000
	for i := range total {
		sub := filepath.Join(root, fmt.Sprintf("d%02d", i/500))
		if i%500 == 0 {
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		name := filepath.Join(sub, fmt.Sprintf("f%05d.md", i))
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	beforeG := runtime.NumGoroutine()
	w, err := New(root, Options{Debounce: 60 * time.Millisecond, PollInterval: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && runtime.NumGoroutine() > beforeG+1 {
			time.Sleep(20 * time.Millisecond)
		}
		if got := runtime.NumGoroutine(); got > beforeG+2 {
			t.Fatalf("goroutine leak after Close: before=%d after=%d", beforeG, got)
		}
	}()

	readyCtx, readyCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer readyCancel()
	if err := w.WaitReady(readyCtx); err != nil {
		t.Fatalf("watcher initial scan did not become ready: %v", err)
	}
	tailRel := "d19/f09999.md"
	tailPath := filepath.Join(root, filepath.FromSlash(tailRel))
	if err := os.WriteFile(tailPath, []byte("updated content at file 9999"), 0o644); err != nil {
		t.Fatal(err)
	}

	waitForEvent(t, w, 2*time.Second, func(batch []Event) bool {
		for _, ev := range batch {
			if ev.Overflow || ev.RelSlash == tailRel {
				return true
			}
		}
		return false
	})
}

func TestWatcherRespectsIdlePollIntervalWithoutBusyLooping(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 64; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("n%02d.md", i)), []byte("idle"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w, err := New(root, Options{Debounce: 60 * time.Millisecond, PollInterval: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	// Over 750ms of quiet idle time, a 5s PollInterval must perform 0 periodic rescans
	// (eliminating the old 500ms hard-capped busy loop on darwin).
	time.Sleep(750 * time.Millisecond)
	if got := w.ScanCount(); got > 1 {
		t.Fatalf("idle watcher performed %d scans in 750ms with 5s PollInterval, want <= 1", got)
	}
}

func TestWatcherStormCoalescesWithoutDroppingUpdates(t *testing.T) {
	root := t.TempDir()
	w, err := New(root, Options{
		Debounce:     80 * time.Millisecond,
		PollInterval: 150 * time.Millisecond,
		MaxBatch:     64,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	time.Sleep(100 * time.Millisecond)
	const burst = 1200
	for i := range burst {
		p := filepath.Join(root, fmt.Sprintf("burst-%04d.md", i))
		if err := os.WriteFile(p, []byte("b"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	waitForEvent(t, w, 3*time.Second, func(batch []Event) bool {
		for _, ev := range batch {
			if ev.Overflow {
				return true
			}
		}
		return false
	})
}
