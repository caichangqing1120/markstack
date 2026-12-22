package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func autoSaveStatusDisplay(state *model) (label string, showSavedDot bool) {
	current := state.session.Current()
	hasSavedFile := current != nil && !current.Dirty() && current.Path != "" && !current.ReadOnly() && !state.hasCardDraft()
	if state.preferences.AutoSave {
		if hasSavedFile {
			return state.local("已保存", "Saved"), true
		}
		return state.local("自动保存", "Auto-save"), false
	}
	if hasSavedFile {
		return state.local("已保存 · 自动保存已关", "Saved · Auto-save off"), true
	}
	return state.local("自动保存已关", "Auto-save off"), false
}
func (state *model) autoSavePillWidth(canvas *gfx.Canvas, palette colors) float32 {
	size := state.preferences.UISize(11)
	label, showDot := autoSaveStatusDisplay(state)
	extra := float32(12)
	if showDot {
		extra = 21
	}
	return canvas.TextWidth(label, size) + extra
}
func (state *model) paintAutoSavePill(canvas *gfx.Canvas, palette colors, x, y, width float32) {
	label, showDot := autoSaveStatusDisplay(state)
	height := palette.scaled(statusBarHeight)
	bounds := ui.Rect{X: x, Y: y + 3, Width: width, Height: max(18, height-6)}
	ink := palette.muted
	if canvas.Hovered() == topAutoSaveID {
		canvas.Rounded(bounds, radiusSM, palette.hover)
		ink = palette.ink
	}
	if canvas.FocusVisible() == topAutoSaveID {
		canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	tx := bounds.X + 6
	if showDot {
		dotCol := palette.success.WithAlpha(0.75)
		canvas.Rounded(ui.Rect{X: tx, Y: bounds.Y + (bounds.Height-5.5)/2, Width: 5.5, Height: 5.5}, 2.75, dotCol)
		tx += 9.5
	}
	canvas.Label(label, ui.Rect{X: tx, Y: bounds.Y, Width: max(0, bounds.Right()-tx-4), Height: bounds.Height}, gfx.TextStyle{
		Size:  state.preferences.UISize(11),
		Color: ink,
	})
	canvas.HitWithOptions(topAutoSaveID, bounds, label, gfx.HitOptions{
		Role:    gfx.RoleSwitch,
		Checked: state.preferences.AutoSave,
		Hint:    state.local("点击切换自动保存", "Click to toggle auto-save"),
	})
	if canvas.Clicked(topAutoSaveID) {
		state.runFileMenuEditingAction(func() {
			next := state.preferences
			next.AutoSave = !next.AutoSave
			state.changeSettings(next)
		})
	}
}
func (state *persistenceState) recoveryStatusWarning(local func(zh, en string) string) string {
	if err := state.recovery.LoadErr(); err != nil {
		return local("恢复快照不可用：", "Recovery snapshot unavailable: ") + err.Error()
	}
	if err := state.recovery.WriteErr(); err != nil {
		return local("恢复快照失败：", "Recovery snapshot failed: ") + err.Error()
	}
	return ""
}
func (state *model) paintRecoveryStatusWarning(canvas *gfx.Canvas, palette colors, size ui.Size, warning string) {
	canvas.PushLayer(layerStatusBar)
	defer canvas.PopLayer()
	statusH := palette.scaled(statusBarHeight)
	bounds := ui.Rect{Y: size.Height - statusH - 22, Width: size.Width, Height: 22}
	canvas.Clip(bounds)
	defer canvas.Unclip()
	canvas.Fill(bounds, palette.warningBg)
	canvas.Fill(ui.Rect{Y: bounds.Y, Width: bounds.Width, Height: 1}, palette.warning.WithAlpha(0.3))
	textSize := state.preferences.UISize(11)
	textBounds := bounds.Inset(gfx.Insets{Left: 14, Right: 14})
	pending := state.persistence.recovery.Pending()
	caption := state.local("重试备份", "Retry Backup")
	if pending {
		caption = state.local("备份中…", "Backing up…")
	}
	buttonWidth := canvas.TextWidth(caption, textSize) + 16
	button := ui.Rect{X: bounds.Right() - buttonWidth - 10, Y: bounds.Y + 1, Width: buttonWidth, Height: bounds.Height - 2}
	textBounds.Width = max(0, button.X-textBounds.X-8)
	paintStyledButton(canvas, controlTree.ID(page, "recovery-retry"), caption, caption, gfx.Icon{}, button, btnGhost, false, !state.persistence.recovery.Active() || pending, palette, state.retryBackupFromUI)
	canvas.Label(ellipsize(canvas, warning, textBounds.Width, textSize), textBounds, gfx.TextStyle{Size: textSize, Weight: gfx.WeightMedium, Color: palette.warning})
}

func paintInPaperTOCPopover(state *model, canvas *gfx.Canvas, palette colors, viewport ui.Rect, statusHeight float32) {
	if !state.chrome.inPaperTOCPopover {
		return
	}
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		state.chrome.inPaperTOCPopover = false
		return
	}
	entries, active := syncDocumentOutlines(state)
	local := state.local
	const width = float32(248)
	const pad = float32(10)
	const rowH = float32(27)
	maxRows := min(max(len(entries), 1), 10)
	height := 38 + float32(maxRows)*rowH + 10
	footerTop := viewport.Height - statusHeight
	x := float32(12)
	if state.panes.Sidebar {
		sidebarW, _ := state.panes.Widths(viewport.Width, state.aiChat.selected)
		x = max(12, min(sidebarW+12, viewport.Width-width-12))
	}
	x = min(x, max(8, viewport.Width-width-12))
	y := max(topBarHeight+6, footerTop-height-8)
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}

	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	canvas.HitWithOptions(inPaperTOCBackdropID, viewport, local("关闭目录卡片", "Close TOC popover"), gfx.HitOptions{
		Role:          gfx.RoleButton,
		Backdrop:      true,
		PassSecondary: true,
		SkipFocus:     true,
	})
	if canvas.Clicked(inPaperTOCBackdropID) {
		state.chrome.inPaperTOCPopover = false
		state.focusRequest = statusTOCToggleID
		return
	}
	paintPopoverSurface(canvas, palette, box)

	// Header + Dock Right action
	dockLabel := local("固定侧栏", "Pin right")
	dockFont := palette.textSize(10.5)
	dockW := canvas.TextWidthWeight(dockLabel, dockFont, gfx.WeightMedium) + 12
	dockRect := ui.Rect{X: box.X + width - pad - dockW, Y: box.Y + 8, Width: dockW, Height: 20}
	dockInk := palette.muted
	if canvas.Hovered() == inPaperTOCDockRightID {
		canvas.Rounded(dockRect, radiusSM, palette.hover)
		dockInk = palette.ink
	}
	canvas.LabelCenter(dockLabel, dockRect, gfx.TextStyle{Size: dockFont, Weight: gfx.WeightMedium, Color: dockInk})
	canvas.HitWithOptions(inPaperTOCDockRightID, dockRect, dockLabel, gfx.HitOptions{Role: gfx.RoleButton})
	if canvas.Clicked(inPaperTOCDockRightID) {
		state.chrome.inPaperTOCPopover = false
		state.panes.Outline = true
		state.aiChat.selected = false
		state.invalidator.Invalidate()
		return
	}

	canvas.Label(local("文档目录", "Contents"), ui.Rect{X: box.X + pad + 2, Y: box.Y + 8, Width: max(40, dockRect.X-(box.X+pad)-6), Height: 20}, gfx.TextStyle{
		Size:   palette.textSize(11.5),
		Weight: gfx.WeightSemibold,
		Color:  palette.ink,
	})
	canvas.Fill(ui.Rect{X: box.X + pad, Y: box.Y + 33, Width: width - 2*pad, Height: 1}, palette.border)

	rowsTop := box.Y + 38
	if len(entries) == 0 {
		canvas.LabelCenter(local("输入 # 标题 自动生成目录", "Add # Heading to build TOC"), ui.Rect{
			X: box.X + pad, Y: rowsTop, Width: width - 2*pad, Height: rowH,
		}, gfx.TextStyle{Size: palette.textSize(11.5), Color: palette.muted})
		return
	}
	startIdx := 0
	if len(entries) > maxRows && active > maxRows/2 {
		startIdx = min(len(entries)-maxRows, active-maxRows/2)
	}
	fontSize := palette.textSize(12)
	for i := startIdx; i < len(entries) && i-startIdx < maxRows; i++ {
		entry := entries[i]
		id := inPaperTOCPopRows.At(i)
		row := ui.Rect{X: box.X + 6, Y: rowsTop + float32(i-startIdx)*rowH, Width: width - 12, Height: rowH - 1}
		isActive := i == active
		hovered := canvas.Hovered() == id
		if isActive {
			canvas.Rounded(row, radiusSM, palette.selected)
			canvas.Rounded(ui.Rect{X: row.X + 2, Y: row.Y + 5, Width: 2, Height: row.Height - 10}, 1, palette.accent)
		} else if hovered {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		indent := float32(min(max(entry.Level-1, 0), 4)) * 9
		tx := row.X + 10 + indent
		tw := max(0, row.X+row.Width-tx-6)
		ink, weight := palette.inkSecondary, float32(gfx.WeightRegular)
		if entry.Level <= 2 {
			ink, weight = palette.ink, gfx.WeightMedium
		}
		if isActive {
			ink, weight = palette.accent, gfx.WeightMedium
		}
		canvas.Label(ellipsizeWeight(canvas, entry.Title, tw, fontSize, weight), ui.Rect{X: tx, Y: row.Y, Width: tw, Height: row.Height}, gfx.TextStyle{
			Size: fontSize, Weight: weight, Color: ink,
		})
		canvas.HitWithOptions(id, row, entry.Title, gfx.HitOptions{Role: gfx.RoleButton, Selected: isActive})
		if canvas.Clicked(id) {
			state.navigateOutline(i)
			state.chrome.inPaperTOCPopover = false
			if state.mode == editMode {
				state.deferEditingFocus()
			}
		}
	}
}
