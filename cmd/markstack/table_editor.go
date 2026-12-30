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
	"markstack/internal/editing"
	"markstack/internal/i18n"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/session"
)

const tableCellCaretWidth = 2

var tableActions = controlTree.Sub(page, controlTree.Name("markdown-table-actions"))

var tableActionButtons = [...]struct {
	icon, label string
	key         string
}{
	{"↑+", "在上方插入行", "u"}, {"↓+", "在下方插入行", "j"}, {"行−", "删除行", "d"},
	{"←+", "在左侧插入列", "h"}, {"→+", "在右侧插入列", "l"}, {"列−", "删除列", "k"},
	{"⇤", "左对齐", "1"}, {"↔", "居中对齐", "2"}, {"⇥", "右对齐", "3"}, {"表−", "删除表格", "0"},
}

var (
	tableMoreID        = tableActions.At(len(tableActionButtons))
	tableMenuDismissID = tableActions.At(len(tableActionButtons) + 1)
	tableMenuScrollID  = tableActions.At(len(tableActionButtons) + 2)
	tableAIActionID    = tableActions.At(len(tableActionButtons) + 3)
	tableCopyID        = tableActions.At(len(tableActionButtons) + 4)
	tableRowGripID     = tableActions.At(len(tableActionButtons) + 5)
	tableColumnGripID  = tableActions.At(len(tableActionButtons) + 6)
	tableMenuScope     = controlTree.ID(page, "markdown-table-menu-scope")
)

type tableEditor struct {
	active        bool
	documentID    int
	renderedIndex int
	sourceIndex   int
	row           int
	column        int
	source        string
	block         markdownedit.Block
	cell          markdownedit.Cell
	input         *text.Editor
	textInput     vivaapp.TextInput
	columns       []float32
	layoutWidth   float32
	equalColumns  bool

	textCanvas     *gfx.Canvas
	textBounds     ui.Rect
	textStyle      gfx.TextStyle
	textAlignment  gfx.Alignment
	textScroll     float32
	textLineHeight float32
	caretBlink     components.CaretBlink

	compositionBackward bool
	pendingBefore       *text.Range
	rejectedValue       string
	rejected            bool
	structured          bool
	moreOpen            bool
	moreScroll          components.MenuScroll
	moreBounds          ui.Rect
	rowPlusVisible      bool
	columnPlusVisible   bool
	layoutAnchor        *tableLayoutAnchor
	selectionDrag       *tableSelectionDrag
	reorder             *tableReorder
	selectionAxis       tableSelectionAxis
	selectionAnchor     int
	selectionLead       int
}

type tableLayoutAnchor struct {
	documentID int
	source     string
	row        int
	screenY    float32
}

func captureTableLayoutAnchor(state *model) {
	table := &state.table
	if !table.active || table.renderedIndex < 0 || table.renderedIndex >= len(state.preview.blocks) || state.previewRect.Height <= 0 {
		return
	}
	layout := state.preview.blocks[table.renderedIndex]
	top := state.previewRect.Y + previewTopInset - state.previewScroll + layout.top
	for row, height := range layout.table.rows {
		if top+height > state.previewRect.Y && top < state.previewRect.Y+state.previewRect.Height {
			table.layoutAnchor = &tableLayoutAnchor{documentID: table.documentID, source: table.source, row: row, screenY: top}
			return
		}
		top += height
	}
}

func restoreTableLayoutAnchor(state *model, bounds ui.Rect, current *session.Document) {
	table := &state.table
	anchor := table.layoutAnchor
	table.layoutAnchor = nil
	if anchor == nil || !table.active || table.documentID != anchor.documentID || current.ID != anchor.documentID || current.Text() != anchor.source || table.renderedIndex >= len(state.preview.blocks) {
		return
	}
	layout := state.preview.blocks[table.renderedIndex]
	if layout.kind != markdown.Table || anchor.row >= len(layout.table.rows) {
		return
	}
	top := bounds.Y + previewTopInset + layout.top
	for _, height := range layout.table.rows[:anchor.row] {
		top += height
	}
	state.previewScroll = top - anchor.screenY
}

func (state *tableEditor) tableComposing() bool {
	if state.input == nil {
		return false
	}
	_, composing := state.input.Composition()
	return composing
}

