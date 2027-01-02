package main

import (
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownview"
)

type tableTextSelection struct {
	block        markdownedit.Block
	anchor, head markdownedit.TablePoint
	input        *text.Editor
	native       vivaapp.TextInput
}

type tableSelectionDrag struct {
	documentID int
	source     string
	index      int
	anchor     markdownedit.TablePoint
	x, y       float32
	active     bool
}

func (selection *renderedSelection) refreshTableText(document *markdown.Document, blocks []markdownedit.Block, mapping []int) bool {
	if selection.wholeDocument || selection.first != selection.last || selection.first < 0 || selection.first >= len(document.Blocks) || document.Blocks[selection.first].Kind != markdown.Table || selection.first >= len(mapping) {
		return false
	}
	index := markdownview.SpecialSourceIndex(selection.source, document, selection.first, blocks)
	if index < 0 || index >= len(blocks) || blocks[index].Kind != markdownedit.Table {
		return false
	}
	block := blocks[index]
	a, okA := markdownedit.TablePointAtOffset(block, selection.firstOffset, false)
	b, okB := markdownedit.TablePointAtOffset(block, selection.lastOffset, true)
	if !okA || !okB {
		return false
	}
	anchor, head := a, b
	if selection.anchorOffset == selection.lastOffset && selection.lastOffset != selection.firstOffset {
		anchor, head = b, a
	}
	selection.tableText = &tableTextSelection{block: block, anchor: anchor, head: head}
	selection.firstOffset, _ = markdownedit.TableTextOffset(block, a)
	selection.lastOffset, _ = markdownedit.TableTextOffset(block, b)
	selection.anchorOffset, _ = markdownedit.TableTextOffset(block, anchor)
	pointSource := func(point markdownedit.TablePoint) int {
		for _, cell := range block.Cells {
			if cell.Row == point.Row && cell.Column == point.Column {
				return markdownedit.CellSourceOffset(selection.source, cell, point.Offset)
			}
		}
		return block.Start
	}
	selection.sourceSelection = editing.TextSelection(pointSource(anchor), pointSource(head))
	selection.start, selection.end = selection.sourceSelection.Range()
	selection.prefix, selection.suffix = "", ""
	value, err := markdownedit.CopyTableTextRange([]byte(selection.source), block, anchor, head)
	selection.editable = err == nil
	if err == nil {
		selection.visible = value
	} else {
		value := markdownview.Plain(document, selection.first)
		selection.visible = value[min(selection.firstOffset, len(value)):min(selection.lastOffset, len(value))]
	}
	return true
}

func restoreTableCellSourceSelection(state *model, row int, block markdownedit.Block, selection editing.Selection) bool {
	a, b := selection.Range()
	base, _ := markdownview.TableRange(&state.parsed, row)
	for i, cell := range block.Cells {
		if !cell.Editable || a < cell.Start || b > cell.End {
			continue
		}
		activateTableCell(state, base+i)
		if state.table.active && state.table.input != nil {
			from := markdownedit.CellVisibleOffset(state.table.source, cell, selection.Anchor)
			to := markdownedit.CellVisibleOffset(state.table.source, cell, selection.Head)
			state.table.input.SetSelection(text.Range{Start: utf8.RuneCountInString(cell.Visible[:from]), End: utf8.RuneCountInString(cell.Visible[:to])})
			state.focusRequest = tableInputID
			return true
		}
	}
	return false
}

func restoreTableTextSourceSelection(state *model, sel editing.Selection) bool {
	current := state.session.Current()
	if current == nil || sel.Anchor == sel.Head {
		return false
	}
	blocks := markdownedit.Parse([]byte(current.Text()))
	for index := range state.parsed.Blocks {
		if state.parsed.Blocks[index].Kind != markdown.Table {
			continue
		}
		sourceIndex := markdownview.SpecialSourceIndex(current.Text(), &state.parsed, index, blocks)
		if sourceIndex < 0 {
			continue
		}
		block := blocks[sourceIndex]
		point := func(at int) (markdownedit.TablePoint, bool) {
			for _, cell := range block.Cells {
				if at >= cell.Start && at <= cell.End && cell.Editable {
					offset := markdownedit.CellVisibleOffset(current.Text(), cell, at)
					if markdownedit.CellSourceOffset(current.Text(), cell, offset) == at && markdownedit.CellTextBoundary(cell, offset) {
						return markdownedit.TablePoint{Row: cell.Row, Column: cell.Column, Offset: offset}, true
					}
				}
			}
			return markdownedit.TablePoint{}, false
		}
		a, okA := point(sel.Anchor)
		b, okB := point(sel.Head)
		if okA && okB {
			return selectTableTextRange(state, index, block, a, b)
		}
	}
	return false
}

