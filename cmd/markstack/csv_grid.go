package main

import (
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

func activateCSVCell(state *model, doc *session.Document, grid *markdownedit.CSVGrid, index int) gfx.EventResult {
	if index < 0 || index >= len(grid.Rows)*grid.Columns {
		return gfx.EventResult{Handled: true, Focus: tableInputID}
	}
	cell := grid.Cell(index/grid.Columns, index%grid.Columns)
	state.table = tableEditor{active: true, documentID: doc.ID, row: cell.Row, column: cell.Column, source: doc.Text(), cell: cell, input: text.NewEditor(cell.Visible), structured: true}
	state.table.input.MoveTo(state.table.input.RuneCount(), false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
}

func editCSVCell(state *model, grid *markdownedit.CSVGrid, event vivaapp.TextEvent) vivaapp.TextState {
	doc := state.session.Current()
	input := state.table.input
	if input == nil || state.table.source != doc.Text() || grid.Source != state.table.source {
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
				activateCSVCell(state, doc, grid, min(row, len(grid.Rows)-1)*grid.Columns+min(col, grid.Columns-1))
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

func syncCSVCell(state *model, doc *session.Document, grid *markdownedit.CSVGrid) {
	table := &state.table
	if table.input == nil || table.source != doc.Text() || grid.Source != table.source || table.tableComposing() {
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
	field := grid.FieldText(cell, value, doc.Newline())
	start := utf8.RuneCountInString(grid.Source[:cell.Start])
	end := start + utf8.RuneCountInString(field)
	err := doc.ApplyPatches([]session.Patch{{Start: cell.Start, End: cell.End, Text: field}}, text.Range{Start: start, End: start + utf8.RuneCountInString(grid.Source[cell.Start:cell.End])}, text.Range{Start: end, End: end})
	if err != nil {
		state.message = err.Error()
		return
	}
	if next, ok := state.csvGridFor(doc); ok {
		table.source = doc.Text()
		table.cell = next.Cell(cell.Row, cell.Column)
	}
}

func applyCSVAction(state *model, doc *session.Document, grid *markdownedit.CSVGrid, action markdownedit.TableAction, column int) gfx.EventResult {
	row := state.table.row
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	// A toolbar command may outlive the projection that supplied its row.
	if doc == nil || grid == nil || doc != state.session.Current() || doc.ReadOnly() || grid.Source != doc.Text() ||
		state.table.active && (state.table.documentID != doc.ID || state.table.source != grid.Source || state.table.tableComposing()) ||
		column < 0 || column >= grid.Columns || state.table.cell.Start < 0 || state.table.cell.Start > len(grid.Source) {
		return result
	}
	if action >= markdownedit.AlignLeft && action <= markdownedit.AlignRight {
		for len(grid.Align) < grid.Columns {
			grid.Align = append(grid.Align, markdownedit.AlignLeft)
		}
		grid.Align[column] = action
		return result
	}
	if action == markdownedit.TableFormat {
		return result
	} // Raw CSV has no layout syntax.
	edit, ok := grid.Edit(action, row, column, doc.Newline())
	if !ok {
		return result
	}
	pos := utf8.RuneCountInString(grid.Source[:state.table.cell.Start])
	if err := doc.ApplyPatches([]session.Patch{{Start: 0, End: len(grid.Source), Text: edit.Source}}, text.Range{Start: pos, End: pos}, text.Range{}); err != nil {
		state.message = err.Error()
		return result
	}
	if updated, ok := state.csvGridFor(doc); ok {
		if action == markdownedit.TableAppendSumRow || action == markdownedit.TableAppendAvgRow {
			updated.Summary = edit.Summary
		}
		return activateCSVCell(state, doc, updated, edit.Row*updated.Columns+min(edit.Column, updated.Columns-1))
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
}

// The existing native grid supplies the cell controls, toolbar, and text geometry.
// Literal cell lines bypass Markdown interpretation for punctuation and whitespace.
func paintCSVGrid(state *model, canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect, grid *markdownedit.CSVGrid) {
	state.previewRect = bounds
	size := float32(state.preferences.ReadingSize)
	lineHeight := state.preferences.BodyLineHeight(size)
	x, width := state.markdownColumn(bounds)
	key := previewLayoutKey{source: grid.Source, width: width, size: size, lineSpacing: state.preferences.LineSpacing, fontFace: state.bodyFace(), fontGeneration: canvas.FontGeneration()}
	if state.preview.layoutKey != key || len(state.preview.blocks) != 1 {
		layout := previewBlock{previewBlockContent: &previewBlockContent{}, kind: markdown.Table, inlineSize: size, lineHeight: lineHeight, width: width}
		table := &layout.table
		table.size, table.face = size, key.fontFace
		table.width = width
		table.columns = make([]float32, grid.Columns)
		for i := range table.columns {
			table.columns[i] = width / float32(grid.Columns)
		}
		for row := range grid.Rows {
			h := float32(38)
			for col := 0; col < grid.Columns; col++ {
				cell := grid.Cell(row, col)
				lines := strings.Split(cell.Visible, "\n")
				table.cells = append(table.cells, previewCell{literalLines: lines, lineHeight: lineHeight, tabular: markdownedit.TabularCell(cell.Visible)})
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
		col := i % grid.Columns
		if col < len(grid.Align) {
			layout.table.cells[i].align = markdown.Align(grid.Align[col] - markdownedit.AlignLeft)
		}
	}
	appearance := state.markdownAppearance(palette)
	look := components.MarkdownLookFor(theme)
	look.Text = palette.ink
	look.Line = palette.border
	_, maximum := state.preview.scrollLimits(state.mode == renderedMode && state.preferences.TypewriterMode, bounds)
	state.previewScroll = max(0, min(maximum, state.previewScroll))
	y := bounds.Y + previewTopInset - state.previewScroll
	paint := components.MarkdownPaint{Look: look, X: x, Y: y, Clip: bounds}
	canvas.Clip(bounds)
	defer canvas.Unclip()
	skip := -1
	if state.table.active && canvas.Focused() == tableInputID {
		skip = state.table.row*grid.Columns + state.table.column
	}
	layout.table.paint(canvas, paint, skip, appearance, 0, false)
	paintTableCellHits(state, canvas, palette, 0, 0, x, y, layout)
	if state.table.active {
		paintTableToolbar(state, canvas, palette, bounds, ui.Rect{X: x, Y: y, Width: width, Height: layout.height})
	}
}
