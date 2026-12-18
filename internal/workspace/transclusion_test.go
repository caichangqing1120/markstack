package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocumentReferenceRootRecognizesWorkspaceAlias(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(root, "notes")
	if err := os.Mkdir(notes, 0700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	alias := filepath.Join(outside, "alias")
	if err := os.Symlink(notes, alias); err != nil {
		t.Skipf("directory aliases unavailable: %v", err)
	}
	if base, rel := DocumentReferenceRoot(root, filepath.Join(alias, "note.md")); base != root || rel != "notes/note.md" {
		t.Fatalf("workspace reference resolved to %q %q", base, rel)
	}
	if base, rel := DocumentReferenceRoot(root, filepath.Join(outside, "note.md")); base != outside || rel != "note.md" {
		t.Fatalf("standalone document inherited workspace %q %q", base, rel)
	}
}

func TestExpandTransclusionsSectionAndCycleSafety(t *testing.T) {
	root := t.TempDir()
	spec := "---\ntitle: Spec\n---\n\n# Overview\n\nTop intro.\n\n## Core Invariant\n\nPreserve BOM and CRLF.\n\n![[main#Entry]]\n\n## Appendix\n\nTail.\n"
	if err := os.WriteFile(filepath.Join(root, "spec.md"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	mainDoc := "# Entry\n\n![[spec#Core Invariant]]\n\n![[assets/pic.png]]\n"
	if err := os.WriteFile(filepath.Join(root, "main.md"), []byte(mainDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	expanded := string(ExpandTransclusions(root, "main.md", []byte(mainDoc), 3))
	if !strings.Contains(expanded, "> **spec § Core Invariant**") || !strings.Contains(expanded, "> Preserve BOM and CRLF.") {
		t.Fatalf("expected section transclusion expanded, got:\n%s", expanded)
	}
	if strings.Contains(expanded, "Appendix") {
		t.Fatalf("section transclusion leaked subsequent section:\n%s", expanded)
	}
	if !strings.Contains(expanded, "![[assets/pic.png]]") {
		t.Fatalf("image embed must remain untouched:\n%s", expanded)
	}
}