func selectTableTextRange(state *model, index int, block markdownedit.Block, anchor, head markdownedit.TablePoint) bool {
	current := state.session.Current()
	a, okA := markdownedit.TableTextOffset(block, anchor)
	b, okB := markdownedit.TableTextOffset(block, head)
	if current == nil || !okA || !okB || index < 0 || index >= len(state.parsed.Blocks) {
		return false
	}
	if _, err := markdownedit.TableTextRanges([]byte(current.Text()), block, anchor, head); err == markdownedit.ErrStaleBlock {
		return false
	}
	selection := renderedSelection{active: true, documentID: current.ID, source: current.Text(), first: index, last: index, anchorIndex: index, extentIndex: index, anchorOffset: a, firstOffset: min(a, b), lastOffset: max(a, b)}
	blocks := markdownedit.Parse([]byte(current.Text()))
	selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
	state.rich, state.table, state.codeBlock = renderedEditor{}, tableEditor{}, codeBlockEditor{}
	state.selection = selection
	state.focusRequest = renderedSelectionID
	state.sourceLocation = nil
	return selection.tableText != nil
}

// The native input owns only the replacement draft. Until composition commits,
// the selected cells and source transaction remain unchanged.
func tableSelectionTextInput(state *model) *vivaapp.TextInput {
	current, selection := state.session.Current(), &state.selection
	part := selection.tableText
	if state.mode != renderedMode || current == nil || current.ReadOnly() || !selection.active || part == nil || !selection.editable || selection.documentID != current.ID || selection.source != current.Text() {
		return nil
	}
	if part.input == nil {
		part.input = text.NewEditor(selection.visible)
		part.input.SetSelection(text.Range{End: part.input.RuneCount()})
	}
	part.native.Editor = nil
	part.native.State = vivaapp.TextStateOf(part.input)
	part.native.HideNativeOverlays = true
	part.native.NavigationKeys = true
	part.native.CopyOverride = true
	part.native.CopyText = func() string { return state.selection.visible }
	part.native.CanCut = func() bool {
		return state.renderedSelectionEditSafe(state.selection, "") && state.pendingCompositionFocus().IsZero()
	}
	part.native.OnEvent = state.runtime.uiTextHandler(state.onTableSelectionTextEvent)
	return &part.native
}

func tablePointAtPointer(state *model, index int, block markdownedit.Block, point ui.Point) (markdownedit.TablePoint, bool) {
	if index < 0 || index >= len(state.preview.blocks) || !contains(state.previewRect, point) {
		return markdownedit.TablePoint{}, false
	}
	layout := &state.preview.blocks[index]
	left, _ := state.markdownColumn(state.previewRect)
	top := state.previewRect.Y + previewTopInset - state.previewScroll + layout.top
	if point.X < left || point.X > left+layout.table.width || point.Y < top || point.Y >= top+layout.height {
		return markdownedit.TablePoint{}, false
	}
	offset := layout.table.readingOffsetAt(state.preview.reuse.readingCanvas, point, left, top)
	before, ok := markdownedit.TablePointAtOffset(block, offset, false)
	after, _ := markdownedit.TablePointAtOffset(block, offset, true)
	a, _ := markdownedit.TableTextOffset(block, before)
	b, _ := markdownedit.TableTextOffset(block, after)
	if offset-a >= b-offset {
		return after, ok
	}
	return before, ok
}

