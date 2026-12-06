package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNavHistoryBackAndForwardAcrossLinks(t *testing.T) {
	rawDir := t.TempDir()
	dir, err := filepath.EvalSymlinks(rawDir)
	if err != nil {
		dir = rawDir
	}
	docA := filepath.Join(dir, "index.md")
	docB := filepath.Join(dir, "guide.md")
	if err := os.WriteFile(docA, []byte("# Index\n\nSee [Guide](guide.md).\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docB, []byte("# Guide\n\nTarget doc.\n"), 0600); err != nil {
		t.Fatal(err)
	}

	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, dir)
	state.openFile(docA)
	if state.session.Current().Path != docA {
		t.Fatalf("expected open %s, got %s", docA, state.session.Current().Path)
	}

	res := state.followMarkdownLink("guide.md")
	if !res.Handled || state.session.Current().Path != docB {
		t.Fatalf("followMarkdownLink failed to open %s: path=%s msg=%q", docB, state.session.Current().Path, state.message)
	}
	if !state.navHistory.canNavigateBack() {
		t.Fatal("expected canNavigateBack() == true")
	}
	if !state.navigateBack() || state.session.Current().Path != docA {
		t.Fatalf("navigateBack did not return to %s: path=%s", docA, state.session.Current().Path)
	}
	if !state.navHistory.canNavigateForward() {
		t.Fatal("expected canNavigateForward() == true")
	}
	if !state.navigateForward() || state.session.Current().Path != docB {
		t.Fatalf("navigateForward did not return to %s: path=%s", docB, state.session.Current().Path)
	}
}