func (table *tableEditor) lineBand(index, count int) ui.Rect {
	band := table.textBounds
	lineHeight := table.textLineHeight
	if lineHeight <= 0 {
		lineHeight = table.textStyle.Size * 1.6
	}
	height := min(lineHeight, table.textStyle.Size*1.4)
	band.Y += max(float32(0), (band.Height-float32(count)*lineHeight)/2) + float32(index)*lineHeight + (lineHeight-height)/2
	band.Height = height
	return band
}

func (table *tableEditor) OffsetAt(point ui.Point) (int, bool) {
	if table.textCanvas == nil || table.input == nil {
		return 0, false
	}
	lines := strings.Split(table.input.String(), "\n")
	lineHeight := table.textLineHeight
	if lineHeight <= 0 {
		lineHeight = table.textStyle.Size * 1.6
	}
	first := table.lineBand(0, len(lines))
	row := max(0, min(len(lines)-1, int((point.Y-first.Y)/lineHeight)))
	start := 0
	for _, line := range lines[:row] {
		start += len(line) + 1
	}
	offset := start + table.textCanvas.TextOffsetAtStyle(lines[row], table.textStyle, point.X-table.textOrigin(lines[row]))
	if !table.tableComposing() && table.input.String() == table.cell.Visible {
		left := markdownedit.CellSnapTextOffset(table.cell, offset, false)
		right := markdownedit.CellSnapTextOffset(table.cell, offset, true)
		if offset-left < right-offset {
			offset = left
		} else {
			offset = right
		}
	}
	return offset, true
}

func (table *tableEditor) CaretBounds() (ui.Rect, bool) {
	if table.textCanvas == nil || table.input == nil {
		return ui.Rect{}, false
	}
	return table.caretAtByte(byteOffsetOfRune(table.input.String(), table.input.Caret())), true
}

func (table *tableEditor) caretAtByte(at int) ui.Rect {
	value := table.input.String()
	row := strings.Count(value[:at], "\n")
	start := strings.LastIndexByte(value[:at], '\n') + 1
	lines := strings.Split(value, "\n")
	band := table.lineBand(row, len(lines))
	position := table.textOrigin(lines[row]) + table.textCanvas.TextCaretStyle(lines[row], table.textStyle, at-start)
	band.X = max(band.X, min(band.X+band.Width-tableCellCaretWidth, position))
	band.Width = tableCellCaretWidth
	return band
}

func (table *tableEditor) textOrigin(value string) float32 {
	return table.textCanvas.LabelOrigin(value, table.textBounds, table.textStyle, table.textAlignment) - table.textScroll
}

func (table *tableEditor) textCaretOffset(value string) float32 {
	at := byteOffsetOfRune(value, table.input.Caret())
	start := strings.LastIndexByte(value[:at], '\n') + 1
	end := len(value)
	if n := strings.IndexByte(value[at:], '\n'); n >= 0 {
		end = at + n
	}
	return table.textCanvas.TextCaretStyle(value[start:end], table.textStyle, at-start)
}

func (table *tableEditor) textBand() ui.Rect {
	return table.lineBand(0, 1)
}

func (table *tableEditor) paintText(canvas *gfx.Canvas, selectionColor gfx.Color) {
	value := table.input.String()
	lines := strings.Split(value, "\n")
	style := table.textStyle
	at := byteOffsetOfRune(value, table.input.Caret())
	row := strings.Count(value[:at], "\n")
	textWidth := canvas.TextWidthStyle(lines[row], style)
	if textWidth <= table.textBounds.Width {
		table.textScroll = 0
	} else {
		caret := table.textCaretOffset(value)
		visibleWidth := table.textBounds.Width - tableCellCaretWidth
		table.textScroll = max(0, caret-visibleWidth, min(table.textScroll, caret, textWidth-visibleWidth))
	}
	selection := table.input.Selection()
	from, to := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	marked, composing := table.input.Composition()
	ma, mz := byteOffsetOfRune(value, marked.Start), byteOffsetOfRune(value, marked.End)
	canvas.Clip(table.textBounds)
	defer canvas.Unclip()
	selectionColor.Alpha = 0.25
	start := 0
	for index, line := range lines {
		band := table.lineBand(index, len(lines))
		origin := table.textOrigin(line)
		for _, span := range canvas.TextSelectionStyle(nil, line, style, max(0, min(len(line), from-start)), max(0, min(len(line), to-start))) {
			canvas.Fill(ui.Rect{X: origin + span.X, Y: band.Y, Width: span.Width, Height: band.Height}, selectionColor)
		}
		label := band
		label.X = origin
		label.Width = max(label.Width, canvas.TextWidthStyle(line, style)+tableCellCaretWidth)
		canvas.LabelAligned(line, label, style, gfx.AlignLeft)
		if composing {
			for _, span := range canvas.TextSelectionStyle(nil, line, style, max(0, min(len(line), ma-start)), max(0, min(len(line), mz-start))) {
				canvas.Fill(ui.Rect{X: origin + span.X, Y: band.Y + band.Height - 1, Width: span.Width, Height: 1}, style.Color)
			}
		}
		start += len(line) + 1
	}
	if !composing && selection.Start == selection.End && table.caretBlink.Lit(canvas, table.input.Caret()) {
		if caret, ok := table.CaretBounds(); ok {
			canvas.Fill(caret, style.Color)
		}
	}
}

