package workspace

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNoteRenameCombinesOnlyTargetRanges(t *testing.T) {
	root := CleanResolvedPath(t.TempDir())
	old := filepath.Join(root, "notes", "old.md")
	next := filepath.Join(root, "notes", "new name.md")
	files := []string{"notes/new name.md", "notes/ref.md", "else/other.md"}
	rename, ok := NewNoteRename(root, old, next, files)
	if !ok {
		t.Fatal("valid rename rejected")
	}
	const body = "[[old#一|别名]]\r\n[go](old.md#x%20y%29)\n`[code](old.md)`\r\n"
	edits := rename.Patches("notes/ref.md", body)
	if len(edits) != 2 {
		t.Fatalf("expected two links, got %+v", edits)
	}
	var out strings.Builder
	last := 0
	for _, e := range edits {
		if e.Start < last || e.End > len(body) || e.Start >= e.End {
			t.Fatal(e)
		}
		out.WriteString(body[last:e.Start])
		out.WriteString(e.Text)
		last = e.End
	}
	out.WriteString(body[last:])
	const want = "[[new name#一|别名]]\r\n[go](new%20name.md#x%20y%29)\n`[code](old.md)`\r\n"
	if out.String() != want {
		t.Fatalf("got %q", out.String())
	}
	if p := rename.Patches("../outside.md", body); len(p) > 0 {
		t.Fatalf("outside changes %+v", p)
	}
	if _, ok := NewNoteRename(root, old, filepath.Join(root, "..", "outside.md"), files); ok {
		t.Fatal("outside target accepted")
	}
}
