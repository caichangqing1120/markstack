package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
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
	textInput     app.TextInput
	columns       []float32
	layoutWidth   float32

	textCanvas     *gfx.Canvas
	textBounds     ui.Rect
	textStyle      gfx.TextStyle
	textAlignment  gfx.Alignment
	textScroll     float32
	textLineHeight float32
	caretBlink     components.CaretBlink

	compositionBackward bool
	pendingBefore       *text.Range
	structured          bool
	moreOpen            bool
	moreScroll          components.MenuScroll
	moreBounds          ui.Rect
	rowPlusVisible      bool
	columnPlusVisible   bool
	layoutAnchor        *tableLayoutAnchor
}

type tableLayoutAnchor struct {
	documentID int
	source     string
	row        int
	screenY    float32
}

func (state *model) captureTableLayoutAnchor() {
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

func (state *model) restoreTableLayoutAnchor(bounds ui.Rect, current *session.Document) {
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

func (state *model) tableComposing() bool {
	if state.table.input == nil {
		return false
	}
	_, composing := state.table.input.Composition()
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
	return start + table.textCanvas.TextOffsetAtStyle(lines[row], table.textStyle, point.X-table.textOrigin(lines[row])), true
}
func (table *tableEditor) CaretBounds() (ui.Rect, bool) {
	if table.textCanvas == nil || table.input == nil {
		return ui.Rect{}, false
	}
	value := table.input.String()
	at := byteOffsetOfRune(value, table.input.Caret())
	row := strings.Count(value[:at], "\n")
	start := strings.LastIndexByte(value[:at], '\n') + 1
	lines := strings.Split(value, "\n")
	band := table.lineBand(row, len(lines))
	position := table.textOrigin(lines[row]) + table.textCanvas.TextCaretStyle(lines[row], table.textStyle, at-start)
	band.X = max(band.X, min(band.X+band.Width-tableCellCaretWidth, position))
	band.Width = tableCellCaretWidth
	return band, true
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

func (state *model) navigateTableCell(backward bool) gfx.EventResult {
	current := state.session.Current()
	if current == nil || !state.table.active || state.table.input == nil || state.tableComposing() {
		return gfx.EventResult{Handled: true}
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
		return state.applyTableAction(markdownedit.RowBelow, true)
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
	return state.activateTableCell(cellBase + index)
}

func (state *model) activateTableCell(hitIndex int) gfx.EventResult {
	current := state.session.Current()
	if current == nil || state.mode != renderedMode {
		return gfx.EventResult{}
	}
	if focus := state.pendingCompositionFocus(); focus != (gfx.ID{}) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
	}
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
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
	sourceIndex := specialSourceBlockIndex(current.Text(), &state.parsed, renderedIndex, blocks)
	if sourceIndex < 0 {
		start, end := tableRawRowRange(current.Text(), rendered.Start, cellIndex/max(1, rendered.Columns))
		return state.tableCellEditUnavailable(start, end)
	}
	block := blocks[sourceIndex]
	cell := block.Cells[cellIndex]
	if (cell.Start != 0 || cell.End != 0 || cell.Editable) && !renderedTableCellSourceMatches(current.Text(), rendered, cell) {
		if cell.End <= cell.Start {
			start, end := tableRawRowRange(current.Text(), rendered.Start, cellIndex/max(1, rendered.Columns))
			return state.tableCellEditUnavailable(start, end)
		}
		return state.tableCellEditUnavailable(cell.Start, cell.End)
	}
	var visible string
	for _, span := range state.parsed.CellSpans(state.parsed.Cells(rendered)[cellIndex]) {
		visible += span.Text
	}
	if !cell.Editable || cell.Row != cellIndex/rendered.Columns || cell.Column != cellIndex%rendered.Columns || cell.Visible != visible && current.Text()[cell.Start:cell.End] == cell.Visible {
		if cell.End <= cell.Start {
			start, end := tableRawRowRange(current.Text(), rendered.Start, cellIndex/max(1, rendered.Columns))
			return state.tableCellEditUnavailable(start, end)
		}
		return state.tableCellEditUnavailable(cell.Start, cell.End)
	}
	state.deactivateRenderedView(current)
	state.codeBlock = codeBlockEditor{}
	state.selection = renderedSelection{}
	state.table = tableEditor{
		active: true, documentID: current.ID, renderedIndex: renderedIndex, sourceIndex: sourceIndex,
		row: cell.Row, column: cell.Column, source: current.Text(), block: block, cell: cell,
		input:      text.NewEditor(cell.Visible),
		structured: markdownedit.CanEditTable([]byte(current.Text()), block),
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

func (state *model) applyTableAction(action markdownedit.TableAction, firstColumn bool) gfx.EventResult {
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
	if !state.activeTableRowVisible() {
		state.message = state.local("当前表格行已滚出视口，请滚回该行后再操作", "Current table row scrolled out of view; scroll back to edit")
		return result
	}
	column := table.column
	if firstColumn {
		column = 0
	}
	patch, err := markdownedit.PatchTable([]byte(table.source), table.block, table.row, column, action)
	if err != nil {
		state.message = err.Error()
		return result
	}
	if table.source[patch.Start:patch.End] == patch.Text {
		return result
	}
	source := table.source
	next := source[:patch.Start] + patch.Text + source[patch.End:]
	before := directedCodeSelection(table.input)
	before = sourceRuneRange(source, tableSourceSelection(source, table.cell, before))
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
	state.syncInactiveViewSource(current, source)
	return state.focusMarkdownGap(current, position)
}

func (state *model) focusMarkdownGap(current *session.Document, position int) gfx.EventResult {
	state.table = tableEditor{}
	state.parseEditableMarkdown(current.Text())
	blocks := markdownedit.Parse([]byte(current.Text()))
	normalizeRenderedTasks(&state.parsed, blocks)
	mapping := renderedMapping(&state.parsed, blocks)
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
		end := sourceLineEnd(current.Text(), position)
		if end < len(current.Text()) {
			end++
		}
		virtual := &renderedVirtualState{kind: markdownedit.Paragraph, start: position, end: end, suffix: current.Text()[position:end]}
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

func (state *model) tableActionShortcut(action markdownedit.TableAction) string {
	switch action {
	case markdownedit.TableFormat, markdownedit.RowDuplicate, markdownedit.RowMoveUp, markdownedit.RowMoveDown:
		return ""
	}
	return state.keybindingLabel(keybindings.TableRowAbove + keybindings.Action(action))
}

func (state *model) tableActionLabel(action markdownedit.TableAction) string {
	switch action {
	case markdownedit.TableFormat:
		return state.local("格式化表格", "Format table")
	case markdownedit.RowDuplicate:
		return state.local("复制当前行", "Duplicate row")
	case markdownedit.RowMoveUp:
		return state.local("上移当前行", "Move row up")
	case markdownedit.RowMoveDown:
		return state.local("下移当前行", "Move row down")
	}
	zh, en, _ := (keybindings.TableRowAbove + keybindings.Action(action)).Labels()
	return state.local(zh, en)
}

func (state *model) tableActionHint(action markdownedit.TableAction) string {
	switch action {
	case markdownedit.TableFormat, markdownedit.RowDuplicate, markdownedit.RowMoveUp, markdownedit.RowMoveDown:
		return state.tableActionLabel(action)
	}
	return state.keybindingHint(state.tableActionLabel(action), keybindings.TableRowAbove+keybindings.Action(action))
}

func (table *tableEditor) actionVisible(action markdownedit.TableAction) bool {
	return table.moreOpen || action == markdownedit.RowBelow && table.rowPlusVisible || action == markdownedit.ColumnRight && table.columnPlusVisible
}

func (state *model) activeTableRowVisible() bool {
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

func (state *model) toggleTableMore() gfx.EventResult {
	if !state.table.active || !state.table.structured {
		return gfx.EventResult{}
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	if !state.activeTableRowVisible() {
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

func (state *model) onTableControlKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || !state.table.active || state.mode != renderedMode {
		return gfx.EventResult{}
	}
	if event.Target == tableInputID && state.preferences.Shortcuts.Matches(keybindings.TableMore, event) {
		if state.table.moreOpen {
			return gfx.EventResult{Handled: true, Focus: tableActions.At(int(markdownedit.RowAbove))}
		}
		return state.toggleTableMore()
	}
	if event.Target == tableMoreID && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace || event.Key == gfx.KeyDown) {
		return state.toggleTableMore()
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
	if event.Target == tableAIActionID && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		state.table.moreOpen = false
		state.openAIQuickPromptAt(tableInputID)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if actionTarget && index < len(tableActionButtons) && state.table.actionVisible(markdownedit.TableAction(index)) && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		state.table.moreOpen = false
		return state.applyTableAction(markdownedit.TableAction(index), false)
	}
	return gfx.EventResult{}
}

func (state *model) onTableControlPointer(event gfx.PointerEvent) gfx.EventResult {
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
		return state.toggleTableMore()
	}
	if event.Target == tableMenuDismissID {
		state.table.moreOpen = false
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	}
	if event.Target == tableAIActionID {
		state.table.moreOpen = false
		state.openAIQuickPromptAt(tableInputID)
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	if index < len(tableActionButtons) && state.table.actionVisible(markdownedit.TableAction(index)) {
		state.table.moreOpen = false
		return state.applyTableAction(markdownedit.TableAction(index), false)
	}
	return gfx.EventResult{}
}

func (state *model) scrollTableMenu(event gfx.ScrollEvent) gfx.EventResult {
	if !state.table.moreOpen || !contains(state.table.moreBounds, ui.Point{X: event.X, Y: event.Y}) {
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: state.table.moreScroll.Wheel(event)}
}

func (state *model) onTableMenuScrollPointer(event gfx.PointerEvent) gfx.EventResult {
	scroll := &state.table.moreScroll
	if !state.table.moreOpen || event.Target != tableMenuScrollID && !scroll.Dragging() {
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: scroll.Drag(event)}
}

func (state *model) paintTableToolbar(canvas *gfx.Canvas, palette colors, clip, tableBounds ui.Rect) {
	_, focusedControl := canvas.Focused().In(tableActions)
	if !state.table.structured || state.findOpen || state.fileMenuOpen || !state.formatMenu.trigger.IsZero() || !state.activeTableRowVisible() {
		state.table.moreOpen = false
		state.table.moreBounds = ui.Rect{}
		return
	}
	if !state.table.moreOpen && !focusedControl && canvas.Focused() != tableInputID {
		return
	}
	table := &state.table
	layout := state.preview.blocks[table.renderedIndex].table
	const size = float32(24)
	rowTop := tableBounds.Y
	for _, height := range layout.rows[:min(table.row, len(layout.rows))] {
		rowTop += height
	}
	rowBottom := rowTop + layout.rows[table.row]
	columnRight := tableBounds.X
	for _, width := range layout.columns[:min(table.column+1, len(layout.columns))] {
		columnRight += width
	}
	rowControl := ui.Rect{X: tableBounds.X - size - 3, Y: rowBottom - size/2, Width: size, Height: size}
	columnControl := ui.Rect{X: columnRight - size/2, Y: tableBounds.Y - size - 3, Width: size, Height: size}
	moreControl := ui.Rect{X: tableBounds.X + tableBounds.Width + 3, Y: max(clip.Y+2, min(rowTop+2, clip.Y+clip.Height-size-2)), Width: 26, Height: size}
	inside := func(bounds ui.Rect) bool {
		return bounds.X >= clip.X+1 && bounds.X+bounds.Width <= clip.X+clip.Width-1 && bounds.Y >= clip.Y+1 && bounds.Y+bounds.Height <= clip.Y+clip.Height-1
	}
	columnOnRow := !inside(columnControl)
	if table.renderedIndex > 0 {
		previous := state.preview.blocks[table.renderedIndex-1]
		current := state.preview.blocks[table.renderedIndex]
		if current.top-previous.top-previous.height < size+3 {
			columnOnRow = true
		}
	}
	if columnOnRow {
		columnControl.Y = rowTop + (layout.rows[table.row]-size)/2
	}
	table.rowPlusVisible, table.columnPlusVisible = inside(rowControl), inside(columnControl)
	if table.rowPlusVisible && !table.moreOpen {
		id := tableActions.At(int(markdownedit.RowBelow))
		state.paintTableEdgeButton(canvas, palette, id, markdownedit.RowBelow, rowControl)
	}
	if table.columnPlusVisible && !table.moreOpen {
		id := tableActions.At(int(markdownedit.ColumnRight))
		state.paintTableEdgeButton(canvas, palette, id, markdownedit.ColumnRight, columnControl)
	}
	if layout.width > tableBounds.Width || !inside(moreControl) || columnOnRow && table.columnPlusVisible && columnControl.X < moreControl.X+moreControl.Width && columnControl.X+columnControl.Width > moreControl.X && columnControl.Y < moreControl.Y+moreControl.Height && columnControl.Y+columnControl.Height > moreControl.Y {
		moreControl.X = tableBounds.X - moreControl.Width - 3
	}
	if inside(moreControl) {
		iconInk := palette.inkSecondary
		if table.moreOpen {
			canvas.Rounded(moreControl, radiusSM, palette.selected)
			iconInk = palette.accent
		} else if canvas.Hovered() == tableMoreID || canvas.Focused() == tableMoreID {
			canvas.RoundedBorder(moreControl, radiusSM, 1, palette.borderControl, palette.elevated.Mix(palette.ink, 0.05))
			iconInk = palette.ink
		} else {
			canvas.RoundedBorder(moreControl, radiusSM, 1, palette.border, palette.elevated)
		}
		if canvas.FocusVisible() == tableMoreID {
			canvas.RoundedBorder(moreControl, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.DrawIcon(icons.Ellipsis, ui.Rect{X: moreControl.X + 5, Y: moreControl.Y + 4, Width: 16, Height: 16}, iconInk)
		canvas.HitWithOptions(tableMoreID, moreControl, state.local("更多表格操作", "More table actions"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.keybindingHint(state.local("更多表格操作（行、列、对齐、删除）", "More table actions (rows, columns, alignment, delete)"), keybindings.TableMore), Selected: table.moreOpen, Expanded: table.moreOpen})
	}
	overlaps := func(a, b ui.Rect) bool {
		return a.X < b.X+b.Width && a.X+a.Width > b.X && a.Y < b.Y+b.Height && a.Y+a.Height > b.Y
	}
	aiControl := ui.Rect{X: moreControl.X, Y: moreControl.Y + moreControl.Height + 3, Width: 26, Height: size}
	if !inside(aiControl) {
		aiControl.Y = moreControl.Y - size - 3
	}
	if !table.moreOpen && inside(aiControl) && (!table.rowPlusVisible || !overlaps(aiControl, rowControl)) && (!table.columnPlusVisible || !overlaps(aiControl, columnControl)) {
		aiInk := palette.inkSecondary
		if canvas.Hovered() == tableAIActionID || canvas.Focused() == tableAIActionID {
			canvas.RoundedBorder(aiControl, radiusSM, 1, palette.borderControl, palette.elevated.Mix(palette.ink, 0.05))
			aiInk = palette.ink
		} else {
			canvas.RoundedBorder(aiControl, radiusSM, 1, palette.border, palette.elevated)
		}
		if canvas.FocusVisible() == tableAIActionID {
			canvas.RoundedBorder(aiControl, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.LabelCenter("AI", aiControl, gfx.TextStyle{Size: palette.textSize(10.5), Weight: gfx.WeightMedium, Color: aiInk})
		canvas.HitWithOptions(tableAIActionID, aiControl, state.local("AI 助手", "AI Assistant"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.keybindingHint(state.local("用 AI 改写或分析当前表格", "Ask AI to edit or explain this table"), keybindings.AIQuickPrompt)})
	}
	if !table.moreOpen {
		return
	}
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.uiSize(13)
	groups := [...][]markdownedit.TableAction{
		{markdownedit.RowAbove, markdownedit.RowBelow, markdownedit.RowDelete},
		{markdownedit.ColumnLeft, markdownedit.ColumnRight, markdownedit.ColumnDelete},
		{markdownedit.AlignLeft, markdownedit.AlignCenter, markdownedit.AlignRight},
		{markdownedit.TableDelete},
	}
	menuWidth, count := float32(172), 0
	for _, group := range groups {
		for _, action := range group {
			count++
			menuWidth = max(menuWidth, components.DropdownMenuItemWidth(canvas, theme, components.DropdownMenuItem{
				Label: state.tableActionLabel(action), Shortcut: state.tableActionShortcut(action),
			}))
		}
	}
	menuHeight := 2*float32(components.DropdownMenuPadding) + float32(count*25) + 3*float32(components.DropdownMenuSeparatorHeight)
	menuX := max(clip.X+4, min(moreControl.X+moreControl.Width-menuWidth, clip.X+clip.Width-menuWidth-4))
	menuY := moreControl.Y + moreControl.Height + 3
	menu := components.BeginDropdownMenu(canvas, theme, ui.Rect{X: menuX, Y: menuY, Width: menuWidth, Height: menuHeight}, components.DropdownMenuOptions{
		Layer: 9, Scope: tableMenuScope, DismissID: tableMenuDismissID, Viewport: clip, Scroll: &table.moreScroll, RowHeight: 25,
	})
	table.moreBounds = menu.Bounds()
	defer menu.End()
	for index, group := range groups {
		if index > 0 {
			menu.AddSeparator()
		}
		for _, action := range group {
			menu.AddItem(components.DropdownMenuItem{ID: tableActions.At(int(action)), Label: state.tableActionLabel(action), Hint: state.tableActionHint(action), Shortcut: state.tableActionShortcut(action)})
		}
	}
}

func (state *model) paintTableEdgeButton(canvas *gfx.Canvas, palette colors, id gfx.ID, action markdownedit.TableAction, bounds ui.Rect) {
	iconInk := palette.inkSecondary
	if canvas.Hovered() == id || canvas.Focused() == id {
		canvas.RoundedBorder(bounds, radiusSM, 1, palette.borderControl, palette.elevated.Mix(palette.ink, 0.05))
		iconInk = palette.ink
	} else {
		canvas.RoundedBorder(bounds, radiusSM, 1, palette.border, palette.elevated)
	}
	iconBounds := ui.Rect{X: bounds.X + 4, Y: bounds.Y + 4, Width: 16, Height: 16}
	canvas.DrawIcon(icons.Plus, iconBounds, iconInk)
	if canvas.FocusVisible() == id {
		canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(id, bounds, state.tableActionLabel(action), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.tableActionHint(action)})
}

func (state *model) tableCellEditUnavailable(start, end int) gfx.EventResult {
	if current := state.session.Current(); current != nil {
		state.deactivateRenderedView(current)
		state.rich.emptyTarget = nil
	}
	state.table = tableEditor{}
	state.explainMarkdownRawBlock(start, end, true)
	state.focusRequest = renderedModeID
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
}

func (state *model) rejectTableCellEdit() {
	state.message = "此单元格输入无法校验；原文未改，字面输入已保留，按 Esc 放弃本次草稿"
	state.focusRequest = tableInputID
	state.invalidator.Invalidate()
}

func (state *model) onTableCellTextEvent(event app.TextEvent) (app.TextState, error) {
	if event.Kind == app.TextCommandEvent && event.Command == app.TextSelectAll && state.expandSelectAllRendered(state.table.input) {
		return app.TextState{Redraw: true}, nil
	}
	if event.Kind == app.TextPaste {
		event.Text = normalizeRenderedClipboard(event.Text)
	}
	input := state.table.input
	if input == nil {
		return app.TextState{}, nil
	}
	if event.Kind == app.TextPaste || event.Kind == app.TextInsert {
		event.Text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(event.Text)
	}
	if event.Kind == app.TextCommandEvent && (event.Command == app.TextInsertNewline || event.Command == app.TextInsertLineBreak) {
		if state.tableComposing() {
			return app.TextStateOf(input), nil
		}
		event = app.TextEvent{Kind: app.TextInsert, Text: "\n"}
	}
	if event.Kind == app.TextCommandEvent && !state.tableComposing() {
		if next, handled := state.handleTableHorizontalTextCommand(event.Command); handled {
			return next, nil
		}
	}
	if event.Kind == app.TextCommandEvent && (event.Command == app.TextUndo || event.Command == app.TextRedo) {
		if state.tableComposing() {
			return app.TextStateOf(input), nil
		}
		state.historyReveal = true
		return state.stepTableSourceHistory(event.Command), nil
	}
	if _, composing := input.Composition(); !composing && input.CommittedString() == state.table.cell.Visible {
		before := directedCodeSelection(input)
		if event.HasReplacement && event.Replacement != (app.TextRange{Start: input.Selection().Start, End: input.Selection().End}) {
			before = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		state.table.pendingBefore = &before
	}
	marked, composing := input.Composition()
	if event.Kind == app.TextSetMarked && (!composing || event.HasReplacement && event.Replacement != (app.TextRange{Start: marked.Start, End: marked.End})) {
		selection := input.Selection()
		state.table.compositionBackward = selection.Start != selection.End && input.Caret() == selection.Start
		if event.HasReplacement && event.Replacement != (app.TextRange{Start: selection.Start, End: selection.End}) {
			state.table.compositionBackward = event.Replacement.Start > event.Replacement.End
		}
	}
	event.Apply(input)
	if event.Kind == app.TextUnmark && composing {
		state.syncTableCellChange(state.session.Current(), &marked)
	}
	if state.table.input == nil {
		return app.TextStateOf(input), nil
	}
	return app.TextStateOf(state.table.input), nil
}

func (state *model) stepTableSourceHistory(command app.TextCommand) app.TextState {
	current := state.session.Current()
	if current == nil || state.table.documentID != current.ID || state.table.source != current.Text() {
		return renderedInputState(state.table.input)
	}
	if !state.flushCardDraft() {
		return renderedInputState(state.table.input)
	}
	return state.stepSourceHistory(command, false)
}

func (state *model) syncTableCell(current *session.Document) {
	state.syncTableCellChange(current, nil)
}

func (state *model) syncTableCellChange(current *session.Document, composition *text.Range) {
	cell := &state.table
	if !cell.active {
		return
	}
	if current == nil || cell.documentID != current.ID || cell.source != current.Text() || cell.input == nil {
		state.table = tableEditor{}
		return
	}
	defer state.syncInactiveViewSource(current, current.Text())
	if _, composing := cell.input.Composition(); composing || cell.input.String() == cell.cell.Visible {
		return
	}
	replacement := cell.input.String()
	candidate := command.ReplaceTableCell([]byte(cell.source), cell.block, cell.row, cell.column, replacement, current.Newline())
	next, err := command.Apply([]byte(cell.source), candidate.Patches), candidate.Err
	if err != nil {
		state.rejectTableCellEdit()
		return
	}
	maxStart := cell.cell.Start
	if replacement == "" {
		for offset := cell.cell.End; offset < len(cell.source) && (cell.source[offset] == ' ' || cell.source[offset] == '\t'); offset++ {
			maxStart++
		}
	}
	updatedIndex := -1
	var updatedBlock markdownedit.Block
	var updatedCell markdownedit.Cell
	for sourceIndex, block := range markdownedit.Parse(next) {
		if block.Kind != markdownedit.Table {
			continue
		}
		for _, updated := range block.Cells {
			if updated.Row == cell.row && updated.Column == cell.column && updated.Start >= cell.cell.Start && updated.Start <= maxStart && updated.Visible == replacement {
				updatedIndex, updatedBlock, updatedCell = sourceIndex, block, updated
				break
			}
		}
		if updatedIndex >= 0 {
			break
		}
	}
	if updatedIndex < 0 {
		state.rejectTableCellEdit()
		return
	}
	// Keep the native input direction and use the cell codec for source coordinates.
	old := cell.cell.Visible
	start, end, _ := renderedInputSourceEdit(old, replacement, byteOffsetOfRune(replacement, cell.input.Caret()))
	beforeSelection := text.Range{Start: utf8.RuneCountInString(old[:start]), End: utf8.RuneCountInString(old[:end])}
	if cell.pendingBefore != nil {
		beforeSelection = *cell.pendingBefore
	}
	if composition != nil && cell.pendingBefore == nil {
		beforeSelection.Start = composition.Start
		beforeSelection.End = utf8.RuneCountInString(old) - (utf8.RuneCountInString(replacement) - composition.End)
		if cell.compositionBackward {
			beforeSelection.Start, beforeSelection.End = beforeSelection.End, beforeSelection.Start
		}
	}
	beforeSel := tableSourceSelection(cell.source, cell.cell, beforeSelection)
	afterSel := tableSourceSelection(string(next), updatedCell, directedCodeSelection(cell.input))
	if replacement == "" {
		afterSel = editing.TextSelection(cell.cell.Start, cell.cell.Start)
	}
	patch := session.Patch{Start: cell.cell.Start, End: cell.cell.End, Text: string(next[cell.cell.Start : len(next)-(len(cell.source)-cell.cell.End)])}
	beforeTarget := state.captureViewTarget(current)
	beforeTarget.Selection = beforeSel
	beforeTarget.InputSelection = beforeSelection
	current.RememberViewTarget(beforeTarget, true)
	current.RememberViewSelection(beforeSel)
	if err = current.ApplyPatches([]session.Patch{patch}, sourceRuneRange(cell.source, beforeSel), sourceRuneRange(string(next), afterSel)); err != nil {
		state.message = err.Error()
		return
	}
	current.RememberViewSelection(afterSel)
	cell.pendingBefore = nil

	cell.block, cell.cell, cell.source = updatedBlock, updatedCell, current.Text()
	cell.sourceIndex = updatedIndex
	state.rememberCurrentView(false)
	state.message = ""
}

func (state *model) paintTableCellHits(canvas *gfx.Canvas, palette colors, blockIndex, cellBase int, x, y float32, layout *previewBlock) {
	table := &layout.table
	var offsetY float32
	for row, height := range table.rows {
		var offsetX float32
		for column, width := range table.columns {
			cellIndex := row*len(table.columns) + column
			bounds := ui.Rect{X: x + offsetX, Y: y + layout.top + offsetY, Width: width, Height: height}
			if state.table.active && state.table.renderedIndex == blockIndex && state.table.row == row && state.table.column == column {
				active := &state.table
				color := palette.background
				if row%2 == 0 {
					color = palette.sidebar
				}
				active.textCanvas = canvas
				active.textBounds = ui.Rect{X: bounds.X + 13, Y: bounds.Y + 6, Width: max(10, bounds.Width-26), Height: max(20, bounds.Height-12)}
				active.textLineHeight = layout.lineHeight
				active.textAlignment = gfx.AlignLeft
				switch table.cells[cellIndex].align {
				case markdown.AlignCenter:
					active.textAlignment = gfx.AlignCenter
				case markdown.AlignRight:
					active.textAlignment = gfx.AlignRight
				}
				weight := gfx.WeightRegular
				if row == 0 {
					weight = gfx.WeightSemibold
				}
				active.textStyle = gfx.TextStyle{Size: layout.inlineSize, Weight: weight, Color: palette.ink}
				if canvas.Focused() == tableInputID {
					canvas.Fill(bounds.Inset(gfx.All(2)), color)
					active.paintText(canvas, palette.accent)
				}
				composingConfirmation := state.confirmationCompositionFocus() == tableInputID
				if composingConfirmation {
					canvas.PushFocusScope(confirmScope)
				}
				canvas.HitWithOptions(tableInputID, bounds, "表格单元格编辑器", gfx.HitOptions{
					Role: gfx.RoleTextField, Cursor: gfx.PointerCursorText, Value: active.input.String(),
					TextBounds: active.textBounds, TextSize: active.textStyle.Size, TextWeight: weight,
					Multiline: true, HideNativeOverlays: true, Placement: active,
				})
				if composingConfirmation {
					canvas.PopFocusScope()
				}
			} else {
				canvas.HitWithOptions(renderedTableCells.At(cellBase+cellIndex), bounds, "编辑表格单元格", gfx.HitOptions{Role: gfx.RoleButton})
			}
			offsetX += width
		}
		offsetY += height
	}
}

// A parser-padded cell has no byte interval. Its physical source row is still
// known, so the explicit source action opens that row instead of byte zero.
func tableRawRowRange(source string, start, row int) (int, int) {
	start = max(0, min(start, len(source)))
	if row > 0 {
		row++
	} // skip the separator row
	for range row {
		n := strings.IndexByte(source[start:], '\n')
		if n < 0 {
			break
		}
		start += n + 1
	}
	end := sourceLineEnd(source, start)
	if end > start && source[end-1] == '\r' {
		end--
	}
	return start, end
}
