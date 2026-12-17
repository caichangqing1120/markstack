package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsTrashChineseLongPath(t *testing.T) {
	root := t.TempDir()
	deep := strings.Repeat("长文件夹", 28)
	dir := filepath.Join(root, deep, deep, deep)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "图表与数据.md")
	if err := os.WriteFile(path, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	resolved := recycleShellPath(path)
	info, err := os.Lstat(resolved)
	if err != nil || !os.SameFile(before, info) || filepath.Base(resolved) != filepath.Base(path) {
		t.Fatalf("wrong shell target %q, %v", resolved, err)
	}
	replaced := filepath.Join(root, "另一份.md")
	if err := os.WriteFile(replaced, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	wrong, err := os.Lstat(replaced)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Trash(root, rel, wrong); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale item accepted, err %v", err)
	}
	if text, err := os.ReadFile(path); err != nil || string(text) != "private" {
		t.Fatalf("changed unconfirmed target, err %v", err)
	}
}
