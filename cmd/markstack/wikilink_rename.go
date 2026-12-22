package main

import (
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/workspace"
)

// rewriteWorkspaceMarkdownLinks updates relative Markdown links across the
// workspace whenever a Markdown file is renamed inside state.session.Root.
func (state *model) rewriteWorkspaceMarkdownLinks(oldAbsPath, newAbsPath string) {
	root := workspace.CleanResolvedPath(state.session.Root)
	files := workspace.NoteRelatives(state.session.Root, state.session.Nodes)
	rename, ok := workspace.NewNoteRename(root, oldAbsPath, newAbsPath, files)
	if !ok {
		return
	}
	openByPath := make(map[string]int, len(state.session.Tabs))
	for i, tab := range state.session.Tabs {
		if tab.Path != "" {
			openByPath[workspace.CleanResolvedPath(tab.Path)] = i
		}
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
		patches := rename.Patches(rel, content)
		if len(patches) == 0 {
			continue
		}
		if isOpen {
			doc := state.session.Tabs[openIdx]
			if !doc.ReadOnly() && !state.documentComposing(doc) {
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
		encoded, encodeErr := snap.EncodePatches(patches)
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
