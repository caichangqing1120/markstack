package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

func requireTreeRows(t *testing.T, s *model, query string, want ...string) {
	t.Helper()
	var got []string
	for _, node := range s.visibleNodes(query) {
		got = append(got, node.Name)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("filter %q showed %q, want %q", query, got, want)
	}
}

func TestTreeFoldersStartClosedAndFilterIsTemporary(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	m5File(t, root, "A/sub/nested.md", "# Hidden")
	m5File(t, root, "A/first.md", "")
	m5File(t, root, "B/second.md", "")
	m5File(t, root, "top.md", "")

	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	m5OpenWorkspace(t, d, root)
	requireTreeRows(t, s, "", "A", "B", "top.md")
	clickID(t, d, folderRows.At(0))
	requireTreeRows(t, s, "", "A", "sub", "first.md", "B", "top.md")
	clickID(t, d, searchID)
	if err := d.Type("nested"); err != nil {
		t.Fatal(err)
	}
	requireTreeRows(t, s, "nested", "A", "sub", "nested.md")
	clickID(t, d, folderRows.At(1))
	clickID(t, d, clearSearchID)
	requireTreeRows(t, s, "", "A", "sub", "first.md", "B", "top.md")
	m5File(t, root, "C/later.md", "")
	s.refresh()
	requireTreeRows(t, s, "", "A", "sub", "first.md", "B", "C", "top.md")
}

func TestTreeExpansionRestoresPerWorkspaceAcrossRestart(t *testing.T) {
	a, b := workspace.CleanResolvedPath(t.TempDir()), workspace.CleanResolvedPath(t.TempDir())
	for _, root := range []string{a, b} {
		m5File(t, root, "A/sub/nested.md", "")
		m5File(t, root, "B/second.md", "")
	}
	store := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	start := func() *model {
		s := newModel()
		t.Cleanup(s.shutdownBackground)
		if err := s.enableSessionManifest(store, true); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.stopSessionManifest(); err != nil {
				t.Error(err)
			}
		})
		return s
	}
	s := start()
	if !switchWorkspaceRoot(s, a) {
		t.Fatal(s.message)
	}
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	toggleOrExpandTreeFolder(s, s.session.Nodes[1])
	if !switchWorkspaceRoot(s, b) {
		t.Fatal(s.message)
	}
	requireTreeRows(t, s, "", "A", "B")
	toggleOrExpandTreeFolder(s, s.session.Nodes[3])
	if !switchWorkspaceRoot(s, a) {
		t.Fatal(s.message)
	}
	requireTreeRows(t, s, "", "A", "sub", "nested.md", "B")
	if err := s.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}
	restarted := start()
	requireTreeRows(t, restarted, "", "A", "sub", "nested.md", "B")
	toggleOrExpandTreeFolder(restarted, restarted.session.Nodes[0])
	if !switchWorkspaceRoot(restarted, b) {
		t.Fatal(restarted.message)
	}
	requireTreeRows(t, restarted, "", "A", "B", "second.md")
	if !closeWorkspace(restarted) || !switchWorkspaceRoot(restarted, a) {
		t.Fatal(restarted.message)
	}
	requireTreeRows(t, restarted, "", "A", "B")
	toggleOrExpandTreeFolder(restarted, restarted.session.Nodes[0])
	requireTreeRows(t, restarted, "", "A", "sub", "nested.md", "B")
}

func TestTreeExpansionRestoresVisibleLazyFoldersAfterDeferredScan(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	m5File(t, root, "A/sub/nested.md", "# Note")
	m5File(t, root, "B/hidden.md", "")
	store := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	first := newModel()
	t.Cleanup(first.shutdownBackground)
	if err := first.enableSessionManifest(store, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.stopSessionManifest() })
	if err := openStartupCLIArgs(first, []string{root}); err != nil {
		t.Fatal(err)
	}
	toggleOrExpandTreeFolder(first, first.session.Nodes[0])
	toggleOrExpandTreeFolder(first, first.session.Nodes[1])
	if err := first.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}

	s := newModel()
	t.Cleanup(s.shutdownBackground)
	s.runtime.desktop.deferWorkspaceScan = true
	if err := s.enableSessionManifest(store, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.stopSessionManifest() })
	if len(s.session.Nodes) != 0 {
		t.Fatal("restoring a folder choice scanned the workspace before the first frame")
	}
	s.runtime.desktop.startDeferredWorkspaceScan(s, func(r string) ([]workspace.Node, error) {
		nodes, _, err := workspace.ScanWithLimit(r, 2)
		return nodes, err
	})
	select {
	case <-s.runtime.desktop.startup.scanDone:
	case <-time.After(3 * time.Second):
		t.Fatal("workspace scan did not complete")
	}
	s.drainUIQueue()
	requireTreeRows(t, s, "", "A", "sub", "nested.md", "B")
	if len(s.session.Nodes) != 4 {
		t.Fatalf("expected only the expanded shell to be loaded: %+v", s.session.Nodes)
	}
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	if err := s.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}
	reopened := newModel()
	t.Cleanup(reopened.shutdownBackground)
	if err := reopened.enableSessionManifest(store, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.stopSessionManifest() })
	if err := openStartupCLIArgs(reopened, []string{root}); err != nil {
		t.Fatal(err)
	}
	requireTreeRows(t, reopened, "", "A", "B")
	toggleOrExpandTreeFolder(reopened, reopened.session.Nodes[0])
	requireTreeRows(t, reopened, "", "A", "sub", "nested.md", "B")
}

