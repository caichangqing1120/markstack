package syncbackup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"markstack/internal/workspace"
)

func TestRestorePreflightAndUndoUseOneRoot(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	prior := []byte("\xef\xbb\xbf原文\r\n")
	if err := os.WriteFile(filepath.Join(dir, "b.md"), prior, 0600); err != nil {
		t.Fatal(err)
	}
	writes := map[string][]byte{"workspace/b.md": []byte("edited"), "workspace/a.md": []byte("added"), "preferences/settings.json": []byte("{}")}
	names, err := RestorePaths(dir, writes)
	if err != nil || !slices.Equal(names, []string{"a.md", "b.md"}) {
		t.Fatal(names, err)
	}
	before := map[string][]byte{"workspace/b.md": prior}
	if err := VerifyInputs(dir, before, writes, nil); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(root, "b.md", writes["workspace/b.md"]); err != nil {
		t.Fatal(err)
	}
	if err := VerifyInputs(dir, before, writes, nil); !errors.Is(err, workspace.ErrConflict) {
		t.Fatal(err)
	}
	if err := (FileChange{Rel: "b.md", Existed: true, Old: prior, Perm: 0600}).Undo(root); err != nil {
		t.Fatal(err)
	}
	if got, err := root.ReadFile("b.md"); err != nil || string(got) != string(prior) {
		t.Fatalf("restored %q / %v", got, err)
	}
	if err := WriteAtomic(root, "a.md", []byte("created")); err != nil {
		t.Fatal(err)
	}
	if err := (FileChange{Rel: "a.md"}).Undo(root); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Lstat("a.md"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if names, err := RestorePaths(dir, map[string][]byte{"workspace/../away.md": prior}); !errors.Is(err, workspace.ErrOutsideWorkspace) || len(names) > 0 {
		t.Fatal(names, err)
	}
}

func TestWorkspaceScanNeverTreatsSkippedNotesAsDeletes(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := CollectInputs(ctx, dir, Config{SyncWorkspace: true}, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("draft"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := CollectInputs(t.Context(), dir, Config{SyncWorkspace: true}, nil, map[string]string{"workspace/a.md": "previous"})
	if err != nil || string(got["workspace/a.md"]) != "draft" {
		t.Fatalf("%v %v", got, err)
	}
}
