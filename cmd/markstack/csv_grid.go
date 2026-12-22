package main

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/markdownedit"
	"markstack/internal/session"
)

func (grid *csvGrid) cell(row, column int) markdownedit.Cell {
	cells := grid.rows[row]
	if column < len(cells) {
		return cells[column]
	}
	end := cells[len(cells)-1].End
	return markdownedit.Cell{Start: end, End: end, Editable: true, Row: row, Column: column}
}

func activateCSVCell(state *model, doc *session.Document, grid *csvGrid, index int) gfx.EventResult {
	if index < 0 || index >= len(grid.rows)*grid.columns {
		return gfx.EventResult{Handled: true, Focus: tableInputID}
	}
	cell := grid.cell(index/grid.columns, index%grid.columns)
	state.table = tableEditor{active: true, documentID: doc.ID, row: cell.Row, column: cell.Column, source: doc.Text(), cell: cell, input: text.NewEditor(cell.Visible), structured: true}
	state.table.input.MoveTo(state.table.input.RuneCount(), false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
}

func editCSVCell(state *model, grid *csvGrid, event vivaapp.TextEvent) vivaapp.TextState {
	doc := state.session.Current()
	input := state.table.input
	if input == nil || state.table.source != doc.Text() {
		return vivaapp.TextState{}
	}
	if event.Kind == vivaapp.TextCommandEvent {
		if key, ok := horizontalMoveKey(event.Command); ok {
			if result := state.moveTableBoundary(gfx.KeyEvent{Key: key}); result.Handled {
				return vivaapp.TextStateOf(state.table.input)
			}
		}
		switch event.Command {
		case vivaapp.TextUndo, vivaapp.TextRedo:
			if state.table.tableComposing() || !state.flushCardDraft() {
				return vivaapp.TextStateOf(input)
			}
			row, col := state.table.row, state.table.column
			if event.Command == vivaapp.TextUndo {
				doc.Editor.Undo()
			} else {
				doc.Editor.Redo()
			}
			if grid, ok := state.csvGridFor(doc); ok {
				activateCSVCell(state, doc, grid, min(row, len(grid.rows)-1)*grid.columns+min(col, grid.columns-1))
			}
			return vivaapp.TextState{Redraw: true}
		case vivaapp.TextInsertNewline, vivaapp.TextInsertLineBreak:
			if state.table.tableComposing() {
				return vivaapp.TextStateOf(input)
			}
			event = vivaapp.TextEvent{Kind: vivaapp.TextInsert, Text: "\n"}
		}
	}
	if event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste {
		event.Text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(event.Text)
	}
	event.Apply(input)
	syncCSVCell(state, doc, grid)
	return vivaapp.TextStateOf(input)
}

func encodeCSVField(value string, comma byte, quoted bool) string {
	if quoted || strings.ContainsAny(value, string(comma)+"\"\r\n") {
		return "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
	}
	return value
}

func (grid *csvGrid) fieldText(cell markdownedit.Cell, value, newline string) string {
	raw := grid.source[cell.Start:cell.End]
	field := encodeCSVField(strings.ReplaceAll(value, "\n", newline), grid.comma, strings.HasPrefix(raw, "\"") || value == "" && len(grid.rows[cell.Row]) == 1)
	if pad := cell.Column - len(grid.rows[cell.Row]) + 1; pad > 0 {
		field = strings.Repeat(string(grid.comma), pad) + field
	}
	return field
}

func syncCSVCell(state *model, doc *session.Document, grid *csvGrid) {
	table := &state.table
	if table.input == nil || table.source != doc.Text() || table.tableComposing() {
		return
	}
	value := table.input.String()
	cell := table.cell
	if value == cell.Visible {
		return
	}
	if strings.IndexByte(value, 0) >= 0 {
		state.message = state.local("CSV 字段不能包含 NUL", "CSV fields cannot contain NUL")
		return
	}
	field := grid.fieldText(cell, value, doc.Newline())
	start := utf8.RuneCountInString(grid.source[:cell.Start])
	end := start + utf8.RuneCountInString(field)
	err := doc.ApplyPatches([]session.Patch{{Start: cell.Start, End: cell.End, Text: field}}, text.Range{Start: start, End: start + utf8.RuneCountInString(grid.source[cell.Start:cell.End])}, text.Range{Start: end, End: end})
	if err != nil {
		state.message = err.Error()
		return
	}
	if next, ok := state.csvGridFor(doc); ok {
		table.source = doc.Text()
		table.cell = next.cell(cell.Row, cell.Column)
	}
}

func applyCSVAction(state *model, doc *session.Document, grid *csvGrid, action markdownedit.TableAction, column int) gfx.EventResult {
	row := state.table.row
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	if action >= markdownedit.AlignLeft && action <= markdownedit.AlignRight {
		for len(grid.align) < grid.columns {
			grid.align = append(grid.align, markdown.AlignLeft)
		}
		grid.align[column] = markdown.Align(action - markdownedit.AlignLeft)
		return result
	}
	if action == markdownedit.TableFormat {
		return result
	} // Raw CSV has no layout syntax.
	rows := slices.Clone(grid.rows)
	dataEnd := len(rows)
	last := rows[dataEnd-1]
	if grid.summary != "" && grid.source[last[0].Start:last[len(last)-1].End] == grid.summary {
		dataEnd--
	}
	newCell := func(value string) markdownedit.Cell { return markdownedit.Cell{Visible: value, Start: -1} }
	switch action {
	case markdownedit.RowAbove, markdownedit.RowBelow:
		if action == markdownedit.RowBelow {
			row++
		}
		cells := make([]markdownedit.Cell, grid.columns)
		for i := range cells {
			cells[i] = newCell("")
		}
		rows = slices.Insert(rows, row, cells)
	case markdownedit.RowDelete:
		rows = slices.Delete(rows, row, row+1)
	case markdownedit.RowDuplicate:
		rows = slices.Insert(rows, row+1, rows[row])
		row++
	case markdownedit.RowMoveUp:
		if row <= 1 {
			return result
		}
		rows[row-1], rows[row] = rows[row], rows[row-1]
		row--
	case markdownedit.RowMoveDown:
		if row < 1 || row+1 >= len(rows) {
			return result
		}
		rows[row], rows[row+1] = rows[row+1], rows[row]
		row++
	case markdownedit.ColumnLeft, markdownedit.ColumnRight:
		if action == markdownedit.ColumnRight {
			column++
		}
		for i, cells := range rows {
			if column <= len(cells) {
				rows[i] = slices.Insert(slices.Clone(cells), column, newCell(""))
			}
		}
	case markdownedit.ColumnDelete:
		if grid.columns == 1 {
			rows = nil
			break
		}
		for i, cells := range rows {
			if column < len(cells) {
				rows[i] = slices.Delete(slices.Clone(cells), column, column+1)
			}
		}
	case markdownedit.TableDelete:
		rows = nil
	case markdownedit.ColumnSortAsc, markdownedit.ColumnSortDesc:
		value := func(row []markdownedit.Cell) string {
			if column >= len(row) {
				return ""
			}
			return row[column].Visible
		}
		if dataEnd < 2 {
			return result
		}
		slices.SortStableFunc(rows[1:dataEnd], func(a, b []markdownedit.Cell) int {
			v := markdownedit.CompareTableCellValues(value(a), value(b))
			if action == markdownedit.ColumnSortDesc {
				return -v
			}
			return v
		})
	case markdownedit.TableAppendSumRow, markdownedit.TableAppendAvgRow:
		if dataEnd < 2 {
			return result
		}
		rows = rows[:dataEnd]
		values := make([][]string, len(rows)-1)
		for i, record := range rows[1:] {
			for _, cell := range record {
				values[i] = append(values[i], cell.Visible)
			}
		}
		var summary []markdownedit.Cell
		for _, v := range markdownedit.SummarizeTableColumns(values, grid.columns, action) {
			summary = append(summary, newCell(v))
		}
		row = len(rows)
		rows = append(rows, summary)
	default:
		return result
	}
	var body strings.Builder
	lastStart := 0
	for i, record := range rows {
		lastStart = body.Len()
		for col, cell := range record {
			if col > 0 {
				body.WriteByte(grid.comma)
			}
			if cell.Start >= 0 {
				body.WriteString(grid.source[cell.Start:cell.End])
			} else {
				body.WriteString(encodeCSVField(cell.Visible, grid.comma, cell.Visible == "" && len(record) == 1))
			}
		}
		// An empty final record needs quotes when the source has no final line break.
		if body.Len() == lastStart && i == len(rows)-1 && !strings.HasSuffix(grid.source, "\n") {
			body.WriteString("\"\"")
		}
		if i+1 < len(rows) || strings.HasSuffix(grid.source, "\n") {
			body.WriteString(doc.Newline())
		}
	}
	next := body.String()
	if next == grid.source {
		return result
	}
	pos := utf8.RuneCountInString(grid.source[:state.table.cell.Start])
	if err := doc.ApplyPatches([]session.Patch{{Start: 0, End: len(grid.source), Text: next}}, text.Range{Start: pos, End: pos}, text.Range{}); err != nil {
		state.message = err.Error()
		return result
	}
	if updated, ok := state.csvGridFor(doc); ok {
		if action == markdownedit.TableAppendSumRow || action == markdownedit.TableAppendAvgRow {
			updated.summary = strings.TrimSuffix(next[lastStart:], doc.Newline())
		}
		return activateCSVCell(state, doc, updated, min(row, len(rows)-1)*updated.columns+min(column, updated.columns-1))
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
}

// The existing native grid supplies the cell controls, toolbar, and text geometry.
// Literal cell lines bypass Markdown interpretation for punctuation and whitespace.
func paintCSVGrid(state *model, canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect, grid *csvGrid) {
	state.previewRect = bounds
	size := float32(state.preferences.ReadingSize)
	lineHeight := state.preferences.BodyLineHeight(size)
	x, width := state.markdownColumn(bounds)
	key := previewLayoutKey{source: grid.source, width: width, size: size, lineSpacing: state.preferences.LineSpacing}
	if state.preview.layoutKey != key || len(state.preview.blocks) != 1 {
		layout := previewBlock{previewBlockContent: &previewBlockContent{}, kind: markdown.Table, inlineSize: size, lineHeight: lineHeight, width: width}
		table := &layout.table
		table.size = size
		table.width = width
		table.columns = make([]float32, grid.columns)
		for i := range table.columns {
			table.columns[i] = width / float32(grid.columns)
		}
		for row := range grid.rows {
			h := float32(38)
			for col := 0; col < grid.columns; col++ {
				cell := grid.cell(row, col)
				lines := strings.Split(cell.Visible, "\n")
				table.cells = append(table.cells, previewCell{literalLines: lines, lineHeight: lineHeight})
				h = max(h, lineHeight*float32(len(lines))+12)
			}
			table.rows = append(table.rows, h)
			layout.height += h
		}
		state.preview.blocks = []previewBlock{layout}
		state.preview.viewportBlocks = nil
		state.preview.height = layout.height
		state.preview.layoutKey = key
	}
	layout := &state.preview.blocks[0]
	for i := range layout.table.cells {
		col := i % grid.columns
		if col < len(grid.align) {
			layout.table.cells[i].align = grid.align[col]
		}
	}
	appearance := state.markdownAppearance(palette)
	look := components.MarkdownLookFor(theme)
	look.Text = palette.ink
	look.Line = palette.border
	_, maximum := state.previewLimits(bounds)
	state.previewScroll = max(0, min(maximum, state.previewScroll))
	y := bounds.Y + previewTopInset - state.previewScroll
	paint := components.MarkdownPaint{Look: look, X: x, Y: y, Clip: bounds}
	canvas.Clip(bounds)
	defer canvas.Unclip()
	skip := -1
	if state.table.active && canvas.Focused() == tableInputID {
		skip = state.table.row*grid.columns + state.table.column
	}
	layout.table.paint(canvas, paint, skip, appearance, 0, false)
	paintTableCellHits(state, canvas, palette, 0, 0, x, y, layout)
	if state.table.active {
		paintTableToolbar(state, canvas, palette, bounds, ui.Rect{X: x, Y: y, Width: width, Height: layout.height})
	}
}