func navigateTableCell(state *model, backward bool) gfx.EventResult {
	current := state.session.Current()
	if current == nil || !state.table.active || state.table.input == nil || state.table.tableComposing() {
		return gfx.EventResult{Handled: true}
	}
	if grid, ok := state.csvGridFor(current); ok {
		index := state.table.row*grid.Columns + state.table.column + 1
		if backward {
			index -= 2
		}
		if index == len(grid.Rows)*grid.Columns {
			return applyTableAction(state, markdownedit.RowBelow, true)
		}
		return activateTableCell(state, index)
	}
	index := -1
	for position, cell := range state.table.block.Cells {
		if cell.Row == state.table.row && cell.Column == state.table.column {
			index = position
			break
		}
	}
	if backward {
		index--
	} else {
		index++
	}
	if !backward && index == len(state.table.block.Cells) && state.table.structured {
		return applyTableAction(state, markdownedit.RowBelow, true)
	}
	if index < 0 || index >= len(state.table.block.Cells) {
		return gfx.EventResult{Handled: true, Focus: tableInputID}
	}
	cellBase := 0
	for blockIndex := 0; blockIndex < state.table.renderedIndex; blockIndex++ {
		if state.parsed.Blocks[blockIndex].Kind == markdown.Table {
			cellBase += len(state.parsed.Cells(&state.parsed.Blocks[blockIndex]))
		}
	}
	return activateTableCell(state, cellBase+index)
}

func activateTableCell(state *model, hitIndex int) gfx.EventResult {
	current := state.session.Current()
	if current == nil || state.mode != renderedMode {
		return gfx.EventResult{}
	}
	if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
	}
	if !(activeSurfaceController{state: state}).ActivateExclusive(surfaceTable) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if grid, ok := state.csvGridFor(current); ok {
		return activateCSVCell(state, current, grid, hitIndex)
	}
	cellBase, renderedIndex, cellIndex := 0, -1, -1
	for index := range state.parsed.Blocks {
		block := &state.parsed.Blocks[index]
		if block.Kind != markdown.Table {
			continue
		}
		count := len(state.parsed.Cells(block))
		if hitIndex >= cellBase && hitIndex < cellBase+count {
			renderedIndex, cellIndex = index, hitIndex-cellBase
			break
		}
		cellBase += count
	}
	if renderedIndex < 0 {
		return gfx.EventResult{}
	}
	blocks := markdownedit.Parse([]byte(current.Text()))
	rendered := &state.parsed.Blocks[renderedIndex]
	sourceIndex := markdownview.SpecialSourceIndex(current.Text(), &state.parsed, renderedIndex, blocks)
	if sourceIndex < 0 {
		start, end := tableRawRowRange(current.Text(), rendered.Start, cellIndex/max(1, rendered.Columns))
		return tableCellEditUnavailable(state, start, end)
	}
	block := blocks[sourceIndex]
	cell := block.Cells[cellIndex]
	if (cell.Start != 0 || cell.End != 0 || cell.Editable) && !markdownview.TableCellMatches(current.Text(), rendered, cell) {
		if cell.End <= cell.Start {
			start, end := tableRawRowRange(current.Text(), rendered.Start, cellIndex/max(1, rendered.Columns))
			return tableCellEditUnavailable(state, start, end)
		}
		return tableCellEditUnavailable(state, cell.Start, cell.End)
	}
	var visible string
	for _, span := range state.parsed.CellSpans(state.parsed.Cells(rendered)[cellIndex]) {
		visible += span.Text
	}
	if !cell.Editable || cell.Row != cellIndex/rendered.Columns || cell.Column != cellIndex%rendered.Columns || cell.Visible != visible && current.Text()[cell.Start:cell.End] == cell.Visible {
		if cell.End <= cell.Start {
			start, end := tableRawRowRange(current.Text(), rendered.Start, cellIndex/max(1, rendered.Columns))
			return tableCellEditUnavailable(state, start, end)
		}
		return tableCellEditUnavailable(state, cell.Start, cell.End)
	}
	state.table = tableEditor{
		active: true, documentID: current.ID, renderedIndex: renderedIndex, sourceIndex: sourceIndex,
		row: cell.Row, column: cell.Column, source: current.Text(), block: block, cell: cell,
		input:        text.NewEditor(cell.Visible),
		structured:   markdownedit.CanEditTable([]byte(current.Text()), block),
		equalColumns: !state.preferences.TableAutoWidth,
	}
	if renderedIndex < len(state.preview.blocks) {
		layout := &state.preview.blocks[renderedIndex]
		if len(layout.table.columns) == rendered.Columns {
			state.table.columns = append([]float32(nil), layout.table.columns...)
			state.table.layoutWidth = layout.width
		}
	}
	state.table.input.MoveTo(utf8.RuneCountInString(cell.Visible), false)
	return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
}

