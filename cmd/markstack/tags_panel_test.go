package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"markstack/internal/workspace"
)

func TestTagsPanelScansAndOpensTaggedNote(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	aPath := filepath.Join(root, "alpha.md")
	bPath := filepath.Join(root, "beta.md")
	if err := os.WriteFile(aPath, []byte("# Alpha\n\nWork on #milestone-3 today.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte("---\ntags: [planning]\n---\n# Beta\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	m5OpenWorkspace(t, driver, root)
	m5OpenFile(t, driver, bPath)
	clickID(t, driver, outlineToggleID)
	clickID(t, driver, tagsTabID)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		if len(state.tags.data.tags) == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(state.tags.data.tags) != 2 {
		t.Fatalf("expected 2 tags, got %+v err=%v", state.tags.data.tags, state.tags.err)
	}
	targetIdx := -1
	for i, item := range state.tags.data.tags {
		if item.Name == "milestone-3" {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		t.Fatalf("milestone-3 missing from tags: %+v", state.tags.data.tags)
	}
	clickID(t, driver, tagRows.At(targetIdx))
	if state.tags.activeTag != "milestone-3" {
		t.Fatalf("activeTag = %q, want milestone-3", state.tags.activeTag)
	}
	clickID(t, driver, tagFileRows.At(0))
	if state.session.Current().Path != aPath {
		t.Fatalf("current path = %q, want %q", state.session.Current().Path, aPath)
	}
}
