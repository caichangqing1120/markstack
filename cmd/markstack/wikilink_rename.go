package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

// rewriteWorkspaceMarkdownLinks updates relative Markdown links across the
// workspace whenever a Markdown file is renamed inside state.session.Root.
func (state *model) rewriteWorkspaceMarkdownLinks(oldAbsPath, newAbsPath string) {
	root := evalPathClean(state.session.Root)
	if root == "" || !workspace.IsMarkdown(oldAbsPath) || !workspace.IsMarkdown(newAbsPath) {
		return
	}
	files := state.workspaceMarkdownRelatives()
	oldClean := evalPathClean(oldAbsPath)
	newClean := evalPathClean(newAbsPath)

	openByPath := make(map[string]int, len(state.session.Tabs))
	for i, tab := range state.session.Tabs {
		if tab.Path != "" {
			openByPath[evalPathClean(tab.Path)] = i
		}
	}

	oldRelToRoot, oldRelErr := filepath.Rel(root, oldClean)
	newRelToRoot, newRelErr := filepath.Rel(root, newClean)
	haveWikiRel := oldRelErr == nil && newRelErr == nil
	var (
		oldRelSlash string
		newRelSlash string
		newBase     string
		newNoExt    string
		preIndex    wikiLinkRewriteIndex
		postIndex   wikiLinkRewriteIndex
	)
	if haveWikiRel {
		oldRelSlash = path.Clean(filepath.ToSlash(oldRelToRoot))
		newRelSlash = path.Clean(filepath.ToSlash(newRelToRoot))
		newBase = strings.TrimSuffix(path.Base(newRelSlash), path.Ext(newRelSlash))
		newNoExt = strings.TrimSuffix(newRelSlash, path.Ext(newRelSlash))
		preIndex = buildWikiLinkRewriteIndex(files, oldRelSlash, newRelSlash, true)
		postIndex = buildWikiLinkRewriteIndex(files, oldRelSlash, newRelSlash, false)
	}

	failedWrites := 0
	for _, rel := range files {
		docAbs := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
		var (
			content string
			snap    workspace.Snapshot
		)
		openIdx, isOpen := openByPath[docAbs]
		if isOpen {
			content = state.session.Tabs[openIdx].Text()
		} else {
			info, statErr := os.Lstat(docAbs)
			if statErr != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
				continue
			}
			loaded, loadErr := workspace.Load(docAbs)
			if loadErr != nil || !utf8.ValidString(loaded.Text) {
				continue
			}
			snap = loaded
			content = snap.Text
		}
		if !hasLocalMarkdownLinkCandidate(content) {
			continue
		}
		var parsedLinks localMarkdownLinks
		parsedLinks.update(content)
		var patches []session.Patch
		docDir := filepath.Dir(docAbs)
		for _, lnk := range parsedLinks.links {
			parsed, local := markdownLinkURL(lnk.destination)
			if !local || parsed.Path == "" {
				continue
			}
			resolved := filepath.Clean(filepath.Join(docDir, filepath.FromSlash(parsed.Path)))
			if resolved != oldClean {
				continue
			}
			nextRel, err := filepath.Rel(docDir, newClean)
			if err != nil {
				continue
			}
			nextDest := escapeMarkdownRelPath(filepath.ToSlash(nextRel))
			if parsed.Fragment != "" {
				nextDest += "#" + parsed.Fragment
			}
			if nextDest == lnk.destination {
				continue
			}
			// Find destination slice right after "](" inside [lnk.closing : lnk.end]
			if strings.HasPrefix(lnk.destination, wikiLinkSchemePrefix) {
				continue
			}
			sub := content[lnk.closing:lnk.end]
			pos := strings.Index(sub, lnk.destination)
			if pos < 0 {
				continue
			}
			dStart := lnk.closing + pos
			patches = append(patches, session.Patch{
				Start: dStart,
				End:   dStart + len(lnk.destination),
				Text:  nextDest,
			})
		}
		// Also rewrite literal [[WikiLink]] tokens strictly referencing oldRelSlash.
		if haveWikiRel {
			relSlash := path.Clean(filepath.ToSlash(rel))
			for _, wl := range workspace.ParseWikiLinks([]byte(content)) {
				if wl.Target == "" || wl.TargetStart >= wl.TargetEnd {
					continue
				}
				if !wikiLinkMatchesRenamedTarget(preIndex, relSlash, wl.Target, oldRelSlash) {
					continue
				}
				replacementTarget := newNoExt
				if !strings.ContainsRune(wl.Target, '/') && path.Dir(oldRelSlash) == path.Dir(newRelSlash) {
					if path.Dir(relSlash) == path.Dir(newRelSlash) || postIndex.uniqueBase(newRelSlash) {
						replacementTarget = newBase
					}
				}
				if path.Ext(wl.Target) != "" {
					replacementTarget += path.Ext(newRelSlash)
				}
				if replacementTarget != wl.Target {
					patches = append(patches, session.Patch{
						Start: wl.TargetStart,
						End:   wl.TargetEnd,
						Text:  replacementTarget,
					})
				}
			}
		}
		if len(patches) == 0 {
			continue
		}
		if isOpen {
			doc := state.session.Tabs[openIdx]
			if !doc.ReadOnly() && !state.documentComposing(doc) {
				sort.Slice(patches, func(i, j int) bool { return patches[i].Start < patches[j].Start })
				wasClean := !doc.Dirty()
				beforeSel := doc.Editor.Selection()
				if err := doc.ApplyPatches(patches, beforeSel, text.Range{}); err != nil {
					failedWrites++
				} else if wasClean {
					if err := state.session.Save(openIdx, ""); err != nil {
						failedWrites++
					}
				}
			}
			continue
		}
		sort.Slice(patches, func(i, j int) bool { return patches[i].Start < patches[j].Start })
		sourcePatches := make([]workspace.TextPatch, len(patches))
		for i, patch := range patches {
			sourcePatches[i] = workspace.TextPatch{Start: patch.Start, End: patch.End, Text: patch.Text}
		}
		encoded, encodeErr := snap.EncodePatches(sourcePatches)
		if encodeErr != nil {
			failedWrites++
			continue
		}
		if _, wErr := workspace.Write(snap, encoded); wErr != nil {
			failedWrites++
		}
	}
	if failedWrites > 0 {
		msg := fmt.Sprintf(state.local("已更新链接，但 %d 个文件写入失败", "Updated links, but %d file(s) failed to save"), failedWrites)
		state.message = msg
		state.showToast(msg, msg)
	}
}

type wikiLinkRewriteIndex struct {
	exactLower  map[string]string
	byBaseLower map[string][]string
}

func buildWikiLinkRewriteIndex(files []string, oldRelSlash, newRelSlash string, preRename bool) wikiLinkRewriteIndex {
	idx := wikiLinkRewriteIndex{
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

func (idx wikiLinkRewriteIndex) uniqueBase(relSlash string) bool {
	base := strings.ToLower(path.Base(relSlash))
	return len(idx.byBaseLower[base]) <= 1
}

func wikiLinkMatchesRenamedTarget(preIndex wikiLinkRewriteIndex, fromRel, rawTarget, oldRelSlash string) bool {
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

func escapeMarkdownRelPath(relSlash string) string {
	parts := strings.Split(relSlash, "/")
	for i, seg := range parts {
		if seg == "." || seg == ".." || seg == "" {
			continue
		}
		parts[i] = escapeMarkdownPathSegment(seg)
	}
	return strings.Join(parts, "/")
}

func escapeMarkdownPathSegment(seg string) string {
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