func applyTableAction(state *model, action markdownedit.TableAction, firstColumn bool) gfx.EventResult {
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	current, table := state.session.Current(), &state.table
	if current == nil || state.mode != renderedMode || !table.active || !table.structured || table.documentID != current.ID || table.source != current.Text() {
		return gfx.EventResult{}
	}
	if !activeTableRowVisible(state) {
		state.message = state.local("当前表格行已滚出视口，请滚回该行后再操作", "Current table row scrolled out of view; scroll back to edit")
		return result
	}
	column := table.column
	if firstColumn {
		column = 0
	}
	if grid, ok := state.csvGridFor(current); ok {
		return applyCSVAction(state, current, grid, action, column)
	}
	patch, err := markdownedit.PatchTable([]byte(table.source), table.block, table.row, column, action)
	if err != nil {
		state.message = err.Error()
		return result
	}
	before := table.source
	result = finishTablePatch(state, current, patch)
	if current.Text() != before {
		switch action {
		case markdownedit.RowAbove, markdownedit.RowBelow:
			showFeedback(state, feedbackSuccess, "已插入一行", "Row inserted")
		case markdownedit.ColumnLeft, markdownedit.ColumnRight:
			showFeedback(state, feedbackSuccess, "已插入一列", "Column inserted")
		}
	}
	return result
}

func finishTablePatch(state *model, current *session.Document, patch markdownedit.TablePatch) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	table := &state.table
	if table.source[patch.Start:patch.End] == patch.Text {
		return result
	}
	source := table.source
	next := source[:patch.Start] + patch.Text + source[patch.End:]
	before := directedCodeSelection(table.input)
	before = editing.SourceRuneRange(source, tableSourceSelection(source, table.cell, before))
	position := patch.Start
	if patch.Text != "" {
		position = markdownedit.CellSourceOffset(next, patch.Cell, byteOffsetOfRune(patch.Cell.Visible, min(table.input.Caret(), utf8.RuneCountInString(patch.Cell.Visible))))
	}
	caret := utf8.RuneCountInString(next[:position])
	if err := applyMarkdownPatch(current, patch.SourcePatch, before, text.Range{Start: caret, End: caret}); err != nil {
		state.message = err.Error()
		return result
	}
	state.message = ""
	state.table, state.codeBlock = tableEditor{}, codeBlockEditor{}
	state.parseEditableMarkdown(current.Text())
	if state.restoreNativeViewSelection(current) {
		state.rememberCurrentView(false)
		state.historyReveal = true
		return result
	}
	state.rich.syncInactiveViewSource(current, source)
	return focusMarkdownGap(state, current, position)
}