func onTableSelectionPointer(state *model, event gfx.PointerEvent) gfx.EventResult {
	current := state.session.Current()
	if state.mode != renderedMode || current == nil || state.session.Pending() != nil || state.settingsOpen || state.chrome.fileMenuOpen || state.chrome.appearanceOpen || state.chrome.statsOpen || state.chrome.inPaperTOCPopover || state.persistence.recentOpen || state.palette.query != nil || state.table.moreOpen || state.find.open || !state.chrome.formatMenu.trigger.IsZero() || state.chrome.headingMenuOpen || state.chrome.linkOpen || state.codeBlock.languageInput != nil || state.slash.documentID != 0 {
		return gfx.EventResult{}
	}
	drag := state.table.selectionDrag
	if state.selection.tableDrag != nil {
		drag = state.selection.tableDrag
	}
	if event.Kind == gfx.PointerDown {
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		if event.Target.IsZero() && contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) && (state.table.active || state.selection.tableText != nil) {
			if focus := state.pendingCompositionFocus(); !focus.IsZero() {
				return gfx.EventResult{Handled: true, Focus: focus}
			}
			if !state.flushCardDraft() {
				return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
			}
			state.table, state.selection = tableEditor{}, renderedSelection{}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
		}
		_, cellTarget := event.Target.In(renderedTableCells)
		if !cellTarget && event.Target != tableInputID && event.Target != renderedSelectionID {
			return gfx.EventResult{}
		}
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			return gfx.EventResult{Handled: true, Focus: focus}
		}
		if !state.flushCardDraft() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
		}
		blocks := markdownedit.Parse([]byte(current.Text()))
		for index, rendered := range state.parsed.Blocks {
			if rendered.Kind != markdown.Table {
				continue
			}
			si := markdownview.SpecialSourceIndex(current.Text(), &state.parsed, index, blocks)
			if si < 0 {
				continue
			}
			point, ok := tablePointAtPointer(state, index, blocks[si], ui.Point{X: event.X, Y: event.Y})
			if !ok {
				continue
			}
			if event.Modifiers&gfx.ModifierShift != 0 && state.table.active && state.table.renderedIndex == index {
				anchor := markdownedit.TablePoint{Row: state.table.row, Column: state.table.column, Offset: byteOffsetOfRune(state.table.cell.Visible, directedCodeSelection(state.table.input).Start)}
				selectTableTextRange(state, index, blocks[si], anchor, point)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
			}
			drag = &tableSelectionDrag{documentID: current.ID, source: current.Text(), index: index, anchor: point, x: event.X, y: event.Y}
			state.table.selectionDrag = drag
			if state.selection.active {
				state.selection.tableDrag = drag
			}
			return gfx.EventResult{}
		}
		if state.selection.active && state.selection.tableText != nil && contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) {
			state.selection = renderedSelection{}
			return gfx.EventResult{Repaint: true}
		}
		return gfx.EventResult{}
	}
	if drag == nil {
		return gfx.EventResult{}
	}
	if current.ID != drag.documentID || current.Text() != drag.source {
		state.table.selectionDrag, state.selection.tableDrag = nil, nil
		return gfx.EventResult{}
	}
	if event.Kind != gfx.PointerMove && event.Kind != gfx.PointerUp {
		return gfx.EventResult{}
	}
	blocks := markdownedit.Parse([]byte(drag.source))
	si := markdownview.SpecialSourceIndex(drag.source, &state.parsed, drag.index, blocks)
	if si < 0 {
		return gfx.EventResult{}
	}
	block := blocks[si]
	head, inside := tablePointAtPointer(state, drag.index, block, ui.Point{X: event.X, Y: event.Y})
	if !drag.active && inside && head.Row == drag.anchor.Row && head.Column == drag.anchor.Column {
		return gfx.EventResult{}
	}
	if !drag.active && (event.X-drag.x)*(event.X-drag.x)+(event.Y-drag.y)*(event.Y-drag.y) < 16 {
		return gfx.EventResult{}
	}
	drag.active = true
	if inside {
		selectTableTextRange(state, drag.index, block, drag.anchor, head)
	} else if point, ok := state.readingSelectionPoint(ui.Point{X: event.X, Y: event.Y}); ok && point.Surface != drag.index {
		anchor, _ := markdownedit.TableTextOffset(block, drag.anchor)
		selection := renderedSelection{active: true, documentID: current.ID, source: drag.source, first: min(drag.index, point.Surface), last: max(drag.index, point.Surface), anchorIndex: drag.index, extentIndex: point.Surface, anchorOffset: anchor}
		selection.firstOffset, selection.lastOffset = anchor, point.Offset
		if point.Surface < drag.index {
			selection.firstOffset, selection.lastOffset = point.Offset, anchor
		}
		selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
		state.rich, state.table, state.codeBlock = renderedEditor{}, tableEditor{}, codeBlockEditor{}
		state.selection = selection
	}
	state.selection.tableDrag = drag
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
}

