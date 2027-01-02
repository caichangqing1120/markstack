package main

import (
	"markstack/internal/workspace"
	"markstack/internal/workspace/treeindex"
)

type treeDocumentCount = treeindex.DocumentCount

// countVisibleDocuments delegates to treeindex.CountDocuments using only the
// loaded workspace snapshot (no filesystem reads during painting).
func countVisibleDocuments(nodes []workspace.Node) map[string]treeDocumentCount {
	return treeindex.CountDocuments(nodes)
}

func (t *fileTreeController) invalidateTreeCache() {
	t.index.Invalidate()
}

func (t *fileTreeController) resetTreeCache() {
	t.index.Reset()
}

func (t *fileTreeController) folderDocumentCount(path string) treeindex.DocumentCount {
	return t.index.DocumentCount(path)
}

func (t *fileTreeController) computeVisibleNodes(root, query string, pruneEmpty bool, nodes []workspace.Node) []workspace.Node {
	return t.index.Visible(treeindex.Query{
		Root:       root,
		Filter:     query,
		Phonetic:   matchPinyin,
		PruneEmpty: pruneEmpty,
		Nodes:      nodes,
		Expanded:   t.expanded,
	})
}
