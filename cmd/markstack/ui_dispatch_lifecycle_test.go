package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"markstack/internal/aiclient"
	"markstack/internal/diskwatch"
	"markstack/internal/imagehost"
	"markstack/internal/session"
	"markstack/internal/spell"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestH53SpellReadyQueuedBeforeCloseNeverRunsOnDrain(t *testing.T) {
	state := newModel()

	mock := spell.NewMockChecker(
		map[string]bool{"hello": true, "world": true},
		map[string][]string{"recieve": {"receive"}},
	)
	svc := state.aux.setSpellChecker(state, mock)

	// 1. Trigger a real spell check and wait until its OnReady task lands in uiQueue.
	_, _ = svc.LookupOrSchedule("hello recieve world", "en")
	deadline := time.Now().Add(2 * time.Second)
	for len(state.runtime.uiQueue) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(state.runtime.uiQueue) == 0 {
		t.Fatal("expected spell OnReady task enqueued in uiQueue before close")
	}

	// 2. Also enqueue an observable async spell UI callback AND a keepOnClose cleanup task.
	var asyncRuns atomic.Int32
	if err := state.dispatchUIAsync(context.Background(), func() {
		asyncRuns.Add(1)
	}); err != nil {
		t.Fatalf("dispatchUIAsync before close failed: %v", err)
	}
	var keepOnCloseRuns atomic.Int32
	state.runtime.uiQueue <- uiTask{
		gen:         state.runtime.windowGen.Load(),
		keepOnClose: true,
		fn: func() {
			keepOnCloseRuns.Add(1)
		},
	}

	if len(state.runtime.uiQueue) < 2 {
		t.Fatalf("expected >= 2 queued items before shutdown, got %d", len(state.runtime.uiQueue))
	}

	// 3. Close window via 4-step shutdownBackground (closes uiDone, bumps windowGen, stops spellservice, drains queue).
	genBefore := state.runtime.windowGen.Load()
	state.shutdownBackground()
	// Calling drainUIQueue again after close must remain safe and run zero stale callbacks.
	state.drainUIQueue()

	if asyncRuns.Load() != 0 {
		t.Fatalf("H53 violated: queued spell async callback ran %d times after close, want 0", asyncRuns.Load())
	}
	if keepOnCloseRuns.Load() != 1 {
		t.Fatalf("expected keepOnClose cleanup task to run exactly once, got %d", keepOnCloseRuns.Load())
	}
	if len(state.runtime.uiQueue) != 0 {
		t.Fatalf("expected uiQueue drained on shutdown, got %d remaining", len(state.runtime.uiQueue))
	}
	if state.runtime.windowGen.Load() <= genBefore {
		t.Fatalf("expected windowGen incremented on shutdown: before=%d after=%d", genBefore, state.runtime.windowGen.Load())
	}
	if !svc.Stats().Closed {
		t.Fatal("expected spellservice shut down during shutdownBackground")
	}
	if err := state.dispatchUIAsync(context.Background(), func() { asyncRuns.Add(1) }); err != errUIUnavailable {
		t.Fatalf("expected errUIUnavailable after close, got %v", err)
	}
	if asyncRuns.Load() != 0 {
		t.Fatalf("post-close dispatchUIAsync executed callback (%d)", asyncRuns.Load())
	}
}

func TestH53DrainUIQueueRejectsCanceledContextAndStaleGeneration(t *testing.T) {
	state := newModel()
	defer state.shutdownBackground()

	ctx, cancel := context.WithCancel(context.Background())
	var canceledRuns, staleGenRuns, liveRuns atomic.Int32

	if err := state.dispatchUIAsync(ctx, func() { canceledRuns.Add(1) }); err != nil {
		t.Fatalf("dispatchUIAsync(ctx) failed: %v", err)
	}
	cancel()

	if err := state.dispatchUIAsync(context.Background(), func() { staleGenRuns.Add(1) }); err != nil {
		t.Fatalf("dispatchUIAsync(staleGen) failed: %v", err)
	}
	state.runtime.windowGen.Add(1)

	if err := state.dispatchUIAsync(context.Background(), func() { liveRuns.Add(1) }); err != nil {
		t.Fatalf("dispatchUIAsync(live) failed: %v", err)
	}

	state.drainUIQueue()

	if canceledRuns.Load() != 0 {
		t.Fatalf("canceled-ctx task ran %d times, want 0", canceledRuns.Load())
	}
	if staleGenRuns.Load() != 0 {
		t.Fatalf("stale-generation task ran %d times, want 0", staleGenRuns.Load())
	}
	if liveRuns.Load() != 1 {
		t.Fatalf("live task ran %d times, want 1", liveRuns.Load())
	}
}

