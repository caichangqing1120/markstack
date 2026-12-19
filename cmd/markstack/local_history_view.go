package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"weak"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/historydiff"
	"markstack/internal/icons"
	"markstack/internal/session"
)

func (state *model) snapshotReasonLabel(reason string) string {
	switch reason {
	case session.SnapshotReasonAutoSave:
		return state.local("自动保存", "Auto-save")
	case session.SnapshotReasonBeforeRestore:
		return state.local("恢复前备份", "Pre-restore")
	default:
		return state.local("手动保存", "Saved")
	}
}

var (
	localHistoryDeleteIDs  = controlTree.Sub(page, controlTree.Name("local-history-delete"))
	localHistoryCopyIDs    = controlTree.Sub(page, controlTree.Name("local-history-copy"))
	localHistoryRows       = controlTree.Sub(page, controlTree.Name("local-history-row"))
	localHistoryModeDiffID = controlTree.ID(page, "local-history-mode-diff")
	localHistoryModeFullID = controlTree.ID(page, "local-history-mode-full")
)

const (
	localHistoryVisualLineH = float32(18)
	localHistoryRowPadY     = float32(4)
	localHistoryCopyBtnW    = float32(22)
)

type localHistoryWrappedRow struct {
	top     float32
	height  float32
	display string
	rows    []gfx.TextRow
}

type localHistoryLayoutKey struct {
	canvas         weak.Pointer[gfx.Canvas]
	filePath       string
	previewID      string
	previewDoc     string
	showFull       bool
	lineCount      int
	width          float32
	fontGeneration uint32
}

type localHistoryLayout struct {
	key    localHistoryLayoutKey
	rows   []localHistoryWrappedRow
	totalH float32
}

var (
	localHistoryLayoutMu    sync.Mutex
	localHistoryLayoutCache localHistoryLayout
)

func wrapLocalHistoryDisplay(canvas *gfx.Canvas, raw string, style gfx.TextStyle, width float32) (string, []gfx.TextRow) {
	display := raw
	if !utf8.ValidString(display) {
		display = strings.ToValidUTF8(display, "\uFFFD")
	}
	if strings.ContainsRune(display, '\t') {
		display = strings.ReplaceAll(display, "\t", "    ")
	}
	if display == "" {
		return "", []gfx.TextRow{{Start: 0, End: 0}}
	}
	rows := canvas.WrapRowsStyle(nil, display, style, max(24, width))
	if len(rows) == 0 {
		rows = []gfx.TextRow{{Start: 0, End: len(display)}}
	}
	return display, rows
}

func computeLocalHistoryLayout(canvas *gfx.Canvas, h *localHistoryModal, style gfx.TextStyle, width float32) ([]localHistoryWrappedRow, float32) {
	lineCount := len(h.diff.Lines)
	if h.showFull {
		lineCount = len(h.previewLines)
	}
	key := localHistoryLayoutKey{
		canvas:         weak.Make(canvas),
		filePath:       h.filePath,
		previewID:      h.previewID,
		previewDoc:     h.previewDoc,
		showFull:       h.showFull,
		lineCount:      lineCount,
		width:          width,
		fontGeneration: canvas.FontGeneration(),
	}
	localHistoryLayoutMu.Lock()
	if localHistoryLayoutCache.key == key && len(localHistoryLayoutCache.rows) == lineCount {
		rows, totalH := localHistoryLayoutCache.rows, localHistoryLayoutCache.totalH
		localHistoryLayoutMu.Unlock()
		return rows, totalH
	}
	localHistoryLayoutMu.Unlock()

	rows := make([]localHistoryWrappedRow, lineCount)
	y := float32(6)
	for i := 0; i < lineCount; i++ {
		raw := ""
		if h.showFull {
			raw = h.previewLines[i]
		} else {
			raw = h.diff.Lines[i].Text
		}
		display, wrapped := wrapLocalHistoryDisplay(canvas, raw, style, width)
		rowH := float32(len(wrapped))*localHistoryVisualLineH + localHistoryRowPadY
		rows[i] = localHistoryWrappedRow{
			top:     y,
			height:  rowH,
			display: display,
			rows:    wrapped,
		}
		y += rowH
	}
	totalH := y + 6

	localHistoryLayoutMu.Lock()
	localHistoryLayoutCache = localHistoryLayout{key: key, rows: rows, totalH: totalH}
	localHistoryLayoutMu.Unlock()
	return rows, totalH
}

