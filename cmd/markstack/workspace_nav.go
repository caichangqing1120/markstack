package main

import (
	"path/filepath"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
)

var (
	wsCtxParentID        = controlTree.ID(page, "workspace-ctx-parent")
	wsCtxSwitchID        = controlTree.ID(page, "workspace-ctx-switch")
	wsCtxCloseID         = controlTree.ID(page, "workspace-ctx-close")
	fileCtxOpenAsRootID  = controlTree.ID(page, "file-ctx-open-as-root")
	menuCloseWorkspaceID = controlTree.ID(page, "menu-close-workspace")
	rootCloseID          = controlTree.ID(page, "workspace-close")
)

func workspaceHeaderLabel(root string) string {
	if root == "" {
		return ""
	}
	clean := filepath.Clean(root)
	base := filepath.Base(clean)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return clean
	}
	return base
}

func parentWorkspaceDir(root string) (string, bool) {
	if root == "" {
		return "", false
	}
	clean := filepath.Clean(root)
	parent := filepath.Dir(clean)
	if parent == "" || parent == clean {
		return "", false
	}
	return parent, true
}

func anyDetachedWindowUsesRoot(entries []detachedWindowEntry, root string, seen map[*model]bool) bool {
	for _, entry := range entries {
		child := entry.state
		if child == nil || seen[child] {
			continue
		}
		seen[child] = true
		if !modelIsClosed(child) && child.session.Root == root {
			return true
		}
		if anyDetachedWindowUsesRoot(child.runtime.detachedWindows, root, seen) {
			return true
		}
	}
	return false
}

func finishWorkspaceSwitch(state *model, previousRoot string, openSidebar bool) {
	if openSidebar {
		state.sidebar = true
	}
	dismissFileContextMenu(state)
	state.cancelFileAction()
	state.tree.selection = ""
	state.workspaceSearch.cancelWorkspaceSearch()
	state.resetDocumentView()
	resetTreeForWorkspace(state)
	watch := &state.persistence.diskWatch
	if watch.treeRoot != "" && watch.treeRoot != state.session.Root {
		watch.treeScan.stop()
		watch.reloadScan.stop()
		watch.reloadPendingAt = time.Time{}
		watch.reloadRoot = ""
		watch.treeRoot = ""
		watch.treeDigest = 0
		watch.treeSeeded = false
		watch.lastDaemonSeq = 0
	}
	watch.detachForRoot(previousRoot, state.session.Root, state.runtime.isDetachedWindow, state.runtime.detachedWindows, state)
	state.syncBacklinks()
	state.syncTags()
	state.recordRecentWorkspace(state.session.Root)
	state.scheduleSessionManifest()
	state.scheduleRecovery()
	state.invalidator.Invalidate()
}

func switchWorkspaceRoot(state *model, target string) bool {
	if target == "" || !state.prepareDocumentNavigation() {
		return false
	}
	previousRoot := state.session.Root
	changed, err := state.session.RequestWorkspace(target)
	if err != nil {
		state.message = err.Error()
		return false
	}
	if !changed {
		state.message = ""
		state.invalidator.Invalidate()
		return false
	}
	finishWorkspaceSwitch(state, previousRoot, true)
	return true
}

func openParentWorkspace(state *model) bool {
	parent, ok := parentWorkspaceDir(state.session.Root)
	if !ok {
		return false
	}
	return switchWorkspaceRoot(state, parent)
}

func closeWorkspace(state *model) bool {
	previousRoot := state.session.Root
	changed, err := state.session.CloseWorkspace()
	if err != nil {
		state.message = err.Error()
		return false
	}
	if !changed {
		return false
	}
	dismissFileContextMenu(state)
	state.cancelFileAction()
	state.tree.selection = ""
	state.tree.collapsed = make(map[string]bool)
	state.tree.lazyExpanded = nil
	state.tree.resetTreeCache()
	state.tree.scroll = 0
	state.visible = nil
	if state.searchInput.Editor != nil && state.searchInput.Editor.String() != "" {
		if _, composing := state.searchInput.Editor.Composition(); !composing {
			state.searchInput.Editor = text.NewEditor("")

		}
	}
	state.workspaceSearch.cancelWorkspaceSearch()
	state.workspaceSearch.open = false
	state.workspaceSearch.rect = ui.Rect{}
	state.workspaceSearch.resultsRect = ui.Rect{}
	state.persistence.diskWatch.detachForRoot(previousRoot, state.session.Root, state.runtime.isDetachedWindow, state.runtime.detachedWindows, state)
	state.syncDiskWatch()
	state.syncBacklinks()
	state.syncTags()
	state.scheduleSessionManifest()
	state.scheduleRecovery()
	state.message = state.local("已关闭工作区", "Workspace closed")
	state.invalidator.Invalidate()
	return true
}

