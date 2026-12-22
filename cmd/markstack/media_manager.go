package main

import (
	"context"
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

var (
	mediaMenuID             = controlTree.ID(page, "media-manager")
	mediaCloseID            = controlTree.ID(page, "media-close")
	mediaTrashID            = controlTree.ID(page, "media-trash")
	mediaConfirmID          = controlTree.ID(page, "media-confirm")
	mediaCancelID           = controlTree.ID(page, "media-cancel")
	mediaRefreshID          = controlTree.ID(page, "media-refresh")
	mediaReferencedID       = controlTree.ID(page, "media-referenced")
	mediaOrphansID          = controlTree.ID(page, "media-orphans")
	mediaSelectAllOrphansID = controlTree.ID(page, "media-select-all-orphans")
	mediaBackID             = controlTree.ID(page, "media-back")
	mediaScope              = controlTree.ID(page, "media-scope")
	mediaBackdropID         = controlTree.ID(page, "media-backdrop")
	mediaRows               = controlTree.Sub(page, controlTree.Name("media-rows"))
	mediaReferenceRows      = controlTree.Sub(page, controlTree.Name("media-reference-rows"))
	mediaInsertID           = controlTree.ID(page, "media-insert")
)

type mediaManager struct {
	documentAssets                        *documentAssets
	open, orphans, confirming, rechecking bool
	root                                  string
	result                                markdownmedia.AuditResult
	scan                                  panelScan[markdownmedia.AuditResult]
	selected                              map[string]bool
	detail                                *markdownmedia.AuditedImage
	previewRel                            string
	thumbs                                map[string]mediaThumbEntry
	status                                string
	rows                                  ui.Rect
	scroll, extent                        float32
	trash                                 func(markdownmedia.AuditResult, string, markdownmedia.AuditedImage) (workspace.TrashResult, error)
}

func (state *model) openMediaManager() {
	if !state.prepareDocumentNavigation() {
		return
	}
	panel := &state.media.manager
	panel.open, panel.orphans = true, false
	panel.root = state.session.Root
	state.scanMedia(false)
}

func (state *mediaCacheState) closeMediaManager() {
	panel := &state.manager
	if panel.documentAssets != nil {
		panel.documentAssets.bundleScan.stop()
		panel.documentAssets.repairScan.stop()
	}
	panel.scan.stop()
	trash := panel.trash
	*panel = mediaManager{trash: trash}
}

func (state *model) scanMedia(recheck bool) {
	panel := &state.media.manager
	panel.confirming, panel.rechecking = false, recheck
	if !recheck {
		panel.selected = make(map[string]bool)
		panel.result, panel.detail = markdownmedia.AuditResult{}, nil
		panel.previewRel = ""
		panel.thumbs = nil
		panel.scroll = 0
	}
	panel.status = ""
	root := panel.root
	if root == "" {
		panel.status = state.local("请先打开工作区", "Open a workspace folder first")
		return
	}
	panel.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (markdownmedia.AuditResult, error) {
		return markdownmedia.Audit(ctx, root)
	})
}

func (state *model) mediaDraftsPending() bool {
	for _, document := range state.session.Tabs {
		if (document.Kind == workspace.MarkdownKind || document.Kind == workspace.RichHTMLKind) && (document.Dirty() || state.documentComposing(document)) {
			return true
		}
	}
	return false
}

