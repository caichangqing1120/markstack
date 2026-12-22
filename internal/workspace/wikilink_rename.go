package workspace

import (
	"path"
	"path/filepath"
	"strings"
)

type WikiLinkRewriteIndex struct {
	exactLower  map[string]string
	byBaseLower map[string][]string
}

func NewWikiLinkRewriteIndex(files []string, oldRelSlash, newRelSlash string, preRename bool) WikiLinkRewriteIndex {
	idx := WikiLinkRewriteIndex{
		exactLower:  make(map[string]string, len(files)+1),
		byBaseLower: make(map[string][]string, len(files)+1),
	}
	add := func(rel string) {
		clean := path.Clean(filepath.ToSlash(rel))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return
		}
		lower := strings.ToLower(clean)
		if _, exists := idx.exactLower[lower]; exists {
			return
		}
		idx.exactLower[lower] = clean
		base := strings.ToLower(path.Base(clean))
		idx.byBaseLower[base] = append(idx.byBaseLower[base], clean)
	}
	sameIgnoreCase := strings.EqualFold(oldRelSlash, newRelSlash)
	for _, rel := range files {
		clean := path.Clean(filepath.ToSlash(rel))
		if preRename {
			if strings.EqualFold(clean, newRelSlash) && !sameIgnoreCase {
				continue
			}
			if sameIgnoreCase && strings.EqualFold(clean, newRelSlash) {
				add(oldRelSlash)
				continue
			}
		} else {
			if strings.EqualFold(clean, oldRelSlash) && !sameIgnoreCase {
				continue
			}
			if sameIgnoreCase && strings.EqualFold(clean, oldRelSlash) {
				add(newRelSlash)
				continue
			}
		}
		add(clean)
	}
	if preRename {
		add(oldRelSlash)
	} else {
		add(newRelSlash)
	}
	return idx
}

func (idx WikiLinkRewriteIndex) UniqueBase(relSlash string) bool {
	base := strings.ToLower(path.Base(relSlash))
	return len(idx.byBaseLower[base]) <= 1
}

func WikiLinkMatchesRenamedTarget(preIndex WikiLinkRewriteIndex, fromRel, rawTarget, oldRelSlash string) bool {
	target := strings.TrimSpace(filepath.ToSlash(rawTarget))
	if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "/") || strings.ContainsRune(target, '\x00') {
		return false
	}
	candidates := []string{target}
	if path.Ext(target) == "" {
		candidates = append(candidates, target+".md", target+".markdown")
	}
	fromDir := "."
	if fromRel != "" {
		fromDir = path.Dir(fromRel)
	}
	// 1. Relative to current document directory.
	for _, cand := range candidates {
		cleaned := path.Clean(path.Join(fromDir, cand))
		if got, ok := preIndex.exactLower[strings.ToLower(cleaned)]; ok {
			return strings.EqualFold(got, oldRelSlash)
		}
	}
	// 2. Relative to workspace root.
	for _, cand := range candidates {
		cleaned := path.Clean(cand)
		if got, ok := preIndex.exactLower[strings.ToLower(cleaned)]; ok {
			return strings.EqualFold(got, oldRelSlash)
		}
	}
	// 3. Unique basename across vault when target has no '/'.
	if strings.ContainsRune(target, '/') {
		return false
	}
	var matched []string
	seen := make(map[string]struct{}, 2)
	for _, cand := range candidates {
		for _, hit := range preIndex.byBaseLower[strings.ToLower(cand)] {
			if _, ok := seen[hit]; !ok {
				seen[hit] = struct{}{}
				matched = append(matched, hit)
			}
		}
	}
	return len(matched) == 1 && strings.EqualFold(matched[0], oldRelSlash)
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