func (h *localHistoryModal) copyParagraph(state *model, raw string) {
	if err := app.SetClipboardText(raw); err != nil {
		state.message = err.Error()
		showFeedback(state, feedbackError, err.Error(), err.Error())
		return
	}
	msg := state.local("已复制整段历史文本", "Copied history paragraph")
	state.message = msg
	state.showToast(msg, msg)
}

func (state *studioPanelsState) onLocalHistoryScroll(event gfx.ScrollEvent) gfx.EventResult {
	h := &state.localHistory
	if !h.open {
		return gfx.EventResult{}
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	switch {
	case contains(h.diffRect, pt) && h.diffExtent > 0:
		next := max(0, min(h.diffExtent, h.diffScroll+event.StepY(20)))
		changed := next != h.diffScroll
		h.diffScroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	case contains(h.listRect, pt) && h.listExtent > 0:
		next := max(0, min(h.listExtent, h.scroll+event.StepY(44)))
		changed := next != h.scroll
		h.scroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

func (state *model) onLocalHistoryKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	h := &state.panels.localHistory
	if !h.open || event.Release {
		return gfx.EventResult{}, false
	}
	switch event.Key {
	case gfx.KeyEscape:
		state.closeLocalHistory()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyUp, gfx.KeyDown:
		if len(h.entries) == 0 {
			return gfx.EventResult{Handled: true}, true
		}
		delta := 1
		if event.Key == gfx.KeyUp {
			delta = -1
		}
		next := (h.selected + delta + len(h.entries)) % len(h.entries)
		state.selectLocalSnapshot(next)
		const rowH = float32(48)
		top := float32(next) * rowH
		if top < h.scroll {
			h.scroll = top
		} else if h.listRect.Height > 0 && top+rowH > h.scroll+h.listRect.Height {
			h.scroll = max(0, top+rowH-h.listRect.Height)
		}
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyEnter:
		if event.Target == localHistoryCloseID || event.Target == localHistoryModeDiffID || event.Target == localHistoryModeFullID {
			return gfx.EventResult{}, false
		}
		if _, isDel := event.Target.In(localHistoryDeleteIDs); isDel {
			return gfx.EventResult{}, false
		}
		if _, isCopy := event.Target.In(localHistoryCopyIDs); isCopy {
			return gfx.EventResult{}, false
		}
		state.restoreLocalSnapshot(h.selected)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (state *model) paintLocalHistory(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	h := &state.panels.localHistory
	if !h.open {
		return
	}
	state.syncLocalHistoryPreview()
	zh := state.chineseUI()

	canvas.PushLayer(layerOverlayPanel)
	canvas.PushFocusScope(localHistoryScope)
	defer func() {
		canvas.SetEscapeTarget(localHistoryCloseID)
		canvas.TrapFocus(localHistoryScope)
		canvas.PopFocusScope()
		canvas.PopLayer()
	}()

	width := min(float32(780), max(460, viewport.Width-40))
	height := min(float32(520), max(340, viewport.Height-56))
	box, clickedBackdrop := paintModalSurface(canvas, palette, viewport, localHistoryBackdropID, state.local("关闭本地历史", "Close local history"), true, width, height, palette.elevated)
	if clickedBackdrop {
		state.closeLocalHistory()
		return
	}

	// Header
	canvas.Label(state.local("本地历史版本与差异对比", "Local Version History & Diff"), ui.Rect{X: box.X + 20, Y: box.Y + 14, Width: width - 80, Height: 26}, gfx.TextStyle{Size: state.uiSize(15), Weight: gfx.WeightSemibold, Color: palette.ink})
	iconButton(canvas, localHistoryCloseID, icons.X, "", state.local("关闭", "Close"), ui.Rect{X: box.X + width - 42, Y: box.Y + 13, Width: 28, Height: 28}, false, false, palette, state.closeLocalHistory)
	canvas.Fill(ui.Rect{X: box.X, Y: box.Y + 48, Width: width, Height: 1}, palette.border)

	bodyTop := box.Y + 56
	bodyH := height - 108
	if len(h.entries) == 0 {
		h.listRect = ui.Rect{}
		h.diffRect = ui.Rect{}
		canvas.LabelCenter(state.local("暂无保存快照（每次保存会自动记录版本）", "No snapshots yet (created automatically on Save)"), ui.Rect{X: box.X + 20, Y: bodyTop, Width: width - 40, Height: bodyH}, gfx.TextStyle{Size: state.uiSize(13), Color: palette.muted})
	} else {
		leftW := min(float32(256), max(190, width*0.33))
		h.listRect = ui.Rect{X: box.X + 12, Y: bodyTop, Width: leftW, Height: bodyH}
		const rowH = float32(48)
		h.listExtent = max(0, float32(len(h.entries))*rowH-h.listRect.Height)
		h.scroll = max(0, min(h.scroll, h.listExtent))

		now := time.Now()
		canvas.Clip(h.listRect)
		for i, entry := range h.entries {
			row := ui.Rect{X: h.listRect.X, Y: h.listRect.Y + float32(i)*rowH - h.scroll, Width: h.listRect.Width, Height: rowH - 4}
			if row.Y+row.Height < h.listRect.Y || row.Y > h.listRect.Y+h.listRect.Height {
				continue
			}
			id := localHistoryItems.At(i)
			delID := localHistoryDeleteIDs.At(i)
			hovered := canvas.Hovered() == id || canvas.Hovered() == delID
			if i == h.selected {
				canvas.Rounded(row, radiusSM, palette.selected)
			} else if hovered {
				canvas.Rounded(row, radiusSM, palette.hover)
			}
			relTime := historydiff.RelativeTime(entry.Timestamp, now, zh)
			stamp := entry.Timestamp.Local().Format("01-02 15:04:05")
			reasonTag := state.snapshotReasonLabel(entry.Reason)
			meta := fmt.Sprintf(state.local("%d 行 · %.1f KiB · %s", "%d lines · %.1f KiB · %s"), entry.Lines, float64(entry.Size)/1024.0, reasonTag)
			titleColor := palette.ink
			if i == h.selected {
				titleColor = palette.accent
			}
			textW := row.Width - 38
			canvas.Label(ellipsizeWeight(canvas, relTime+"  "+stamp, textW, state.uiSize(12.5), gfx.WeightMedium), ui.Rect{X: row.X + 10, Y: row.Y + 4, Width: textW, Height: 18}, gfx.TextStyle{Size: state.uiSize(12.5), Weight: gfx.WeightMedium, Color: titleColor})
			canvas.Label(ellipsize(canvas, meta, textW, state.uiSize(11)), ui.Rect{X: row.X + 10, Y: row.Y + 23, Width: textW, Height: 16}, gfx.TextStyle{Size: state.uiSize(11), Color: palette.muted})
			canvas.HitWithOptions(id, ui.Rect{X: row.X, Y: row.Y, Width: row.Width - 28, Height: row.Height}, stamp+" "+meta, gfx.HitOptions{Role: gfx.RoleButton, Selected: i == h.selected})
			if canvas.Clicked(id) {
				idx := i
				canvas.AfterPaint(func() { state.selectLocalSnapshot(idx) })
			}
			if i == h.selected || hovered {
				delRect := ui.Rect{X: row.X + row.Width - 26, Y: row.Y + (row.Height-22)/2, Width: 22, Height: 22}
				iconButton(canvas, delID, icons.Trash2, "", state.local("删除快照", "Delete snapshot"), delRect, false, false, palette, func() {
					idx := i
					canvas.AfterPaint(func() { state.deleteLocalSnapshot(idx) })
				})
			}
		}
		canvas.Unclip()

		// Right vertical divider + Preview pane
		divX := h.listRect.X + h.listRect.Width + 10
		canvas.Fill(ui.Rect{X: divX, Y: bodyTop, Width: 1, Height: bodyH}, palette.border)
		paneX := divX + 12
		paneW := max(160, box.X+width-14-paneX)

		// Toolbar strip above preview
		modeY := bodyTop
		currentMode := "diff"
		if h.showFull {
			currentMode = "full"
		}
		paintSegmentedControl(canvas, ui.Rect{X: paneX, Y: modeY, Width: 172, Height: 26}, currentMode, []settingOption{
			{id: localHistoryModeDiffID, value: "diff", caption: state.local("对比当前", "Diff")},
			{id: localHistoryModeFullID, value: "full", caption: state.local("完整内容", "Full")},
		}, true, palette, func(value string) {
			h.showFull = value == "full"
			h.diffScroll = 0
		})
		if !h.showFull {
			dirX := paneX + 182
			addText := fmt.Sprintf("+%d", h.diff.Added)
			remText := fmt.Sprintf("-%d", h.diff.Removed)
			addW := canvas.TextWidthStyle(addText, gfx.TextStyle{Size: state.uiSize(11.5), Weight: gfx.WeightSemibold, Mono: true}) + 6
			remW := canvas.TextWidthStyle(remText, gfx.TextStyle{Size: state.uiSize(11.5), Weight: gfx.WeightSemibold, Mono: true}) + 6
			canvas.Label(addText, ui.Rect{X: dirX, Y: modeY, Width: addW, Height: 26}, gfx.TextStyle{Size: state.uiSize(11.5), Weight: gfx.WeightSemibold, Color: palette.success, Mono: true})
			canvas.Label(remText, ui.Rect{X: dirX + addW + 2, Y: modeY, Width: remW, Height: 26}, gfx.TextStyle{Size: state.uiSize(11.5), Weight: gfx.WeightSemibold, Color: palette.danger, Mono: true})
			hintX := dirX + addW + remW + 10
			if avail := paneX + paneW - hintX; avail >= 72 {
				dirLabel := state.local("所选快照 → 当前文档", "Snapshot → Current")
				canvas.Label(ellipsize(canvas, dirLabel, avail, state.uiSize(11)), ui.Rect{X: hintX, Y: modeY, Width: avail, Height: 26}, gfx.TextStyle{Size: state.uiSize(11), Color: palette.muted})
			}
		}

		diffTop := modeY + 34
		diffH := bodyH - 34
		if !h.showFull && (h.diff.Added > 0 || h.diff.Removed > 0) {
			diffH -= 20
		}
		h.diffRect = ui.Rect{X: paneX, Y: diffTop, Width: paneW, Height: max(60, diffH)}
		canvas.RoundedBorder(h.diffRect, radiusMD, 1, palette.border, palette.bar)

		baseTextStyle := gfx.TextStyle{Size: 11.5, Color: palette.ink, Mono: true}
		if h.showFull {
			if h.previewLines == nil {
				h.previewLines = strings.Split(strings.ReplaceAll(h.previewText, "\r\n", "\n"), "\n")
			}
			lines := h.previewLines
			textW := max(40, h.diffRect.Width-42-localHistoryCopyBtnW-12)
			layoutRows, totalH := computeLocalHistoryLayout(canvas, h, baseTextStyle, textW)
			h.diffExtent = max(0, totalH-h.diffRect.Height)
			h.diffScroll = max(0, min(h.diffScroll, h.diffExtent))
			canvas.Clip(h.diffRect)
			for i, lr := range layoutRows {
				y := h.diffRect.Y + lr.top - h.diffScroll
				if y+lr.height < h.diffRect.Y {
					continue
				}
				if y > h.diffRect.Y+h.diffRect.Height {
					break
				}
				rowRect := ui.Rect{X: h.diffRect.X + 1, Y: y, Width: h.diffRect.Width - 2, Height: lr.height}
				rowID := localHistoryRows.At(i)
				copyID := localHistoryCopyIDs.At(i)
				hovered := canvas.Hovered() == rowID || canvas.Hovered() == copyID
				if hovered {
					canvas.Fill(rowRect, palette.hover.WithAlpha(0.55))
				}
				num := fmt.Sprintf("%3d", i+1)
				canvas.Label(num, ui.Rect{X: h.diffRect.X + 8, Y: y + localHistoryRowPadY/2, Width: 30, Height: localHistoryVisualLineH}, gfx.TextStyle{Size: 11, Color: palette.muted, Mono: true})
				for subIdx, seg := range lr.rows {
					subY := y + localHistoryRowPadY/2 + float32(subIdx)*localHistoryVisualLineH
					canvas.Label(lr.display[seg.Start:seg.End], ui.Rect{X: h.diffRect.X + 42, Y: subY, Width: textW, Height: localHistoryVisualLineH}, baseTextStyle)
				}
				rawLine := lines[i]
				copyRect := ui.Rect{X: h.diffRect.X + h.diffRect.Width - localHistoryCopyBtnW - 6, Y: y + 1, Width: localHistoryCopyBtnW, Height: min(lr.height-2, 20)}
				iconButton(canvas, copyID, icons.Copy, "", state.local("复制此段", "Copy paragraph"), copyRect, false, false, palette, func() {
					textToCopy := rawLine
					canvas.AfterPaint(func() { h.copyParagraph(state, textToCopy) })
				})
				canvas.HitWithOptions(rowID, ui.Rect{X: rowRect.X, Y: rowRect.Y, Width: max(0, copyRect.X-rowRect.X-2), Height: rowRect.Height}, num, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
			}
			canvas.Unclip()
		} else {
			textW := max(40, h.diffRect.Width-26-localHistoryCopyBtnW-12)
			layoutRows, totalH := computeLocalHistoryLayout(canvas, h, baseTextStyle, textW)
			h.diffExtent = max(0, totalH-h.diffRect.Height)
			h.diffScroll = max(0, min(h.diffScroll, h.diffExtent))
			canvas.Clip(h.diffRect)
			for i, lr := range layoutRows {
				dl := h.diff.Lines[i]
				y := h.diffRect.Y + lr.top - h.diffScroll
				if y+lr.height < h.diffRect.Y {
					continue
				}
				if y > h.diffRect.Y+h.diffRect.Height {
					break
				}
				rowRect := ui.Rect{X: h.diffRect.X + 1, Y: y, Width: h.diffRect.Width - 2, Height: lr.height}
				rowID := localHistoryRows.At(i)
				copyID := localHistoryCopyIDs.At(i)
				sign := " "
				signColor := palette.muted
				textColor := palette.inkSecondary
				switch dl.Kind {
				case historydiff.Added:
					canvas.Fill(rowRect, palette.success.WithAlpha(0.12))
					sign = "+"
					signColor = palette.success
					textColor = palette.ink
				case historydiff.Removed:
					canvas.Fill(rowRect, palette.danger.WithAlpha(0.12))
					sign = "-"
					signColor = palette.danger
					textColor = palette.ink
				default:
					if canvas.Hovered() == rowID || canvas.Hovered() == copyID {
						canvas.Fill(rowRect, palette.hover.WithAlpha(0.45))
					}
				}
				canvas.Label(sign, ui.Rect{X: h.diffRect.X + 10, Y: y + localHistoryRowPadY/2, Width: 14, Height: localHistoryVisualLineH}, gfx.TextStyle{Size: 11.5, Weight: gfx.WeightSemibold, Color: signColor, Mono: true})
				lineStyle := gfx.TextStyle{Size: 11.5, Color: textColor, Mono: true}
				for subIdx, seg := range lr.rows {
					subY := y + localHistoryRowPadY/2 + float32(subIdx)*localHistoryVisualLineH
					canvas.Label(lr.display[seg.Start:seg.End], ui.Rect{X: h.diffRect.X + 26, Y: subY, Width: textW, Height: localHistoryVisualLineH}, lineStyle)
				}
				rawLine := dl.Text
				copyRect := ui.Rect{X: h.diffRect.X + h.diffRect.Width - localHistoryCopyBtnW - 6, Y: y + 1, Width: localHistoryCopyBtnW, Height: min(lr.height-2, 20)}
				iconButton(canvas, copyID, icons.Copy, "", state.local("复制此段", "Copy paragraph"), copyRect, false, false, palette, func() {
					textToCopy := rawLine
					canvas.AfterPaint(func() { h.copyParagraph(state, textToCopy) })
				})
				canvas.HitWithOptions(rowID, ui.Rect{X: rowRect.X, Y: rowRect.Y, Width: max(0, copyRect.X-rowRect.X-2), Height: rowRect.Height}, sign, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true})
			}
			canvas.Unclip()
			if h.diff.Added > 0 || h.diff.Removed > 0 {
				note := state.local("注：绿行为当前较快照新增，点击「恢复此版本」将还原为左侧所选快照（恢复前自动备份当前内容）", "Note: Green lines were added after this snapshot; restoring reverts to the snapshot (current state is auto-backed up)")
				canvas.Label(ellipsize(canvas, note, paneW, state.uiSize(10.5)), ui.Rect{X: paneX + 2, Y: h.diffRect.Y + h.diffRect.Height + 4, Width: paneW - 4, Height: 16}, gfx.TextStyle{Size: state.uiSize(10.5), Color: palette.muted})
			}
		}
	}

	footerY := box.Y + height - 44
	canvas.Fill(ui.Rect{X: box.X, Y: footerY - 8, Width: width, Height: 1}, palette.border)
	canvas.Label(state.local("↑↓ 切换版本   Enter 恢复   Esc 关闭", "↑↓ Select   Enter Restore   Esc Close"), ui.Rect{X: box.X + 20, Y: footerY, Width: width - 180, Height: 30}, gfx.TextStyle{Size: state.uiSize(11.5), Color: palette.muted})
	disabled := len(h.entries) == 0 || h.selected < 0 || h.selected >= len(h.entries)
	paintStyledButton(canvas, localHistoryRestoreID, state.local("恢复此版本", "Restore Snapshot"), "", icons.Check, ui.Rect{X: box.X + width - 148, Y: footerY, Width: 128, Height: 30}, btnPrimary, false, disabled, palette, func() {
		state.restoreLocalSnapshot(h.selected)
	})
}
