package workspace

import (
	"path"
	"path/filepath"
	"strings"
)

// A rename can be observed before, during or after the workspace index is
// refreshed. Exclude both spellings from the common set and add each to exactly
// one side. Keep distinct case-sensitive files in the common set.
func renameIndexes(files []string, oldRel, newRel string) (before, after *WikiLinkIndex) {
	before, after = NewWikiLinkIndex(nil), NewWikiLinkIndex(nil)
	for _, rel := range files {
		rel = path.Clean(filepath.ToSlash(rel))
		if rel == oldRel || rel == newRel {
			continue
		}
		before.Add(rel)
		after.Add(rel)
	}
	before.Add(oldRel)
	after.Add(newRel)
	return before, after
}

// replacementTarget keeps the old shorthand when it still opens the renamed
// file. Qualify a shadowed name by extension, path, or an explicit relative
// path. Never substitute another note on a basename tie.
func (r NoteRename) replacementTarget(from, original string) (string, bool) {
	if original == "" {
		return "", false
	}
	old, ok := r.before.resolve(from, original, true)
	if !ok || old != r.oldRel {
		return "", false
	}
	keepExt := path.Ext(original) != ""
	check := func(candidate string) (string, bool) {
		if strings.ContainsAny(candidate, "#|[]\r\n") {
			return "", false
		}
		if !keepExt {
			short := strings.TrimSuffix(candidate, path.Ext(candidate))
			if got, ok := r.after.resolve(from, short, true); ok && got == r.newRel {
				return short, true
			}
		}
		if got, ok := r.after.resolve(from, candidate, true); ok && got == r.newRel {
			return candidate, true
		}
		return "", false
	}
	if !strings.ContainsRune(original, '/') && path.Dir(r.oldRel) == path.Dir(r.newRel) {
		if candidate, ok := check(path.Base(r.newRel)); ok {
			return candidate, true
		}
	}
	if candidate, ok := check(r.newRel); ok {
		return candidate, true
	}
	relative, err := filepath.Rel(filepath.FromSlash(path.Dir(from)), filepath.FromSlash(r.newRel))
	if err != nil {
		return "", false
	}
	return check(filepath.ToSlash(relative))
}

func EscapeMarkdownRelPath(relSlash string) string {
	parts := strings.Split(relSlash, "/")
	for i, seg := range parts {
		if seg == "." || seg == ".." || seg == "" {
			continue
		}
		parts[i] = EscapeMarkdownPathSegment(seg)
	}
	return strings.Join(parts, "/")
}

func EscapeMarkdownPathSegment(seg string) string {
	needsEscape := false
	for i := 0; i < len(seg); i++ {
		switch seg[i] {
		case ' ', '#', '?', '(', ')', '%', '<', '>':
			needsEscape = true
		}
		if needsEscape {
			break
		}
	}
	if !needsEscape {
		return seg
	}
	var b strings.Builder
	b.Grow(len(seg) + 6)
	for i := 0; i < len(seg); i++ {
		switch seg[i] {
		case ' ':
			b.WriteString("%20")
		case '#':
			b.WriteString("%23")
		case '?':
			b.WriteString("%3F")
		case '(':
			b.WriteString("%28")
		case ')':
			b.WriteString("%29")
		case '%':
			b.WriteString("%25")
		case '<':
			b.WriteString("%3C")
		case '>':
			b.WriteString("%3E")
		default:
			b.WriteByte(seg[i])
		}
	}
	return b.String()
}
