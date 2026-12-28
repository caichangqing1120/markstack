package session

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"markstack/internal/privatefile"
	"markstack/internal/recoverycoord"
	"markstack/internal/workspace"
)

const (
	treeHistorySuffix   = ".tree.json"
	maxTreeHistoryBytes = 1 << 20
	maxTreePaths        = 512
	// Allow for a 4 KiB root and worst-case JSON escaping in each of 8 entries.
	maxTreePathBytes = 16 << 10
)

type treeExpansion struct {
	Root     string   `json:"root"`
	Expanded []string `json:"expanded"` // relative directory names only
}

// TreeHistory is shared by the main and detached windows. Each window owns
// its live expansion map. Only a deliberate change updates the saved choice.
// The zero value provides in-memory history when persistence is disabled.
type TreeHistory struct {
	mu      sync.Mutex
	entries []treeExpansion
	writer  *recoverycoord.SnapshotWriter[[]treeExpansion]
}

// OpenTreeHistory keeps optional sidebar preferences separate from the strict
// document manifest. A missing or damaged preference never blocks recovery.
func (store SessionStore) OpenTreeHistory() *TreeHistory {
	h := &TreeHistory{}
	dir, name, err := privatefile.SplitPath(store.Path)
	if err != nil {
		return h
	}
	name += treeHistorySuffix
	if root, err := privatefile.OpenRoot(dir, false); err == nil {
		data, err := privatefile.Read(root, name, maxTreeHistoryBytes)
		root.Close()
		var records []treeExpansion
		if err == nil && utf8.Valid(data) && json.Unmarshal(data, &records) == nil && len(records) <= maxRecentPaths {
			for _, r := range records {
				if validRecentPath(r.Root) && len(r.Expanded) <= maxTreePaths {
					if entry := treeRecord(r.Root, r.paths()); len(entry.Expanded) > 0 {
						h.entries = append(h.entries, entry)
					}
				}
			}
		}
	}
	h.writer = recoverycoord.NewSnapshotWriter(func(entries []treeExpansion) error {
		data, err := json.Marshal(entries)
		if err != nil {
			return err
		}
		if len(data) > maxTreeHistoryBytes {
			return privatefile.ErrTooLarge
		}
		root, err := privatefile.OpenRoot(dir, true)
		if err != nil {
			return err
		}
		defer root.Close()
		return privatefile.Replace(root, name, data)
	}, nil)
	return h
}

func (entry treeExpansion) paths() map[string]bool {
	paths := make(map[string]bool, len(entry.Expanded))
	for _, rel := range entry.Expanded {
		if rel != "." && filepath.IsLocal(rel) && filepath.Clean(rel) == rel && !strings.ContainsRune(rel, 0) {
			paths[filepath.Join(entry.Root, rel)] = true
		}
	}
	return paths
}

func treeRecord(root string, expanded map[string]bool) treeExpansion {
	entry := treeExpansion{Root: root}
	for path, open := range expanded {
		if !open || !validRecentPath(path) || path == root || !workspace.HasPathPrefix(path, root) {
			continue
		}
		if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) && rel != "." {
			entry.Expanded = append(entry.Expanded, rel)
		}
	}
	// Lexical order keeps a recorded parent ahead of its children at the cap.
	slices.Sort(entry.Expanded)
	remaining := maxTreePathBytes
	for i, rel := range entry.Expanded {
		remaining -= len(rel)
		if i == maxTreePaths || remaining < 0 {
			entry.Expanded = slices.Clone(entry.Expanded[:i])
			break
		}
	}
	return entry
}

func (h *TreeHistory) Expanded(root string) map[string]bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, entry := range h.entries {
		if entry.Root == root {
			return entry.paths()
		}
	}
	return make(map[string]bool)
}

// replace publishes an immutable snapshot, including the nested path slices.
func (h *TreeHistory) replace(entries []treeExpansion) {
	h.entries = entries
	if h.writer != nil {
		h.writer.Schedule(entries)
	}
}

func (h *TreeHistory) Remember(root string, expanded map[string]bool) {
	if !validRecentPath(root) {
		return
	}
	entry := treeRecord(root, expanded)
	h.mu.Lock()
	defer h.mu.Unlock()
	next := make([]treeExpansion, 0, maxRecentPaths)
	if len(entry.Expanded) > 0 {
		next = append(next, entry)
	}
	for _, previous := range h.entries {
		if previous.Root != root && len(next) < maxRecentPaths {
			next = append(next, previous)
		}
	}
	if len(entry.Expanded) != 0 || len(next) != len(h.entries) {
		h.replace(next)
	}
}

func (h *TreeHistory) Clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.replace([]treeExpansion{})
}

// RewritePaths also covers a nested folder that was opened as its own workspace.
func (h *TreeHistory) RewritePaths(oldPath, newPath string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	changed := false
	next := make([]treeExpansion, 0, len(h.entries))
	for _, entry := range h.entries {
		switch {
		case workspace.HasPathPrefix(entry.Root, oldPath):
			changed = true
			if newPath == "" {
				continue
			}
			entry.Root = workspace.RebasePath(entry.Root, oldPath, newPath)
		case workspace.HasPathPrefix(oldPath, entry.Root):
			paths := entry.paths()
			for path := range paths {
				if workspace.HasPathPrefix(path, oldPath) {
					changed = true
					delete(paths, path)
					if newPath != "" {
						paths[workspace.RebasePath(path, oldPath, newPath)] = true
					}
				}
			}
			entry = treeRecord(entry.Root, paths)
		}
		if len(entry.Expanded) > 0 && validRecentPath(entry.Root) {
			next = append(next, entry)
		}
	}
	if changed {
		h.replace(next)
	}
}

func (h *TreeHistory) Close() error {
	if h.writer != nil {
		return h.writer.Close()
	}
	return nil
}
