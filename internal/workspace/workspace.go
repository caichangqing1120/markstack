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
	MaxDocumentSize = 16 << 20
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
	var nodes []Node
	truncated := false
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if depth > 1 && (errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist)) {
				return nil
			}
			return err
		}
		slices.SortFunc(entries, func(left, right os.DirEntry) int {
			if left.IsDir() != right.IsDir() {
				if left.IsDir() {
					return -1
				}
				return 1
			}
			return strings.Compare(strings.ToLower(left.Name()), strings.ToLower(right.Name()))
		})
		for _, entry := range entries {
			if limit > 0 && len(nodes) >= limit {
				truncated = true
				if depth > 1 {
					return nil
				}
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if entry.IsDir() && ShouldSkipDir(name) {
				continue
			}
			path := filepath.Join(dir, name)
			if !entry.IsDir() && KindOf(path) == UnsupportedKind {
				continue
			}
			nodes = append(nodes, Node{Path: path, Name: name, Depth: depth, Dir: entry.IsDir()})
			if entry.IsDir() && !truncated {
				if err := walk(path, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, 1); err != nil {
		return nil, false, err
	}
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
