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
	root := workspace.CleanResolvedPath(state.session.Root)
	if root == "" || !workspace.IsMarkdown(oldAbsPath) || !workspace.IsMarkdown(newAbsPath) {
		return
	}
	files := workspace.NoteRelatives(state.session.Root, state.session.Nodes)
	oldClean := workspace.CleanResolvedPath(oldAbsPath)
	newClean := workspace.CleanResolvedPath(newAbsPath)

	openByPath := make(map[string]int, len(state.session.Tabs))
	for i, tab := range state.session.Tabs {
		if tab.Path != "" {
			openByPath[workspace.CleanResolvedPath(tab.Path)] = i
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
		preIndex    workspace.WikiLinkRewriteIndex
		postIndex   workspace.WikiLinkRewriteIndex
	)
	if haveWikiRel {
		oldRelSlash = path.Clean(filepath.ToSlash(oldRelToRoot))
		newRelSlash = path.Clean(filepath.ToSlash(newRelToRoot))
		newBase = strings.TrimSuffix(path.Base(newRelSlash), path.Ext(newRelSlash))
		newNoExt = strings.TrimSuffix(newRelSlash, path.Ext(newRelSlash))
		preIndex = workspace.NewWikiLinkRewriteIndex(files, oldRelSlash, newRelSlash, true)
		postIndex = workspace.NewWikiLinkRewriteIndex(files, oldRelSlash, newRelSlash, false)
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
		if !workspace.HasLocalMarkdownLinkCandidate(content) {
			continue
		}
		var parsedLinks workspace.LinkIndex
		parsedLinks.Update(content)
		var patches []session.Patch
		docDir := filepath.Dir(docAbs)
		for _, lnk := range parsedLinks.Links {
			parsed, local := workspace.MarkdownLinkURL(lnk.Destination)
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
			nextDest := workspace.EscapeMarkdownRelPath(filepath.ToSlash(nextRel))
			if parsed.Fragment != "" {
				nextDest += "#" + parsed.Fragment
			}
			if nextDest == lnk.Destination {
				continue
			}
			// Find destination slice right after "](" inside [lnk.closing : lnk.end]
			if strings.HasPrefix(lnk.Destination, workspace.WikiLinkSchemePrefix) {
				continue
			}
			sub := content[lnk.Closing:lnk.End]
			pos := strings.Index(sub, lnk.Destination)
			if pos < 0 {
				continue
			}
			dStart := lnk.Closing + pos
			patches = append(patches, session.Patch{
				Start: dStart,
				End:   dStart + len(lnk.Destination),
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
				if !workspace.WikiLinkMatchesRenamedTarget(preIndex, relSlash, wl.Target, oldRelSlash) {
					continue
				}
				replacementTarget := newNoExt
				if !strings.ContainsRune(wl.Target, '/') && path.Dir(oldRelSlash) == path.Dir(newRelSlash) {
					if path.Dir(relSlash) == path.Dir(newRelSlash) || postIndex.UniqueBase(newRelSlash) {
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
