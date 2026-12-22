package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRenameLeavesExplicitWikiSchemeAlone(t *testing.T) {
	root := CleanResolvedPath(t.TempDir())
	rename, ok := NewNoteRename(root, filepath.Join(root, "old.md"), filepath.Join(root, "new.md"), []string{"new.md", "ref.md"})
	if !ok {
		t.Fatal("rename rejected")
	}
	const body = "[ref](wikilink:old.md#节)\r\n[local](old.md#x%20y)"
	edits := rename.Patches("ref.md", body)
	if len(edits) != 1 || body[:edits[0].Start]+edits[0].Text+body[edits[0].End:] != "[ref](wikilink:old.md#节)\r\n[local](new.md#x%20y)" {
		t.Fatalf("edited a protocol or lost the escaped fragment: %+v", edits)
	}
}

func TestRenameWikiLinksResolveToTheRenamedFile(t *testing.T) {
	for _, tc := range []struct {
		name, from, old, next, target, want string
		others                              []string
	}{
		{"dotted-name", "ref.md", "old.md", "v1.2.md", "old", "v1.2.md", nil},
		{"extension-shadowed", "ref.md", "old.markdown", "new.markdown", "old", "new.markdown", []string{"new.md"}},
		{"mdown", "ref.md", "old.mdown", "new.mdown", "old", "new", nil},
		{"explicit-extension", "ref.md", "old.markdown", "new.md", "old.markdown", "new.md", nil},
		{"root-shadowed-by-sibling", "notes/ref.md", "old.md", "new.md", "old", "../new", []string{"notes/new.md"}},
		{"path-shadowed-by-sibling", "notes/ref.md", "lib/old.md", "lib/new.md", "lib/old", "../lib/new", []string{"notes/lib/new.md"}},
		{"sibling-with-md-priority", "docs/ref.md", "docs/old.md", "docs/new.md", "old", "new", []string{"docs/new.markdown"}},
		{"old-target-was-another-file", "ref.md", "old.markdown", "new.markdown", "old", "", []string{"old.md"}},
		{"unchanged-ambiguous-name", "docs/ref.md", "a/old.md", "a/new.md", "old", "", []string{"b/old.md"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := CleanResolvedPath(t.TempDir())
			filename := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
			files := append([]string{tc.from, tc.old}, tc.others...)
			for _, file := range files {
				p := filename(file)
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("# "+file+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.want != "" {
				if got, found := ResolveWikiLinkTarget(root, tc.from, tc.target); !found || got != tc.old {
					t.Fatalf("original resolved to %q", got)
				}
			}
			if err := os.Rename(filename(tc.old), filename(tc.next)); err != nil {
				t.Fatal(err)
			}
			// During a refresh both entries can occur in the snapshot.
			files = append(files, tc.next)
			rename, ok := NewNoteRename(root, filename(tc.old), filename(tc.next), files)
			if !ok {
				t.Fatal("rename rejected")
			}
			const prefix = "前 ![["
			const suffix = "#节|别名]]\r\n"
			source := prefix + tc.target + suffix
			edits := rename.Patches(tc.from, source)
			if tc.want == "" {
				if len(edits) != 0 {
					t.Fatalf("rewrote unrelated or ambiguous link %+v", edits)
				}
				return
			}
			if len(edits) != 1 {
				t.Fatalf("wanted a single target edit, got %+v", edits)
			}
			edit := edits[0]
			if got, ok := ResolveWikiLinkTarget(root, tc.from, edit.Text); !ok || got != tc.next {
				t.Errorf("new target %q resolves to %q instead of %q", edit.Text, got, tc.next)
			}
			if got := source[:edit.Start] + edit.Text + source[edit.End:]; got != prefix+tc.want+suffix {
				t.Errorf("unexpected rewrite %q", got)
			}
		})
	}
}
