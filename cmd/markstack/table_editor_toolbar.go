package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
)

func paintTableToolbar(state *model, canvas *gfx.Canvas, palette colors, clip, tableBounds ui.Rect) {
	_, focusedControl := canvas.Focused().In(tableActions)
	if !state.table.structured || state.find.open || state.chrome.fileMenuOpen || !state.chrome.formatMenu.trigger.IsZero() || !activeTableRowVisible(state) {
		state.table.moreOpen = false
		state.table.moreBounds = ui.Rect{}
		return
	}
	if !state.table.moreOpen && !focusedControl && canvas.Focused() != tableInputID {
		return
	}
	// Divider actions sit above the cell hit areas, inside the text padding.
	canvas.PushLayer(layerCardAction)
	defer canvas.PopLayer()
	table := &state.table
	layout := state.preview.blocks[table.renderedIndex].table
	// Leave 4 px in each 30 px gutter for the adjacent pane resize handle.
	const size, moreWidth = float32(24), float32(26)
	rowGap := max(0, min(3, tableBounds.X-clip.X-4-size))
	leftGap := max(0, min(3, tableBounds.X-clip.X-4-moreWidth))
	rightGap := max(0, min(3, clip.Right()-tableBounds.Right()-4-moreWidth))
	rowTop := tableBounds.Y
	for _, height := range layout.rows[:min(table.row, len(layout.rows))] {
		rowTop += height
	}
	rowBottom := rowTop + layout.rows[table.row]
	columnRight := tableBounds.X
	for _, width := range layout.columns[:min(table.column+1, len(layout.columns))] {
		columnRight += width
	}
	rowControl := ui.Rect{X: tableBounds.X - size - rowGap, Y: rowBottom - size/2, Width: size, Height: size}
	columnControl := ui.Rect{X: columnRight - size/2, Y: tableBounds.Y - size - 3, Width: size, Height: size}
	moreControl := ui.Rect{X: tableBounds.Right() + rightGap, Y: max(clip.Y+2, min(rowTop+2, clip.Y+clip.Height-size-2)), Width: moreWidth, Height: size}
	inside := func(bounds ui.Rect) bool {
		return bounds.X >= clip.X+4 && bounds.Right() <= clip.Right()-4 && bounds.Y >= clip.Y+1 && bounds.Y+bounds.Height <= clip.Y+clip.Height-1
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
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Fill(ui.Rect{X: tableBounds.X, Y: rowBottom - 1, Width: min(layout.width, tableBounds.Width), Height: 2}, palette.accent)
		}
		paintTableEdgeButton(state, canvas, palette, id, markdownedit.RowBelow, rowControl)
	}
	if table.columnPlusVisible && !table.moreOpen {
		id := tableActions.At(int(markdownedit.ColumnRight))
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Fill(ui.Rect{X: columnRight - 1, Y: tableBounds.Y, Width: 2, Height: tableBounds.Height}, palette.accent)
		}
		paintTableEdgeButton(state, canvas, palette, id, markdownedit.ColumnRight, columnControl)
	}
	if layout.width > tableBounds.Width || !inside(moreControl) || columnOnRow && table.columnPlusVisible && columnControl.X < moreControl.X+moreControl.Width && columnControl.X+columnControl.Width > moreControl.X && columnControl.Y < moreControl.Y+moreControl.Height && columnControl.Y+columnControl.Height > moreControl.Y {
		moreControl.X = tableBounds.X - moreControl.Width - leftGap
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
		canvas.HitWithOptions(tableMoreID, moreControl, state.local("更多表格操作", "More table actions"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.preferences.Shortcuts.Hint(state.local("更多表格操作（行、列、对齐、删除）", "More table actions (rows, columns, alignment, delete)"), keybindings.TableMore), Selected: table.moreOpen, Expanded: table.moreOpen})
	}
	overlaps := func(a, b ui.Rect) bool {
		return a.X < b.X+b.Width && a.X+a.Width > b.X && a.Y < b.Y+b.Height && a.Y+a.Height > b.Y
	}
	aiControl := ui.Rect{X: moreControl.X, Y: moreControl.Y + moreControl.Height + 3, Width: moreWidth, Height: size}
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
		const aiIconSize = float32(14.5)
		canvas.DrawIcon(icons.Sparkles, ui.Rect{
			X:      aiControl.X + (aiControl.Width-aiIconSize)/2,
			Y:      aiControl.Y + (aiControl.Height-aiIconSize)/2,
			Width:  aiIconSize,
			Height: aiIconSize,
		}, aiInk)
		canvas.HitWithOptions(tableAIActionID, aiControl, state.local("AI 助手", "AI Assistant"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.preferences.Shortcuts.Hint(state.local("用 AI 改写或分析当前表格", "Ask AI to edit or explain this table"), keybindings.AIQuickPrompt)})
	}
	if !table.moreOpen {
		paintTableReorder(state, canvas, palette, clip, tableBounds, rowTop, columnRight, columnOnRow, moreControl.X < tableBounds.X)
		for _, top := range []float32{moreControl.Bottom() + size + 6, moreControl.Y - size - 3, moreControl.Y - 2*size - 6} {
			button := ui.Rect{X: moreControl.X, Y: top, Width: moreWidth, Height: size}
			if inside(button) && !overlaps(button, aiControl) && !overlaps(button, rowControl) && !overlaps(button, columnControl) {
				paintCopyIcon(canvas, palette, tableCopyID, state.local("复制表格（TSV）", "Copy table as TSV"), button, wasCopied(state, canvas, tableCopyID, table.renderedIndex))
				break
			}
		}
		return
	}
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.preferences.UISize(13)
	groups := [...][]markdownedit.TableAction{
		{markdownedit.RowAbove, markdownedit.RowBelow, markdownedit.RowDelete},
		{markdownedit.ColumnLeft, markdownedit.ColumnRight, markdownedit.ColumnDelete},
		{markdownedit.AlignLeft, markdownedit.AlignCenter, markdownedit.AlignRight},
		{markdownedit.TableDelete},
	}
	menuWidth, count := float32(188), 0
	for _, group := range groups {
		for _, action := range group {
			count++
			icon := tableActionIcon(action)
			item := components.DropdownMenuItem{
				Label: tableActionLabel(state.effectiveLocale(), action), Shortcut: tableActionShortcut(&state.preferences.Shortcuts, action), Icon: icon, Inset: len(icon.Commands) == 0,
			}
			menuWidth = max(menuWidth, components.DropdownMenuItemWidth(canvas, theme, prepareDropdownItemKbd(canvas, item, palette)))
		}
	}
	menuHeight := 2*float32(components.DropdownMenuPadding) + float32(count*25) + 3*float32(components.DropdownMenuSeparatorHeight)
	menuX := max(clip.X+4, min(moreControl.X+moreControl.Width-menuWidth, clip.X+clip.Width-menuWidth-4))
	menuY := moreControl.Y + moreControl.Height + 3
	menu := components.BeginDropdownMenu(canvas, theme, ui.Rect{X: menuX, Y: menuY, Width: menuWidth, Height: menuHeight}, components.DropdownMenuOptions{
		Layer: layerDropdownMenu, Scope: tableMenuScope, DismissID: tableMenuDismissID, Viewport: clip, Scroll: &table.moreScroll, RowHeight: 25,
	})
	table.moreBounds = menu.Bounds()
	defer menu.End()
	var kbdSlots []menuKbdSlot
	for index, group := range groups {
		if index > 0 {
			menu.AddSeparator()
		}
		for _, action := range group {
			icon := tableActionIcon(action)
			opt := components.DropdownMenuItem{
				ID:       tableActions.At(int(action)),
				Label:    tableActionLabel(state.effectiveLocale(), action),
				Hint:     tableActionHint(state.effectiveLocale(), &state.preferences.Shortcuts, action),
				Shortcut: tableActionShortcut(&state.preferences.Shortcuts, action),
				Icon:     icon,
				Inset:    len(icon.Commands) == 0,
			}
			if action == markdownedit.RowDelete || action == markdownedit.ColumnDelete || action == markdownedit.TableDelete {
				opt.Variant = components.DropdownMenuItemDestructive
			}
			addDropdownItemWithKbd(&menu, canvas, opt, palette, &kbdSlots)
		}
	}
	menu.BeginContent()
	paintMenuKbdSlots(canvas, kbdSlots, palette)
	menu.EndContent()
}

