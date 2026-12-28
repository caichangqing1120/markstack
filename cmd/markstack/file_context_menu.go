package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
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
	input    vivaapp.TextInput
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

func revealInFileManagerLabel(local func(string, string) string) string {
	switch runtime.GOOS {
	case "darwin":
		return local("在访达中显示", "Reveal in Finder")
	case "windows":
		return local("在资源管理器中显示", "Reveal in Explorer")
	default:
		return local("在文件管理器中显示", "Reveal in File Manager")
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

func isTreeRowAction(id gfx.ID) bool {
	return id == treeOpenRootID || id == treeRenameID || id == treeTrashID || id == refTreeOpenID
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
		state.tree.dismissMenu()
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
	} else if isTreeRowAction(event.Target) && state.session.Root != "" {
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
	} else if state.panes.Sidebar && !state.workspaceSearch.open && state.session.Root != "" && !state.chrome.fileMenuOpen && state.chrome.formatMenu.trigger.IsZero() && !state.chrome.appearanceOpen && !state.chrome.statsOpen && contains(state.tree.rect, pt) {
		next = fileContextMenuState{
			open: true,
			kind: fileContextTreeEmpty,
			x:    event.X,
			y:    event.Y,
		}
	}
	if !next.open {
		if state.tree.itemMenu.open {
			state.tree.dismissMenu()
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
		state.tree.dismissMenu()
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
	if err := vivaapp.SetClipboardText(path); err != nil {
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
		if err := vivaapp.RevealPath(path); err != nil {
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

func paintFileContextMenu(state *model, canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	if !state.tree.itemMenu.open {
		return
	}
	entries := buildFileContextEntries(state)
	if len(entries) == 0 {
		state.tree.dismissMenu()
		return
	}
	_, palette := state.look()
	theme.Metrics.FontSizeM = state.preferences.UISize(13)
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
		state.tree.dismissMenu()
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
			state.tree.dismissMenu()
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
	canvas.Label(title, ui.Rect{X: box.X + 22, Y: box.Y + 18, Width: width - 44, Height: 24}, gfx.TextStyle{Size: state.preferences.UISize(15), Weight: gfx.WeightSemibold, Color: palette.ink})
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
		canvas.Label(ellipsize(canvas, modal.errMsg, width-44, state.preferences.UISize(11.5)), ui.Rect{X: box.X + 22, Y: box.Y + 92, Width: width - 44, Height: 18}, gfx.TextStyle{Size: state.preferences.UISize(11.5), Color: palette.danger})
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

func (tree *fileTreeController) dismissMenu() {
	tree.itemMenu = fileContextMenuState{}
}