func (state *model) drainMediaManager() {
	panel := &state.media.manager
	if !panel.open {
		return
	}
	if panel.root != state.session.Root {
		state.media.closeMediaManager()
		return
	}
	if panel.documentAssets != nil {
		panel.documentAssets.drainBundle(state)
		panel.documentAssets.drainImageRepair(state)
		return
	}
	result, ready := panel.scan.receive()
	if !ready {
		return
	}
	recheck := panel.rechecking
	panel.rechecking = false
	if result.err != nil {
		panel.status = state.local("扫描失败：", "Scan failed: ") + result.err.Error()
		clear(panel.selected)
		return
	}
	if !recheck {
		panel.result = result.data
		return
	}
	confirmed, err := result.data.ConfirmedOrphans(panel.result, panel.selected)
	panel.result = result.data
	clear(panel.selected)
	if err != nil || state.mediaDraftsPending() || !workspace.TrashAvailable() {
		panel.status = state.local("引用、图片或草稿已变化，未移动文件", "References or drafts changed; no files moved")
		return
	}
	trash := panel.trash
	if trash == nil {
		trash = markdownmedia.AuditResult.Trash
	}
	var failures int
	var firstError error
	for _, image := range confirmed {
		if _, err := trash(panel.result, panel.root, image); err != nil {
			failures++
			if firstError == nil {
				firstError = err
			}
		}
	}
	state.refresh()
	state.scanMedia(false)
	panel.status = fmt.Sprintf(state.local("已移入回收站 %d 项", "Moved %d item(s) to Trash"), len(confirmed)-failures)
	if failures != 0 {
		panel.status += fmt.Sprintf(state.local("，失败 %d 项：%v", "; %d failed: %v"), failures, firstError)
	}
}

