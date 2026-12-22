package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var emptySidebarOpenID = controlTree.ID(page, "empty-sidebar-open-folder")

func (t *fileTreeController) paintEmpty(state *model, canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	local := state.local
	center := bounds.X + bounds.Width/2
	recents := state.persistence.recents.Workspaces
	if len(recents) > 3 {
		recents = recents[:3]
	}
	blockH := float32(158)
	if len(recents) > 0 {
		blockH += float32(34 + len(recents)*28)
	}
	top := bounds.Y + max(20, (bounds.Height-blockH)*0.38)

	badge := ui.Rect{X: center - 22, Y: top, Width: 44, Height: 44}
	canvas.Rounded(badge, radiusLG, palette.selected)
	canvas.DrawIcon(icons.FolderOpen, ui.Rect{X: center - 11, Y: top + 11, Width: 22, Height: 22}, palette.accent)

	title, subtitle := local("未打开工作区", "No workspace open"), local("打开文件夹整理笔记与文档", "Open a folder to organize notes")
	if current := state.session.Current(); current != nil && current.Path != "" {
		title, subtitle = local("独立文档", "Standalone file"), local("尚未关联本地工作区", "Not linked to a workspace")
	}
	titleSize := palette.textSize(13.5)
	subSize := palette.textSize(11.5)
	canvas.LabelCenter(ellipsizeWeight(canvas, title, bounds.Width-12, titleSize, gfx.WeightSemibold), ui.Rect{X: bounds.X + 6, Y: top + 52, Width: bounds.Width - 12, Height: 22}, gfx.TextStyle{Size: titleSize, Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.LabelCenter(ellipsize(canvas, subtitle, bounds.Width-12, subSize), ui.Rect{X: bounds.X + 6, Y: top + 74, Width: bounds.Width - 12, Height: 20}, gfx.TextStyle{Size: subSize, Color: palette.muted})

	label := local("打开文件夹", "Open Folder")
	btnW := min(bounds.Width-24, max(124, canvas.TextWidthWeight(label, palette.textSize(12), gfx.WeightSemibold)+36))
	openRect := ui.Rect{X: center - btnW/2, Y: top + 104, Width: btnW, Height: 32}
	paintStyledButton(canvas, emptySidebarOpenID, label, label, icons.FolderOpen, openRect, btnPrimary, false, false, palette, func() {
		canvas.AfterPaint(state.openFolder)
	})

	curY := openRect.Y + openRect.Height + 10
	if len(recents) > 0 {
		canvas.Fill(ui.Rect{X: bounds.X + 12, Y: curY + 4, Width: bounds.Width - 24, Height: 1}, palette.border)
		curY += 14
		canvas.Label(local("最近工作区", "Recent Workspaces"), ui.Rect{X: bounds.X + 12, Y: curY, Width: bounds.Width - 24, Height: 18}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.muted})
		curY += 20
		labels := session.RecentLabels(recents)
		for i, wsPath := range recents {
			row := ui.Rect{X: bounds.X + 6, Y: curY, Width: bounds.Width - 12, Height: 26}
			removeSize := float32(22)
			removeRect := ui.Rect{X: row.X + row.Width - removeSize - 2, Y: row.Y + (row.Height-removeSize)/2, Width: removeSize, Height: removeSize}
			openRect := ui.Rect{X: row.X, Y: row.Y, Width: max(0, removeRect.X-row.X), Height: row.Height}
			id := emptyRecentRows.At(i)
			removeID := emptyRecentRemoveIDs.At(i)
			rowHovered := canvas.Hovered() == id || canvas.Hovered() == removeID
			showRemove := rowHovered || canvas.FocusVisible() == id || canvas.FocusVisible() == removeID
			if rowHovered {
				canvas.Rounded(row, radiusSM, palette.hover)
			}
			canvas.DrawIcon(icons.Folder, ui.Rect{X: row.X + 8, Y: row.Y + 6, Width: 14, Height: 14}, palette.muted)
			labelW := max(0, row.Width-32)
			if showRemove {
				labelW = max(0, removeRect.X-(row.X+27)-4)
			}
			canvas.Label(ellipsize(canvas, labels[i], labelW, palette.textSize(12)), ui.Rect{X: row.X + 27, Y: row.Y, Width: labelW, Height: row.Height}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
			if canvas.FocusVisible() == id {
				canvas.RoundedBorder(openRect, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			canvas.HitWithOptions(id, openRect, labels[i], gfx.HitOptions{Role: gfx.RoleButton, Hint: wsPath})
			if canvas.Clicked(id) {
				target := wsPath
				canvas.AfterPaint(func() { state.openRecentWorkspace(target) })
			}
			removeLabel := local("从最近列表移除 ", "Remove from recent ") + labels[i]
			removeHint := local("仅从最近列表移除，不删除本地文件夹", "Remove from recent list only; keeps folder on disk")
			if paintRecentRemoveButton(canvas, removeID, removeRect, 5, showRemove, removeLabel, removeHint, palette) {
				target := wsPath
				canvas.AfterPaint(func() { removeRecentWithFeedback(state, target, false) })
			}
			curY += 28
		}
	} else {
		newLabel := local("新建空白文档", "New Document")
		newRect := ui.Rect{X: center - btnW/2, Y: curY, Width: btnW, Height: 28}
		paintStyledButton(canvas, emptyNewDocID, newLabel, newLabel, icons.FilePlus2, newRect, btnGhost, false, false, palette, state.newDocumentFromControl)
		curY += 32
	}
	guideLabel := local("欢迎指南", "Welcome Guide")
	guideRect := ui.Rect{X: center - btnW/2, Y: curY + 4, Width: btnW, Height: 28}
	paintStyledButton(canvas, emptyWelcomeID, guideLabel, guideLabel, icons.Info, guideRect, btnGhost, false, false, palette, state.openWelcomeGuide)
}
func (state *model) visibleNodes(query string) []workspace.Node {
	return state.tree.computeVisibleNodes(state.session.Root, query, state.preferences.PruneEmptyFolders, state.session.Nodes)
}
