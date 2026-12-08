//go:build darwin

package workspace

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func dirEntryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestRenameCaseOnlyFileAndFolderOnDarwin(t *testing.T) {
	root := t.TempDir()
	want := append([]byte{0xef, 0xbb, 0xbf}, []byte("# Case Test\r\n")...)
	oldPath := filepath.Join(root, "note.md")
	if err := os.WriteFile(oldPath, want, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Rename(root, "note.md", "Note.md"); err != nil {
		t.Fatalf("case-only file rename failed: %v", err)
	}
	names := dirEntryNames(t, root)
	if len(names) != 1 || names[0] != "Note.md" {
		t.Fatalf("directory entries after file rename = %q, want [Note.md]", names)
	}
	newPath := filepath.Join(root, "Note.md")
	info, err := os.Lstat(newPath)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("mode after case-only rename = %v, err = %v", info, err)
	}
	if got, err := os.ReadFile(newPath); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("bytes after case-only rename = %q, err = %v", got, err)
	}

	if err := os.MkdirAll(filepath.Join(root, "notes", "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "sub", "child.md"), []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Rename(root, "notes", "Notes"); err != nil {
		t.Fatalf("case-only folder rename failed: %v", err)
	}
	foundNotes := false
	for _, name := range dirEntryNames(t, root) {
		if name == "notes" {
			t.Fatalf("lowercase folder name remained")
		}
		if name == "Notes" {
			foundNotes = true
		}
	}
	if !foundNotes {
		t.Fatalf("renamed folder Notes missing from %q", dirEntryNames(t, root))
	}
	if got, err := os.ReadFile(filepath.Join(root, "Notes", "sub", "child.md")); err != nil || string(got) != "keep" {
		t.Fatalf("folder child after rename = %q, err = %v", got, err)
	}
}

func TestRenameCaseOnlyDarwinRejectsHardlinkAndRollsBackOnFailure(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "note.md")
	if err := os.WriteFile(src, []byte("shared"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(src, filepath.Join(root, "alias.md")); err != nil {
		t.Fatal(err)
	}
	// On case-insensitive APFS, Lstat("Note.md") hits the same inode with Nlink=2.
	if _, err := os.Lstat(filepath.Join(root, "Note.md")); err == nil {
		if err := Rename(root, "note.md", "Note.md"); !errors.Is(err, ErrRenameTargetExists) {
			t.Fatalf("hardlinked case-only rename = %v, want ErrRenameTargetExists", err)
		}
	}
	if err := os.Remove(filepath.Join(root, "alias.md")); err != nil {
		t.Fatal(err)
	}

	// Deterministic rollback verification when step 2 (tmp -> new) fails.
	info, err := os.Lstat(src)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	calls := 0
	injected := os.ErrExist
	err = renameCaseOnlyDarwinWith(dir, "note.md", "Note.md", info, info, func(oldDir *os.File, oldName string, newDir *os.File, newName string) error {
		calls++
		if calls == 2 {
			return injected
		}
		return renameNoReplace(oldDir, oldName, newDir, newName)
	})
	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("step-2 failure err = %v, want os.ErrExist", err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 rename calls (old->tmp, fail tmp->new, rollback tmp->old), got %d", calls)
	}
	names := dirEntryNames(t, root)
	if len(names) != 1 || names[0] != "note.md" {
		t.Fatalf("directory after rollback = %q, want [note.md]", names)
	}
	if got, err := os.ReadFile(src); err != nil || string(got) != "shared" {
		t.Fatalf("content after rollback = %q, err = %v", got, err)
	}

	// Double-failure (both tmp->new and rollback tmp->old fail with EEXIST) must preserve .markstack-rename-<hex> filename.
	prevHook := renameCaseOnly
	t.Cleanup(func() { renameCaseOnly = prevHook })
	renameCaseOnly = func(d *os.File, oldName, newName string, srcInfo, dstInfo os.FileInfo) error {
		stepCalls := 0
		return renameCaseOnlyDarwinWith(d, oldName, newName, srcInfo, dstInfo, func(oldDir *os.File, oName string, newDir *os.File, nName string) error {
			stepCalls++
			if stepCalls >= 2 {
				return os.ErrExist
			}
			return renameNoReplace(oldDir, oName, newDir, nName)
		})
	}
	dblErr := Rename(root, "note.md", "Note.md")
	if dblErr == nil {
		t.Fatal("expected error on double-failure case-only rename")
	}
	if errors.Is(dblErr, ErrRenameTargetExists) {
		t.Fatalf("Rename swallowed recovery filename into ErrRenameTargetExists: %v", dblErr)
	}
	if !strings.Contains(dblErr.Error(), ".markstack-rename-") {
		t.Fatalf("double-failure error missing recovery dotfile name: %v", dblErr)
	}
	foundTmp := false
	for _, name := range dirEntryNames(t, root) {
		if strings.HasPrefix(name, ".markstack-rename-") {
			foundTmp = true
			if !strings.Contains(dblErr.Error(), name) {
				t.Fatalf("error %q did not report exact recovery filename %q", dblErr.Error(), name)
			}
		}
	}
	if !foundTmp {
		t.Fatalf("expected .markstack-rename-* file in %q", dirEntryNames(t, root))
	}
}