func tableActionIcon(action markdownedit.TableAction) gfx.Icon {
	switch action {
	case markdownedit.RowAbove:
		return icons.RowAbove
	case markdownedit.RowBelow:
		return icons.RowBelow
	case markdownedit.RowDelete:
		return icons.RowDelete
	case markdownedit.ColumnLeft:
		return icons.ColBefore
	case markdownedit.ColumnRight:
		return icons.ColAfter
	case markdownedit.ColumnDelete:
		return icons.ColDelete
	case markdownedit.AlignLeft:
		return icons.ImageAlignLeft
	case markdownedit.AlignCenter:
		return icons.ImageAlignCenter
	case markdownedit.AlignRight:
		return icons.ImageAlignRight
	case markdownedit.ColumnSortAsc:
		return icons.SortAscending
	case markdownedit.ColumnSortDesc:
		return icons.SortDescending
	case markdownedit.TableAppendSumRow:
		return icons.Sigma
	case markdownedit.TableAppendAvgRow:
		return icons.Mean
	case markdownedit.TableDelete:
		return icons.Trash2
	default:
		return gfx.Icon{}
	}
}

func paintTableEdgeButton(state *model, canvas *gfx.Canvas, palette colors, id gfx.ID, action markdownedit.TableAction, bounds ui.Rect) {
	iconInk := palette.inkSecondary
	if canvas.Hovered() == id || canvas.Focused() == id {
		canvas.RoundedBorder(bounds, radiusSM, 1, palette.borderControl, palette.elevated.Mix(palette.ink, 0.05))
		iconInk = palette.ink
	} else {
		canvas.RoundedBorder(bounds, radiusSM, 1, palette.border, palette.elevated)
	}
	edgeIcon := tableActionIcon(action)
	if len(edgeIcon.Commands) == 0 {
		edgeIcon = icons.Plus
	}
	const edgeIconSize = float32(15)
	iconBounds := ui.Rect{
		X:      bounds.X + (bounds.Width-edgeIconSize)/2,
		Y:      bounds.Y + (bounds.Height-edgeIconSize)/2,
		Width:  edgeIconSize,
		Height: edgeIconSize,
	}
	canvas.DrawIcon(edgeIcon, iconBounds, iconInk)
	if canvas.FocusVisible() == id {
		canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(id, bounds, tableActionLabel(state.effectiveLocale(), action), gfx.HitOptions{Role: gfx.RoleButton, Hint: tableActionHint(state.effectiveLocale(), &state.preferences.Shortcuts, action)})
}

func tableCellEditUnavailable(state *model, start, end int) gfx.EventResult {
	if current := state.session.Current(); current != nil {
		state.deactivateRenderedView(current)
		state.rich.virtualBlock.emptyTarget = nil
	}
	state.table = tableEditor{}
	state.explainMarkdownRawBlock(start, end, true)
	state.focusRequest = renderedModeID
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
}

func rejectTableCellEdit(state *model) {
	state.table.rejectedValue = state.table.input.String()
	state.table.rejected = true
	state.message = state.local("此单元格输入无法校验；原文未改，字面输入已保留，按 Esc 放弃本次草稿", "This cell input could not be validated. The source is unchanged and the literal input is preserved; press Esc to discard this draft")
	state.focusRequest = tableInputID
	state.invalidator.Invalidate()
}

func (state *model) onTableCellTextEvent(event vivaapp.TextEvent) (vivaapp.TextState, error) {
	state.table.reorder = nil
	state.viewport.Stop()
	if state.table.tableComposing() && textSelectionEvent(event) {
		return vivaapp.TextStateOf(state.table.input), nil
	}
	if grid, ok := state.csvGridFor(state.session.Current()); ok && state.table.active {
		return editCSVCell(state, grid, event), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && event.Command == vivaapp.TextSelectAll && expandSelectAllRendered(state, state.table.input) {
		return vivaapp.TextState{Redraw: true}, nil
	}
	if event.Kind == vivaapp.TextPaste {
		event.Text = normalizeRenderedClipboard(event.Text)
	}
	input := state.table.input
	if input == nil {
		return vivaapp.TextState{}, nil
	}
	if event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextInsert {
		event.Text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(event.Text)
	}
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextInsertNewline || event.Command == vivaapp.TextInsertLineBreak) {
		if state.table.tableComposing() {
			return vivaapp.TextStateOf(input), nil
		}
		if event.Command == vivaapp.TextInsertNewline {
			result := applyTableAction(state, markdownedit.RowBelow, true)
			state.focusRequest = result.Focus
			return renderedInputState(state.table.input), nil
		}
		event = vivaapp.TextEvent{Kind: vivaapp.TextInsert, Text: "\n"}
	}
	if event.Kind == vivaapp.TextCommandEvent && !state.table.tableComposing() {
		if extendTableTextCommand(state, event.Command) {
			return vivaapp.TextState{Redraw: true}, nil
		}
		if next, handled := state.handleTableHorizontalTextCommand(event.Command); handled {
			return next, nil
		}
	}
	if event.Kind == vivaapp.TextCommandEvent && (event.Command == vivaapp.TextUndo || event.Command == vivaapp.TextRedo) {
		if state.table.tableComposing() {
			return vivaapp.TextStateOf(input), nil
		}
		state.historyReveal = true
		return stepTableSourceHistory(state, event.Command), nil
	}
	if _, composing := input.Composition(); !composing && input.CommittedString() == state.table.cell.Visible {
		before := directedCodeSelection(input)
		if event.HasReplacement && event.Replacement != (vivaapp.TextRange{Start: input.Selection().Start, End: input.Selection().End}) {
			before = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
		}
		state.table.pendingBefore = &before
	}
	marked, composing := input.Composition()
	if event.Kind == vivaapp.TextSetMarked && (!composing || event.HasReplacement && event.Replacement != (vivaapp.TextRange{Start: marked.Start, End: marked.End})) {
		selection := input.Selection()
		state.table.compositionBackward = selection.Start != selection.End && input.Caret() == selection.Start
		if event.HasReplacement && event.Replacement != (vivaapp.TextRange{Start: selection.Start, End: selection.End}) {
			state.table.compositionBackward = event.Replacement.Start > event.Replacement.End
		}
	}
	beforeCaret := input.Caret()
	if event.Kind == vivaapp.TextCommandEvent && !composing && input.String() == state.table.cell.Visible && input.Selection().Start == input.Selection().End && (event.Command == vivaapp.TextDeleteBackward || event.Command == vivaapp.TextDeleteForward) {
		at := byteOffsetOfRune(state.table.cell.Visible, input.Caret())
		if from, to, ok := markdownedit.CellAtomicTextRange(state.table.cell, at, event.Command == vivaapp.TextDeleteBackward); ok {
			input.SetSelection(text.Range{Start: utf8.RuneCountInString(state.table.cell.Visible[:from]), End: utf8.RuneCountInString(state.table.cell.Visible[:to])})
		}
	}
	event.Apply(input)
	snapTableCellTextEvent(state, event, beforeCaret)
	if event.Kind == vivaapp.TextUnmark && composing {
		syncTableCellChange(state, state.session.Current(), &marked)
	}
	if state.table.input == nil {
		return vivaapp.TextStateOf(input), nil
	}
	state.checkWikiLinkTrigger()
	return vivaapp.TextStateOf(state.table.input), nil
}

func stepTableSourceHistory(state *model, command vivaapp.TextCommand) vivaapp.TextState {
	current := state.session.Current()
	if current == nil || state.table.documentID != current.ID || state.table.source != current.Text() {
		return renderedInputState(state.table.input)
	}
	if !state.flushCardDraft() {
		return renderedInputState(state.table.input)
	}
	return state.stepSourceHistory(command, false)
}

func syncTableCell(state *model, current *session.Document) {
	syncTableCellChange(state, current, nil)
}

func syncTableCellChange(state *model, current *session.Document, composition *text.Range) {
	cell := &state.table
	if !cell.active {
		return
	}
	if current == nil || cell.documentID != current.ID || cell.source != current.Text() || cell.input == nil {
		state.table = tableEditor{}
		return
	}
	if grid, ok := state.csvGridFor(current); ok {
		syncCSVCell(state, current, grid)
		return
	}
	defer state.rich.syncInactiveViewSource(current, current.Text())
	if _, composing := cell.input.Composition(); composing {
		return
	}
	replacement := cell.input.String()
	if replacement == cell.cell.Visible {
		cell.rejected = false
		return
	}
	if cell.rejected && cell.rejectedValue == replacement {
		return
	}
	cell.rejected = false
	var candidate command.Result
	exactRange := false
	if cell.pendingBefore != nil {
		a := byteOffsetOfRune(cell.cell.Visible, min(cell.pendingBefore.Start, cell.pendingBefore.End))
		b := byteOffsetOfRune(cell.cell.Visible, max(cell.pendingBefore.Start, cell.pendingBefore.End))
		prefix, suffix := cell.cell.Visible[:a], cell.cell.Visible[b:]
		if len(replacement) >= len(prefix)+len(suffix) && strings.HasPrefix(replacement, prefix) && strings.HasSuffix(replacement, suffix) {
			inserted := replacement[len(prefix) : len(replacement)-len(suffix)]
			candidate = command.ReplaceTableTextRange([]byte(cell.source), cell.block, markdownedit.TablePoint{Row: cell.row, Column: cell.column, Offset: a}, markdownedit.TablePoint{Row: cell.row, Column: cell.column, Offset: b}, inserted, current.Newline())
			exactRange = true
		}
	}
	if !exactRange {
		candidate = command.ReplaceTableCell([]byte(cell.source), cell.block, cell.row, cell.column, replacement, current.Newline())
	}
	next, err := command.Apply([]byte(cell.source), candidate.Patches), candidate.Err
	if err != nil {
		rejectTableCellEdit(state)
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
		rejectTableCellEdit(state)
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
	if err = current.ApplyPatches([]session.Patch{patch}, editing.SourceRuneRange(cell.source, beforeSel), editing.SourceRuneRange(string(next), afterSel)); err != nil {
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

func paintTableCellHits(state *model, canvas *gfx.Canvas, palette colors, blockIndex, cellBase int, x, y float32, layout *previewBlock) {
	table := &layout.table
	hovered, hoverCell := canvas.Hovered().In(renderedTableCells)
	if canvas.Hovered() == tableInputID && state.table.active && state.table.renderedIndex == blockIndex {
		hovered, hoverCell = cellBase+state.table.row*len(table.columns)+state.table.column, true
	}
	hovered -= cellBase
	hoverCell = hoverCell && hovered >= 0 && hovered < len(table.cells) && !hasBlockingOverlay(state) && !state.table.moreOpen
	coordinates := state.local("第 %d 行，第 %d 列", "Row %d, column %d")
	var offsetY float32
	for row, height := range table.rows {
		var offsetX float32
		for column, width := range table.columns {
			cellIndex := row*len(table.columns) + column
			bounds := ui.Rect{X: x + offsetX, Y: y + layout.top + offsetY, Width: width, Height: height}
			if state.table.active && state.table.renderedIndex == blockIndex {
				first, last := tableSelectionRange(&state.table, state.table.selectionAxis)
				if state.table.selectionAxis == tableSelectionRows && row > 0 && row >= first && row <= last || state.table.selectionAxis == tableSelectionColumns && column >= first && column <= last {
					canvas.Fill(bounds.Inset(gfx.All(1)), palette.accent.WithAlpha(.10))
				}
			}
			if hoverCell && (row == hovered/len(table.columns) || column == hovered%len(table.columns)) {
				canvas.Fill(bounds.Inset(gfx.All(1)), palette.accent.WithAlpha(.055))
				if cellIndex == hovered {
					canvas.RoundedBorder(bounds.Inset(gfx.All(.5)), 1.5, 1, palette.accent.WithAlpha(.48), ui.Color{})
				}
			}
			if state.table.active && state.table.renderedIndex == blockIndex && state.table.row == row && state.table.column == column {
				active := &state.table
				appearance := state.markdownAppearance(palette)
				color := appearance.palette.background
				if row == 0 {
					color = appearance.tableHeader
				} else if row%2 == 0 {
					color = appearance.tableStripe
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
				active.textStyle = gfx.TextStyle{Size: layout.inlineSize, Weight: weight, Color: palette.ink, Face: state.bodyFace()}
				if canvas.Focused() == tableInputID {
					canvas.Fill(bounds.Inset(gfx.All(2)), color)
					active.paintText(canvas, palette.accent)
				}
				composingConfirmation := state.confirmationCompositionFocus() == tableInputID
				if composingConfirmation {
					canvas.PushFocusScope(confirmScope)
				}
				canvas.HitWithOptions(tableInputID, bounds, state.local("表格单元格编辑器", "Table cell editor"), gfx.HitOptions{
					Role: gfx.RoleTextField, Cursor: gfx.PointerCursorText, Value: active.input.String(),
					TextBounds: active.textBounds, TextSize: active.textStyle.Size, TextWeight: weight, TextFace: active.textStyle.Face,
					Multiline: true, HideNativeOverlays: true, Placement: active,
				})
				if composingConfirmation {
					canvas.PopFocusScope()
				}
			} else {
				canvas.HitWithOptions(renderedTableCells.At(cellBase+cellIndex), bounds, state.local("编辑表格单元格", "Edit table cell"), gfx.HitOptions{Role: gfx.RoleButton, Hint: fmt.Sprintf(coordinates, row+1, column+1)})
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
	end := markdownedit.SourceLineEnd(source, start)
	if end > start && source[end-1] == '\r' {
		end--
	}
	return start, end
}
