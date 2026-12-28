package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/workspace"
)

func TestPaletteDocumentScopeIncludesDeduplicatedRecents(t *testing.T) {
	dir := canonicalTestDir(t)
	opened, recent := filepath.Join(dir, "opened.md"), filepath.Join(dir, "recent.md")
	for _, path := range []string{opened, recent} {
		if err := os.WriteFile(path, []byte("# Heading\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(opened) {
		t.Fatal(state.message)
	}
	state.session.Nodes = []workspace.Node{{Path: opened, Name: "opened.md"}}
	state.persistence.recents.Files = []string{opened, recent}
	state.paletteCtrl().open(false, gfx.ID{})
	state.palette.query.Insert("@")
	state.paletteCtrl().filter()
	counts := map[string]int{}
	for _, entry := range state.palette.entries {
		if entry.category != paletteCatFile {
			t.Fatal("@ scope includes a non-document command")
		}
		counts[entry.en]++
	}
	if counts["opened.md"] != 1 || counts["recent.md"] != 1 {
		t.Fatalf("open/tree/recent entries were missing or duplicated: %v", counts)
	}
	state.palette.query = text.NewEditor("")
	state.paletteCtrl().filter()
	hasFile, hasHeading, hasCommand := false, false, false
	for _, entry := range state.palette.entries {
		hasFile = hasFile || entry.category == paletteCatFile
		hasHeading = hasHeading || entry.category == paletteCatOutline
		hasCommand = hasCommand || entry.category == paletteCatCommand
	}
	if !hasFile || !hasHeading || !hasCommand {
		t.Fatal("default palette does not aggregate documents, headings, and commands")
	}
	before := len(state.palette.entries)
	state.palette.query.SetMarkedText(">", text.Range{})
	state.paletteCtrl().filter()
	if len(state.palette.entries) != before {
		t.Fatal("IME preedit changed palette scope")
	}
}

func TestRecentSearchFiltersAndRemovesOnlyMatchedHistory(t *testing.T) {
	dir := canonicalTestDir(t)
	paths := []string{filepath.Join(dir, "other.md"), filepath.Join(dir, "needle.md")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("unchanged"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.persistence.recents.Files = paths
	state.openRecentPanel()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	id := controlTree.ID(page, "recent-search")
	if _, ok := findHitBounds(driver, id); !ok {
		t.Fatal("recent panel has no searchable input")
	}
	clickID(t, driver, id)
	if err := driver.Type("needle"); err != nil {
		t.Fatal(err)
	}
	if _, ok := findHitBounds(driver, recentRows.At(0)); ok {
		t.Fatal("unmatched history is still visible")
	}
	clickID(t, driver, recentRowRemoveIDs.At(1))
	if len(state.persistence.recents.Files) != 1 || state.persistence.recents.Files[0] != paths[0] {
		t.Fatal("filtered remove action targeted a different history item")
	}
	for _, path := range paths {
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "unchanged" {
			t.Fatal("removing a recent entry changed its file")
		}
	}
}

func TestSidebarStandaloneAndRecentSectionsKeepDraftsReachable(t *testing.T) {
	dir := canonicalTestDir(t)
	outside := filepath.Join(canonicalTestDir(t), "outside.md")
	if err := os.WriteFile(outside, []byte("# Outside\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	m5OpenWorkspace(t, driver, dir)
	if !state.openFile(outside) {
		t.Fatal(state.message)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	draftID := controlTree.ID(page, "standalone-document-1")
	if _, ok := findHitBounds(driver, draftID); !ok {
		t.Fatal("workspace sidebar hides the untitled draft")
	}
	clickID(t, driver, draftID)
	if state.session.Current().Path != "" {
		t.Fatal("standalone draft row did not activate its own document")
	}
}

func TestTreePruneEmptyPreservesSupportedDocumentsAndLazyNodes(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "not-a-real-workspace")
	nodes := []workspace.Node{
		{Path: filepath.Join(root, "empty"), Name: "empty", Depth: 1, Dir: true, ChildrenComplete: true},
		{Path: filepath.Join(root, "code"), Name: "code", Depth: 1, Dir: true, ChildrenComplete: true},
		{Path: filepath.Join(root, "code", "main.go"), Name: "main.go", Depth: 2},
		{Path: filepath.Join(root, "html"), Name: "html", Depth: 1, Dir: true, ChildrenComplete: true},
		{Path: filepath.Join(root, "html", "note.mh"), Name: "note.mh", Depth: 2},
		{Path: filepath.Join(root, "lazy"), Name: "lazy", Depth: 1, Dir: true},
	}
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.session.Root, state.session.Nodes = root, nodes
	state.tree.expanded[nodes[1].Path], state.tree.expanded[nodes[3].Path] = true, true
	state.preferences.PruneEmptyFolders = true
	shown := state.visibleNodes("")
	if len(shown) != len(nodes)-1 || shown[0].Name == "empty" {
		t.Fatal("pruning hid a supported document or an unloaded directory")
	}
	counts := countVisibleDocuments(nodes)
	if counts[nodes[1].Path].Count != 1 || !counts[nodes[1].Path].Complete || counts[nodes[5].Path].Complete {
		t.Fatalf("counts do not describe the loaded snapshot: %v", counts)
	}
	state.preferences.PruneEmptyFolders = false
	if len(state.visibleNodes("")) != len(nodes) {
		t.Fatal("preference change reused a pruned tree cache")
	}
}

func TestTreeLazyExpansionPublishesCompleteCountsIncludingEmptyFolder(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"empty", "loaded"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "loaded", "note.md"), []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.session.Root = root
	state.session.Nodes = []workspace.Node{
		{Path: filepath.Join(root, "empty"), Name: "empty", Dir: true, Depth: 1},
		{Path: filepath.Join(root, "loaded"), Name: "loaded", Dir: true, Depth: 1},
	}
	for _, node := range append([]workspace.Node(nil), state.session.Nodes...) {
		toggleOrExpandTreeFolder(state, node)
	}
	counts := countVisibleDocuments(state.session.Nodes)
	if !counts[filepath.Join(root, "empty")].Complete || !counts[filepath.Join(root, "loaded")].Complete || counts[filepath.Join(root, "loaded")].Count != 1 {
		t.Fatalf("completed lazy scan still appeared unloaded: %+v", counts)
	}
	state.preferences.PruneEmptyFolders = true
	for _, node := range state.visibleNodes("") {
		if node.Name == "empty" {
			t.Fatal("a confirmed empty folder remained visible after explicit pruning")
		}
	}
}
