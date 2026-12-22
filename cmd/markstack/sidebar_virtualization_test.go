package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/workspace"
)

func TestSidebarTreeVirtualizesLargeFileList(t *testing.T) {
	state, driver := testDriver(t)
	root := t.TempDir()
	state.session.Root = root

	const totalFiles = 5000
	nodes := make([]workspace.Node, 0, totalFiles+10)
	for i := range totalFiles {
		if i%500 == 0 {
			dirName := fmt.Sprintf("dir-%02d", i/500)
			nodes = append(nodes, workspace.Node{
				Path:  filepath.Join(root, dirName),
				Name:  dirName,
				Depth: 1,
				Dir:   true,
			})
		}
		name := fmt.Sprintf("note-%04d.md", i)
		nodes = append(nodes, workspace.Node{
			Path:  filepath.Join(root, name),
			Name:  name,
			Depth: 1,
		})
	}
	state.session.Nodes = nodes
	state.panes.Sidebar = true

	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}

	countTreeHits := func() (files, folders, minFileIdx, maxFileIdx int) {
		minFileIdx = -1
		for _, hit := range driver.Snapshot().Hits {
			if idx, ok := hit.ID.In(fileRows); ok {
				files++
				if minFileIdx == -1 || idx < minFileIdx {
					minFileIdx = idx
				}
				if idx > maxFileIdx {
					maxFileIdx = idx
				}
			} else if idx, ok := hit.ID.In(folderRows); ok && idx < 100000 {
				folders++
			}
		}
		return
	}

	files, folders, minIdx, maxIdx := countTreeHits()
	if files+folders == 0 || files+folders > 45 {
		t.Fatalf("expected virtualized sidebar tree rows in (0, 45], got files=%d folders=%d (total nodes=%d)", files, folders, len(nodes))
	}
	if minIdx != 0 || maxIdx > 45 {
		t.Fatalf("unexpected top window file indices: [%d, %d]", minIdx, maxIdx)
	}

	_, palette := state.look()
	rowH := palette.scaled(sidebarRowHeight)
	state.tree.scroll = rowH * 2000
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	files, folders, minIdx, maxIdx = countTreeHits()
	if files+folders == 0 || files+folders > 45 {
		t.Fatalf("scrolled tree not virtualized: files=%d folders=%d", files, folders)
	}
	if minIdx < 1990 || minIdx > 2005 {
		t.Fatalf("stable file index shifted unexpectedly after scrolling: [%d, %d]", minIdx, maxIdx)
	}

	// Wheel scroll must be able to reach the very last node using matching rowH.
	state.tree.scroll = float32(len(nodes)) * rowH
	_ = state.onScroll(gfx.ScrollEvent{
		X:      state.tree.rect.X + 10,
		Y:      state.tree.rect.Y + 10,
		DeltaY: 1000,
	})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	_, _, _, maxIdx = countTreeHits()
	if maxIdx != totalFiles-1 {
		t.Fatalf("wheel scroll did not reach last file row: maxIdx=%d want %d", maxIdx, totalFiles-1)
	}
}

func TestResetTreeForWorkspaceAutoCollapsesLargeWorkspaces(t *testing.T) {
	state := newModel()
	root := t.TempDir()
	state.session.Root = root

	// Small workspace stays expanded.
	state.session.Nodes = []workspace.Node{
		{Path: filepath.Join(root, "sub"), Name: "sub", Depth: 1, Dir: true},
		{Path: filepath.Join(root, "sub", "a.md"), Name: "a.md", Depth: 2},
	}
	resetTreeForWorkspace(state)
	if len(state.tree.collapsed) != 0 {
		t.Fatalf("small workspace unexpectedly collapsed: %+v", state.tree.collapsed)
	}

	// Large workspace (>200 nodes) collapses subdirectories automatically.
	large := make([]workspace.Node, 0, autoCollapseWorkspaceThreshold+20)
	sub := filepath.Join(root, "repo")
	large = append(large, workspace.Node{Path: sub, Name: "repo", Depth: 1, Dir: true})
	for i := range autoCollapseWorkspaceThreshold + 10 {
		large = append(large, workspace.Node{Path: filepath.Join(sub, fmt.Sprintf("%d.md", i)), Name: fmt.Sprintf("%d.md", i), Depth: 2})
	}
	large = append(large, workspace.Node{Path: filepath.Join(root, "top.md"), Name: "top.md", Depth: 1})
	state.session.Nodes = large
	state.tree.scroll = 320
	resetTreeForWorkspace(state)
	if !state.tree.collapsed[sub] || state.tree.scroll != 0 {
		t.Fatalf("large workspace did not collapse/reset scroll: collapsed=%v scroll=%v", state.tree.collapsed, state.tree.scroll)
	}
	visible := state.visibleNodes("")
	if len(visible) != 2 || visible[0].Name != "repo" || visible[1].Name != "top.md" {
		t.Fatalf("expected only 2 top-level visible rows, got %+v", visible)
	}

	// Reaching MaxScanNodes emits a friendly status bar message.
	state.message = ""
	state.session.Nodes = make([]workspace.Node, workspace.MaxScanNodes)
	resetTreeForWorkspace(state)
	if state.message == "" {
		t.Fatal("expected status message when workspace hits MaxScanNodes")
	}
}