func moveTablePoint(block markdownedit.Block, point markdownedit.TablePoint, key gfx.Key) (markdownedit.TablePoint, bool) {
	for i, cell := range block.Cells {
		if cell.Row != point.Row || cell.Column != point.Column {
			continue
		}
		switch key {
		case gfx.KeyLeft:
			if point.Offset > 0 {
				point.Offset = markdownedit.CellSnapTextOffset(cell, gfx.GraphemeStart(cell.Visible, point.Offset-1), false)
				return point, true
			}
			if i > 0 {
				previous := block.Cells[i-1]
				return markdownedit.TablePoint{Row: previous.Row, Column: previous.Column, Offset: len(previous.Visible)}, true
			}
		case gfx.KeyRight:
			if point.Offset < len(cell.Visible) {
				point.Offset = markdownedit.CellSnapTextOffset(cell, text.NextGraphemeBoundary(cell.Visible, point.Offset), true)
				return point, true
			}
			if i+1 < len(block.Cells) {
				next := block.Cells[i+1]
				return markdownedit.TablePoint{Row: next.Row, Column: next.Column}, true
			}
		case gfx.KeyUp, gfx.KeyDown:
			row := cell.Row - 1
			if key == gfx.KeyDown {
				row = cell.Row + 1
			}
			for _, next := range block.Cells {
				if next.Row == row && next.Column == cell.Column {
					return markdownedit.TablePoint{Row: next.Row, Column: next.Column, Offset: markdownedit.CellSnapTextOffset(next, min(point.Offset, len(next.Visible)), key == gfx.KeyDown)}, true
				}
			}
		}
		return point, false
	}
	return point, false
}

