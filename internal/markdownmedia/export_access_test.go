package markdownmedia

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/workspace"
)

func TestExportAccessAndRetention(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "chapter.md")
	if err := os.WriteFile(file, []byte("# Test"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := workspace.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	a := Access{Root: root, Path: file, Saved: doc.Location()}
	if _, _, err := a.ResolveImage("missing.png", false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing image returned %v", err)
	}
	b := NewImageBudget(5)
	data := []byte("12345")
	if !b.Charge(data[:3]) || !b.Charge(data) || !b.Charge(data) || b.Charge([]byte("x")) || !b.Exceeded() {
		t.Fatal("aliased image charged twice or budget overrun")
	}
}
