package treeindex

import (
	"path/filepath"
	"testing"
	"unsafe"

	"markstack/internal/workspace"
)

func TestCountDocumentsAndPruneEmpty(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "vault")
	nodes := []workspace.Node{
		{Path: filepath.Join(root, "empty"), Name: "empty", Depth: 1, Dir: true, ChildrenComplete: true},
		{Path: filepath.Join(root, "docs"), Name: "docs", Depth: 1, Dir: true, ChildrenComplete: true},
		{Path: filepath.Join(root, "docs", "sub"), Name: "sub", Depth: 2, Dir: true, ChildrenComplete: true},
		{Path: filepath.Join(root, "docs", "sub", "note.md"), Name: "note.md", Depth: 3},
		{Path: filepath.Join(root, "docs", "sub", "blob.bin"), Name: "blob.bin", Depth: 3},
		{Path: filepath.Join(root, "lazy"), Name: "lazy", Depth: 1, Dir: true, ChildrenComplete: false},
	}

	counts := CountDocuments(nodes)
	if c := counts[nodes[0].Path]; c.Count != 0 || !c.Complete {
		t.Fatalf("empty count = %+v, want {0, true}", c)
	}
	if c := counts[nodes[1].Path]; c.Count != 1 || !c.Complete {
		t.Fatalf("docs count = %+v, want {1, true}", c)
	}
	if c := counts[nodes[2].Path]; c.Count != 1 || !c.Complete {
		t.Fatalf("docs/sub count = %+v, want {1, true}", c)
	}
	if c := counts[nodes[5].Path]; c.Count != 0 || c.Complete {
		t.Fatalf("lazy count = %+v, want {0, false}", c)
	}

	var idx Index
	q := Query{
		Root:       root,
		PruneEmpty: true,
		Nodes:      nodes,
	}
	first := idx.Visible(q)
	if len(first) != len(nodes)-1 {
		t.Fatalf("pruned visible len = %d, want %d", len(first), len(nodes)-1)
	}
	if first[0].Name == "empty" {
		t.Fatal("confirmed empty folder was not pruned")
	}
	if got := idx.DocumentCount(nodes[1].Path); got.Count != 1 || !got.Complete {
		t.Fatalf("Index.DocumentCount(docs) = %+v, want {1, true}", got)
	}

	// Repeat identical query returns the exact cached backing slice.
	second := idx.Visible(q)
	if len(first) > 0 && unsafe.SliceData(first) != unsafe.SliceData(second) {
		t.Fatal("Visible rebuilt slice instead of hitting cache")
	}
	if !idx.HasCachedRefs() {
		t.Fatal("expected HasCachedRefs == true after Visible")
	}

	// Toggling PruneEmpty invalidates cache automatically.
	q.PruneEmpty = false
	unpruned := idx.Visible(q)
	if len(unpruned) != len(nodes) {
		t.Fatalf("unpruned visible len = %d, want %d", len(unpruned), len(nodes))
	}

	// Reset releases slice and pointer references.
	idx.Reset()
	if idx.HasCachedRefs() {
		t.Fatal("Reset did not release cached references")
	}
}

func TestIndexFilterQueryAndCollapsedVisibility(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "vault")
	docsDir := filepath.Join(root, "docs")
	nestedDir := filepath.Join(docsDir, "nested")
	nodes := []workspace.Node{
		{Path: docsDir, Name: "docs", Depth: 1, Dir: true, ChildrenComplete: true},
		{Path: nestedDir, Name: "nested", Depth: 2, Dir: true, ChildrenComplete: true},
		{Path: filepath.Join(nestedDir, "Guide.md"), Name: "Guide.md", Depth: 3},
		{Path: filepath.Join(root, "readme.md"), Name: "readme.md", Depth: 1},
	}

	var idx Index
	collapsed := map[string]bool{docsDir: true}
	shown := idx.Visible(Query{
		Root:      root,
		Nodes:     nodes,
		Collapsed: collapsed,
	})
	if len(shown) != 2 || shown[0].Path != docsDir || shown[1].Name != "readme.md" {
		t.Fatalf("collapsed visible = %+v", shown)
	}

	// Expanding docsDir + Invalidate reveals descendants.
	collapsed[docsDir] = false
	idx.Invalidate()
	expanded := idx.Visible(Query{
		Root:      root,
		Nodes:     nodes,
		Collapsed: collapsed,
	})
	if len(expanded) != 4 {
		t.Fatalf("expanded visible len = %d, want 4", len(expanded))
	}

	// Case-insensitive query keeps matching file and its ancestor directories.
	filtered := idx.Visible(Query{
		Root:      root,
		Filter:    "  guide ",
		Nodes:     nodes,
		Collapsed: collapsed,
	})
	if len(filtered) != 3 || filtered[0].Path != docsDir || filtered[1].Path != nestedDir || filtered[2].Name != "Guide.md" {
		t.Fatalf("filtered visible = %+v", filtered)
	}
}

