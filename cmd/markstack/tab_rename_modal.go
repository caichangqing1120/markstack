package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func closeTabRenameModal(state *model) {
	state.tree.tabRename = tabRenameModalState{}
	switch state.mode {
	case renderedMode:
		switch {
		case state.rich.active && state.rich.rect.Width > 0:
			state.focusRequest, state.focusReset = richInputID, true
		case state.codeBlock.active:
			state.focusRequest, state.focusReset = codeInputID, true
		case state.table.active:
			state.focusRequest, state.focusReset = tableInputID, true
		case (state.html.active || state.html.atomic) && state.html.inputRect.Width > 0:
			state.focusRequest, state.focusReset = htmlInputID, true
		case state.selection.active:
			state.focusRequest, state.focusReset = renderedSelectionID, true
		default:
			state.focusRequest, state.focusReset = renderedModeID, true
		}
	case readMode:
		state.focusRequest, state.focusReset = readModeID, true
	default:
		state.deferEditingFocus()
	}
	state.invalidator.Invalidate()
}
func applyTabRename(state *model) {
	modal := &state.tree.tabRename
	if !modal.open || modal.editor == nil {
		return
	}
	if _, composing := modal.editor.Composition(); composing {
		return
	}
	name := strings.TrimSpace(modal.editor.String())
	if name == "" {
		msg := state.local("请输入文件名", "Enter a file name")
		modal.errMsg = msg
		state.message = msg
		state.invalidator.Invalidate()
		return
	}
	if modal.tabIndex < 0 || modal.tabIndex >= len(state.session.Tabs) {
		closeTabRenameModal(state)
		return
	}
	beforeDocPath := state.session.Tabs[modal.tabIndex].Path
	oldPath, newPath, err := state.session.RenameDocument(modal.tabIndex, name)
	postRenameConflict := err != nil && oldPath != "" && newPath != "" && oldPath != newPath && errors.Is(err, workspace.ErrConflict)
	if err != nil && !postRenameConflict {
		msg := err.Error()
		if errors.Is(err, workspace.ErrRenameTargetExists) {
			msg = state.local("目标文件名已存在", "A file with that name already exists")
		}
		modal.errMsg = msg
		state.message = msg
		state.invalidator.Invalidate()
		return
	}
	var recentErr error
	if oldPath != "" && newPath != "" && oldPath != newPath {
		if state.session.Root != "" {
			root := state.session.Root
			if resolved, evalErr := filepath.EvalSymlinks(root); evalErr == nil {
				root = resolved
			}
			if rel, relErr := filepath.Rel(root, oldPath); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				state.rewriteWorkspaceMarkdownLinks(oldPath, newPath)
				state.tree.rebaseCollapsedNodes(oldPath, newPath)
				if state.tree.selection == oldPath || state.tree.selection == beforeDocPath {
					state.tree.selection = newPath
				}
			}
		}
		recentErr = state.persistence.recents.RewritePaths(state.persistence.recentStore, oldPath, newPath)
		state.navHistory.rename(oldPath, newPath)
		publication.MoveProfiles(state.settingsStore, oldPath, newPath, nil)
		_ = state.persistence.snapshots.MigrateBucket(oldPath, newPath)
		if beforeDocPath != "" && beforeDocPath != oldPath && beforeDocPath != newPath {
			_ = state.persistence.snapshots.MigrateBucket(beforeDocPath, newPath)
		}
		if state.panels.localHistory.open && (state.panels.localHistory.filePath == oldPath || state.panels.localHistory.filePath == beforeDocPath) {
			state.panels.localHistory.filePath = newPath
		}
	}
	state.resetDocumentView()
	renamedTitle := name
	var renamedDoc *session.Document
	if modal.tabIndex < len(state.session.Tabs) {
		renamedDoc = state.session.Tabs[modal.tabIndex]
		renamedTitle = renamedDoc.Title
	}
	closeTabRenameModal(state)
	if postRenameConflict {
		for _, tab := range state.session.Tabs {
			if tab != nil && (tab == renamedDoc || tab.Path == newPath) {
				state.observeDisk(tab, true)
			}
		}
		state.message = fmt.Sprintf(state.local("已重命名为 %s，但磁盘文件已更改", "Renamed to %s, but file changed on disk"), renamedTitle)
		state.invalidator.Invalidate()
		return
	}
	if recentErr != nil {
		state.message = state.local("已重命名，但最近记录未保存：", "Renamed, but failed to update recents: ") + recentErr.Error()
		return
	}
	state.message = state.local("已重命名为 ", "Renamed to ") + renamedTitle
	offerMovedArticleAssets(state, renamedDoc, oldPath, "")
}
