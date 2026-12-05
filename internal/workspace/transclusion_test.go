package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
