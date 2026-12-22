package session

import (
	"path/filepath"
	"strings"

	"markstack/internal/workspace"
)

// PaletteFile is either an open tab or a candidate local path. Enumeration
// uses only captured workspace and recent-file metadata, never a disk probe.
type PaletteFile struct {
	Document            *Document
	Path, Title, Detail string
	Recent, Current     bool
}

func (s *Session) PaletteFiles(recents []string, openLabel string) []PaletteFile {
	items := make([]PaletteFile, 0, len(s.Tabs)+len(s.Nodes))
	seen := make(map[string]bool)
	pathLabel := func(path string) string {
		path = filepath.Clean(path)
		if s.Root != "" {
			if relative, err := filepath.Rel(s.Root, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return filepath.ToSlash(relative)
			}
		}
		return filepath.ToSlash(path)
	}

	for i, tab := range s.Tabs {
		detail := openLabel
		if tab.Path != "" {
			seen[filepath.Clean(tab.Path)] = true
			if saved := tab.SavedLocation(); saved != "" {
				seen[filepath.Clean(saved)] = true
			}
			detail = pathLabel(tab.Path)
		}
		items = append(items, PaletteFile{Document: tab, Path: tab.Path, Title: tab.Title, Detail: detail, Current: i == s.Active})
	}
	add := func(path, title string, recent bool) {
		clean := filepath.Clean(path)
		if seen[clean] || recent && !filepath.IsAbs(clean) || workspace.KindOf(clean) == workspace.UnsupportedKind {
			return
		}
		seen[clean] = true
		items = append(items, PaletteFile{Path: clean, Title: title, Detail: pathLabel(clean), Recent: recent})
	}
	for _, node := range s.Nodes {
		if !node.Dir {
			add(node.Path, node.Name, false)
		}
	}
	for _, path := range recents {
		add(path, filepath.Base(filepath.Clean(path)), true)
	}
	return items
}
