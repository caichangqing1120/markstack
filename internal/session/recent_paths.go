package session

import (
	"errors"
	"os"

	"markstack/internal/workspace"
)

func (state *RecentState) RewritePaths(store *RecentStore, oldPath, newPath string) error {
	if store == nil {
		return nil
	}
	if location, err := workspace.CanonicalLocation(oldPath); err == nil {
		oldPath = location
	}
	if newPath != "" {
		if location, err := workspace.CanonicalLocation(newPath); err == nil {
			newPath = location
		}
	}
	changed := false
	rebase := func(paths []string) []string {
		next := make([]string, 0, len(paths))
		seen := make(map[string]bool, len(paths))
		for _, path := range paths {
			if workspace.HasPathPrefix(path, oldPath) {
				changed = true
				if newPath == "" {
					continue
				}
				path = workspace.RebasePath(path, oldPath, newPath)
			}
			if !seen[path] {
				seen[path] = true
				next = append(next, path)
			}
		}
		return next
	}
	next := *state
	next.Workspaces = rebase(next.Workspaces)
	next.Files = rebase(next.Files)
	if !changed {
		return nil
	}
	*state = next
	return store.Save(next)
}

func (state *RecentState) RemoveEntry(store *RecentStore, path string, isFile bool) (bool, error) {
	next := *state
	var removed bool
	if isFile {
		removed = next.RemoveFile(path)
	} else {
		removed = next.RemoveWorkspace(path)
	}
	if !removed {
		return false, nil
	}
	if store != nil {
		if err := store.Save(next); err != nil {
			return false, err
		}
	}
	*state = next
	return true, nil
}

func (state *RecentState) PruneMissing(store *RecentStore) (int, error) {
	next := *state
	removed := 0
	for _, ws := range state.Workspaces {
		if isMissingRecentPath(ws) && next.RemoveWorkspace(ws) {
			removed++
		}
	}
	for _, file := range state.Files {
		if isMissingRecentPath(file) && next.RemoveFile(file) {
			removed++
		}
	}
	if removed == 0 {
		return 0, nil
	}
	if store != nil {
		if err := store.Save(next); err != nil {
			return 0, err
		}
	}
	*state = next
	return removed, nil
}

func isMissingRecentPath(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}

func IsMissingRecentError(path string, err error) bool {
	return errors.Is(err, os.ErrNotExist) && isMissingRecentPath(path)
}