func TestTreeExpansionForgetsRemovedDirectoryAndRecents(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	m5File(t, root, "A/sub/nested.md", "")
	m5File(t, root, "B/stay.md", "")
	s := newModel()
	t.Cleanup(s.shutdownBackground)
	if err := s.persistence.enableRecents(testRecentStore(t)); err != nil {
		t.Fatal(err)
	}
	if !switchWorkspaceRoot(s, root) {
		t.Fatal(s.message)
	}
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	toggleOrExpandTreeFolder(s, s.session.Nodes[1])
	toggleOrExpandTreeFolder(s, s.session.Nodes[3])
	if err := os.Rename(filepath.Join(root, "A"), filepath.Join(root, "external")); err != nil {
		t.Fatal(err)
	}
	s.refresh()
	m5File(t, root, "A/new.md", "")
	s.refresh()
	requireTreeRows(t, s, "", "A", "B", "stay.md", "external")
	removeRecentWithFeedback(s, root, false)
	if !switchWorkspaceRoot(s, root) {
		t.Fatal(s.message)
	}
	requireTreeRows(t, s, "", "A", "B", "stay.md", "external")
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	s.clearRecents()
	if !switchWorkspaceRoot(s, root) {
		t.Fatal(s.message)
	}
	requireTreeRows(t, s, "", "A", "new.md", "B", "stay.md", "external")
}

func TestTreeExpansionDoesNotSurviveConfirmedEmptyWorkspace(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	m5File(t, root, "A/one.md", "")
	s := newModel()
	t.Cleanup(s.shutdownBackground)
	if !switchWorkspaceRoot(s, root) {
		t.Fatal(s.message)
	}
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	if !closeWorkspace(s) {
		t.Fatal(s.message)
	}
	if err := os.Rename(filepath.Join(root, "A"), filepath.Join(root, ".hidden")); err != nil {
		t.Fatal(err)
	}
	if !switchWorkspaceRoot(s, root) {
		t.Fatal(s.message)
	}
	requireTreeRows(t, s, "")
	m5File(t, root, "A/new.md", "")
	s.refresh()
	requireTreeRows(t, s, "", "A")
}

func TestTreeExpansionCancelSwitchAndDetachedWindow(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	m5File(t, root, "A/note.md", "")
	s := newModel()
	t.Cleanup(s.shutdownBackground)
	if !switchWorkspaceRoot(s, root) {
		t.Fatal(s.message)
	}
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	s.session.Current().Replace("unsaved")
	if switchWorkspaceRoot(s, t.TempDir()) || s.session.Pending() == nil {
		t.Fatal("expected a pending workspace confirmation")
	}
	if _, err := s.session.Resolve(session.Cancel, ""); err != nil {
		t.Fatal(err)
	}
	requireTreeRows(t, s, "", "A", "note.md")
	child := s.buildDetachedWindowModel("")
	t.Cleanup(child.shutdownBackground)
	requireTreeRows(t, child, "", "A", "note.md")
	toggleOrExpandTreeFolder(child, child.session.Nodes[0])
	requireTreeRows(t, child, "", "A")
	requireTreeRows(t, s, "", "A", "note.md")
	if !closeWorkspace(child) || !switchWorkspaceRoot(child, root) {
		t.Fatal(child.message)
	}
	requireTreeRows(t, child, "", "A")
	if s.session.Current().Text() != "unsaved" {
		t.Fatal("window switch lost unsaved text")
	}
}

func TestTreeExpansionReopensHiddenPartialBranch(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	m5File(t, root, "A/sub/child.md", "")
	s := newModel()
	t.Cleanup(s.shutdownBackground)
	if !switchWorkspaceRoot(s, root) {
		t.Fatal(s.message)
	}
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	toggleOrExpandTreeFolder(s, s.session.Nodes[1])
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	nodes, truncated, err := workspace.ScanWithLimit(root, 2)
	if err != nil || !truncated {
		t.Fatalf("partial scan: truncated=%v err=%v", truncated, err)
	}
	s.session.Nodes = nodes
	resetTreeForWorkspace(s)
	if len(s.session.Nodes) != 2 {
		t.Fatal("scanned a child hidden behind a closed parent")
	}
	toggleOrExpandTreeFolder(s, s.session.Nodes[0])
	requireTreeRows(t, s, "", "A", "sub", "child.md")
}

func TestTreeExpansionSurvivesBlankStartupAndUnrelatedDocumentSave(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	note := m5File(t, root, "A/note.md", "original")
	m5File(t, root, "B/other.md", "")
	store := session.SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	if err := store.Save(session.SessionManifest{Version: 1, Root: root}); err != nil {
		t.Fatal(err)
	}
	first := newModel()
	t.Cleanup(first.shutdownBackground)
	if err := first.enableSessionManifest(store, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.stopSessionManifest() })
	requireTreeRows(t, first, "", "A", "B")
	toggleOrExpandTreeFolder(first, first.session.Nodes[0])
	if !first.openFile(note) {
		t.Fatal(first.message)
	}
	first.session.Current().Replace("updated")
	m5File(t, root, "C/new.md", "")
	if err := first.session.Save(first.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	requireTreeRows(t, first, "", "A", "note.md", "B", "C")
	if err := first.stopSessionManifest(); err != nil {
		t.Fatal(err)
	}
	blank := newModel()
	t.Cleanup(blank.shutdownBackground)
	blank.preferences.StartupBehavior = "blank"
	if err := blank.enableSessionManifest(store, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blank.stopSessionManifest() })
	if blank.session.Root != "" {
		t.Fatal("expansion history changed the blank startup preference")
	}
	if !switchWorkspaceRoot(blank, root) {
		t.Fatal(blank.message)
	}
	requireTreeRows(t, blank, "", "A", "note.md", "B", "C")
}
