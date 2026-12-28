package main

import (
	"path/filepath"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/workspace"
)

func (state *model) paintTreeInlineInput(canvas *gfx.Canvas, theme ui.Theme, palette colors, width, y float32) float32 {
	state.tree.nameRect = ui.Rect{}
	if state.tree.fileAction == fileActionNone || state.tree.fileAction == fileActionTrashConfirm {
		return y
	}
	input := ui.Rect{X: 10, Y: y, Width: max(40, width-76), Height: 28}
	state.tree.nameRect = input
	inputTheme := theme
	inputTheme.Metrics.FontSizeM = palette.textSize(12)
	value := state.tree.nameInput.Editor.String()
	focused := canvas.Focused() == treeNameID
	components.PaintInput(canvas, inputTheme, input, components.InputSnapshot{
		ID: treeNameID, Label: state.local("文件或文件夹名称", "File or folder name"), Value: value, Placeholder: state.local("输入名称…", "Name…"), Focused: focused,
		PlatformEditing: focused && value != "", ShowCaret: false,
	})
	iconButton(canvas, treeApplyID, icons.Check, "", state.local("确认名称", "Confirm name"), ui.Rect{X: width - 62, Y: y + 1, Width: 26, Height: 26}, false, false, palette, state.applyFileAction)
	iconButton(canvas, treeCancelID, icons.X, "", state.local("取消文件操作", "Cancel"), ui.Rect{X: width - 34, Y: y + 1, Width: 26, Height: 26}, false, false, palette, state.cancelFileAction)
	return y + 34
}

func paintTreeRowActions(state *model, canvas *gfx.Canvas, palette colors, row ui.Rect, nodePath string, isDir bool) {
	canRename := workspace.RenameAvailable()
	canTrash := workspace.TrashAvailable()
	btnSize := float32(22)
	y := row.Y + (row.Height-btnSize)/2
	right := row.X + row.Width - 4
	if canTrash {
		right -= btnSize
		iconButton(canvas, treeTrashID, icons.Trash2, "", state.local("移到系统回收站", "Move to Trash"), ui.Rect{X: right, Y: y, Width: btnSize, Height: btnSize}, false, false, palette, func() {
			state.tree.selection = nodePath
			state.beginFileAction(fileActionTrashConfirm)
		})
		right -= 2
	}
	if canRename {
		right -= btnSize
		iconButton(canvas, treeRenameID, icons.Pencil, "", state.local("重命名选中项", "Rename"), ui.Rect{X: right, Y: y, Width: btnSize, Height: btnSize}, false, false, palette, func() {
			state.tree.selection = nodePath
			state.beginFileAction(fileActionRename)
		})
		right -= 2
	}
	if !isDir && workspace.IsMarkdown(nodePath) && state.session.Current() != nil {
		rect := ui.Rect{X: right - btnSize, Y: y, Width: btnSize, Height: btnSize}
		paintSideAction(canvas, palette, refTreeOpenID, rect, state.local("在旁边打开", "Open to the Side"), state.pendingCompositionFocus().IsZero(), func() { state.openPathInReferencePane(nodePath) })
	}
	if isDir {
		right -= btnSize
		target := nodePath
		iconButton(canvas, treeOpenRootID, icons.FolderInput, "", state.local("进入此文件夹（设为工作区根目录）", "Open Folder as Workspace Root"), ui.Rect{X: right, Y: y, Width: btnSize, Height: btnSize}, false, false, palette, func() {
			canvas.AfterPaint(func() { switchWorkspaceRoot(state, target) })
		})
	}
}

func (state *model) paintTreeTrashConfirmation(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	canvas.PushLayer(layerTreeConfirm)
	canvas.PushFocusScope(treeTrashScope)
	width := min(float32(420), viewport.Width-40)
	box, dismissed := paintModalSurface(canvas, palette, viewport, treeTrashBackdropID, state.local("取消回收站操作", "Cancel"), true, width, 162, palette.elevated)
	if dismissed {
		state.cancelFileAction()
	}
	canvas.Label(state.local("移到系统回收站？", "Move to Trash?"), ui.Rect{X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 28}, gfx.TextStyle{Size: state.preferences.UISize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Label(ellipsize(canvas, filepath.Base(state.tree.fileActionTarget), width-48, state.preferences.UISize(13)), ui.Rect{X: box.X + 24, Y: box.Y + 54, Width: width - 48, Height: 24}, gfx.TextStyle{Size: state.preferences.UISize(13), Color: palette.muted})
	paintStyledButton(canvas, treeTrashCancelID, state.local("取消", "Cancel"), state.local("取消回收站操作", "Cancel"), gfx.Icon{}, ui.Rect{X: box.X + width - 210, Y: box.Y + 108, Width: 82, Height: 32}, btnSecondary, false, false, palette, state.cancelFileAction)
	paintStyledButton(canvas, treeTrashApproveID, state.local("移到回收站", "Move to Trash"), state.local("确认移到系统回收站", "Confirm move to Trash"), gfx.Icon{}, ui.Rect{X: box.X + width - 120, Y: box.Y + 108, Width: 96, Height: 32}, btnDanger, false, false, palette, state.confirmTreeTrash)
	canvas.SetInitialFocus(treeTrashCancelID)
	canvas.SetEscapeTarget(treeTrashCancelID)
	canvas.TrapFocus(treeTrashScope)
	canvas.PopFocusScope()
	canvas.PopLayer()
}
