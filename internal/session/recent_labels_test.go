package session

import (
	"path/filepath"
	"testing"
)

func TestRecentPathCollisionAfterFolderRename(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(root, "a")
	next := filepath.Join(root, "b")
	a := filepath.Join(old, "文.md")
	b := filepath.Join(next, "文.md")
	other := filepath.Join(root, "aa", "文.md")
	labels := RecentLabels([]string{a, b, other})
	if labels[0] == labels[1] || labels[1] == labels[2] {
		t.Fatalf("labels %q", labels)
	}
	store := RecentStore{Path: filepath.Join(root, "history", "recent.json")}
	var history RecentState
	history.AddFile(a)
	history.AddFile(b)
	history.AddFile(other)
	if err := history.RewritePaths(&store, old, next); err != nil {
		t.Fatal(err)
	}
	read, err := store.Load()
	if err != nil || len(read.Files) != 2 || read.Files[0] != other || read.Files[1] != b {
		t.Fatalf("history=%+v err=%v", read, err)
	}
}
