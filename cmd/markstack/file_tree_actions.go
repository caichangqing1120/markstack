package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"markstack/internal/workspace/treeindex"
)

type fileActionKind uint8

const (
	fileActionNone fileActionKind = iota
	fileActionCreateFile
	fileActionCreateFolder
	fileActionRename
	fileActionTrashConfirm
)

func (state *model) beginFileAction(action fileActionKind) {
	state.chrome.fileMenuOpen = false
	if state.session.Root == "" {
		state.message = state.local("请先打开工作区", "Open a workspace folder first")
		return
	}
	currentPath := ""
	if current := state.session.Current(); current != nil {
		currentPath = current.Path
	}
	selected := treeindex.SelectedNode(state.tree.selection, currentPath, state.session.Root)
	if action == fileActionRename || action == fileActionTrashConfirm {
		if selected == "" {
			state.message = state.local("请先选择文件或文件夹", "Select a file or folder first")
			return
		}
	}
	state.tree.fileAction = action
	state.tree.fileActionTarget = selected
	if action == fileActionCreateFile || action == fileActionCreateFolder {
		parent := state.session.Root
		if selected != "" {
			if info, err := os.Lstat(selected); err == nil && info.IsDir() {
				parent = selected
			} else {
				parent = filepath.Dir(selected)
			}
		}
		state.tree.fileActionTarget = parent
	}
	if action == fileActionTrashConfirm {
		state.invalidator.Invalidate()
		return
	}
	name := ""
	isDir := false
	if action == fileActionRename {
		name = filepath.Base(selected)
		if info, err := os.Lstat(selected); err == nil && info.IsDir() {
			isDir = true
		}
	}
	state.tree.nameInput.Editor = text.NewEditor(name)
	if name != "" {
		selectFileNameStem(state.tree.nameInput.Editor, name, isDir)
	}
	state.focusRequest, state.focusReset = treeNameID, true
	state.invalidator.Invalidate()
}

func (state *model) cancelFileAction() {
	state.tree.fileAction = fileActionNone
	state.tree.fileActionTarget = ""
	state.tree.nameRect = ui.Rect{}
	state.invalidator.Invalidate()
}

func (state *model) applyFileAction() {
	if state.tree.fileAction == fileActionNone || state.tree.fileAction == fileActionTrashConfirm {
		return
	}
	if state.tree.nameInput.Editor != nil {
		if _, composing := state.tree.nameInput.Editor.Composition(); composing {
			return
		}
	}
	name := strings.TrimSpace(state.tree.nameInput.Editor.String())
	if name == "" {
		state.message = state.local("请输入名称", "Enter a name")
		return
	}
	root := state.session.Root
	var resultPath string
	var recentErr error
	var postRenameConflict bool
	var conflictDocs []*session.Document
	switch state.tree.fileAction {
	case fileActionCreateFile:
		if filepath.Ext(name) == "" {
			name += ".md"
		}
		resultPath = filepath.Join(state.tree.fileActionTarget, name)
		relative, err := filepath.Rel(root, resultPath)
		if err != nil {
			state.message = err.Error()
			return
		}
		snapshot, err := workspace.CreateMarkdown(root, relative, nil)
		if err != nil {
			state.message = err.Error()
			return
		}
		if state.openFile(snapshot.Path) {
			state.session.Current().InitializeEmptyNewline(state.preferences.NewlineForNewFiles())
		}
		resultPath = snapshot.Path
	case fileActionCreateFolder:
		resultPath = filepath.Join(state.tree.fileActionTarget, name)
		relative, err := filepath.Rel(root, resultPath)
		if err != nil {
			state.message = err.Error()
			return
		}
		if err := workspace.CreateFolder(root, relative); err != nil {
			state.message = err.Error()
			return
		}
	case fileActionRename:
		oldPath := state.tree.fileActionTarget
		resultPath = filepath.Join(filepath.Dir(oldPath), name)
		beforeNodes := state.session.Nodes
		beforePaths := make(map[*session.Document]string, len(state.session.Tabs))
		for _, tab := range state.session.Tabs {
			if tab != nil && tab.Path != "" {
				beforePaths[tab] = tab.Path
			}
		}
		if err := state.session.RenameNode(oldPath, name); err != nil {
			if oldPath != "" && resultPath != "" && oldPath != resultPath && errors.Is(err, workspace.ErrConflict) {
				for _, tab := range state.session.Tabs {
					if tab != nil && tab.Path != "" && beforePaths[tab] != "" && tab.Path != beforePaths[tab] {
						conflictDocs = append(conflictDocs, tab)
					}
				}
			}
			if len(conflictDocs) == 0 {
				state.message = err.Error()
				if errors.Is(err, workspace.ErrRenameTargetExists) {
					state.message = state.local("目标名称已存在", "A file or folder with that name already exists")
				}
				return
			}
			postRenameConflict = true
		}
		if oldPath != "" && resultPath != "" && oldPath != resultPath {
			state.rewriteWorkspaceMarkdownLinks(oldPath, resultPath)
			state.tree.rebaseCollapsedNodes(oldPath, resultPath)
			recentErr = state.persistence.recents.RewritePaths(state.persistence.recentStore, oldPath, resultPath)
			state.navHistory.rename(oldPath, resultPath)
			state.persistence.sessionWriter.markDirty()
			publication.MoveProfiles(state.settingsStore, oldPath, resultPath, beforeNodes)
			migrateSnapshotBuckets(state.persistence.snapshots, oldPath, resultPath, beforeNodes)
			if state.panels.localHistory.open && workspace.HasPathPrefix(state.panels.localHistory.filePath, oldPath) {
				state.panels.localHistory.filePath = workspace.RebasePath(state.panels.localHistory.filePath, oldPath, resultPath)
			}
		}
		state.resetDocumentView()
		if !postRenameConflict {
			if doc := state.session.Current(); doc != nil {
				offerMovedArticleAssets(state, doc, beforePaths[doc], "")
			}
		}
	}
	if nodes, err := workspace.Scan(root); err == nil {
		state.session.Nodes = mergeLazyExpandedSubtrees(state, nodes)
		state.tree.invalidateTreeCache()
	}
	state.tree.selection = resultPath
	state.cancelFileAction()
	if state.session.Current().Path == resultPath {
		state.deferEditingFocus()
	}
	if postRenameConflict {
		for _, doc := range conflictDocs {
			state.observeDisk(doc, true)
		}
		state.message = state.local("已重命名，但磁盘文件已更改", "Renamed, but file changed on disk")
		state.invalidator.Invalidate()
		return
	}
	state.message = state.local("已完成文件操作", "File operation completed")
	if recentErr != nil {
		state.message = state.local("最近记录未保存：", "Failed to save recent items: ") + recentErr.Error()
	}
}

