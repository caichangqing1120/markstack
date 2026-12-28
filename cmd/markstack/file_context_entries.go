package main

import (
	"github.com/vivaui/viva/components"
	"markstack/internal/icons"
	"markstack/internal/workspace"
)

func buildFileContextEntries(state *model) []fileMenuEntry {
	ctx := state.tree.itemMenu
	local := state.local
	switch ctx.kind {
	case fileContextTreeNode:
		path := ctx.path
		if path == "" || state.session.Root == "" {
			return nil
		}
		var entries []fileMenuEntry
		if ctx.isDir {
			entries = append(entries,
				fileMenuEntry{
					option: components.DropdownMenuItem{ID: fileCtxNewFileID, Label: local("新建 Markdown 文件", "New Markdown File"), Icon: icons.FilePlus2},
					action: func() {
						state.tree.selection = path
						state.beginFileAction(fileActionCreateFile)
					},
				},
				fileMenuEntry{
					option: components.DropdownMenuItem{ID: fileCtxNewFolderID, Label: local("新建文件夹", "New Folder"), Icon: icons.FolderPlus},
					action: func() {
						state.tree.selection = path
						state.beginFileAction(fileActionCreateFolder)
					},
				},
				fileMenuEntry{
					option: components.DropdownMenuItem{ID: fileCtxOpenAsRootID, Label: local("设为工作区根目录", "Open as Workspace Root"), Icon: icons.FolderInput},
					action: func() {
						switchWorkspaceRoot(state, path)
					},
				},
			)
		} else {
			entries = append(entries, fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxOpenID, Label: local("打开", "Open"), Icon: icons.FileText},
				action: func() {
					state.tree.selection = path
					state.openFile(path)
				},
			})
			if workspace.IsMarkdown(path) {
				entries = append(entries, state.panels.refPane.menuEntry(state, nil, path))
			}
		}
		entries = append(entries,
			fileMenuEntry{separator: true},
			fileMenuEntry{
				option: components.DropdownMenuItem{
					ID:       fileCtxRenameID,
					Label:    local("重命名…", "Rename…"),
					Icon:     icons.Pencil,
					Disabled: !workspace.RenameAvailable(),
				},
				action: func() {
					state.tree.selection = path
					state.beginFileAction(fileActionRename)
				},
			},
			fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxCopyPathID, Label: local("复制路径", "Copy Path"), Icon: icons.Copy},
				action: func() { copyPathWithToast(state, path) },
			},
			fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxRevealID, Label: revealInFileManagerLabel(state.local), Icon: icons.ExternalLink},
				action: func() { revealPathWithToast(state, path) },
			},
			fileMenuEntry{separator: true},
			fileMenuEntry{
				option: components.DropdownMenuItem{
					ID:       fileCtxTrashID,
					Label:    local("移到回收站…", "Move to Trash…"),
					Icon:     icons.Trash2,
					Variant:  components.DropdownMenuItemDestructive,
					Disabled: !workspace.TrashAvailable(),
				},
				action: func() {
					state.tree.selection = path
					state.beginFileAction(fileActionTrashConfirm)
				},
			},
		)
		return entries
	case fileContextTreeEmpty:
		if state.session.Root == "" {
			return nil
		}
		return []fileMenuEntry{
			{
				option: components.DropdownMenuItem{ID: fileCtxNewFileID, Label: local("新建 Markdown 文件", "New Markdown File"), Icon: icons.FilePlus2},
				action: func() {
					state.tree.selection = ""
					state.beginFileAction(fileActionCreateFile)
					state.tree.fileActionTarget = state.session.Root
				},
			},
			{
				option: components.DropdownMenuItem{ID: fileCtxNewFolderID, Label: local("新建文件夹", "New Folder"), Icon: icons.FolderPlus},
				action: func() {
					state.tree.selection = ""
					state.beginFileAction(fileActionCreateFolder)
					state.tree.fileActionTarget = state.session.Root
				},
			},
			{separator: true},
			{
				option: components.DropdownMenuItem{ID: fileCtxRefreshID, Label: local("刷新工作区", "Refresh Workspace"), Icon: icons.RefreshCw},
				action: state.refresh,
			},
		}
	case fileContextTab:
		if ctx.tabIndex < 0 || ctx.tabIndex >= len(state.session.Tabs) {
			return nil
		}
		tabIdx := ctx.tabIndex
		doc := state.session.Tabs[tabIdx]
		renameDisabled := doc.Path != "" && !workspace.RenameAvailable()
		entries := []fileMenuEntry{
			{
				option: components.DropdownMenuItem{
					ID:       fileCtxRenameID,
					Label:    local("重命名…", "Rename…"),
					Icon:     icons.Pencil,
					Disabled: renameDisabled,
				},
				action: func() { openTabRenameModal(state, tabIdx) },
			},
		}
		if doc.Kind == workspace.MarkdownKind {
			entries = append(entries, state.panels.refPane.menuEntry(state, doc, ""))
		}
		if doc.Path != "" {
			docPath := doc.Path
			entries = append(entries,
				fileMenuEntry{
					option: components.DropdownMenuItem{ID: fileCtxCopyPathID, Label: local("复制路径", "Copy Path"), Icon: icons.Copy},
					action: func() { copyPathWithToast(state, docPath) },
				},
				fileMenuEntry{
					option: components.DropdownMenuItem{ID: fileCtxRevealID, Label: revealInFileManagerLabel(state.local), Icon: icons.ExternalLink},
					action: func() { revealPathWithToast(state, docPath) },
				},
			)
		} else {
			entries = append(entries, fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxSaveAsID, Label: local("保存为…", "Save As…"), Icon: icons.SaveAll},
				action: func() {
					if state.prepareDocumentNavigation() {
						state.session.Active = tabIdx
						state.resetDocumentView()
						state.saveActive(true)
					}
				},
			})
		}
		entries = append(entries,
			fileMenuEntry{separator: true},
			fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxCloseTabID, Label: local("关闭标签", "Close Tab"), Icon: icons.X},
				action: func() {
					if state.prepareDocumentNavigation() {
						state.session.RequestClose(tabIdx)
						state.resetDocumentView()
					}
				},
			},
		)
		if len(state.session.Tabs) > 1 {
			entries = append(entries, fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxCloseOthersID, Label: local("关闭其他未修改标签", "Close Other Clean Tabs"), Inset: true},
				action: func() {
					if state.prepareDocumentNavigation() {
						closeOtherCleanTabs(state, tabIdx)
					}
				},
			})
		}
		return entries
	case fileContextWorkspaceRoot:
		root := state.session.Root
		if root == "" {
			return nil
		}
		parent, hasParent := parentWorkspaceDir(root)
		return []fileMenuEntry{
			{
				option: components.DropdownMenuItem{
					ID:       wsCtxParentID,
					Label:    local("返回上一级目录", "Open Parent Folder"),
					Icon:     icons.ArrowUp,
					Disabled: !hasParent,
				},
				action: func() { switchWorkspaceRoot(state, parent) },
			},
			{
				option: components.DropdownMenuItem{
					ID:    wsCtxSwitchID,
					Label: local("切换文件夹…", "Switch Folder…"),
					Icon:  icons.FolderOpen,
				},
				action: state.openFolder,
			},
			{
				option: components.DropdownMenuItem{
					ID:    wsCtxCloseID,
					Label: local("关闭工作区", "Close Workspace"),
					Icon:  icons.FolderX,
				},
				action: func() { closeWorkspace(state) },
			},
			{separator: true},
			{
				option: components.DropdownMenuItem{
					ID:    fileCtxCopyPathID,
					Label: local("复制路径", "Copy Path"),
					Icon:  icons.Copy,
				},
				action: func() { copyPathWithToast(state, root) },
			},
			{
				option: components.DropdownMenuItem{
					ID:    fileCtxRevealID,
					Label: revealInFileManagerLabel(state.local),
					Icon:  icons.ExternalLink,
				},
				action: func() { revealPathWithToast(state, root) },
			},
		}
	default:
		return nil
	}
}