func (t *fileTreeController) paintWorkspaceHeader(state *model, canvas *gfx.Canvas, palette colors, bounds ui.Rect, headerY float32) {
	local := state.local
	root := workspaceHeaderLabel(state.session.Root)
	menuOpen := t.itemMenu.open && t.itemMenu.kind == fileContextWorkspaceRoot
	rootBounds := ui.Rect{X: 8, Y: headerY, Width: max(28, bounds.Width-124), Height: 24}

	textColor := palette.ink
	chevColor := palette.muted
	switch {
	case menuOpen:
		canvas.Rounded(rootBounds, radiusSM, palette.selected)
		textColor = palette.accent
		chevColor = palette.accent
	case canvas.Pressed() == rootSelectID:
		canvas.Rounded(rootBounds, radiusSM, palette.pressed)
		chevColor = palette.ink
	case canvas.Hovered() == rootSelectID:
		canvas.Rounded(rootBounds, radiusSM, palette.hover)
		chevColor = palette.ink
	}

	const (
		padL     = float32(6)
		padR     = float32(4)
		chevSize = float32(12)
		chevGap  = float32(3)
	)
	fontSize := palette.textSize(12.5)
	labelAvail := max(0, rootBounds.Width-padL-chevGap-chevSize-padR)
	shown := ellipsizeWeight(canvas, root, labelAvail, fontSize, gfx.WeightSemibold)
	shownW := min(labelAvail, canvas.TextWidthWeight(shown, fontSize, gfx.WeightSemibold))
	labelRect := ui.Rect{X: rootBounds.X + padL, Y: rootBounds.Y, Width: labelAvail, Height: rootBounds.Height}
	canvas.Label(shown, labelRect, gfx.TextStyle{Size: fontSize, Weight: gfx.WeightSemibold, Color: textColor})
	if rootBounds.Width >= padL+chevSize+padR {
		chevX := min(rootBounds.X+rootBounds.Width-padR-chevSize, labelRect.X+shownW+chevGap)
		chevRect := ui.Rect{X: chevX, Y: rootBounds.Y + (rootBounds.Height-chevSize)/2, Width: chevSize, Height: chevSize}
		canvas.DrawIcon(icons.ChevronDown, chevRect, chevColor)
	}
	if canvas.FocusVisible() == rootSelectID {
		canvas.RoundedBorder(rootBounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	hint := state.session.Root + " — " + local("点击返回上级、切换或关闭工作区", "Click to navigate, switch, or close workspace")
	canvas.HitWithOptions(rootSelectID, rootBounds, root, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint, Selected: menuOpen})
	if canvas.Clicked(rootSelectID) {
		if state.session.Root != "" && !modalBlockingFileContext(state) {
			if focus := state.pendingCompositionFocus(); !focus.IsZero() {
				state.focusRequest = focus
			} else {
				t.selection = ""
				dismissOtherPopoversForFileContext(state)
				t.itemMenu = fileContextMenuState{
					open:        true,
					kind:        fileContextWorkspaceRoot,
					x:           rootBounds.X,
					y:           rootBounds.Y + rootBounds.Height + 4,
					path:        state.session.Root,
					isDir:       true,
					returnFocus: rootSelectID,
				}
				state.invalidator.Invalidate()
			}
		}
	}
	closeRect := ui.Rect{X: bounds.Width - 114, Y: headerY, Width: 24, Height: 24}
	showClose := canvas.Hovered() == rootSelectID || canvas.Hovered() == rootCloseID || canvas.FocusVisible() == rootSelectID || canvas.FocusVisible() == rootCloseID
	if paintRecentRemoveButton(canvas, rootCloseID, closeRect, 5, showClose, local("关闭工作区", "Close Workspace"), local("保留已打开的文档和草稿", "Keep open documents and drafts"), palette) {
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			state.focusRequest = focus
		} else {
			canvas.AfterPaint(func() { closeWorkspace(state) })
		}
	}

	iconButton(canvas, fileNewID, icons.FilePlus2, "", local("新建 Markdown 文件", "New Markdown file"), ui.Rect{X: bounds.Width - 88, Y: headerY, Width: 24, Height: 24}, false, false, palette, func() { state.beginFileAction(fileActionCreateFile) })
	iconButton(canvas, folderNewID, icons.FolderPlus, "", local("新建文件夹", "New folder"), ui.Rect{X: bounds.Width - 62, Y: headerY, Width: 24, Height: 24}, false, false, palette, func() { state.beginFileAction(fileActionCreateFolder) })
	iconButton(canvas, refreshID, icons.RefreshCw, "", local("刷新工作区", "Refresh workspace"), ui.Rect{X: bounds.Width - 36, Y: headerY, Width: 24, Height: 24}, false, false, palette, state.refresh)
}