func TestFolderChildRangeSpliceAndMergeLazyExpanded(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "vault")
	aDir := filepath.Join(root, "a")
	bDir := filepath.Join(root, "b")
	missingDir := filepath.Join(root, "gone")
	scanned := []workspace.Node{
		{Path: aDir, Name: "a", Depth: 1, Dir: true},
		{Path: bDir, Name: "b", Depth: 1, Dir: true},
	}

	idx, end, ok := FolderChildRange(scanned, aDir)
	if !ok || idx != 0 || end != 1 {
		t.Fatalf("FolderChildRange(a) = (%d, %d, %v), want (0, 1, true)", idx, end, ok)
	}

	lazyExpanded := map[string]bool{aDir: true, bDir: true, missingDir: true}
	collapsed := map[string]bool{bDir: true}
	merged := MergeLazyExpanded(scanned, collapsed, lazyExpanded, 100, func(path string, depth, limit int) ([]workspace.Node, error) {
		return []workspace.Node{
			{Path: filepath.Join(path, "child.md"), Name: "child.md", Depth: depth},
		}, nil
	})
	if _, stillPresent := lazyExpanded[missingDir]; stillPresent {
		t.Fatal("MergeLazyExpanded did not prune deleted directory from lazyExpanded")
	}
	if len(merged) != 3 || merged[1].Name != "child.md" || !merged[0].ChildrenComplete {
		t.Fatalf("unexpected merged nodes: %+v", merged)
	}
}

func TestSelectedNodeAndNodesDiff(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "vault")
	inside := filepath.Join(root, "notes", "a.md")
	outside := filepath.Join(string(filepath.Separator), "other", "a.md")

	if got := SelectedNode(inside, "", root); got != inside {
		t.Fatalf("SelectedNode inside = %q, want %q", got, inside)
	}
	if got := SelectedNode("", inside, root); got != inside {
		t.Fatalf("SelectedNode fallback = %q, want %q", got, inside)
	}
	if got := SelectedNode(outside, inside, root); got != "" {
		t.Fatalf("SelectedNode outside = %q, want empty", got)
	}

	oldNodes := []workspace.Node{{Path: inside, Name: "a.md", Depth: 1}}
	if changed, img := NodesDiff(oldNodes, append([]workspace.Node(nil), oldNodes...)); changed || img {
		t.Fatalf("identical NodesDiff = (%v, %v), want (false, false)", changed, img)
	}
	withMD := append(append([]workspace.Node(nil), oldNodes...), workspace.Node{Path: filepath.Join(root, "b.md"), Name: "b.md", Depth: 1})
	if changed, img := NodesDiff(oldNodes, withMD); !changed || img {
		t.Fatalf("markdown NodesDiff = (%v, %v), want (true, false)", changed, img)
	}
	withImg := append(append([]workspace.Node(nil), oldNodes...), workspace.Node{Path: filepath.Join(root, "pic.PNG"), Name: "pic.PNG", Depth: 1})
	if changed, img := NodesDiff(oldNodes, withImg); !changed || !img {
		t.Fatalf("image NodesDiff = (%v, %v), want (true, true)", changed, img)
	}
}
