package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/session"
)

// A drag belongs to the active table editor. A new editor, tab, scroll or
// resize invalidates its coordinate system. Only release creates a patch.
type tableReorder struct {
	grip     gfx.ID
	pointer  int32
	document *session.Document
	source   string
	viewport ui.Rect
	scroll   float32
	origin   ui.Point
	target   int
	line     ui.Rect
	first    int
	last     int
	axis     tableSelectionAxis
}

type tableSelectionAxis uint8

const (
	tableSelectionNone tableSelectionAxis = iota
	tableSelectionRows
	tableSelectionColumns
)

func tableSelectionRange(table *tableEditor, axis tableSelectionAxis) (int, int) {
	if table.selectionAxis != axis {
		if axis == tableSelectionRows {
			return table.row, table.row
		}
		return table.column, table.column
	}
	return min(table.selectionAnchor, table.selectionLead), max(table.selectionAnchor, table.selectionLead)
}

func setTableSelection(table *tableEditor, axis tableSelectionAxis, index int, extend bool) {
	if !extend || table.selectionAxis != axis {
		table.selectionAnchor = index
	}
	table.selectionAxis, table.selectionLead = axis, index
}

func canReorderTable(s *model) bool {
	t, d := &s.table, s.session.Current()
	if d == nil || d.ReadOnly() || s.mode != renderedMode || !t.active || !t.structured || t.block.Kind != markdownedit.Table {
		return false
	}
	if t.documentID != d.ID || t.source != d.Text() || t.input == nil || t.moreOpen || s.find.open || hasBlockingOverlay(s) {
		return false
	}
	return s.pendingCompositionFocus().IsZero() && !s.hasCardDraft() && activeTableRowVisible(s)
}

func paintTableReorder(s *model, c *gfx.Canvas, pal colors, clip, box ui.Rect, rowTop, right float32, columnOnRow, menuOnLeft bool) {
	if !canReorderTable(s) {
		return
	}
	t := &s.table
	layout := &s.preview.blocks[t.renderedIndex].table
	if t.column < 0 || t.column >= len(layout.columns) {
		return
	}
	paint := func(id gfx.ID, r ui.Rect, label, hint string) {
		if r.X < clip.X+4 || r.Y < clip.Y || r.Right() > clip.Right()-4 || r.Bottom() > clip.Bottom() {
			return
		}
		cursor := gfx.PointerCursorHand
		ink, bg, border := pal.inkSecondary, pal.elevated, pal.border
		dragging := t.reorder != nil && t.reorder.grip == id
		if dragging || c.Hovered() == id || c.FocusVisible() == id {
			ink, bg, border = pal.accentInk, pal.accentFill, pal.accentFill
		}
		if dragging {
			cursor = gfx.PointerCursorGrabbing
		}
		c.RoundedBorder(r, 5, 1, border, bg)
		for i := -1; i <= 1; i++ {
			for _, j := range []float32{-2, 2} {
				dx, dy := j, float32(i*4)
				if id == tableColumnGripID {
					dx, dy = dy, dx
				}
				c.Rounded(ui.Rect{X: r.X + r.Width/2 + dx - 1, Y: r.Y + r.Height/2 + dy - 1, Width: 2, Height: 2}, 1, ink)
			}
		}
		c.HitWithOptions(id, r, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: cursor, Hint: hint})
	}
	if t.row > 0 && len(layout.rows) > 2 {
		r := ui.Rect{X: box.X - 26, Y: rowTop + 2, Width: 22, Height: min(22, layout.rows[t.row]-16)}
		if menuOnLeft {
			r.X = box.X
			r.Width = 12
		}
		if r.Height >= 14 {
			paint(tableRowGripID, r, s.local("移动行", "Move row"), s.local("拖动行或按上下键移动", "Drag row or use Up and Down"))
		}
	}
	if len(layout.columns) > 1 {
		col := ui.Rect{X: right - layout.columns[t.column]/2 - 15, Y: box.Y - 26, Width: 30, Height: 22}
		if columnOnRow {
			// Each cell has 6 px of vertical padding on the shared divider.
			col.Y = rowTop - 6
			col.Height = 12
		}
		paint(tableColumnGripID, col, s.local("移动列", "Move column"), s.local("拖动列或按左右键移动", "Drag column or use Left and Right"))
	}
	if drag := t.reorder; drag != nil && drag.target >= 0 {
		c.Clip(clip)
		c.Rounded(drag.line, 1.5, pal.accent)
		c.Unclip()
	}
}

