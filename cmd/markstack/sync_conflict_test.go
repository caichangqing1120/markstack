package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestBidirectionalSyncDetectsConflictAndModalResolvesCleanly(t *testing.T) {
	var mu sync.Mutex
	objects := make(map[string][]byte)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = b
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			b, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	// Seed remote from Device A via S3 incremental sync.
	cfgA := syncbackup.DefaultConfig()
	cfgA.Provider = syncbackup.ProviderS3
	cfgA.S3Endpoint = srv.URL
	cfgA.S3Bucket = "vault"
	cfgA.S3Prefix = "notes"
	cfgA.S3AccessKey = "AKIA1"
	cfgA.DeviceID, cfgA.DeviceName = "dev-a", "StudioMac"
	sec := syncbackup.Secrets{Passphrase: "conflict-pass-2026", S3SecretKey: "SEC1"}

	if _, err := syncbackup.SyncBidirectional(t.Context(), cfgA, sec, "", nil, map[string][]byte{
		"workspace/roadmap.md": []byte("# Roadmap from StudioMac\nLine A\n"),
	}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// Device B (UI model) has a different local roadmap.md and runs Sync Now.
	rootB := workspace.CleanResolvedPath(t.TempDir())
	noteB := filepath.Join(rootB, "roadmap.md")
	if err := os.WriteFile(noteB, []byte("# Roadmap from LaptopB\nLine B\n"), 0644); err != nil {
		t.Fatal(err)
	}
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv(syncbackup.EnvConfigPath, filepath.Join(privDir, "sync.json"))

	state, driver := testDriver(t)
	if err := driver.Resize(1200, 800); err != nil {
		t.Fatal(err)
	}
	state.sync.loadSyncBackup()
	if _, err := state.session.RequestWorkspace(rootB); err != nil {
		t.Fatal(err)
	}
	cfgB := cfgA
	cfgB.DeviceID, cfgB.DeviceName = "dev-b", "LaptopB"
	state.sync.cfg = cfgB
	state.sync.secrets = sec
	syncCoordinator{state: state}.runSyncPush(false)

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		if !state.sync.busy() && len(state.sync.conflicts) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(state.sync.conflicts) != 1 {
		t.Fatalf("expected 1 conflict in UI state, got %d (feedback=%q)", len(state.sync.conflicts), state.sync.feedback)
	}
	// Verify local roadmap.md was NOT overwritten!
	gotLocal, _ := os.ReadFile(noteB)
	if string(gotLocal) != "# Roadmap from LaptopB\nLine B\n" {
		t.Fatalf("local note was overwritten: %q", string(gotLocal))
	}
	conflictFile := filepath.Join(rootB, state.sync.conflicts[0].ConflictRel)
	if _, err := os.Stat(conflictFile); err != nil {
		t.Fatalf("expected conflict copy on disk at %s: %v", conflictFile, err)
	}

	// Open Sync Conflict Modal and click Accept Remote -> backs up local & writes remote!
	state.syncCoord().openConflicts()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, syncConflictAcceptRemoteID)
	if len(state.sync.conflicts) != 0 || state.sync.conflictModal.open {
		t.Fatal("conflict should be resolved and modal closed")
	}
	resolvedBytes, _ := os.ReadFile(noteB)
	if !strings.Contains(string(resolvedBytes), "StudioMac") {
		t.Fatalf("expected remote version after Accept Remote, got %q", string(resolvedBytes))
	}
	if _, err := os.Stat(conflictFile); !os.IsNotExist(err) {
		t.Fatal("expected temporary conflict copy to be cleaned up after resolution")
	}
}
