package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloseWorkspacePreservesTabsAndDirtyEdits(t *testing.T) {
	root := t.TempDir()
	cleanPath := filepath.Join(root, "clean.md")
	dirtyPath := filepath.Join(root, "dirty.md")
	for path, body := range map[string]string{
		cleanPath: "# Clean\n",
		dirtyPath: "# Original\r\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	s := New()
	if changed, err := s.CloseWorkspace(); changed || err != nil {
		t.Fatalf("empty CloseWorkspace = (%v, %v), want (false, nil)", changed, err)
	}
	if changed, err := s.RequestWorkspace(root); !changed || err != nil {
		t.Fatalf("RequestWorkspace = (%v, %v), want (true, nil)", changed, err)
	}
	if s.Root == "" || len(s.Nodes) != 2 {
		t.Fatalf("expected loaded workspace root=%q nodes=%d", s.Root, len(s.Nodes))
	}

	cleanDoc, err := s.Open(cleanPath)
	if err != nil {
		t.Fatal(err)
	}
	dirtyDoc, err := s.Open(dirtyPath)
	if err != nil {
		t.Fatal(err)
	}
	dirtyDoc.Replace("# Unsaved edit\r\n保留正文\r\n")
	untitled := s.NewDocument()
	untitled.Replace("草稿内容")
	s.Active = 2 // dirtyDoc

	changed, err := s.CloseWorkspace()
	if !changed || err != nil {
		t.Fatalf("CloseWorkspace = (%v, %v), want (true, nil)", changed, err)
	}
	if s.Root != "" || s.Nodes != nil {
		t.Fatalf("workspace not cleared: root=%q nodes=%v", s.Root, s.Nodes)
	}
	if len(s.Tabs) != 4 || s.Current() != dirtyDoc {
		t.Fatalf("tabs/active changed: len=%d active=%d", len(s.Tabs), s.Active)
	}
	if cleanDoc.Text() != "# Clean\n" || cleanDoc.Dirty() {
		t.Fatalf("clean tab altered: text=%q dirty=%v", cleanDoc.Text(), cleanDoc.Dirty())
	}
	if dirtyDoc.Text() != "# Unsaved edit\r\n保留正文\r\n" || !dirtyDoc.Dirty() {
		t.Fatalf("dirty disk tab altered: text=%q dirty=%v", dirtyDoc.Text(), dirtyDoc.Dirty())
	}
	if untitled.Text() != "草稿内容" || !untitled.Dirty() {
		t.Fatalf("dirty untitled tab altered: text=%q dirty=%v", untitled.Text(), untitled.Dirty())
	}
	// Closing a second time is a safe no-op.
	if changed, err := s.CloseWorkspace(); changed || err != nil {
		t.Fatalf("second CloseWorkspace = (%v, %v), want (false, nil)", changed, err)
	}
	// Original disk file remains untouched.
	if raw, err := os.ReadFile(dirtyPath); err != nil || string(raw) != "# Original\r\n" {
		t.Fatalf("disk file mutated: %q err=%v", raw, err)
	}
}

func TestCloseWorkspaceRefusedWhenTransitionPending(t *testing.T) {
	root := t.TempDir()
	notePath := filepath.Join(root, "note.md")
	if err := os.WriteFile(notePath, []byte("base"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New()
	if changed, err := s.RequestWorkspace(root); !changed || err != nil {
		t.Fatalf("RequestWorkspace = (%v, %v)", changed, err)
	}
	doc, err := s.Open(notePath)
	if err != nil {
		t.Fatal(err)
	}
	doc.Replace("modified")
	if closed := s.RequestClose(s.Active); closed || s.Pending() == nil {
		t.Fatalf("expected pending close confirmation: closed=%v pending=%v", closed, s.Pending())
	}
	wantRoot := s.Root
	wantNodes := len(s.Nodes)
	if changed, err := s.CloseWorkspace(); changed || err == nil {
		t.Fatalf("CloseWorkspace during pending = (%v, %v), want (false, error)", changed, err)
	}
	if s.Root != wantRoot || len(s.Nodes) != wantNodes {
		t.Fatalf("CloseWorkspace mutated workspace while pending: root=%q nodes=%d", s.Root, len(s.Nodes))
	}
}

func TestCloseWorkspaceManifestAndRecoveryPersistEmptyRoot(t *testing.T) {
	root := t.TempDir()
	cleanPath := filepath.Join(root, "clean.md")
	dirtyPath := filepath.Join(root, "dirty.md")
	if err := os.WriteFile(cleanPath, []byte("clean"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dirtyPath, []byte("disk"), 0o600); err != nil {
		t.Fatal(err)
	}

	manifestStore := SessionStore{Path: filepath.Join(t.TempDir(), "private", "session.json")}
	recoveryStore := RecoveryStore{Path: filepath.Join(t.TempDir(), "private", "recovery.json")}

	// Case 1: open clean + dirty tabs kept after CloseWorkspace -> saved manifest & recovery have Root == "".
	s := New()
	if changed, err := s.RequestWorkspace(root); !changed || err != nil {
		t.Fatalf("RequestWorkspace = (%v, %v)", changed, err)
	}
	if _, err := s.Open(cleanPath); err != nil {
		t.Fatal(err)
	}
	dirtyDoc, err := s.Open(dirtyPath)
	if err != nil {
		t.Fatal(err)
	}
	dirtyDoc.Replace("draft-after-close")
	if err := manifestStore.Save(s.Manifest()); err != nil {
		t.Fatal(err)
	}
	if err := recoveryStore.Save(s.RecoverySnapshot()); err != nil {
		t.Fatal(err)
	}

	if changed, err := s.CloseWorkspace(); !changed || err != nil {
		t.Fatalf("CloseWorkspace = (%v, %v)", changed, err)
	}
	if err := manifestStore.Save(s.Manifest()); err != nil {
		t.Fatal(err)
	}
	if err := recoveryStore.Save(s.RecoverySnapshot()); err != nil {
		t.Fatal(err)
	}

	loadedManifest, err := manifestStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loadedManifest.Root != "" || len(loadedManifest.Tabs) != 2 {
		t.Fatalf("loaded manifest = %+v, want empty root and 2 tabs", loadedManifest)
	}
	loadedRecovery, err := recoveryStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loadedRecovery.Root != "" || len(loadedRecovery.Drafts) != 1 {
		t.Fatalf("loaded recovery = %+v, want empty root and 1 draft", loadedRecovery)
	}

	restarted := New()
	if err := restarted.RestoreRecovery(loadedRecovery); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.RestoreManifest(loadedManifest); err != nil {
		t.Fatal(err)
	}
	if restarted.Root != "" || len(restarted.Nodes) != 0 {
		t.Fatalf("restart reopened workspace: root=%q nodes=%d", restarted.Root, len(restarted.Nodes))
	}
	if len(restarted.Tabs) != 2 || restarted.Tabs[1].Text() != "draft-after-close" || !restarted.Tabs[1].Dirty() {
		t.Fatalf("restart lost tabs/draft: %+v", restarted.Tabs)
	}

	// Case 2: only empty untitled tab after CloseWorkspace -> session.json is removed.
	empty := New()
	if changed, err := empty.RequestWorkspace(root); !changed || err != nil {
		t.Fatalf("RequestWorkspace = (%v, %v)", changed, err)
	}
	if err := manifestStore.Save(empty.Manifest()); err != nil {
		t.Fatal(err)
	}
	if changed, err := empty.CloseWorkspace(); !changed || err != nil {
		t.Fatalf("CloseWorkspace = (%v, %v)", changed, err)
	}
	if err := manifestStore.Save(empty.Manifest()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(manifestStore.Path); !os.IsNotExist(err) {
		t.Fatalf("expected manifest file removed after closing empty workspace, err=%v", err)
	}
	afterEmpty, err := manifestStore.Load()
	if err != nil || afterEmpty.Root != "" || len(afterEmpty.Tabs) != 0 {
		t.Fatalf("reloaded empty manifest = %+v err=%v", afterEmpty, err)
	}
}
