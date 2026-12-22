package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNotePreviewAndEmbeddedNoteKeepTheirOwnLimits(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	source := "\ufeff" + strings.Repeat("a", 512<<10)
	file := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadNotePreview(root, "draft.md"); err != nil || got != source[3:] {
		t.Fatal(len(got), err)
	}
	if _, err := ReadEmbeddedNote(root, "draft.md"); err == nil {
		t.Fatal("expanded over the embed limit")
	}
	for _, bad := range []string{strings.Repeat("a", 1<<20+1), "\xff"} {
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadNotePreview(root, "draft.md"); err == nil {
			t.Fatal("unsupported hover source")
		}
	}
}