func migrateSnapshotBuckets(store session.SnapshotStore, oldPath, newPath string, nodes []workspace.Node) {
	if store.Dir == "" || oldPath == "" || newPath == "" || oldPath == newPath {
		return
	}
	if _, err := os.Stat(store.Dir); err != nil {
		return
	}
	_ = store.MigrateBucket(oldPath, newPath)
	for _, node := range nodes {
		if node.Dir || node.Path == oldPath || !workspace.HasPathPrefix(node.Path, oldPath) {
			continue
		}
		_ = store.MigrateBucket(node.Path, workspace.RebasePath(node.Path, oldPath, newPath))
	}
}

func (state *fileTreeController) rebaseCollapsedNodes(oldPath, newPath string) {
	updated := make(map[string]bool, len(state.collapsed))
	for path, value := range state.collapsed {
		if workspace.HasPathPrefix(path, oldPath) {
			path = workspace.RebasePath(path, oldPath, newPath)
		}
		updated[path] = value
	}
	state.collapsed = updated
	if len(state.lazyExpanded) > 0 {
		lazy := make(map[string]bool, len(state.lazyExpanded))
		for path, value := range state.lazyExpanded {
			if workspace.HasPathPrefix(path, oldPath) {
				path = workspace.RebasePath(path, oldPath, newPath)
			}
			lazy[path] = value
		}
		state.lazyExpanded = lazy
	}
	state.invalidateTreeCache()
}

func (state *model) confirmTreeTrash() {
	if state.tree.fileAction != fileActionTrashConfirm {
		return
	}
	result, err := state.session.TrashNode(state.tree.fileActionTarget)
	if err != nil {
		state.cancelFileAction()
		state.message = err.Error()
		return
	}
	old := state.tree.fileActionTarget
	recentErr := state.persistence.recents.RewritePaths(state.persistence.recentStore, old, "")
	for path := range state.tree.collapsed {
		if workspace.HasPathPrefix(path, old) {
			delete(state.tree.collapsed, path)
		}
	}
	for path := range state.tree.lazyExpanded {
		if workspace.HasPathPrefix(path, old) {
			delete(state.tree.lazyExpanded, path)
		}
	}
	state.tree.invalidateTreeCache()
	state.tree.trashResult = result
	state.tree.selection = ""
	state.cancelFileAction()
	state.resetDocumentView()
	state.message = state.local("已移到系统回收站", "Moved to Trash")
	if recentErr != nil {
		state.message = state.local("最近记录未保存：", "Failed to save recent items: ") + recentErr.Error()
	}
}