func (state *model) paintMediaManager(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	panel := &state.media.manager
	if !panel.open {
		return
	}
	canvas.PushLayer(layerModal)
	defer canvas.PopLayer()
	canvas.PushFocusScope(mediaScope)
	defer canvas.PopFocusScope()
	canvas.TrapFocus(mediaScope)
	width, height := min(float32(820), viewport.Width-40), min(float32(580), viewport.Height-56)
	if panel.confirming {
		width = min(float32(440), viewport.Width-44)
		height = 180
	}
	box, _ := paintModalSurface(canvas, palette, viewport, mediaBackdropID, state.local("图片资源管理", "Workspace Media Manager"), false, width, height, palette.elevated)
	label := func(value string, x, y, w, h, font float32, color ui.Color) {
		canvas.Label(ellipsize(canvas, value, w, font), ui.Rect{X: x, Y: y, Width: w, Height: h}, gfx.TextStyle{Size: font, Color: color})
	}
	if panel.documentAssets != nil {
		paintDocumentAssets(state, canvas, palette, box)
		return
	}

	if panel.confirming {
		canvas.Label(state.local("移入系统回收站？", "Move to System Trash?"), ui.Rect{X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 28}, gfx.TextStyle{Size: state.preferences.UISize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
		label(fmt.Sprintf(state.local("已选择 %d 张未引用图片，确认后将再次核对引用关系。", "%d unreferenced image(s) selected. References will be re-verified."), len(panel.selected)), box.X+24, box.Y+54, width-48, 26, state.preferences.UISize(12.5), palette.muted)
		paintStyledButton(canvas, mediaCancelID, state.local("取消", "Cancel"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 228, Y: box.Y + height - 52, Width: 78, Height: 32}, btnSecondary, false, false, palette, func() { panel.confirming = false })
		paintStyledButton(canvas, mediaConfirmID, state.local("确认移入回收站", "Move to Trash"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 142, Y: box.Y + height - 52, Width: 118, Height: 32}, btnDanger, false, false, palette, func() { state.scanMedia(true) })
		canvas.SetInitialFocus(mediaCancelID)
		canvas.SetEscapeTarget(mediaCancelID)
		return
	}
	paintStyledButton(canvas, assetControls.At(0), state.local("文内图片", "Article images"), "", icons.Image, ui.Rect{X: box.X + width - 274, Y: box.Y + 14, Width: 122, Height: 28}, btnSecondary, false, false, palette, func() { openDocumentAssets(state) })
	canvas.Label(state.local("图片资源管理", "Workspace Media Manager"), ui.Rect{X: box.X + 22, Y: box.Y + 14, Width: width - 180, Height: 28}, gfx.TextStyle{Size: state.preferences.UISize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	iconButton(canvas, mediaCloseID, icons.X, "", state.local("关闭", "Close"), ui.Rect{X: box.X + width - 44, Y: box.Y + 14, Width: 28, Height: 28}, false, false, palette, state.media.closeMediaManager)
	canvas.SetInitialFocus(mediaCloseID)
	canvas.SetEscapeTarget(mediaCloseID)
	if panel.scan.ready == nil && panel.root != "" {
		paintStyledButton(canvas, mediaRefreshID, state.local("重新扫描", "Rescan"), "", icons.RefreshCw, ui.Rect{X: box.X + width - 144, Y: box.Y + 14, Width: 92, Height: 28}, btnSecondary, false, false, palette, func() { state.scanMedia(false) })
	}
	label(fmt.Sprintf(state.local("工作区图片总占用：%s（%d 张已引用，%d 张未引用）", "Workspace total: %s (%d referenced, %d unreferenced)"), formatByteSize(panel.result.TotalBytes), len(panel.result.Referenced), len(panel.result.Orphans)), box.X+22, box.Y+42, width-44, 22, state.preferences.UISize(12), palette.muted)
	bodyOffset := float32(0)
	if detail := panel.detail; detail == nil {
		selectCaption := state.local("全选未引用", "Select all")
		allSelected := state.media.allTrashableOrphansSelected()
		if allSelected {
			selectCaption = state.local("取消全选", "Deselect all")
		}
		selectWidth := max(float32(112), canvas.TextWidthWeight(selectCaption, palette.textSize(12), gfx.WeightMedium)+46)
		showSelect := panel.orphans && len(panel.result.Orphans) > 0 && panel.scan.ready == nil
		if showSelect && 288+12+selectWidth > width-44 {
			bodyOffset = 34
		}
		activeCat := "ref"
		if panel.orphans {
			activeCat = "orphans"
		}
		paintSegmentedControl(canvas, ui.Rect{X: box.X + 22, Y: box.Y + 70, Width: 288, Height: 30}, activeCat, []settingOption{
			{mediaReferencedID, "ref", fmt.Sprintf(state.local("已引用 (%d)", "Referenced (%d)"), len(panel.result.Referenced)), ""},
			{mediaOrphansID, "orphans", fmt.Sprintf(state.local("未引用 (%d)", "Unreferenced (%d)"), len(panel.result.Orphans)), ""},
		}, true, palette, func(v string) {
			panel.orphans, panel.scroll, panel.previewRel = v == "orphans", 0, ""
		})
		if showSelect {
			paintStyledButton(canvas, mediaSelectAllOrphansID, selectCaption, "", icons.Check, ui.Rect{X: box.X + width - selectWidth - 22, Y: box.Y + 71 + bodyOffset, Width: selectWidth, Height: 28}, btnSecondary, allSelected, false, palette, state.media.toggleSelectAllOrphans)
		}
	} else {
		paintStyledButton(canvas, mediaBackID, state.local("返回", "Back"), "", icons.ArrowLeft, ui.Rect{X: box.X + 22, Y: box.Y + 70, Width: 72, Height: 30}, btnSecondary, false, false, palette, func() { panel.detail, panel.scroll = nil, 0 })
		canvas.Label(ellipsizeWeight(canvas, detail.Relative, width-124, state.preferences.UISize(13), gfx.WeightMedium), ui.Rect{X: box.X + 104, Y: box.Y + 70, Width: width - 124, Height: 30}, gfx.TextStyle{Size: state.preferences.UISize(13), Weight: gfx.WeightMedium, Color: palette.ink})
	}
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + 108 + bodyOffset, Width: width - 2, Height: 1}, palette.border)
	bodyRect := ui.Rect{X: box.X + 18, Y: box.Y + 114 + bodyOffset, Width: width - 36, Height: height - 170 - bodyOffset}
	showSplitPreview := panel.detail == nil && bodyRect.Width >= 560
	if showSplitPreview {
		previewW := min(float32(280), max(210, bodyRect.Width*0.38))
		listW := bodyRect.Width - previewW - 21
		panel.rows = ui.Rect{X: bodyRect.X, Y: bodyRect.Y, Width: listW, Height: bodyRect.Height}
		state.paintMediaRows(canvas, palette)
		divX := bodyRect.X + listW + 10
		canvas.Fill(ui.Rect{X: divX, Y: bodyRect.Y, Width: 1, Height: bodyRect.Height}, palette.border)
		rows := panel.result.Referenced
		if panel.orphans {
			rows = panel.result.Orphans
		}
		state.paintMediaPreviewPane(canvas, palette, ui.Rect{X: divX + 11, Y: bodyRect.Y, Width: previewW, Height: bodyRect.Height}, state.media.activeMediaPreview(rows))
	} else {
		panel.rows = bodyRect
		state.paintMediaRows(canvas, palette)
	}
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + height - 52, Width: width - 2, Height: 1}, palette.border)
	status := panel.status
	if status == "" {
		switch {
		case panel.rechecking:
			status = state.local("正在重新核对引用与文件版本…", "Re-verifying references and file revisions…")
		case panel.scan.ready != nil:
			status = state.local("正在扫描工作区…", "Scanning workspace…")
		case panel.result.Incomplete:
			status = state.local("扫描不完整：存在跳过的内容或已达扫描上限", "Incomplete scan: skipped entries or limit reached")
		case state.mediaDraftsPending():
			status = state.local("存在未保存的 Markdown 草稿，暂不可清理", "Save unsaved drafts before moving images to Trash")
		case !workspace.TrashAvailable():
			status = state.local("当前运行环境不支持系统回收站", "System Trash is unavailable in this environment")
		default:
			status = fmt.Sprintf(state.local("已勾选 %d 项", "%d selected"), len(panel.selected))
		}
	}
	showTrash := panel.orphans && panel.detail == nil && panel.scan.ready == nil && !panel.result.Incomplete && len(panel.selected) > 0 && !state.mediaDraftsPending() && workspace.TrashAvailable()
	insertCaption := state.local("插入当前文档", "Insert into document")
	trashCaption := state.local("移入回收站", "Move to Trash")
	insertWidth := max(float32(120), canvas.TextWidthWeight(insertCaption, palette.textSize(12), gfx.WeightMedium)+46)
	trashWidth := max(float32(120), canvas.TextWidthWeight(trashCaption, palette.textSize(12), gfx.WeightMedium)+46)
	actionX := box.X + width - insertWidth - 22
	if showTrash {
		actionX -= trashWidth + 12
	}
	image := panel.detail
	if image == nil {
		rows := panel.result.Referenced
		if panel.orphans {
			rows = panel.result.Orphans
		}
		image = state.media.activeMediaPreview(rows)
	}
	if image != nil {
		paintStyledButton(canvas, mediaInsertID, insertCaption, "", icons.Image, ui.Rect{X: actionX, Y: box.Y + height - 42, Width: insertWidth, Height: 32}, btnPrimary, false, !state.canInsertMediaImage(), palette, func() {
			if err := state.insertMediaImage(image.Relative); err != nil {
				panel.status = err.Error()
			}
		})
	}
	label(status, box.X+22, box.Y+height-40, max(0, actionX-box.X-34), 26, state.preferences.UISize(12), palette.muted)
	if showTrash {
		paintStyledButton(canvas, mediaTrashID, trashCaption, "", icons.Trash2, ui.Rect{X: box.X + width - trashWidth - 22, Y: box.Y + height - 42, Width: trashWidth, Height: 32}, btnDanger, false, false, palette, func() { panel.confirming = true })
	}
}

