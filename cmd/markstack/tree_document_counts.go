package main

import (
	"strings"
	"unsafe"

	"markstack/internal/workspace"
	"markstack/internal/workspace/treeindex"
)

// treeDocumentCount aliases treeindex.DocumentCount so existing
// model_subsystems.go fields and tests remain source-compatible in Stage C-1.
type treeDocumentCount = treeindex.DocumentCount

// countVisibleDocuments delegates to treeindex.CountDocuments using only the
// loaded workspace snapshot (no filesystem reads during painting).
func countVisibleDocuments(nodes []workspace.Node) map[string]treeDocumentCount {
	return treeindex.CountDocuments(nodes)
}

// Stage C-2 (Integrator-C): once fileTreeController replaces its 10 flat cache
// fields with `index treeindex.Index`, the four methods below collapse to
// direct one-line delegations to t.index.

func (t *fileTreeController) invalidateTreeCache() {
	t.cacheValid = false
}

func (t *fileTreeController) resetTreeCache() {
	t.cachedVisible = nil
	t.cacheNodesPtr = nil
	t.cacheNodesLen = 0
	t.cacheFirstPath = ""
	t.cacheLastPath = ""
	t.cacheRoot = ""
	t.cacheQuery = ""
	t.documentCounts = nil
	t.cachePruneEmpty = false
	t.cacheValid = false
}

func (t *fileTreeController) folderDocumentCount(path string) treeindex.DocumentCount {
	if t.documentCounts == nil {
		return treeindex.DocumentCount{}
	}
	return t.documentCounts[path]
}

func (t *fileTreeController) computeVisibleNodes(root, query string, pruneEmpty bool, nodes []workspace.Node) []workspace.Node {
	query = strings.ToLower(strings.TrimSpace(query))
	var nodesPtr *workspace.Node
	firstPath, lastPath := "", ""
	if len(nodes) > 0 {
		nodesPtr = unsafe.SliceData(nodes)
		firstPath = nodes[0].Path
		lastPath = nodes[len(nodes)-1].Path
	}
	if t.cacheValid && t.cacheRoot == root && t.cacheQuery == query &&
		t.cachePruneEmpty == pruneEmpty &&
		t.cacheNodesPtr == nodesPtr && t.cacheNodesLen == len(nodes) &&
		t.cacheFirstPath == firstPath && t.cacheLastPath == lastPath {
		return t.cachedVisible
	}
	t.documentCounts = treeindex.CountDocuments(nodes)
	shown := treeindex.FilterVisible(treeindex.Query{
		Root:       root,
		Filter:     query,
		PruneEmpty: pruneEmpty,
		Nodes:      nodes,
		Collapsed:  t.collapsed,
	}, t.documentCounts)
	t.cachedVisible = shown
	t.cacheValid = true
	t.cachePruneEmpty = pruneEmpty
	t.cacheRoot = root
	t.cacheQuery = query
	t.cacheNodesPtr = nodesPtr
	t.cacheNodesLen = len(nodes)
	t.cacheFirstPath = firstPath
	t.cacheLastPath = lastPath
	return shown
}