func onTableTextSelectionKey(state *model, event gfx.KeyEvent) gfx.EventResult {
	if event.Release || state.mode != renderedMode || event.Modifiers&^gfx.ModifierShift != 0 {
		return gfx.EventResult{}
	}
	if event.Target == renderedSelectionID {
		current := state.session.Current()
		if current == nil || state.selection.documentID != current.ID || state.selection.source != current.Text() {
			state.selection = renderedSelection{}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	part, index := state.selection.tableText, state.selection.first
	if event.Target == tableInputID && state.table.active && event.Modifiers&gfx.ModifierShift != 0 && !state.table.tableComposing() {
		if event.Key != gfx.KeyLeft && event.Key != gfx.KeyRight && event.Key != gfx.KeyUp && event.Key != gfx.KeyDown {
			return gfx.EventResult{}
		}
		if _, csv := state.csvGridFor(state.session.Current()); csv || !state.flushCardDraft() {
			return gfx.EventResult{}
		}
		table := &state.table
		current := state.session.Current()
		if !table.active || table.input == nil || current == nil || table.documentID != current.ID || table.source != current.Text() {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		native := directedCodeSelection(table.input)
		part = &tableTextSelection{block: table.block, anchor: markdownedit.TablePoint{Row: table.row, Column: table.column, Offset: byteOffsetOfRune(table.cell.Visible, native.Start)}, head: markdownedit.TablePoint{Row: table.row, Column: table.column, Offset: byteOffsetOfRune(table.cell.Visible, native.End)}}
		index = table.renderedIndex
	} else if event.Target != renderedSelectionID || !state.selection.active || part == nil {
		return gfx.EventResult{}
	}
	if part.input != nil {
		if _, composing := part.input.Composition(); composing {
			if event.Key == gfx.KeyEscape {
				state.onTableSelectionTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextCancelComposition})
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
	}
	if event.Key == gfx.KeyEscape || event.Modifiers&gfx.ModifierShift == 0 {
		point := part.head
		if event.Key == gfx.KeyEscape {
			point = part.anchor
		} else if event.Key != gfx.KeyLeft && event.Key != gfx.KeyRight && event.Key != gfx.KeyUp && event.Key != gfx.KeyDown {
			return gfx.EventResult{}
		}
		for _, cell := range part.block.Cells {
			if cell.Row == point.Row && cell.Column == point.Column {
				at := markdownedit.CellSourceOffset(state.session.Current().Text(), cell, point.Offset)
				restoreTableCellSourceSelection(state, index, part.block, editing.TextSelection(at, at))
				return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
			}
		}
	}
	if event.Key != gfx.KeyLeft && event.Key != gfx.KeyRight && event.Key != gfx.KeyUp && event.Key != gfx.KeyDown {
		return gfx.EventResult{}
	}
	head, ok := moveTablePoint(part.block, part.head, event.Key)
	if event.Target == tableInputID && ok && head.Row == part.head.Row && head.Column == part.head.Column {
		// The native cell editor owns selection inside one cell, including
		// grapheme boundaries and embedded-object snapping. Widen to a table
		// selection only when this key actually crosses a cell boundary.
		return gfx.EventResult{}
	}
	if ok {
		selectTableTextRange(state, index, part.block, part.anchor, head)
	} else {
		neighbor := index + 1
		offset := 0
		if event.Key == gfx.KeyLeft || event.Key == gfx.KeyUp {
			neighbor = index - 1
			if neighbor >= 0 {
				offset = len(markdownview.Plain(&state.parsed, neighbor))
			}
		}
		if neighbor >= 0 && neighbor < len(state.parsed.Blocks) {
			anchor, _ := markdownedit.TableTextOffset(part.block, part.anchor)
			current := state.session.Current()
			selection := renderedSelection{active: true, documentID: current.ID, source: current.Text(), first: min(index, neighbor), last: max(index, neighbor), anchorIndex: index, extentIndex: neighbor, anchorOffset: anchor, firstOffset: anchor, lastOffset: offset}
			if neighbor < index {
				selection.firstOffset, selection.lastOffset = offset, anchor
			}
			blocks := markdownedit.Parse([]byte(current.Text()))
			selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
			state.rich, state.table, state.selection = renderedEditor{}, tableEditor{}, selection
		}
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
}

func snapTableCellTextEvent(state *model, event vivaapp.TextEvent, beforeCaret int) {
	table := &state.table
	if table.input == nil || table.tableComposing() || table.input.String() != table.cell.Visible {
		return
	}
	selection := directedCodeSelection(table.input)
	a, b := byteOffsetOfRune(table.cell.Visible, selection.Start), byteOffsetOfRune(table.cell.Visible, selection.End)
	if a == b {
		b = markdownedit.CellSnapTextOffset(table.cell, b, table.input.Caret() >= beforeCaret)
		a = b
	} else {
		backward := a > b
		lo := markdownedit.CellSnapTextOffset(table.cell, min(a, b), false)
		hi := markdownedit.CellSnapTextOffset(table.cell, max(a, b), true)
		a, b = lo, hi
		if backward {
			a, b = hi, lo
		}
	}
	table.input.SetSelection(text.Range{Start: utf8.RuneCountInString(table.cell.Visible[:a]), End: utf8.RuneCountInString(table.cell.Visible[:b])})
}

func paintTableSelectionDraft(state *model, canvas *gfx.Canvas, palette colors) {
	selection := &state.selection
	part := selection.tableText
	if part == nil || selection.first < 0 || selection.first >= len(state.preview.blocks) {
		return
	}
	point, ok := markdownedit.TablePointAtOffset(part.block, selection.firstOffset, false)
	if !ok {
		return
	}
	layout := &state.preview.blocks[selection.first]
	if point.Row < 0 || point.Column < 0 || point.Row >= len(layout.table.rows) || point.Column >= len(layout.table.columns) {
		return
	}
	cellIndex := point.Row*len(layout.table.columns) + point.Column
	if cellIndex >= len(part.block.Cells) {
		return
	}
	cell := part.block.Cells[cellIndex]
	if point.Offset < 0 || point.Offset > len(cell.Visible) {
		return
	}
	left, _ := state.markdownColumn(state.previewRect)
	top := state.previewRect.Y + previewTopInset - state.previewScroll + layout.top
	for _, width := range layout.table.columns[:point.Column] {
		left += width
	}
	for _, height := range layout.table.rows[:point.Row] {
		top += height
	}
	if cellIndex >= len(layout.table.cells) {
		return
	}
	style := layout.table.cellStyle(cellIndex)
	style.Color = palette.ink
	cellBand := ui.Rect{X: left + 13, Width: layout.table.columns[point.Column] - 26}
	x := canvas.LabelOrigin(cell.Visible, cellBand, style, layout.table.cells[cellIndex].alignment()) + canvas.TextCaretStyle(cell.Visible, style, point.Offset)
	band := ui.Rect{X: min(x, left+layout.table.columns[point.Column]-15), Y: top + 6, Width: max(10, left+layout.table.columns[point.Column]-13-x), Height: layout.lineHeight}
	part.native.Bounds = band
	part.native.FontSize, part.native.Weight = style.Size, style.Weight
	part.native.Face = style.Face
	part.native.Color = style.Color
	if part.input == nil {
		return
	}
	if _, composing := part.input.Composition(); !composing {
		return
	}
	canvas.Clip(ui.Rect{X: left + 2, Y: top + 2, Width: layout.table.columns[point.Column] - 4, Height: layout.table.rows[point.Row] - 4})
	defer canvas.Unclip()
	value := part.input.String()
	width := min(band.Width, canvas.TextWidthStyle(value, style)+2)
	canvas.Fill(ui.Rect{X: band.X, Y: band.Y, Width: width, Height: band.Height}, palette.background)
	canvas.LabelAligned(value, band, style, gfx.AlignLeft)
	canvas.Fill(ui.Rect{X: band.X, Y: band.Y + band.Height - 1, Width: width, Height: 1}, palette.accent)
}

func (state *model) onTableSelectionTextEvent(event vivaapp.TextEvent) (vivaapp.TextState, error) {
	part := state.selection.tableText
	if tableSelectionTextInput(state) == nil || part == nil || part.input == nil {
		return vivaapp.TextState{}, nil
	}
	input := part.input
	_, composing := input.Composition()
	wasComposing := composing
	if composing && textSelectionEvent(event) {
		return vivaapp.TextStateOf(input), nil
	}
	if event.Kind == vivaapp.TextCommandEvent && !composing {
		switch event.Command {
		case vivaapp.TextSelectAll:
			selectAllRenderedDocumentIf(state, true)
			return vivaapp.TextState{Redraw: true}, nil
		case vivaapp.TextMoveLeft, vivaapp.TextMoveRight, vivaapp.TextMoveLeftAndModifySelection, vivaapp.TextMoveRightAndModifySelection:
			key, modifiers := gfx.KeyLeft, gfx.Modifiers(0)
			if event.Command == vivaapp.TextMoveRight || event.Command == vivaapp.TextMoveRightAndModifySelection {
				key = gfx.KeyRight
			}
			if event.Command == vivaapp.TextMoveLeftAndModifySelection || event.Command == vivaapp.TextMoveRightAndModifySelection {
				modifiers = gfx.ModifierShift
			}
			onTableTextSelectionKey(state, gfx.KeyEvent{Target: renderedSelectionID, Key: key, Modifiers: modifiers})
			return vivaapp.TextState{Redraw: true}, nil
		case vivaapp.TextUndo, vivaapp.TextRedo:
			return state.stepSourceHistory(event.Command, false), nil
		case vivaapp.TextDeleteBackward, vivaapp.TextDeleteForward:
			state.applyRenderedSelectionCommand("", false)
			return vivaapp.TextState{Redraw: true}, nil
		case vivaapp.TextInsertNewline:
			addRowAfterTableSelection(state)
			return vivaapp.TextState{Redraw: true}, nil
		case vivaapp.TextInsertLineBreak:
			state.applyRenderedSelectionCommand("\n", false)
			return vivaapp.TextState{Redraw: true}, nil
		default:
			return vivaapp.TextStateOf(input), nil
		}
	}
	if event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextInsert {
		event.Text = normalizeRenderedClipboard(event.Text)
	}
	event.Apply(input)
	_, composing = input.Composition()
	if !composing && event.Kind != vivaapp.TextCancelComposition && (event.Kind == vivaapp.TextInsert || event.Kind == vivaapp.TextPaste || event.Kind == vivaapp.TextUnmark && wasComposing) {
		value := input.String()
		nativeSelection := directedCodeSelection(input)
		part.input = nil
		applyTableSelectionReplacement(state, value, &nativeSelection)
		return vivaapp.TextState{Redraw: true}, nil
	}
	next := vivaapp.TextStateOf(input)
	next.Redraw = true
	return next, nil
}

func addRowAfterTableSelection(state *model) gfx.EventResult {
	selection := state.selection
	part := selection.tableText
	current := state.session.Current()
	if part == nil || current == nil || !selection.active || current.ID != selection.documentID || current.Text() != selection.source || !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{Handled: true, Focus: renderedSelectionID}
	}
	patch, err := markdownedit.PatchTable([]byte(selection.source), part.block, part.head.Row, 0, markdownedit.RowBelow)
	r := command.Result{Err: err}
	if err == nil {
		r.Patches = []command.Patch{patch.SourcePatch}
		next := command.Apply([]byte(selection.source), r.Patches)
		at := markdownedit.CellSourceOffset(string(next), patch.Cell, 0)
		r.Sel = editing.TextSelection(at, at)
	}
	return applyMarkdownCommandWithSelection(state, selection.sourceSelection, r, false)
}

func applyTableSelectionReplacement(state *model, inserted string, nativeSelection *text.Range) gfx.EventResult {
	selection := state.selection
	part := selection.tableText
	current := state.session.Current()
	if part == nil || current == nil || !selection.active || current.ID != selection.documentID || current.Text() != selection.source {
		return gfx.EventResult{Handled: true, Focus: renderedSelectionID}
	}
	r := command.ReplaceTableTextRange([]byte(selection.source), part.block, part.anchor, part.head, inserted, current.Newline())
	if nativeSelection != nil && r.Err == nil && len(r.Patches) > 0 {
		next := command.Apply([]byte(selection.source), r.Patches)
		first, _ := markdownedit.TablePointAtOffset(part.block, selection.firstOffset, false)
		for _, block := range markdownedit.Parse(next) {
			if block.Kind != markdownedit.Table || block.Start != part.block.Start {
				continue
			}
			for _, cell := range block.Cells {
				if cell.Row == first.Row && cell.Column == first.Column {
					a := first.Offset + byteOffsetOfRune(inserted, nativeSelection.Start)
					b := first.Offset + byteOffsetOfRune(inserted, nativeSelection.End)
					r.Sel = editing.TextSelection(markdownedit.CellSourceOffset(string(next), cell, a), markdownedit.CellSourceOffset(string(next), cell, b))
					break
				}
			}
		}
	}
	return applyMarkdownCommandWithSelection(state, selection.sourceSelection, r, false)
}

func extendTableTextCommand(state *model, command vivaapp.TextCommand) bool {
	key := gfx.KeyLeft
	switch command {
	case vivaapp.TextMoveLeftAndModifySelection:
	case vivaapp.TextMoveRightAndModifySelection:
		key = gfx.KeyRight
	default:
		return false
	}
	return onTableTextSelectionKey(state, gfx.KeyEvent{Target: tableInputID, Key: key, Modifiers: gfx.ModifierShift}).Handled
}
