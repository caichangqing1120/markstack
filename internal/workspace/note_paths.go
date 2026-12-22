package workspace

import (
	"path/filepath"
	"sort"
)

func NoteRelatives(root string, nodes []Node) []string {
	if root == "" {
		return nil
	}
	if daemon := PeekVaultDaemon(root); daemon != nil {
		if snap := daemon.Snapshot(); snap != nil && snap.Ready {
			out := snap.NoteRelatives()
			if len(nodes) > 0 {
				var seenExtra map[string]struct{}
				added := false
				for _, node := range nodes {
					if node.Dir || !IsMarkdown(node.Path) {
						continue
					}
					rel, err := filepath.Rel(root, node.Path)
					if err != nil || !filepath.IsLocal(rel) {
						continue
					}
					relSlash := filepath.ToSlash(rel)
					if _, ok := snap.Notes[relSlash]; ok {
						continue
					}
					if seenExtra == nil {
						seenExtra = make(map[string]struct{}, 4)
					}
					if _, dup := seenExtra[relSlash]; dup {
						continue
					}
					seenExtra[relSlash] = struct{}{}
					out = append(out, relSlash)
					added = true
				}
				if added {
					sort.Strings(out)
				}
			}
			return out
		}
	}
	var out []string
	for _, node := range nodes {
		if node.Dir {
			continue
		}
		if IsMarkdown(node.Path) {
			if rel, err := filepath.Rel(root, node.Path); err == nil && filepath.IsLocal(rel) {
				out = append(out, filepath.ToSlash(rel))
			}
		}
	}
	sort.Strings(out)
	return out
}
