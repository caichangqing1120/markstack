// Package treeindex encapsulates pure workspace file-tree indexing, visible-row
// filtering, per-directory document counting, lazy subtree merging, and node
// diffing with zero UI or Viva dependencies.
package treeindex

import (
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"markstack/internal/workspace"
)

// DocumentCount summarizes supported document counts under a directory node
// from the currently loaded workspace snapshot.
type DocumentCount struct {
	Count    int
	Complete bool
}

// Query specifies inputs for visible-row filtering and caching.
type Query struct {
	Root       string
	Filter     string
	PruneEmpty bool
	Nodes      []workspace.Node
	Collapsed  map[string]bool
}

// Index caches the filtered visible tree rows and per-directory document counts
// for a workspace snapshot.
type Index struct {
	visible    []workspace.Node
	valid      bool
	pruneEmpty bool
	counts     map[string]DocumentCount
	root       string
	query      string
	nodesPtr   *workspace.Node
	nodesLen   int
	firstPath  string
	lastPath   string
}

// CountDocuments computes bottom-up document counts for every directory in nodes
// using only the loaded snapshot (no filesystem I/O).
func CountDocuments(nodes []workspace.Node) map[string]DocumentCount {
	counts := make(map[string]DocumentCount)
	for _, node := range nodes {
		if node.Dir {
			counts[node.Path] = DocumentCount{Complete: node.ChildrenComplete}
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

// FilterVisible computes the visible rows for q using precomputed counts.
func FilterVisible(q Query, counts map[string]DocumentCount) []workspace.Node {
	query := strings.ToLower(strings.TrimSpace(q.Filter))
	nodes := q.Nodes
	var shown []workspace.Node
	if query != "" {
		ancestors := make(map[string]bool)
		matched := make([]bool, len(nodes))
		for i, node := range nodes {
			if node.Dir || !strings.Contains(strings.ToLower(node.Name), query) {
				continue
			}
			matched[i] = true
			for dir := filepath.Dir(node.Path); dir != q.Root && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
				ancestors[dir] = true
			}
		}
		for i, node := range nodes {
			if node.Dir && ancestors[node.Path] || matched[i] {
				shown = append(shown, node)
			}
		}
		return shown
	}
	shown = make([]workspace.Node, 0, len(nodes))
	collapsedDepth := 0
	for _, node := range nodes {
		if node.Dir && q.PruneEmpty {
			count := counts[node.Path]
			if count.Complete && count.Count == 0 {
				continue
			}
		}
		if collapsedDepth != 0 {
			if node.Depth > collapsedDepth {
				continue
			}
			collapsedDepth = 0
		}
		shown = append(shown, node)
		if node.Dir && q.Collapsed[node.Path] {
			collapsedDepth = node.Depth
		}
	}
	return shown
}

// Visible returns the cached visible rows for q, rebuilding counts and visible
// rows only when the snapshot or query parameters changed or the cache was
// invalidated.
func (idx *Index) Visible(q Query) []workspace.Node {
	query := strings.ToLower(strings.TrimSpace(q.Filter))
	nodes := q.Nodes
	var nodesPtr *workspace.Node
	firstPath, lastPath := "", ""
	if len(nodes) > 0 {
		nodesPtr = unsafe.SliceData(nodes)
		firstPath = nodes[0].Path
		lastPath = nodes[len(nodes)-1].Path
	}
	if idx.valid && idx.root == q.Root && idx.query == query &&
		idx.pruneEmpty == q.PruneEmpty &&
		idx.nodesPtr == nodesPtr && idx.nodesLen == len(nodes) &&
		idx.firstPath == firstPath && idx.lastPath == lastPath {
		return idx.visible
	}
	idx.counts = CountDocuments(nodes)
	shown := FilterVisible(Query{
		Root:       q.Root,
		Filter:     query,
		PruneEmpty: q.PruneEmpty,
		Nodes:      nodes,
		Collapsed:  q.Collapsed,
	}, idx.counts)
	idx.visible = shown
	idx.valid = true
	idx.pruneEmpty = q.PruneEmpty
	idx.root = q.Root
	idx.query = query
	idx.nodesPtr = nodesPtr
	idx.nodesLen = len(nodes)
	idx.firstPath = firstPath
	idx.lastPath = lastPath
	return shown
}

// DocumentCount returns the cached document count for directory path.
func (idx *Index) DocumentCount(path string) DocumentCount {
	if idx == nil || idx.counts == nil {
		return DocumentCount{}
	}
	return idx.counts[path]
}

// Invalidate marks the cached visible rows stale so the next Visible call
// recomputes them.
func (idx *Index) Invalidate() {
	if idx == nil {
		return
	}
	idx.valid = false
}

// Reset clears all cached slices, pointers, and maps so closed workspaces do
// not retain memory references.
func (idx *Index) Reset() {
	if idx == nil {
		return
	}
	*idx = Index{}
}

// HasCachedRefs reports whether the index still holds references to cached
// visible rows or backing node slices.
func (idx *Index) HasCachedRefs() bool {
	if idx == nil {
		return false
	}
	return idx.visible != nil || idx.nodesPtr != nil
}

// FolderChildRange locates folderPath in nodes and returns its index and the
// exclusive end index of its contiguous descendant range.
func FolderChildRange(nodes []workspace.Node, folderPath string) (idx, childEnd int, found bool) {
	for i := range nodes {
		if nodes[i].Dir && nodes[i].Path == folderPath {
			depth := nodes[i].Depth
			end := i + 1
			for end < len(nodes) && nodes[end].Depth > depth {
				end++
			}
			return i, end, true
		}
	}
	return -1, -1, false
}

// SpliceSubtree marks nodes[folderIdx].ChildrenComplete and inserts subNodes
// immediately after folderIdx in a new slice.
func SpliceSubtree(nodes []workspace.Node, folderIdx int, subNodes []workspace.Node, complete bool) []workspace.Node {
	nodes[folderIdx].ChildrenComplete = complete
	spliced := make([]workspace.Node, 0, len(nodes)+len(subNodes))
	spliced = append(spliced, nodes[:folderIdx+1]...)
	spliced = append(spliced, subNodes...)
	spliced = append(spliced, nodes[folderIdx+1:]...)
	return spliced
}

// MergeLazyExpanded re-applies lazily expanded subtrees onto a freshly scanned
// workspace node list, pruning entries that no longer exist in scanned.
func MergeLazyExpanded(
	scanned []workspace.Node,
	collapsed, lazyExpanded map[string]bool,
	scanLimit int,
	scanSubtree func(path string, depth, limit int) ([]workspace.Node, error),
) []workspace.Node {
	if len(lazyExpanded) == 0 || scanSubtree == nil {
		return scanned
	}
	paths := make([]string, 0, len(lazyExpanded))
	for p := range lazyExpanded {
		paths = append(paths, p)
	}
	slices.SortFunc(paths, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	nodes := scanned
	for _, path := range paths {
		idx, childEnd, found := FolderChildRange(nodes, path)
		if !found {
			delete(lazyExpanded, path)
			continue
		}
		if collapsed[path] || childEnd > idx+1 {
			continue
		}
		subNodes, err := scanSubtree(path, nodes[idx].Depth+1, scanLimit)
		if err != nil {
			continue
		}
		nodes = SpliceSubtree(nodes, idx, subNodes, len(subNodes) < scanLimit)
	}
	return nodes
}

// SelectedNode returns selection (falling back to currentPath) only if it lies
// within root.
func SelectedNode(selection, currentPath, root string) string {
	path := selection
	if path == "" {
		path = currentPath
	}
	if path == "" || root == "" {
		return ""
	}
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ""
	}
	return path
}

// IsImageExt reports whether path has a workspace image file extension.
func IsImageExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".avif":
		return true
	}
	return false
}

// NodesDiff compares two workspace node snapshots and reports whether any node
// changed and whether the set of workspace image files changed.
func NodesDiff(oldNodes, newNodes []workspace.Node) (changed, imageChanged bool) {
	if len(oldNodes) == len(newNodes) {
		same := true
		for i := range oldNodes {
			if oldNodes[i] != newNodes[i] {
				same = false
				break
			}
		}
		if same {
			return false, false
		}
	}
	oldImages := make(map[string]struct{})
	for _, n := range oldNodes {
		if !n.Dir && IsImageExt(n.Path) {
			oldImages[n.Path] = struct{}{}
		}
	}
	newImageCount := 0
	for _, n := range newNodes {
		if !n.Dir && IsImageExt(n.Path) {
			newImageCount++
			if _, ok := oldImages[n.Path]; !ok {
				return true, true
			}
		}
	}
	return true, newImageCount != len(oldImages)
}
