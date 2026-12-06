package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

func waitVaultDaemonReady(t *testing.T, root string) {
	t.Helper()
	daemon, err := workspace.GetVaultDaemon(root)
	if err != nil {
		t.Fatalf("GetVaultDaemon(%q): %v", root, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := daemon.WaitReady(ctx); err != nil {
		t.Fatalf("WaitReady(%q): %v", root, err)
	}
}

func canonicalTestDir(t *testing.T) string {
	t.Helper()
	raw := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(raw); err == nil {
		return resolved
	}
	return raw
}

func TestWikiLinkTriggerAndCompletion(t *testing.T) {
	dir := canonicalTestDir(t)
	notesDir := filepath.Join(dir, "notes")
	if err := os.MkdirAll(notesDir, 0755); err != nil {
		t.Fatal(err)
	}
	mainDoc := filepath.Join(dir, "index.md")
	targetDoc := filepath.Join(notesDir, "architecture.md")
	if err := os.WriteFile(mainDoc, []byte("See "), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(targetDoc, []byte("# Architecture\n"), 0600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, dir)
	waitVaultDaemonReady(t, state.session.Root)
	state.openFile(mainDoc)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))

	if err := driver.Type("[[arch"); err != nil {
		t.Fatal(err)
	}
	if !state.wikiLink.open || len(state.wikiLink.matches) == 0 || state.wikiLink.matches[0].RelPath != "notes/architecture.md" {
		t.Fatalf("expected wikilink popup for notes/architecture.md, got %+v", state.wikiLink)
	}
	if !state.applyWikiLinkSelection(0) {
		t.Fatal("applyWikiLinkSelection returned false")
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "[architecture](notes/architecture.md)") {
		t.Fatalf("wiki-link insertion unexpected: %q", got)
	}
}

func TestRenameUpdatesLinksAcrossWorkspace(t *testing.T) {
	dir := canonicalTestDir(t)
	aPath := filepath.Join(dir, "a.md")
	oldB := filepath.Join(dir, "old-name.md")
	newB := filepath.Join(dir, "new-name.md")
	if err := os.WriteFile(aPath, []byte("Read [Old](old-name.md#intro).\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldB, []byte("# Old\n"), 0600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, dir)
	if err := os.Rename(oldB, newB); err != nil {
		t.Fatal(err)
	}
	state.rewriteWorkspaceMarkdownLinks(oldB, newB)
	updated, err := os.ReadFile(aPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updated), "[Old](new-name.md#intro)") {
		t.Fatalf("expected updated link in a.md, got: %q", string(updated))
	}
}

func TestLocalHistoryRecordsAndRestoresWithUndo(t *testing.T) {
	t.Setenv("MARKSTACK_SNAPSHOTS_DIR", t.TempDir())
	dir := t.TempDir()
	docPath := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(docPath, []byte("# Version 1\n"), 0600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	state.persistence.snapshots = session.SnapshotStore{Dir: session.DefaultSnapshotDir()}
	state.openFile(docPath)

	// Save v1 snapshot, edit to v2 and save.
	state.saveActive(false)
	state.session.Current().Replace("# Version 2\nChanged line\n")
	state.saveActive(false)

	state.openLocalHistory()
	if !state.panels.localHistory.open || len(state.panels.localHistory.entries) != 2 {
		t.Fatalf("expected 2 snapshots, got %+v (msg=%q)", state.panels.localHistory, state.message)
	}
	// Restore oldest (Version 1, index 1)
	if !state.restoreLocalSnapshot(1) {
		t.Fatalf("restoreLocalSnapshot failed: %q", state.message)
	}
	if got := state.session.Current().Text(); got != "# Version 1\n" {
		t.Fatalf("restored text = %q, want # Version 1", got)
	}
	// Restore must be single-step Undoable back to Version 2
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if undone := state.session.Current().Text(); undone != "# Version 2\nChanged line\n" {
		t.Fatalf("undo after restore = %q", undone)
	}
}
