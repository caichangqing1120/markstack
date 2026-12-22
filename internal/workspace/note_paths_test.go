package workspace

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestNoteRelativesIncludesUnindexedAndExcludesOutside(t *testing.T) {
	root := t.TempDir()
	nodes := []Node{{Path: filepath.Join(root, "二.md")}, {Path: filepath.Join(root, "a", "一.md")}, {Path: filepath.Join(root, "a.md"), Dir: true}, {Path: filepath.Join(root, "x.txt")}, {Path: filepath.Join(root, "..", "other.md")}}
	if got := NoteRelatives(root, nodes); !slices.Equal(got, []string{"a/一.md", "二.md"}) {
		t.Fatalf("relatives %v", got)
	}
	if got := NoteRelatives("", nodes); len(got) > 0 {
		t.Fatal(got)
	}
}

func TestLocalLinkIndexHandlesByteShifts(t *testing.T) {
	const raw = "中文 [alpha](folder/doc.md) and [beta](b.md)"
	var index LinkIndex
	index.Update(raw)
	if index.At(9) != "folder/doc.md" || index.At(len(raw)-1) != "b.md" {
		t.Fatalf("links %+v", index)
	}
	if !index.ShiftAfterLocalEdit(raw, "新"+raw, 0, 3) || index.At(12) != "folder/doc.md" {
		t.Fatal("wrong shift after CJK insert")
	}
}
