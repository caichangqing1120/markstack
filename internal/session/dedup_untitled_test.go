package session

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNextUntitledTitleSkipsWorkspaceTopLevelFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"未命名-1.md", "未命名-2.MD"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("disk"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// Nested file must not block top-level untitled numbering.
	if err := os.WriteFile(filepath.Join(sub, "未命名-3.md"), []byte("nested"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := New()
	if changed, err := s.RequestWorkspace(root); !changed || err != nil {
		t.Fatalf("RequestWorkspace = (%v, %v)", changed, err)
	}
	if got := s.Current().Title; got != "未命名-3.md" {
		t.Fatalf("initial workspace untitled title = %q, want %q", got, "未命名-3.md")
	}
	second := s.NewDocument()
	if second.Title != "未命名-4.md" {
		t.Fatalf("second untitled title = %q, want %q", second.Title, "未命名-4.md")
	}

	// RestoreManifest with zero tabs in the same workspace also skips 未命名-1.md / 未命名-2.MD.
	restored := New()
	if _, err := restored.RestoreManifest(SessionManifest{Version: manifestVersion, Root: root}); err != nil {
		t.Fatal(err)
	}
	if got := restored.Current().Title; got != "未命名-3.md" {
		t.Fatalf("restored fallback title = %q, want %q", got, "未命名-3.md")
	}
}

func TestCaseInsensitiveCanonicalDedupOnDarwinAndWindows(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("case-insensitive canonical dedup only applies on darwin/windows")
	}
	dir := t.TempDir()
	lower := filepath.Join(dir, "note.md")
	upper := filepath.Join(dir, "Note.md")
	if err := os.WriteFile(lower, []byte("# Hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	infoL, errL := os.Stat(lower)
	infoU, errU := os.Stat(upper)
	if errL != nil || errU != nil || !os.SameFile(infoL, infoU) {
		t.Skip("filesystem is case-sensitive")
	}

	s := New()
	first, err := s.Open(lower)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Open(upper)
	if err != nil {
		t.Fatal(err)
	}
	if again != first || len(s.Tabs) != 2 {
		t.Fatalf("Open(%q) opened duplicate tab: len=%d same=%v", upper, len(s.Tabs), again == first)
	}

	// Save refuses saving another tab onto the same case-folded open file.
	other := s.NewDocument()
	other.Replace("conflict")
	if err := s.Save(s.Active, upper); err == nil {
		t.Fatal("Save allowed saving second tab over case-folded open file")
	}

	// RestoreManifest collapses case-variant duplicate paths into one tab.
	manifest := SessionManifest{
		Version:  manifestVersion,
		ActiveID: 2,
		Tabs: []SessionTab{
			{ID: 1, Path: lower, Caret: 1},
			{ID: 2, Path: upper, Caret: 2},
		},
	}
	reloaded := New()
	warnings, err := reloaded.RestoreManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Tabs) != 1 || len(warnings) != 1 {
		t.Fatalf("RestoreManifest dedup: tabs=%d warnings=%v, want 1 tab and 1 warning", len(reloaded.Tabs), warnings)
	}
}