func (state *model) paintMediaRows(canvas *gfx.Canvas, palette colors) {
	panel := &state.media.manager
	rows := panel.result.Referenced
	if panel.orphans {
		rows = panel.result.Orphans
	}
	count := len(rows)
	if panel.detail != nil {
		count = len(panel.detail.Documents)
	}
	rowHeight := 44
	if panel.detail != nil {
		rowHeight = 32
	}
	panel.extent = max(0, float32(count*rowHeight)-panel.rows.Height)
	panel.scroll = max(0, min(panel.scroll, panel.extent))
	canvas.Clip(panel.rows)
	defer canvas.Unclip()
	for index := int(panel.scroll / float32(rowHeight)); index < count; index++ {
		row := ui.Rect{X: panel.rows.X, Y: panel.rows.Y + float32(index*rowHeight) - panel.scroll, Width: panel.rows.Width, Height: float32(rowHeight - 2)}
		if row.Y >= panel.rows.Y+panel.rows.Height {
			break
		}
		if panel.detail != nil {
			state.paintMediaReferenceRow(canvas, palette, index, panel.detail.Documents[index], row, 12)
			if !panel.open {
				return
			}
			continue
		}
		image, id := rows[index], mediaRows.At(index)
		checked := panel.selected[image.Relative]
		hovered := canvas.Hovered() == id
		if hovered {
			panel.previewRel = image.Relative
		}
		previewed := panel.previewRel == image.Relative
		if checked {
			canvas.Rounded(row, radiusSM, palette.selected)
		} else if hovered || previewed || canvas.FocusVisible() == id {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		curX := row.X + 8
		suffix := fmt.Sprintf(state.local("%s · %d 篇引用", "%s · %d refs"), formatByteSize(image.Bytes), len(image.Documents))
		options := gfx.HitOptions{Role: gfx.RoleButton, Hint: suffix}
		if panel.orphans {
			disabled := !image.Trashable() || panel.result.Incomplete || panel.scan.ready != nil || !workspace.TrashAvailable()
			paintCheckboxVisual(canvas, ui.Rect{X: curX, Y: row.Y + (row.Height-15)/2, Width: 15, Height: 15}, checked, disabled, palette)
			curX += 22
			suffix = formatByteSize(image.Bytes)
			options = gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: checked, Disabled: disabled}
		}
		thumbBox := ui.Rect{X: curX, Y: row.Y + (row.Height-30)/2, Width: 30, Height: 30}
		paintMediaThumbBox(canvas, state.media.mediaThumb(panel.root, image.Relative), image.Relative, thumbBox, palette)
		textX := curX + 38
		textW := max(40, row.X+row.Width-10-textX)
		canvas.Label(ellipsizeWeight(canvas, image.Relative, textW, state.preferences.UISize(12), gfx.WeightMedium), ui.Rect{X: textX, Y: row.Y + 4, Width: textW, Height: 18}, gfx.TextStyle{Size: state.preferences.UISize(12), Weight: gfx.WeightMedium, Color: palette.ink})
		canvas.Label(ellipsize(canvas, suffix, textW, state.preferences.UISize(11)), ui.Rect{X: textX, Y: row.Y + 22, Width: textW, Height: 16}, gfx.TextStyle{Size: state.preferences.UISize(11), Color: palette.muted})
		canvas.HitWithOptions(id, row, image.Relative, options)
		if !options.Disabled && canvas.Clicked(id) {
			panel.previewRel = image.Relative
			if !panel.orphans {
				panel.detail, panel.scroll = &image, 0
				return
			}
			if checked {
				delete(panel.selected, image.Relative)
			} else {
				panel.selected[image.Relative] = true
			}
		}
	}
	if count == 0 && panel.scan.ready == nil {
		canvas.LabelCenter(state.local("没有图片", "No images"), panel.rows, gfx.TextStyle{Size: 12, Color: palette.muted})
	}
}

func (state *mediaCacheState) allTrashableOrphansSelected() bool {
	panel := &state.manager
	trashableCount := 0
	for _, image := range panel.result.Orphans {
		if image.Trashable() {
			trashableCount++
			if !panel.selected[image.Relative] {
				return false
			}
		}
	}
	return trashableCount > 0
}

func (state *mediaCacheState) toggleSelectAllOrphans() {
	panel := &state.manager
	if state.allTrashableOrphansSelected() {
		clear(panel.selected)
		return
	}
	if panel.selected == nil {
		panel.selected = make(map[string]bool)
	}
	for _, image := range panel.result.Orphans {
		if image.Trashable() {
			panel.selected[image.Relative] = true
		}
	}
}
