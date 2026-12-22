package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"markstack/internal/workspace"
)

func awaitBacklinksScan(t *testing.T, state *model) backlinksData {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if result, ok := state.panels.backlinks.scan.receive(); ok {
			if result.err != nil {
				t.Fatalf("backlinks scan: %v", result.err)
			}
			state.panels.backlinks.data = result.data
			return result.data
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("backlinks scan timed out")
	return backlinksData{}
}

func TestH84VaultSidebarAutoSwitchOnReady(t *testing.T) {
	root := t.TempDir()
	// Session roots compare against canonical saved locations.
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	root = resolved
	target := filepath.Join(root, "target.md")
	if err := os.WriteFile(target, []byte("# Target\n目标正文\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "source.md"), []byte("# Source\n[[target]] 目标\n"), 0644); err != nil {
		t.Fatal(err)
	}
	release, err := workspace.RegisterUnreadyVaultDaemonForTest(root)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	d := workspace.PeekVaultDaemon(root)
	if d == nil || d.Snapshot().Ready || d.SnapshotSeq() != 0 {
		t.Fatal("expected an unready daemon without a published snapshot")
	}

	state := newModel()
	defer state.shutdownBackground()
	state.session.Root = root
	if !state.openFile(target) {
		t.Fatalf("open target: %s", state.message)
	}
	state.panes.Outline = true
	state.panels.backlinks.selected = true

	// Cold start: no snapshot yet, so the panel keeps using the streaming scan.
	state.syncBacklinks()
	cold := awaitBacklinksScan(t, state)
	if len(cold.rows) == 0 {
		t.Fatalf("cold scan lost backlinks: %#v", cold)
	}
	if state.panels.backlinks.vaultSnapSeq != 0 {
		t.Fatal("panel latched a sequence before publish")
	}

	if err := d.Sync(); err != nil {
		t.Fatal(err)
	}
	if !d.Snapshot().Ready || d.SnapshotSeq() == 0 {
		t.Fatal("snapshot did not become ready")
	}
	if d.FSEventSeq() != 0 {
		t.Fatal("snapshot publish must not advance the file-tree event sequence")
	}

	// A published snapshot restarts the panel and answers from memory only.
	workspace.ResetVaultSidebarReadCount()
	state.syncBacklinks()
	if state.panels.backlinks.vaultSnapSeq != d.SnapshotSeq() {
		t.Fatal("panel did not observe the new snapshot sequence")
	}
	ready := awaitBacklinksScan(t, state)
	if len(ready.rows) != len(cold.rows) || len(ready.rows) == 0 {
		t.Fatalf("snapshot rows differ: %#v vs %#v", ready.rows, cold.rows)
	}
	if workspace.VaultSidebarReadCount() != 0 {
		t.Fatalf("ready panel read files: %d", workspace.VaultSidebarReadCount())
	}

	// Re-syncing with nothing changed must not restart the panel scan.
	state.syncBacklinks()
	if _, ok := state.panels.backlinks.scan.receive(); ok {
		t.Fatal("unchanged panel restarted its scan")
	}

	tags, _, err := d.SidebarTags(context.Background(), filepath.Join(root, "source.md"), "# Source\n[[target]] #alpha\n")
	if err != nil || len(tags) == 0 {
		t.Fatalf("sidebar tags: %v %#v", err, tags)
	}
}