func TestH55DiskWatchQueuedBeforeCloseNeverRunsOnDrain(t *testing.T) {
	root := t.TempDir()
	notePath := filepath.Join(root, "note.md")
	original := "# Initial\n\nSafe content.\n"
	if err := os.WriteFile(notePath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	state.preferences.ExternalChangePolicy = "auto_reload"
	doc, err := state.session.Open(notePath)
	if err != nil {
		t.Fatal(err)
	}
	watch := &state.persistence.diskWatch

	var callbackRuns atomic.Int32
	enqueued := make(chan struct{}, 1)
	watch.poller = diskwatch.NewPoller(diskwatch.Config{
		Interval:        5 * time.Millisecond,
		WatcherInterval: 5 * time.Millisecond,
		ReadRevision:    workspace.ReadDiskRevision,
		OnChange: func(ctx context.Context, changed []diskwatch.Observation) {
			if err := state.dispatchUIAsync(ctx, func() {
				callbackRuns.Add(1)
				watch.applyObservations(state, changed)
			}); err == nil {
				select {
				case enqueued <- struct{}{}:
				default:
				}
			}
		},
	})
	state.syncDiskWatch()

	// Modify file atomically on disk and wait until the poller has enqueued its UI callback.
	tmpPath := notePath + ".tmp"
	updated := "# Modified Externally\n\nUpdated content.\n"
	if err := os.WriteFile(tmpPath, []byte(updated), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpPath, notePath); err != nil {
		t.Fatal(err)
	}

	select {
	case <-enqueued:
	case <-time.After(2 * time.Second):
		t.Fatal("diskwatch poller did not enqueue observation callback in uiQueue")
	}
	if len(state.runtime.uiQueue) == 0 {
		t.Fatal("expected diskwatch observation callback waiting in uiQueue before close")
	}

	// Close window BEFORE draining uiQueue: shutdownBackground must stop poller and discard queued callback.
	state.shutdownBackground()
	state.drainUIQueue()

	if callbackRuns.Load() != 0 {
		t.Fatalf("H55 violated: queued diskwatch callback ran %d times after close, want 0", callbackRuns.Load())
	}
	if doc.Text() != original {
		t.Fatalf("H55 violated: closed document was mutated after shutdown: got %q, want %q", doc.Text(), original)
	}
	if len(state.runtime.uiQueue) != 0 {
		t.Fatalf("expected uiQueue empty after close, got %d", len(state.runtime.uiQueue))
	}
}

func TestH60DeferredWorkspaceScanAndCredentialsBarrier(t *testing.T) {
	// Part 1: Deferred workspace scan — zero workspace.Scan before first frame, async backfill after.
	root := t.TempDir()
	for _, name := range []string{"one.md", "two.md", "three.md"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("# "+name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifestPath := filepath.Join(t.TempDir(), "private", "session.json")
	store := session.SessionStore{Path: manifestPath}
	seed := session.New()
	if _, err := seed.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Open(filepath.Join(root, "one.md")); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(seed.Manifest()); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	defer state.shutdownBackground()
	state.runtime.desktop.deferWorkspaceScan = true
	if err := state.enableSessionManifest(store, true); err != nil {
		t.Fatalf("enableSessionManifest(DeferWorkspaceScan): %v", err)
	}
	if state.session.Root == "" {
		t.Fatal("expected workspace root restored in deferred scan mode")
	}
	if len(state.session.Nodes) != 0 {
		t.Fatalf("H60 violated: expected 0 pre-first-frame scanned nodes, got %d", len(state.session.Nodes))
	}

	var scanCalls atomic.Int32
	state.runtime.desktop.startDeferredWorkspaceScan(state, func(r string) ([]workspace.Node, error) {
		scanCalls.Add(1)
		return workspace.Scan(r)
	})
	deadline := time.Now().Add(2 * time.Second)
	for len(state.runtime.uiQueue) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	state.drainUIQueue()

	if scanCalls.Load() != 1 {
		t.Fatalf("expected 1 post-first-frame background workspace.Scan, got %d", scanCalls.Load())
	}
	if len(state.session.Nodes) != 3 {
		t.Fatalf("expected 3 backfilled workspace nodes after async scan, got %d", len(state.session.Nodes))
	}

	// Part 2: Async credentials ready barrier — user trigger waits for in-flight loader instead of falsely reporting unconfigured.
	gate := make(chan struct{})
	state.runtime.desktop.deferCredentials = true
	state.runtime.desktop.startAsyncCredentials(state, false, func(ctx context.Context) loadedStartupCredentials {
		select {
		case <-gate:
		case <-ctx.Done():
			return loadedStartupCredentials{}
		}
		return loadedStartupCredentials{
			hasImageHost: true,
			imageHostCfg: imagehost.Config{
				Mode: imagehost.ModeHTTP,
				HTTP: imagehost.HTTPConfig{Endpoint: "https://upload.example/h60"},
			},
			hasSync: true,
			syncCfg: syncbackup.Config{
				Provider: syncbackup.ProviderWebDAV,
			},
			syncSecrets: syncbackup.Secrets{
				Passphrase: "h60-passphrase",
			},
			hasAI: true,
			aiCfg: aiclient.Config{
				Provider: "openai",
				APIKey:   "sk-h60-barrier",
				Model:    "gpt-4o",
			},
		}
	})

	// Release loader after a short delay while caller immediately hits the ready barrier.
	go func() {
		time.Sleep(25 * time.Millisecond)
		close(gate)
	}()

	state.runtime.desktop.ensureCredentialsReady(state)

	if state.runtime.desktop.startup.credWaitCount.Load() < 1 {
		t.Fatal("expected ensureCredentialsReady to wait on in-flight credentials barrier")
	}
	if !state.ai.aiEnabled() || state.ai.config.APIKey != "sk-h60-barrier" {
		t.Fatalf("H60 barrier failed for AI config: enabled=%v cfg=%+v", state.ai.aiEnabled(), state.ai.config)
	}
	if state.sync.cfg.Provider != syncbackup.ProviderWebDAV || state.sync.secrets.Passphrase != "h60-passphrase" {
		t.Fatalf("H60 barrier failed for Sync config: cfg=%+v", state.sync.cfg)
	}
	if state.imageHost.cfg.Mode != imagehost.ModeHTTP || state.imageHost.cfg.HTTP.Endpoint != "https://upload.example/h60" {
		t.Fatalf("H60 barrier failed for ImageHost config: cfg=%+v", state.imageHost.cfg)
	}
	// Draining the follow-up async apply task must be an idempotent no-op.
	state.drainUIQueue()
}
