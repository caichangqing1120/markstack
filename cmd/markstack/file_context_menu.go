package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type fileContextTargetKind uint8

const (
	fileContextNone fileContextTargetKind = iota
	fileContextTreeNode
	fileContextTreeEmpty
	fileContextTab
	fileContextWorkspaceRoot
)

type fileContextMenuState struct {
	open        bool
	kind        fileContextTargetKind
	x, y        float32
	menuRect    ui.Rect
	path        string
	isDir       bool
	tabIndex    int
	returnFocus gfx.ID
	scroll      components.MenuScroll
}

type tabRenameModalState struct {
	open     bool
	tabIndex int
	editor   *text.Editor
	input    app.TextInput
	errMsg   string
	lastVal  string
}

var (
	fileCtxScope         = controlTree.ID(page, "file-ctx-scope")
	fileCtxBackdropID    = controlTree.ID(page, "file-ctx-backdrop")
	fileCtxOpenID        = controlTree.ID(page, "file-ctx-open")
	fileCtxNewFileID     = controlTree.ID(page, "file-ctx-new-file")
	fileCtxNewFolderID   = controlTree.ID(page, "file-ctx-new-folder")
	fileCtxRefreshID     = controlTree.ID(page, "file-ctx-refresh")
	fileCtxRenameID      = controlTree.ID(page, "file-ctx-rename")
	fileCtxCopyPathID    = controlTree.ID(page, "file-ctx-copy-path")
	fileCtxRevealID      = controlTree.ID(page, "file-ctx-reveal")
	fileCtxSaveAsID      = controlTree.ID(page, "file-ctx-save-as")
	fileCtxTrashID       = controlTree.ID(page, "file-ctx-trash")
	fileCtxCloseTabID    = controlTree.ID(page, "file-ctx-close-tab")
	fileCtxCloseOthersID = controlTree.ID(page, "file-ctx-close-others")
	fileRenameScope      = controlTree.ID(page, "file-rename-scope")
	fileRenameBackdropID = controlTree.ID(page, "file-rename-backdrop")
	fileRenameInputID    = controlTree.ID(page, "file-rename-input")
	fileRenameCancelID   = controlTree.ID(page, "file-rename-cancel")
	fileRenameApplyID    = controlTree.ID(page, "file-rename-apply")
)

func revealInFileManagerLabel(state *model) string {
	switch runtime.GOOS {
	case "darwin":
		return state.local("在访达中显示", "Reveal in Finder")
	case "windows":
		return state.local("在资源管理器中显示", "Reveal in Explorer")
	default:
		return state.local("在文件管理器中显示", "Reveal in File Manager")
	}
}

func resolveVisibleTreeNode(visible []workspace.Node, target gfx.ID) (workspace.Node, bool) {
	if idx, ok := target.In(folderRows); ok {
		if idx >= 100000 {
			idx -= 100000
		}
		seen := 0
		for _, n := range visible {
			if n.Dir {
				if seen == idx {
					return n, true
				}
				seen++
			}
		}
		return workspace.Node{}, false
	}
	if idx, ok := target.In(fileRows); ok {
		seen := 0
		for _, n := range visible {
			if !n.Dir {
				if seen == idx {
					return n, true
				}
				seen++
			}
		}
	}
	return workspace.Node{}, false
}

func modalBlockingFileContext(state *model) bool {
	return state.settingsOpen || state.palette.query != nil || state.persistence.recentOpen ||
		state.tree.fileAction == fileActionTrashConfirm || state.tree.tabRename.open ||
		state.media.imageInspector.open || state.media.manager.open ||
		state.persistence.diskWatch.confirm != nil || state.session.Pending() != nil ||
		state.panels.localHistory.open || state.sync.conflictModal.open ||
		state.panels.presentation.open || state.panels.vaultHealth.open || state.panels.publication.open ||
		state.panels.vaultGraph.open || state.panels.manuscriptBinder.open ||
		state.panels.changeset.open || state.quickCapture.open
}

func dismissFileContextMenu(state *model) {
	state.tree.itemMenu = fileContextMenuState{}
}

func dismissOtherPopoversForFileContext(state *model) {
	state.chrome.fileMenuOpen = false
	state.chrome.fileMenuSub = components.SubmenuState{}
	state.chrome.formatMenu = markdownMenu{}
	state.chrome.appearanceOpen = false
	state.chrome.statsOpen = false
	state.chrome.docTitleMenuOpen = false
	state.chrome.inPaperTOCPopover = false
	state.slash = slashMenu{}
	state.gutter.closeGutterMenu()
	state.renderedContext.open = false
}