func focusMarkdownGap(state *model, current *session.Document, position int) gfx.EventResult {
	state.table = tableEditor{}
	state.parseEditableMarkdown(current.Text())
	blocks := markdownedit.Parse([]byte(current.Text()))
	markdownview.NormalizeTasks(&state.parsed, blocks)
	mapping := markdownview.Mapping(&state.parsed, blocks)
	index := 0
	for index < len(state.parsed.Blocks) && state.parsed.Blocks[index].Start < position {
		index++
	}
	if index < len(mapping) && mapping[index] >= 0 && state.parsed.Blocks[index].Start == position {
		result := state.activateRendered(index)
		state.rich.input.MoveTo(0, false)
		state.historyReveal = true
		state.focusRequest = result.Focus
		return result
	}
	if position == len(current.Text()) || strings.HasPrefix(current.Text()[position:], "\n") || strings.HasPrefix(current.Text()[position:], "\r\n") {
		end := markdownedit.SourceLineEnd(current.Text(), position)
		if end < len(current.Text()) {
			end++
		}
		virtual := &markdownview.VirtualBlock{Kind: markdownedit.Paragraph, Start: position, End: end, Suffix: current.Text()[position:end]}
		if state.restoreRenderedStructureView(index, 0, virtual) {
			state.historyReveal = true
			return gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
		}
	}
	if state.restoreMarkdownCommandCaret(editing.TextSelection(position, position)) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.revealSourceLocation(position, position, "已定位表格后的原文位置")
	state.focusRequest = renderedModeID
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
}

func (table *tableEditor) actionVisible(action markdownedit.TableAction) bool {
	return table.moreOpen || action == markdownedit.RowBelow && table.rowPlusVisible || action == markdownedit.ColumnRight && table.columnPlusVisible
}

func activeTableRowVisible(state *model) bool {
	table := &state.table
	if !table.active || table.renderedIndex < 0 || table.renderedIndex >= len(state.preview.blocks) || state.previewRect.Height <= 0 {
		return false
	}
	layout := state.preview.blocks[table.renderedIndex].table
	if table.row < 0 || table.row >= len(layout.rows) {
		return false
	}
	top := state.previewRect.Y + previewTopInset - state.previewScroll + state.preview.blocks[table.renderedIndex].top
	for _, height := range layout.rows[:table.row] {
		top += height
	}
	return top < state.previewRect.Y+state.previewRect.Height && top+layout.rows[table.row] > state.previewRect.Y
}

func toggleTableMore(state *model) gfx.EventResult {
	if !state.table.active || !state.table.structured {
		return gfx.EventResult{}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	if !activeTableRowVisible(state) {
		state.table.moreOpen = false
		state.message = state.local("当前表格行已滚出视口，请滚回该行后再操作", "Current table row scrolled out of view; scroll back to edit")
		return result
	}
	state.table.moreOpen = !state.table.moreOpen
	if state.table.moreOpen {
		state.table.moreScroll = components.MenuScroll{BarID: tableMenuScrollID}
		result.Focus = tableActions.At(int(markdownedit.RowAbove))
	} else {
		state.table.moreBounds = ui.Rect{}
	}
	return result
}

func onTableControlKey(state *model, event gfx.KeyEvent) gfx.EventResult {
	if event.Release || !state.table.active || state.mode != renderedMode {
		return gfx.EventResult{}
	}
	if event.Target == tableRowGripID || event.Target == tableColumnGripID {
		return onTableGripKey(state, event)
	}
	if event.Target == tableInputID && state.preferences.Shortcuts.Matches(keybindings.TableMore, keybindingsEvent(event)) {
		if state.table.moreOpen {
			return gfx.EventResult{Handled: true, Focus: tableActions.At(int(markdownedit.RowAbove))}
		}
		return toggleTableMore(state)
	}
	if event.Target == tableMoreID && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace || event.Key == gfx.KeyDown) {
		return toggleTableMore(state)
	}
	index, actionTarget := event.Target.In(tableActions)
	if state.table.moreOpen {
		if event.Key == gfx.KeyEscape {
			state.table.moreOpen = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
		if event.Key == gfx.KeyTab {
			state.table.moreOpen = false
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
		if actionTarget && event.Modifiers == 0 {
			if target, handled := state.table.moreScroll.Navigate(event.Key, event.Target, true); handled {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: target}
			}
		}
	}
	if event.Target == tableCopyID && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		return copyActiveTable(state)
	}
	if event.Target == tableAIActionID && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		state.table.moreOpen = false
		state.aiCtrl().openAIQuickPromptAt(tableInputID)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if actionTarget && index < len(tableActionButtons) && state.table.actionVisible(markdownedit.TableAction(index)) && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		state.table.moreOpen = false
		return applyTableAction(state, markdownedit.TableAction(index), false)
	}
	return gfx.EventResult{}
}

