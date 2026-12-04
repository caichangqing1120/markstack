package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
)

var (
	localHistoryScope      = controlTree.ID(page, "local-history-scope")
	localHistoryBackdropID = controlTree.ID(page, "local-history-backdrop")
	localHistoryCloseID    = controlTree.ID(page, "local-history-close")
	localHistoryRestoreID  = controlTree.ID(page, "local-history-restore")
	localHistoryItems      = controlTree.Sub(page, controlTree.Name("local-history-item"))
)

type localHistoryModal struct {
	open     bool
	filePath string
	entries  []session.SnapshotEntry
	selected int
	scroll   float32
}

func (state *model) recordLocalSnapshot(doc *session.Document) {
	if doc == nil || doc.Path == "" || state.snapshots.Dir == "" || doc.ReadOnly() {
		return
	}
	_, _ = state.snapshots.Record(doc.Path, []byte(doc.Editor.CommittedString()))
}

func (state *model) openLocalHistory() {
	cur := state.session.Current()
	if cur == nil || cur.Path == "" {
		state.message = state.local("仅已保存文档支持本地历史版本", "Local history requires a saved document")
		return
	}
	entries := state.snapshots.List(cur.Path)
	state.localHistory = localHistoryModal{
		open:     true,
		filePath: cur.Path,
		entries:  entries,
		selected: 0,
	}
	state.invalidator.Invalidate()
}

func (state *model) closeLocalHistory() {
	state.localHistory = localHistoryModal{}
	state.invalidator.Invalidate()
}

func (state *model) restoreLocalSnapshot(index int) bool {
	h := &state.localHistory
	cur := state.session.Current()
	if !h.open || cur == nil || cur.Path != h.filePath || index < 0 || index >= len(h.entries) || cur.ReadOnly() {
		return false
	}
	if state.documentComposing(cur) {
		state.message = session.ErrCompositionPending.Error()
		return false
	}
	raw, err := state.snapshots.Load(h.filePath, h.entries[index].ID)
	if err != nil {
		state.message = err.Error()
		return false
	}
	rawText := strings.TrimPrefix(string(raw), "\ufeff")
	before := cur.Text()
	start := 0
	if strings.HasPrefix(before, "\ufeff") {
		start = len("\ufeff")
	}
	textValue := rawText
	beforeRune := utf8.RuneCountInString(before[:start])
	beforeRange := text.Range{Start: beforeRune, End: beforeRune}
	if err := cur.ApplyPatches([]session.Patch{{Start: start, End: len(before), Text: textValue}}, beforeRange, beforeRange); err != nil {
		state.message = err.Error()
		return false
	}
	state.resetDocumentView()
	state.closeLocalHistory()
	state.message = state.local("已恢复选中快照（支持 Cmd/Ctrl+Z 撤销）", "Restored snapshot (Undo available)")
	return true
}

func (state *model) paintLocalHistory(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	h := &state.localHistory
	if !h.open {
		return
	}
	canvas.PushLayer(10)
	canvas.PushFocusScope(localHistoryScope)
	width := min(float32(520), viewport.Width-40)
	height := min(float32(420), viewport.Height-60)
	box, clickedBackdrop := paintModalSurface(canvas, palette, viewport, localHistoryBackdropID, state.local("关闭本地历史", "Close local history"), true, width, height, palette.elevated)
	if clickedBackdrop {
		state.closeLocalHistory()
		canvas.PopFocusScope()
		canvas.PopLayer()
		return
	}
	canvas.Label(state.local("本地历史版本", "Local Version History"), ui.Rect{X: box.X + 20, Y: box.Y + 16, Width: width - 80, Height: 26}, gfx.TextStyle{Size: state.uiSize(15), Weight: gfx.WeightSemibold, Color: palette.ink})
	iconButton(canvas, localHistoryCloseID, icons.X, "", state.local("关闭", "Close"), ui.Rect{X: box.X + width - 42, Y: box.Y + 14, Width: 28, Height: 28}, false, false, palette, state.closeLocalHistory)
	canvas.Fill(ui.Rect{X: box.X, Y: box.Y + 50, Width: width, Height: 1}, palette.border)

	listRect := ui.Rect{X: box.X + 16, Y: box.Y + 60, Width: width - 32, Height: height - 116}
	if len(h.entries) == 0 {
		canvas.LabelCenter(state.local("暂无保存快照（每次保存会自动记录版本）", "No snapshots yet (created automatically on Save)"), listRect, gfx.TextStyle{Size: state.uiSize(13), Color: palette.muted})
	} else {
		rowH := float32(38)
		canvas.Clip(listRect)
		for i, entry := range h.entries {
			row := ui.Rect{X: listRect.X, Y: listRect.Y + float32(i)*rowH - h.scroll, Width: listRect.Width, Height: rowH - 4}
			if row.Y+row.Height < listRect.Y || row.Y > listRect.Y+listRect.Height {
				continue
			}
			id := localHistoryItems.At(i)
			if i == h.selected {
				canvas.Rounded(row, radiusSM, palette.selected)
			} else if canvas.Hovered() == id {
				canvas.Rounded(row, radiusSM, palette.hover)
			}
			stamp := entry.Timestamp.Local().Format("2006-01-02 15:04:05")
			meta := fmt.Sprintf("%d 行 · %.1f KiB", entry.Lines, float64(entry.Size)/1024.0)
			canvas.Label(stamp, ui.Rect{X: row.X + 12, Y: row.Y, Width: 220, Height: row.Height}, gfx.TextStyle{Size: state.uiSize(13), Weight: gfx.WeightMedium, Color: palette.ink})
			canvas.Label(meta, ui.Rect{X: row.X + row.Width - 150, Y: row.Y, Width: 138, Height: row.Height}, gfx.TextStyle{Size: state.uiSize(12), Color: palette.muted})
			canvas.HitWithOptions(id, row, stamp, gfx.HitOptions{Role: gfx.RoleButton, Selected: i == h.selected})
			if canvas.Clicked(id) {
				h.selected = i
				state.invalidator.Invalidate()
			}
		}
		canvas.Unclip()
	}

	footerY := box.Y + height - 46
	canvas.Fill(ui.Rect{X: box.X, Y: footerY - 8, Width: width, Height: 1}, palette.border)
	disabled := len(h.entries) == 0 || h.selected < 0 || h.selected >= len(h.entries)
	paintStyledButton(canvas, localHistoryRestoreID, state.local("恢复此版本", "Restore Snapshot"), "", icons.Check, ui.Rect{X: box.X + width - 144, Y: footerY, Width: 124, Height: 30}, btnPrimary, false, disabled, palette, func() {
		state.restoreLocalSnapshot(h.selected)
	})
	canvas.SetEscapeTarget(localHistoryCloseID)
	canvas.TrapFocus(localHistoryScope)
	canvas.PopFocusScope()
	canvas.PopLayer()
}