func selectFileNameStem(editor *text.Editor, name string, isDir bool) {
	if editor == nil || name == "" {
		return
	}
	selectEnd := editor.RuneCount()
	if !isDir {
		if ext := filepath.Ext(name); ext != "" && len(ext) < len(name) {
			selectEnd = utf8.RuneCountInString(strings.TrimSuffix(name, ext))
		}
	}
	if selectEnd > 0 {
		editor.SetSelection(text.Range{End: selectEnd})
	}
}

func resolveTreeNodeByPath(visible []workspace.Node, targetPath string) (workspace.Node, bool) {
	if targetPath == "" {
		return workspace.Node{}, false
	}
	for _, n := range visible {
		if n.Path == targetPath {
			return n, true
		}
	}
	return workspace.Node{}, false
}

func handleFileContextPointer(state *model, event gfx.PointerEvent) gfx.EventResult {
	if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonSecondary {
		return gfx.EventResult{}
	}
	if modalBlockingFileContext(state) {
		return gfx.EventResult{}
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	if state.tree.itemMenu.open && contains(state.tree.itemMenu.menuRect, pt) {
		dismissFileContextMenu(state)
		state.invalidator.Invalidate()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	var next fileContextMenuState
	if event.Target == rootSelectID && state.session.Root != "" {
		next = fileContextMenuState{
			open:        true,
			kind:        fileContextWorkspaceRoot,
			x:           event.X,
			y:           event.Y,
			path:        state.session.Root,
			isDir:       true,
			returnFocus: rootSelectID,
		}
	} else if node, ok := resolveVisibleTreeNode(state.visible, event.Target); ok && state.session.Root != "" {
		next = fileContextMenuState{
			open:  true,
			kind:  fileContextTreeNode,
			x:     event.X,
			y:     event.Y,
			path:  node.Path,
			isDir: node.Dir,
		}
	} else if (event.Target == treeOpenRootID || event.Target == treeRenameID || event.Target == treeTrashID) && state.session.Root != "" {
		if node, ok := resolveTreeNodeByPath(state.visible, state.tree.actionNode); ok {
			next = fileContextMenuState{
				open:  true,
				kind:  fileContextTreeNode,
				x:     event.X,
				y:     event.Y,
				path:  node.Path,
				isDir: node.Dir,
			}
		}
	} else if tabIdx, ok := event.Target.In(tabRows); ok && tabIdx >= 0 && tabIdx < len(state.session.Tabs) {
		next = fileContextMenuState{
			open:     true,
			kind:     fileContextTab,
			x:        event.X,
			y:        event.Y,
			tabIndex: tabIdx,
		}
	} else if tabIdx, ok := event.Target.In(tabClose); ok && tabIdx >= 0 && tabIdx < len(state.session.Tabs) {
		next = fileContextMenuState{
			open:     true,
			kind:     fileContextTab,
			x:        event.X,
			y:        event.Y,
			tabIndex: tabIdx,
		}
	} else if !state.showTabBar() && len(state.session.Tabs) > 0 && !state.chrome.fileMenuOpen && state.chrome.formatMenu.trigger.IsZero() && !state.chrome.appearanceOpen && !state.chrome.statsOpen && contains(state.tree.singleDocTitleRect, pt) {
		next = fileContextMenuState{
			open:     true,
			kind:     fileContextTab,
			x:        event.X,
			y:        event.Y,
			tabIndex: 0,
		}
	} else if state.sidebar && !state.workspaceSearch.open && state.session.Root != "" && !state.chrome.fileMenuOpen && state.chrome.formatMenu.trigger.IsZero() && !state.chrome.appearanceOpen && !state.chrome.statsOpen && contains(state.tree.rect, pt) {
		next = fileContextMenuState{
			open: true,
			kind: fileContextTreeEmpty,
			x:    event.X,
			y:    event.Y,
		}
	}
	if !next.open {
		if state.tree.itemMenu.open {
			dismissFileContextMenu(state)
			state.invalidator.Invalidate()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{}
	}
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	switch next.kind {
	case fileContextWorkspaceRoot:
		state.tree.selection = ""
	case fileContextTreeNode:
		state.tree.selection = next.path
	}
	dismissOtherPopoversForFileContext(state)
	state.tree.itemMenu = next
	state.invalidator.Invalidate()
	return gfx.EventResult{Handled: true, Repaint: true}
}

func handleFileContextKey(state *model, event gfx.KeyEvent) gfx.EventResult {
	if state.tree.tabRename.open {
		if state.tree.tabRename.editor != nil {
			if _, composing := state.tree.tabRename.editor.Composition(); composing {
				return gfx.EventResult{}
			}
		}
		if !event.Release {
			switch event.Key {
			case gfx.KeyEnter:
				if event.Target == fileRenameInputID {
					applyTabRename(state)
					return gfx.EventResult{Handled: true, Repaint: true}
				}
			case gfx.KeyEscape:
				closeTabRenameModal(state)
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
		return gfx.EventResult{}
	}
	if !state.tree.itemMenu.open {
		return gfx.EventResult{}
	}
	if !event.Release && event.Key == gfx.KeyEscape {
		ret := state.tree.itemMenu.returnFocus
		dismissFileContextMenu(state)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: ret}
	}
	if !event.Release && event.Modifiers&^gfx.ModifierShift == 0 {
		if target, handled := state.tree.itemMenu.scroll.Navigate(event.Key, event.Target, true); handled {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: target}
		}
	}
	return gfx.EventResult{}
}

func copyPathWithToast(state *model, path string) {
	if path == "" {
		return
	}
	if err := app.SetClipboardText(path); err != nil {
		state.message = state.local("复制路径失败：", "Failed to copy path: ") + err.Error()
		return
	}
	state.showToast("已复制文件路径", "Copied path to clipboard")
}

func revealPathWithToast(state *model, path string) {
	if path == "" {
		return
	}
	go func() {
		if err := app.RevealPath(path); err != nil {
			errText := err.Error()
			_ = state.dispatchUIAsync(context.Background(), func() {
				state.message = state.local("无法在文件管理器中显示：", "Could not reveal path: ") + errText
				state.invalidator.Invalidate()
			})
		}
	}()
}

func closeOtherCleanTabs(state *model, keepIndex int) {
	if keepIndex < 0 || keepIndex >= len(state.session.Tabs) {
		return
	}
	keepDoc := state.session.Tabs[keepIndex]
	skippedDirty := 0
	closed := 0
	for i := len(state.session.Tabs) - 1; i >= 0; i-- {
		doc := state.session.Tabs[i]
		if doc == keepDoc {
			continue
		}
		if doc.Dirty() || state.documentComposing(doc) {
			skippedDirty++
			continue
		}
		if state.session.RequestClose(i) {
			closed++
		}
	}
	for i, doc := range state.session.Tabs {
		if doc == keepDoc {
			state.session.Active = i
			break
		}
	}
	state.resetDocumentView()
	if skippedDirty > 0 {
		state.message = fmt.Sprintf(
			state.local("已关闭 %d 个标签，保留 %d 个未保存标签", "Closed %d tab(s); kept %d unsaved tab(s)"),
			closed, skippedDirty,
		)
	}
}

func openTabRenameModal(state *model, tabIndex int) {
	if tabIndex < 0 || tabIndex >= len(state.session.Tabs) {
		return
	}
	doc := state.session.Tabs[tabIndex]
	if doc.Path != "" && !workspace.RenameAvailable() {
		state.message = state.local("当前平台暂不支持无覆盖重命名", "Safe no-replace rename is unavailable on this platform")
		return
	}
	initial := doc.Title
	if doc.Path != "" {
		initial = filepath.Base(doc.Path)
	}
	editor := text.NewEditor(initial)
	selectFileNameStem(editor, initial, false)
	state.tree.tabRename = tabRenameModalState{
		open:     true,
		tabIndex: tabIndex,
		editor:   editor,
		lastVal:  initial,
	}
	state.focusRequest, state.focusReset = fileRenameInputID, true
	state.invalidator.Invalidate()
}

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
		recentErr = state.persistence.rebaseRecents(oldPath, newPath)
		state.navHistory.rename(oldPath, newPath)
		movePublicationSettings(state, oldPath, newPath, nil)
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
				option: components.DropdownMenuItem{ID: fileCtxRevealID, Label: revealInFileManagerLabel(state), Icon: icons.ExternalLink},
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
		if doc.Path != "" {
			docPath := doc.Path
			entries = append(entries,
				fileMenuEntry{
					option: components.DropdownMenuItem{ID: fileCtxCopyPathID, Label: local("复制路径", "Copy Path"), Icon: icons.Copy},
					action: func() { copyPathWithToast(state, docPath) },
				},
				fileMenuEntry{
					option: components.DropdownMenuItem{ID: fileCtxRevealID, Label: revealInFileManagerLabel(state), Icon: icons.ExternalLink},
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
					Label: revealInFileManagerLabel(state),
					Icon:  icons.ExternalLink,
				},
				action: func() { revealPathWithToast(state, root) },
			},
		}
	default:
		return nil
	}
}

func paintFileContextMenu(state *model, canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	if !state.tree.itemMenu.open {
		return
	}
	entries := buildFileContextEntries(state)
	if len(entries) == 0 {
		dismissFileContextMenu(state)
		return
	}
	_, palette := state.look()
	theme.Metrics.FontSizeM = state.uiSize(13)
	availH := max(100, viewport.Height-12)
	width, height, rowH := measureFileMenuWithExtra(canvas, theme, entries, palette, 188, max(188, min(280, viewport.Width-8)), 26, 22, availH, 4, true)
	x := max(4, min(state.tree.itemMenu.x, viewport.Width-width-4))
	y := max(4, min(state.tree.itemMenu.y, viewport.Height-height-4))
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}
	state.tree.itemMenu.menuRect = box
	options := components.DropdownMenuOptions{
		ID:        fileCtxScope,
		Layer:     layerContextMenu,
		Scope:     fileCtxScope,
		DismissID: fileCtxBackdropID,
		Viewport:  viewport,
		Scroll:    &state.tree.itemMenu.scroll,
		RowHeight: rowH,
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(fileCtxBackdropID) {
		ret := state.tree.itemMenu.returnFocus
		dismissFileContextMenu(state)
		if !ret.IsZero() {
			state.focusRequest = ret
		}
		return
	}
	var first gfx.ID
	var kbdSlots []menuKbdSlot
	for _, entry := range entries {
		if entry.separator {
			menu.AddSeparator()
			continue
		}
		if first.IsZero() && !entry.option.Disabled {
			first = entry.option.ID
		}
		addMenuEntryWithKbd(&menu, canvas, entry, palette, &kbdSlots)
		if !entry.option.Disabled && canvas.Clicked(entry.option.ID) && entry.action != nil {
			act := entry.action
			dismissFileContextMenu(state)
			act()
		}
	}
	menu.AddContent(4)
	menu.BeginContent()
	paintMenuKbdSlots(canvas, kbdSlots, palette)
	menu.EndContent()
	if !first.IsZero() {
		canvas.PushFocusScope(fileCtxScope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}

func paintTabRenameModal(state *model, canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	modal := &state.tree.tabRename
	if !modal.open || modal.editor == nil {
		return
	}
	if modal.tabIndex < 0 || modal.tabIndex >= len(state.session.Tabs) {
		closeTabRenameModal(state)
		return
	}
	local := state.local
	canvas.PushLayer(layerModal)
	defer canvas.PopLayer()
	canvas.PushFocusScope(fileRenameScope)
	defer canvas.PopFocusScope()
	val := modal.editor.String()
	if val != modal.lastVal {
		modal.lastVal = val
		modal.errMsg = ""
	}
	width := min(float32(420), viewport.Width-32)
	modalH := float32(152)
	if modal.errMsg != "" {
		modalH = 172
	}
	box, dismissed := paintModalSurface(canvas, palette, viewport, fileRenameBackdropID, local("取消重命名", "Cancel rename"), true, width, modalH, palette.elevated)
	if dismissed {
		closeTabRenameModal(state)
		return
	}
	title := local("重命名文件", "Rename File")
	if state.session.Tabs[modal.tabIndex].Path == "" {
		title = local("编辑文档名称", "Rename Untitled Document")
	}
	canvas.Label(title, ui.Rect{X: box.X + 22, Y: box.Y + 18, Width: width - 44, Height: 24}, gfx.TextStyle{Size: state.uiSize(15), Weight: gfx.WeightSemibold, Color: palette.ink})
	inputRect := ui.Rect{X: box.X + 22, Y: box.Y + 54, Width: width - 44, Height: 34}
	inputTheme := theme
	inputTheme.Metrics.FontSizeM = palette.textSize(13)
	focused := canvas.Focused() == fileRenameInputID
	components.PaintInput(canvas, inputTheme, inputRect, components.InputSnapshot{
		ID:              fileRenameInputID,
		Label:           local("文件名", "File name"),
		Value:           val,
		Placeholder:     local("输入新文件名…", "Enter new file name…"),
		Invalid:         modal.errMsg != "",
		Focused:         focused,
		PlatformEditing: focused && val != "",
		ShowCaret:       false,
	})
	btnY := box.Y + 104
	if modal.errMsg != "" {
		canvas.Label(ellipsize(canvas, modal.errMsg, width-44, state.uiSize(11.5)), ui.Rect{X: box.X + 22, Y: box.Y + 92, Width: width - 44, Height: 18}, gfx.TextStyle{Size: state.uiSize(11.5), Color: palette.danger})
		btnY = box.Y + 122
	}
	paintStyledButton(canvas, fileRenameCancelID, local("取消", "Cancel"), local("取消重命名", "Cancel rename"), gfx.Icon{}, ui.Rect{X: box.X + width - 196, Y: btnY, Width: 82, Height: 30}, btnSecondary, false, false, palette, func() {
		closeTabRenameModal(state)
	})
	paintStyledButton(canvas, fileRenameApplyID, local("确认重命名", "Rename"), local("确认重命名", "Confirm rename"), gfx.Icon{}, ui.Rect{X: box.X + width - 106, Y: btnY, Width: 84, Height: 30}, btnPrimary, false, strings.TrimSpace(val) == "", palette, func() {
		applyTabRename(state)
	})
	canvas.SetInitialFocus(fileRenameInputID)
	canvas.SetEscapeTarget(fileRenameCancelID)
	canvas.TrapFocus(fileRenameScope)
}