func onTableReorderPointer(s *model, event gfx.PointerEvent) gfx.EventResult {
	t := &s.table
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	if event.Kind == gfx.PointerDown {
		t.reorder = nil
		if event.Target != tableRowGripID && event.Target != tableColumnGripID {
			return gfx.EventResult{}
		}
		if event.Button != gfx.PointerButtonPrimary || !canReorderTable(s) {
			return gfx.EventResult{Handled: true}
		}
		t.selectionDrag = nil
		t.reorder = &tableReorder{
			grip: event.Target, pointer: event.PointerID, document: s.session.Current(), source: t.source,
			viewport: s.previewRect, scroll: s.previewScroll, origin: ui.Point{X: event.X, Y: event.Y}, target: -1,
		}
		axis, index := tableSelectionRows, t.row
		if event.Target == tableColumnGripID {
			axis, index = tableSelectionColumns, t.column
		}
		first, last := tableSelectionRange(t, axis)
		keepRange := t.selectionAxis == axis && index >= first && index <= last
		if !keepRange || event.Modifiers&gfx.ModifierShift != 0 {
			setTableSelection(t, axis, index, event.Modifiers&gfx.ModifierShift != 0)
		}
		t.reorder.axis = axis
		t.reorder.first, t.reorder.last = tableSelectionRange(t, axis)
		return result
	}
	drag := t.reorder
	if drag == nil {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerExit || !canReorderTable(s) || drag.document != s.session.Current() || drag.source != t.source || drag.viewport != s.previewRect || drag.scroll != s.previewScroll {
		t.reorder = nil
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if drag.pointer != event.PointerID {
		return gfx.EventResult{Handled: true}
	}
	drag.update(s, ui.Point{X: event.X, Y: event.Y})
	if event.Kind == gfx.PointerUp {
		t.reorder = nil
		if drag.target >= 0 && event.Button == gfx.PointerButtonPrimary {
			return moveSelectedTable(s, drag)
		}
	}
	return result
}

func (drag *tableReorder) update(s *model, p ui.Point) {
	drag.target = -1
	dx, dy := p.X-drag.origin.X, p.Y-drag.origin.Y
	if dx*dx+dy*dy < 16 || !contains(s.previewRect, p) {
		return
	}
	t := &s.table
	block := &s.preview.blocks[t.renderedIndex]
	layout := &block.table
	left, _ := s.markdownColumn(s.previewRect)
	top := s.previewRect.Y + previewTopInset - s.previewScroll + block.top
	rows := drag.grip == tableRowGripID
	if p.X < left-30 || p.X >= left+layout.width || p.Y < top-30 || p.Y >= top+block.height {
		return
	}
	sizes, at, from, pos := layout.columns, left, t.column, p.X
	if rows {
		sizes, at, from, pos = layout.rows, top, drag.first, p.Y
	} else if drag.axis == tableSelectionColumns {
		from = drag.first
	}
	if pos < at {
		return
	}
	for i, size := range sizes {
		if pos >= at+size {
			at += size
			continue
		}
		if i == from || rows && i == 0 {
			return
		}
		if drag.first <= i && i <= drag.last {
			return
		}
		if i > from {
			at += size
		}
		if rows && (at < s.previewRect.Y || at > s.previewRect.Bottom()) || !rows && (at < s.previewRect.X || at > s.previewRect.Right()) {
			return
		}
		drag.target = i
		if rows {
			drag.line = ui.Rect{X: left, Y: at - 1.5, Width: layout.width, Height: 3}
		} else {
			drag.line = ui.Rect{X: at - 1.5, Y: top, Width: 3, Height: block.height}
		}
		return
	}
}

func onTableGripKey(s *model, event gfx.KeyEvent) gfx.EventResult {
	if event.Modifiers&^gfx.ModifierShift != 0 {
		return gfx.EventResult{}
	}
	if event.Modifiers&gfx.ModifierShift != 0 {
		axis, index := tableSelectionRows, s.table.row
		if event.Target == tableColumnGripID {
			axis, index = tableSelectionColumns, s.table.column
		}
		delta := -1
		if event.Key == gfx.KeyDown || event.Key == gfx.KeyRight {
			delta = 1
		}
		if axis == tableSelectionRows && event.Key != gfx.KeyUp && event.Key != gfx.KeyDown || axis == tableSelectionColumns && event.Key != gfx.KeyLeft && event.Key != gfx.KeyRight {
			return gfx.EventResult{}
		}
		index += delta
		layout := &s.preview.blocks[s.table.renderedIndex].table
		if axis == tableSelectionRows && (index < 1 || index >= len(layout.rows)) || axis == tableSelectionColumns && (index < 0 || index >= len(layout.columns)) {
			return gfx.EventResult{Handled: true, Focus: event.Target, Repaint: true}
		}
		if s.table.selectionAxis != axis {
			s.table.selectionAxis = axis
			s.table.selectionAnchor = s.table.row
			if axis == tableSelectionColumns {
				s.table.selectionAnchor = s.table.column
			}
		}
		setTableSelection(&s.table, axis, index, true)
		return gfx.EventResult{Handled: true, Focus: event.Target, Repaint: true}
	}
	var result gfx.EventResult
	switch event.Key {
	case gfx.KeyEscape, gfx.KeyEnter, gfx.KeySpace:
		return gfx.EventResult{Handled: true, Focus: tableInputID, Repaint: true}
	case gfx.KeyUp, gfx.KeyDown:
		if event.Target == tableRowGripID {
			delta := -1
			if event.Key == gfx.KeyDown {
				delta = 1
			}
			result = moveActiveTable(s, event.Target, s.table.row+delta)
		}
	case gfx.KeyLeft, gfx.KeyRight:
		if event.Target == tableColumnGripID {
			delta := -1
			if event.Key == gfx.KeyRight {
				delta = 1
			}
			result = moveActiveTable(s, event.Target, s.table.column+delta)
		}
	}
	// Keep the handle focused for consecutive moves. Escape returns to editing.
	if result.Focus == tableInputID && s.table.active {
		result.Focus = event.Target
	}
	return result
}

func moveActiveTable(s *model, grip gfx.ID, target int) gfx.EventResult {
	if !canReorderTable(s) {
		return gfx.EventResult{Handled: true}
	}
	t := &s.table
	layout := &s.preview.blocks[t.renderedIndex].table
	row, column := t.row, t.column
	if grip == tableRowGripID {
		if row == 0 || target < 1 || target >= len(layout.rows) {
			return gfx.EventResult{Handled: true}
		}
		row = target
	} else {
		if target < 0 || target >= len(layout.columns) {
			return gfx.EventResult{Handled: true}
		}
		column = target
	}
	patch, err := markdownedit.MoveTable([]byte(t.source), t.block, t.row, t.column, row, column)
	if err != nil {
		s.message = s.local("无法安全移动，请检查表格格式", "Cannot move safely. Check the table format.")
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	}
	return finishTablePatch(s, s.session.Current(), patch)
}

func moveSelectedTable(s *model, drag *tableReorder) gfx.EventResult {
	if drag == nil || drag.first == drag.last {
		return moveActiveTable(s, drag.grip, drag.target)
	}
	if !canReorderTable(s) || drag.target < 0 {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	}
	t := &s.table
	layout := &s.preview.blocks[t.renderedIndex].table
	if drag.target >= drag.first && drag.target <= drag.last {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	}
	insertAt := drag.target
	if drag.target > drag.last {
		insertAt -= drag.last - drag.first + 1
	}
	var patch markdownedit.TablePatch
	var err error
	if drag.axis == tableSelectionRows {
		if drag.first < 1 || drag.last >= len(layout.rows) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
		patch, err = markdownedit.MoveTableRows([]byte(t.source), t.block, drag.first, drag.last, insertAt, t.column)
	} else {
		if drag.first < 0 || drag.last >= len(layout.columns) {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
		patch, err = markdownedit.MoveTableColumns([]byte(t.source), t.block, drag.first, drag.last, insertAt, t.row)
	}
	if err != nil {
		s.message = s.local("无法安全移动，请检查表格格式", "Cannot move safely. Check the table format.")
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	}
	return finishTablePatch(s, s.session.Current(), patch)
}
