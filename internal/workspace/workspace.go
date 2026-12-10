package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxDocumentSize = 32 << 20
	// MaxScanNodes bounds recursive workspace scanning so opening broad folders
	// like ~/Documents or a home directory cannot exhaust memory.
	MaxScanNodes = 25000
)

// ShouldSkipDir reports whether a non-hidden dependency, build, or cache directory basename
// should be skipped during recursive workspace walks (case-insensitive).
func ShouldSkipDir(name string) bool {
	switch strings.ToLower(name) {
	case "node_modules", "vendor", "dist", "build", "target", "coverage", "out",
		"__pycache__", "venv", "pods", "deriveddata", "_build", "bower_components":
		return true
	}
	return false
}

type Node struct {
	Path  string
	Name  string
	Depth int
	Dir   bool
	// ChildrenComplete is false for lazy or truncated directory snapshots.
	ChildrenComplete bool
}

func IsMarkdown(path string) bool {
	return KindOf(path) == MarkdownKind
}

func Scan(root string) ([]Node, error) {
	nodes, _, err := ScanWithLimit(root, MaxScanNodes)
	return nodes, err
}

func ScanWithLimit(root string, limit int) ([]Node, bool, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, false, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, false, err
	}
	if !info.IsDir() {
		return nil, false, fmt.Errorf("not a directory: %s", root)
	}
	return scanTreeBFS(root, 1, limit, true)
}

// ScanSubtree scans a single subdirectory on demand using the same skip/symlink
// rules and breadth-first level fairness as ScanWithLimit, emitting pre-order
// DFS Node entries starting at childDepth.
func ScanSubtree(dirPath string, childDepth, limit int) ([]Node, error) {
	if dirPath == "" {
		return nil, errors.New("empty directory path")
	}
	clean := filepath.Clean(dirPath)
	if childDepth < 1 {
		childDepth = 1
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, nil
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", clean)
	}
	nodes, _, err := scanTreeBFS(clean, childDepth, limit, false)
	return nodes, err
}

type scanTreeNode struct {
	node     Node
	children []*scanTreeNode
}

func readSortedValidEntries(dir string, ignoreAccessErr bool) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if ignoreAccessErr && (errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist)) {
			return nil, nil
		}
		return nil, err
	}
	filtered := entries[:0]
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if entry.IsDir() {
			if ShouldSkipDir(name) {
				continue
			}
		} else if KindOf(filepath.Join(dir, name)) == UnsupportedKind {
			continue
		}
		filtered = append(filtered, entry)
	}
	slices.SortFunc(filtered, func(left, right os.DirEntry) int {
		if left.IsDir() != right.IsDir() {
			if left.IsDir() {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(left.Name()), strings.ToLower(right.Name()))
	})
	return filtered, nil
}

func scanTreeBFS(root string, startDepth, limit int, preserveFirstLevel bool) ([]Node, bool, error) {
	topEntries, err := readSortedValidEntries(root, false)
	if err != nil {
		return nil, false, err
	}
	topNodes := make([]*scanTreeNode, 0, len(topEntries))
	var queue []*scanTreeNode
	count := 0
	truncated := false
	for _, entry := range topEntries {
		if limit > 0 && count >= limit {
			truncated = true
			if !preserveFirstLevel {
				break
			}
		}
		isDir := entry.IsDir()
		item := &scanTreeNode{
			node: Node{
				Path:  filepath.Join(root, entry.Name()),
				Name:  entry.Name(),
				Depth: startDepth,
				Dir:   isDir,
			},
		}
		topNodes = append(topNodes, item)
		count++
		if isDir {
			queue = append(queue, item)
		}
	}
	for head := 0; head < len(queue) && !truncated; head++ {
		parent := queue[head]
		childDepth := parent.node.Depth + 1
		entries, err := readSortedValidEntries(parent.node.Path, true)
		if err != nil {
			return nil, false, err
		}
		for _, entry := range entries {
			if limit > 0 && count >= limit {
				truncated = true
				break
			}
			isDir := entry.IsDir()
			child := &scanTreeNode{
				node: Node{
					Path:  filepath.Join(parent.node.Path, entry.Name()),
					Name:  entry.Name(),
					Depth: childDepth,
					Dir:   isDir,
				},
			}
			parent.children = append(parent.children, child)
			count++
			if isDir {
				queue = append(queue, child)
			}
		}
		parent.node.ChildrenComplete = len(parent.children) == len(entries)
	}
	nodes := make([]Node, 0, count)
	var flatten func([]*scanTreeNode)
	flatten = func(items []*scanTreeNode) {
		for _, item := range items {
			nodes = append(nodes, item.node)
			if len(item.children) > 0 {
				flatten(item.children)
			}
		}
	}
	flatten(topNodes)
	return nodes, truncated, nil
}

func Read(path string) (string, error) {
	snapshot, err := Load(path)
	return snapshot.Text, err
}

func Save(path, body string) error {
	if path == "" || !IsMarkdown(path) {
		return fmt.Errorf("choose a Markdown file path: %s", path)
	}
	if !utf8.ValidString(body) || strings.IndexByte(body, 0) >= 0 {
		return errors.New("document is not UTF-8 text")
	}
	mode := os.FileMode(0644)
	exists := false
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot replace a non-regular file: %s", path)
		}
		exists = true
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !exists {
		return writeAtomicNew(path, []byte(body), mode)
	}
	return writeAtomic(path, []byte(body), mode)
}
