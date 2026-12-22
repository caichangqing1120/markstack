package session

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDailyTemplatePriorityAndIndependentOpenPaths(t *testing.T) {
	root := t.TempDir()
	store := &PreferencesStore{Path: filepath.Join(t.TempDir(), "cfg", "settings.json")}
	dir, err := store.Directory()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := EnsureDailyTemplateFile(dir, GlobalDailyTemplateName, "global"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	if s := DailyNoteBody(root, store, now, true); s != "global" {
		t.Fatalf("global fallback %q", s)
	}
	if _, _, err := EnsureWorkspaceDailyTemplate(root, "local"); err != nil {
		t.Fatal(err)
	}
	if s := DailyNoteBody(root, store, now, false); s != "local" {
		t.Fatalf("workspace precedence %q", s)
	}
	if list := CustomTemplates(root); len(list) != 0 {
		t.Fatal("daily template leaked into custom list")
	}
	s := New()
	s.Root = root
	if len(s.StandaloneDocuments()) != 1 {
		t.Fatal("unsaved document should remain visible")
	}
	if i, d := s.FindOpenTabByPath(filepath.Join(root, "missing.md")); i != -1 || d != nil {
		t.Fatal("unexpected open tab")
	}
}
