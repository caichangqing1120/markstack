package workspace

import (
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// NoteRename resolves links against the original vault, then chooses a target
// that is still unambiguous after the rename. Both indexes are shared by all
// open and on-disk notes in one operation.
type NoteRename struct {
	root, oldPath, newPath string
	oldRel, newRel         string
	before, after          *WikiLinkIndex
}

func NewNoteRename(root, oldPath, newPath string, files []string) (NoteRename, bool) {
	if root == "" || !IsMarkdown(oldPath) || !IsMarkdown(newPath) {
		return NoteRename{}, false
	}
	r := NoteRename{root: root, oldPath: CleanResolvedPath(oldPath), newPath: CleanResolvedPath(newPath)}
	old, err := filepath.Rel(root, r.oldPath)
	if err != nil || !filepath.IsLocal(old) {
		return NoteRename{}, false
	}
	next, err := filepath.Rel(root, r.newPath)
	if err != nil || !filepath.IsLocal(next) {
		return NoteRename{}, false
	}
	r.oldRel, r.newRel = filepath.ToSlash(old), filepath.ToSlash(next)
	r.before, r.after = renameIndexes(files, r.oldRel, r.newRel)
	return r, true
}

// Patches returns half-open UTF-8 ranges in the original note. Both the editor
// and the disk snapshot apply these exact edits without regenerating Markdown.
func (r NoteRename) Patches(rel, source string) []TextPatch {
	if r.root == "" || !filepath.IsLocal(filepath.FromSlash(rel)) || !HasLocalMarkdownLinkCandidate(source) {
		return nil
	}
	raw := []byte(source)
	dir := filepath.Dir(filepath.Join(r.root, filepath.FromSlash(rel)))
	next, err := filepath.Rel(dir, r.newPath)
	if err != nil {
		return nil
	}
	dest := EscapeMarkdownRelPath(filepath.ToSlash(next))
	var patches []TextPatch
	for _, link := range scanLocalLinks(raw, nil) {
		// Explicit wikilink: URLs are opaque to relative Markdown path edits.
		if strings.HasPrefix(link.Destination, WikiLinkSchemePrefix) {
			continue
		}
		target, local := MarkdownLinkURL(link.Destination)
		if !local || target.Path == "" || filepath.Join(dir, filepath.FromSlash(target.Path)) != r.oldPath {
			continue
		}
		// Only replace the path. URL parsing decodes fragments, so reassembling a
		// destination from target.Fragment can introduce spaces or a closing ')'.
		original, _, _ := strings.Cut(link.Destination, "#")
		if original == dest || link.Closing < 0 || link.End < link.Closing || link.End > len(source) {
			continue
		}
		at := strings.Index(source[link.Closing:link.End], link.Destination)
		if at < 0 {
			continue
		}
		start := link.Closing + at
		patches = append(patches, TextPatch{Start: start, End: start + len(original), Text: dest})
	}
	from := path.Clean(filepath.ToSlash(rel))
	for _, link := range ParseWikiLinks(raw) {
		if link.TargetStart >= link.TargetEnd {
			continue
		}
		if target, ok := r.replacementTarget(from, link.Target); ok && target != link.Target {
			patches = append(patches, TextPatch{Start: link.TargetStart, End: link.TargetEnd, Text: target})
		}
	}
	sort.Slice(patches, func(i, j int) bool { return patches[i].Start < patches[j].Start })
	return patches
}