func onTableControlPointer(state *model, event gfx.PointerEvent) gfx.EventResult {
	index, ok := event.Target.In(tableActions)
	if !ok || !state.table.active {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown {
		return gfx.EventResult{Focus: tableInputID}
	}
	if event.Kind != gfx.PointerUp {
		return gfx.EventResult{}
	}
	if event.Target == tableMoreID {
		return toggleTableMore(state)
	}
	if event.Target == tableMenuDismissID {
		state.table.moreOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	}
	if event.Target == tableCopyID {
		return copyActiveTable(state)
	}
	if event.Target == tableAIActionID {
		state.table.moreOpen = false
		state.aiCtrl().openAIQuickPromptAt(tableInputID)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if index < len(tableActionButtons) && state.table.actionVisible(markdownedit.TableAction(index)) {
		state.table.moreOpen = false
		return applyTableAction(state, markdownedit.TableAction(index), false)
	}
	return gfx.EventResult{}
}

func (state *tableEditor) scrollTableMenu(event gfx.ScrollEvent) gfx.EventResult {
	if !state.moreOpen || !contains(state.moreBounds, ui.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: state.moreScroll.Wheel(event)}
}

func (state *tableEditor) onTableMenuScrollPointer(event gfx.PointerEvent) gfx.EventResult {
	scroll := &state.moreScroll
	if !state.moreOpen || event.Target != tableMenuScrollID && !scroll.Dragging() {
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: scroll.Drag(event)}
}

func tableActionLabel(locale i18n.Locale, action markdownedit.TableAction) string {
	switch action {
	case markdownedit.TableFormat:
		return i18n.Legacy(locale, "格式化表格", "Format table")
	case markdownedit.RowDuplicate:
		return i18n.Legacy(locale, "复制当前行", "Duplicate row")
	case markdownedit.RowMoveUp:
		return i18n.Legacy(locale, "上移当前行", "Move row up")
	case markdownedit.RowMoveDown:
		return i18n.Legacy(locale, "下移当前行", "Move row down")
	case markdownedit.ColumnSortAsc:
		return i18n.Legacy(locale, "按当前列升序排序", "Sort column ascending")
	case markdownedit.ColumnSortDesc:
		return i18n.Legacy(locale, "按当前列降序排序", "Sort column descending")
	case markdownedit.TableAppendSumRow:
		return i18n.Legacy(locale, "插入数值合计行 (SUM)", "Append SUM summary row")
	case markdownedit.TableAppendAvgRow:
		return i18n.Legacy(locale, "插入数值均值行 (AVG)", "Append AVG summary row")
	}
	zh, en, _ := (keybindings.TableRowAbove + keybindings.Action(action)).Labels()
	return i18n.Legacy(locale, zh, en)
}

func tableActionHint(locale i18n.Locale, bindings *keybindings.Overrides, action markdownedit.TableAction) string {
	switch action {
	case markdownedit.TableFormat, markdownedit.RowDuplicate, markdownedit.RowMoveUp, markdownedit.RowMoveDown,
		markdownedit.ColumnSortAsc, markdownedit.ColumnSortDesc, markdownedit.TableAppendSumRow, markdownedit.TableAppendAvgRow:
		return tableActionLabel(locale, action)
	}
	return bindings.Hint(tableActionLabel(locale, action), keybindings.TableRowAbove+keybindings.Action(action))
}

func tableActionShortcut(bindings *keybindings.Overrides, action markdownedit.TableAction) string {
	switch action {
	case markdownedit.TableFormat, markdownedit.RowDuplicate, markdownedit.RowMoveUp, markdownedit.RowMoveDown,
		markdownedit.ColumnSortAsc, markdownedit.ColumnSortDesc, markdownedit.TableAppendSumRow, markdownedit.TableAppendAvgRow:
		return ""
	}
	return bindings.Label(keybindings.TableRowAbove + keybindings.Action(action))
}
