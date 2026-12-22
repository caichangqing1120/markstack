package main

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/icons"
	"markstack/internal/workspace"
)

func (watch *diskWatch) paintBanners(state *model, canvas *gfx.Canvas, palette colors, bounds ui.Rect) ui.Rect {
	document := state.session.Current()
	if document == nil {
		return bounds
	}
	reserve := func(height float32, bg, line ui.Color) ui.Rect {
		bar := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: height}
		bounds.Y += height
		bounds.Height = max(0, bounds.Height-height)
		canvas.Fill(bar, bg)
		canvas.Fill(ui.Rect{X: bar.X, Y: bar.Y + bar.Height - 1, Width: bar.Width, Height: 1}, line)
		return bar
	}
	bounds = paintCrashRecoveryBanner(state, canvas, palette, bounds, reserve)
	if document.ReadOnly() {
		bar := reserve(34, palette.bar, palette.border).Inset(gfx.Insets{Left: 14, Right: 14})
		label := fmt.Sprintf(state.local("%s · 前 %d KiB / %.1f MiB", "%s · First %d KiB of %.1f MiB"), largeFilePreviewLabel(state.local), workspace.LargePreviewSize>>10, float64(document.DiskSize())/(1<<20))
		canvas.DrawIcon(icons.Info, ui.Rect{X: bar.X, Y: bar.Y + (bar.Height-14)/2, Width: 14, Height: 14}, palette.muted)
		canvas.Label(ellipsize(canvas, label, bar.Width-22, palette.textSize(12)), ui.Rect{X: bar.X + 20, Y: bar.Y, Width: max(0, bar.Width-20), Height: bar.Height}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
	} else if _, bound := state.csvBinding(document); !bound && state.labEnabled(labCSVGrid) && document.Kind == workspace.PlainKind && isTabularDataFile(document.Path) && documentHasCSVDelimiter(watch, document) {
		bar := reserve(34, palette.bar, palette.border).Inset(gfx.Insets{Left: 14, Right: 14})
		btnW := float32(142)
		btnRect := ui.Rect{X: bar.Right() - btnW, Y: bar.Y + 5, Width: btnW, Height: 24}
		docPath := document.Path
		button(canvas, csvOpenTableViewBtnID, state.local("转为表格视图编辑", "Open as Table"), btnRect, false, palette, func() {
			state.openCSVFileAsMarkdownTable(docPath)
		})
		hint := state.local("检测到 CSV / TSV 结构化表格数据，可切换原位表格视图排序、求和并直接保存回原文件", "CSV / TSV tabular file detected — switch to in-place table grid to sort, summarize & save back")
		canvas.DrawIcon(icons.Table, ui.Rect{X: bar.X, Y: bar.Y + (bar.Height-14)/2, Width: 14, Height: 14}, palette.accent)
		canvas.Label(ellipsize(canvas, hint, max(40, btnRect.X-(bar.X+22)-8), palette.textSize(12)), ui.Rect{
			X: bar.X + 22, Y: bar.Y, Width: max(40, btnRect.X-(bar.X+22)-8), Height: bar.Height,
		}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
	} else if _, isCSVGrid := state.csvBinding(document); isCSVGrid {
		bar := reserve(34, palette.bar, palette.border).Inset(gfx.Insets{Left: 14, Right: 14})
		btnW := float32(126)
		btnRect := ui.Rect{X: bar.Right() - btnW, Y: bar.Y + 5, Width: btnW, Height: 24}
		button(canvas, csvSwitchRawBtnID, state.local("切回原始 CSV", "Raw CSV Text"), btnRect, false, palette, func() {
			state.switchCSVTableBackToRaw()
		})
		hint := state.local("CSV 原位网格视图：按 Cmd/Ctrl+S 将无损序列化写回原 .csv/.tsv 文件", "In-place CSV grid view: Cmd/Ctrl+S writes RFC-4180 CSV/TSV directly back to disk")
		canvas.DrawIcon(icons.Table, ui.Rect{X: bar.X, Y: bar.Y + (bar.Height-14)/2, Width: 14, Height: 14}, palette.accent)
		canvas.Label(ellipsize(canvas, hint, max(40, btnRect.X-(bar.X+22)-8), palette.textSize(12)), ui.Rect{
			X: bar.X + 22, Y: bar.Y, Width: max(40, btnRect.X-(bar.X+22)-8), Height: bar.Height,
		}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
	}
	entry, watched := watch.entries[document]
	dirty := document.Dirty() || state.documentComposing(document)
	if !watched || entry.path != document.Path || !entry.baseline.Same(document.SavedRevision()) || entry.observed.Same(entry.baseline) || entry.ignored && entry.ignoredDirty == dirty {
		return bounds
	}
	message := state.local("文件已在磁盘上更改", "The file changed on disk")
	if !entry.observed.Available() {
		message = state.local("磁盘文件已移除或不可访问", "The disk file was removed or is unavailable")
	}
	if dirty {
		message += state.local("，当前草稿仍保留", "; your current draft is preserved")
	}
	buttonWidth := float32(180)
	if dirty {
		buttonWidth = 314
	}
	stack := bounds.Width < buttonWidth+244
	height := float32(38)
	if stack {
		height = 68
	}
	bar := reserve(height, palette.warningBg, palette.warning.WithAlpha(0.28))
	labelWidth, actionsY := bar.Width-buttonWidth-44, bar.Y+5
	if stack {
		labelWidth, actionsY = bar.Width-44, bar.Y+33
	}
	canvas.DrawIcon(icons.TriangleAlert, ui.Rect{X: bar.X + 14, Y: bar.Y + 11, Width: 15, Height: 15}, palette.warning)
	canvas.Label(ellipsize(canvas, message, labelWidth, palette.textSize(12)), ui.Rect{X: bar.X + 35, Y: bar.Y + 4, Width: labelWidth, Height: 28}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
	ignore := func() {
		entry.ignored, entry.ignoredDirty = true, dirty
		watch.entries[document] = entry
		state.focusRequest = state.pendingCompositionFocus()
	}
	if dirty {
		x := bar.X + max(0, bar.Width-buttonWidth-10)
		if entry.observed.Available() {
			paintStyledButton(canvas, diskReloadID, state.local("加载磁盘版本", "Load disk version"), "", gfx.Icon{}, ui.Rect{X: x, Y: actionsY, Width: 112, Height: 28}, btnSecondary, false, false, palette, func() { watch.openReload(state, document, entry.observed) })
		}
		paintStyledButton(canvas, diskIgnoreID, state.local("保留当前草稿", "Keep current draft"), "", gfx.Icon{}, ui.Rect{X: x + 118, Y: actionsY, Width: 110, Height: 28}, btnSecondary, false, false, palette, ignore)
		paintStyledButton(canvas, diskSaveAsID, state.local("另存为", "Save As"), "", gfx.Icon{}, ui.Rect{X: x + 234, Y: actionsY, Width: 74, Height: 28}, btnPrimary, false, false, palette, func() { state.saveActive(true) })
	} else {
		x := bar.X + max(0, bar.Width-buttonWidth-10)
		if entry.observed.Available() {
			paintStyledButton(canvas, diskReloadID, state.local("重新加载", "Reload"), "", gfx.Icon{}, ui.Rect{X: x, Y: actionsY, Width: 88, Height: 28}, btnPrimary, false, false, palette, func() { watch.openReload(state, document, entry.observed) })
		}
		paintStyledButton(canvas, diskIgnoreID, state.local("忽略", "Ignore"), "", gfx.Icon{}, ui.Rect{X: x + 96, Y: actionsY, Width: 76, Height: 28}, btnSecondary, false, false, palette, ignore)
	}
	return bounds
}

func (watch *diskWatch) paintReloadConfirmation(state *model, canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	request := watch.confirm
	if request == nil {
		return
	}
	canvas.PushLayer(layerModal)
	defer canvas.PopLayer()
	canvas.PushFocusScope(diskReloadScope)
	defer canvas.PopFocusScope()
	canvas.TrapFocus(diskReloadScope)
	width := min(float32(440), viewport.Width-40)
	box, _ := paintModalSurface(canvas, palette, viewport, diskReloadBackdrop, state.local("重载磁盘版本确认", "Confirm reloading from disk"), false, width, 174, palette.elevated)
	canvas.Label(state.local("放弃草稿并加载磁盘版本？", "Discard the draft and load the disk version?"), ui.Rect{X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 28}, gfx.TextStyle{Size: state.preferences.UISize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Label(ellipsize(canvas, request.document.Title, width-48, state.preferences.UISize(13)), ui.Rect{X: box.X + 24, Y: box.Y + 54, Width: width - 48, Height: 24}, gfx.TextStyle{Size: state.preferences.UISize(13), Color: palette.muted})
	paintStyledButton(canvas, diskReloadCancelID, state.local("取消", "Cancel"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 242, Y: box.Y + 118, Width: 78, Height: 32}, btnSecondary, false, false, palette, func() { watch.confirm = nil })
	paintStyledButton(canvas, diskReloadConfirmID, state.local("放弃草稿并加载", "Discard draft and load"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 156, Y: box.Y + 118, Width: 132, Height: 32}, btnDanger, false, false, palette, func() {
		watch.confirm = nil
		document := state.session.Current()
		if document != request.document || editoradapter.Native(document.Editor) != request.editor || document.Editor.CommittedString() != request.draft {
			state.message = state.local("当前草稿已变化，请重新确认", "The current draft changed; please confirm again")
			return
		}
		state.reloadDisk(document, request.revision, true)
	})
	canvas.SetInitialFocus(diskReloadCancelID)
	canvas.SetEscapeTarget(diskReloadCancelID)
}
