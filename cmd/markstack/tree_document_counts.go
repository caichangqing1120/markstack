package main

import (
	"path/filepath"

	"markstack/internal/workspace"
)

type treeDocumentCount struct {
	Count    int
	Complete bool
}

// Counts use only the loaded snapshot, without directory reads during painting.
func countVisibleDocuments(nodes []workspace.Node) map[string]treeDocumentCount {
	counts := make(map[string]treeDocumentCount)
	for _, node := range nodes {
		if node.Dir {
			counts[node.Path] = treeDocumentCount{Complete: node.ChildrenComplete}
		}
	}
	for index := len(nodes) - 1; index >= 0; index-- {
		node := nodes[index]
		parentPath := filepath.Dir(node.Path)
		parent := counts[parentPath]
		if node.Dir {
			child := counts[node.Path]
			parent.Count += child.Count
			parent.Complete = parent.Complete && child.Complete
		} else if workspace.KindOf(node.Path) != workspace.UnsupportedKind {
			parent.Count++
		}
		counts[parentPath] = parent
	}
	return counts
}
