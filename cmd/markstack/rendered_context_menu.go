package main

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/workspace"
)

var (
	renderedContextItems          = controlTree.Sub(page, controlTree.Name("rendered-context-items"))
	renderedContextParagraphItems = controlTree.Sub(page, controlTree.Name("rendered-context-paragraph-items"))
	renderedContextScope          = controlTree.ID(page, "rendered-context-scope")
	renderedContextDismissID      = controlTree.ID(page, "rendered-context-dismiss")
)

const (
	renderedContextCopy = iota
	renderedContextCut
	renderedContextPaste
	renderedContextSelectAll
	renderedContextBold
	renderedContextItalic
	renderedContextInlineCode
	renderedContextLink
	renderedContextClear
	renderedContextParagraph
	renderedContextTable
	renderedContextCopyMarkdown
)

var renderedContextTableItems = controlTree.Sub(page, controlTree.Name("rendered-context-table-items"))

var renderedContextFormats = [...]formatCommand{cmdBold, cmdItalic, cmdInlineCode, cmdLink, cmdClear}
var renderedContextParagraphFormats = [...]formatCommand{
	cmdParagraph, cmdHeading1, cmdHeading2, cmdHeading3, cmdHeading4, cmdHeading5, cmdHeading6,
	cmdQuote, cmdBullet, cmdOrdered, cmdTask,
	cmdHeadingCenter,
}

type renderedContextMenu struct {
	open, nativeTextMenu bool
	target               gfx.ID
	point                ui.Point
	documentID           int
	source               string
	owner                *text.Editor
	value                string
	markdown             string
	selection            text.Range
	selectionHits        []ui.Rect
	blockStart, blockEnd int
	blockKind            markdownedit.Kind
	generation           uint64
	safeInline           [len(renderedContextFormats)]bool
	submenu              components.SubmenuState
	rootScroll           components.MenuScroll
	paragraphScroll      components.MenuScroll
	tableScroll          components.MenuScroll
	rootRect             ui.Rect
	paragraphTrigger     ui.Rect
	paragraphRect        ui.Rect
	tableTrigger         ui.Rect
	tableRect            ui.Rect
	tablePlaceCaret      bool
	codePlaceCaret       bool
	tableRow             int
	tableColumn          int
}

func (state *model) renderedSelectionContainsPoint(point ui.Point) bool {
	if !contains(state.previewRect, point) {
		return false
	}
	for _, bounds := range state.renderedContext.selectionHits {
		if bounds.Width > 0 && bounds.Height > 0 && contains(bounds, point) {
			return true
		}
	}
	return false
}

func (state *model) collapseRenderedContextSelection(point ui.Point) {
	input := state.rich.input
	if input == nil {
		return
	}
	if offset, ok := state.rich.OffsetAt(point); ok && offset >= 0 && offset <= len(input.String()) {
		input.MoveTo(utf8.RuneCountInString(input.String()[:offset]), false)
	} else {
		input.MoveTo(input.Caret(), false)
	}
}

func (state *model) tableContextSelectionContains(point ui.Point, value string, selection text.Range) bool {
	table := &state.table
	if table.textCanvas == nil || !contains(table.textBounds, point) {
		return false
	}
	origin, band := table.textOrigin(value), table.textBand()
	for _, span := range table.textCanvas.TextSelectionStyle(nil, value, table.textStyle,
		byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)) {
		if contains(ui.Rect{X: origin + span.X, Y: band.Y, Width: span.Width, Height: band.Height}, point) {
			return true
		}
	}
	return false
}

func (state *model) codeContextSelectionContains(point ui.Point, selection text.Range) bool {
	if selection.Start == selection.End {
		return false
	}
	for _, bounds := range state.renderedContext.selectionHits {
		if bounds.Width > 0 && bounds.Height > 0 && contains(bounds, point) {
			return true
		}
	}
	return false
}

func (state *model) captureCodeContextSelection(canvas *gfx.Canvas, theme ui.Theme) {
	if !state.codeBlock.active || state.codeBlock.input == nil {
		return
	}
	state.renderedContext.selectionHits = state.renderedContext.selectionHits[:0]
	selection := state.codeBlock.input.Selection()
	if selection.Start == selection.End {
		return
	}
	color := theme.Selection
	if color.Alpha == 0 {
		color = theme.Primary
	}
	for _, hit := range canvas.Hits() {
		if hit.ID != codeInputID {
			continue
		}
		for _, rectangle := range canvas.Rectangles() {
			bounds := rectangle.Bounds
			if rectangle.Color == color && bounds.X < hit.Bounds.X+hit.Bounds.Width && bounds.X+bounds.Width > hit.Bounds.X &&
				bounds.Y < hit.Bounds.Y+hit.Bounds.Height && bounds.Y+bounds.Height > hit.Bounds.Y {
				state.renderedContext.selectionHits = append(state.renderedContext.selectionHits, rectangle.Bounds)
			}
		}
		break
	}
}

func (state *model) refreshTextMenuLabels() {
	state.textMenuLabels.Cut = state.local("剪切", "Cut")
	state.textMenuLabels.Copy = state.local("复制", "Copy")
	state.textMenuLabels.Paste = state.local("粘贴", "Paste")
	state.textMenuLabels.SelectAll = state.local("全选", "Select All")
}

func (state *model) closeRenderedContextMenu() {
	if state.renderedContext.open {
		state.renderedContext.generation++
	}
	state.renderedContext.open = false
	state.renderedContext.owner = nil
	state.renderedContext.source = ""
	state.renderedContext.value = ""
	state.renderedContext.markdown = ""
	state.renderedContext.safeInline = [len(renderedContextFormats)]bool{}
	state.renderedContext.submenu = state.renderedContext.submenu.Close()
	state.renderedContext.rootScroll = components.MenuScroll{}
	state.renderedContext.paragraphScroll = components.MenuScroll{}
	state.renderedContext.tableScroll = components.MenuScroll{}
	state.renderedContext.rootRect = ui.Rect{}
	state.renderedContext.paragraphTrigger = ui.Rect{}
	state.renderedContext.paragraphRect = ui.Rect{}
	state.renderedContext.tableTrigger = ui.Rect{}
	state.renderedContext.tableRect = ui.Rect{}
	state.renderedContext.tablePlaceCaret = false
	state.renderedContext.codePlaceCaret = false
}

func (state *model) renderedContextValid() bool {
	return state.renderedContextMatches(state.renderedContext)
}

func (state *model) renderedContextMatches(menu renderedContextMenu) bool {
	current := state.session.Current()
	if !menu.open || !state.renderedContext.open || menu.generation != state.renderedContext.generation ||
		current == nil || current.Kind != workspace.MarkdownKind || state.mode != renderedMode ||
		current.ID != menu.documentID || current.Text() != menu.source || state.settingsOpen || state.session.Pending() != nil ||
		state.fileMenuOpen || state.findOpen || state.linkOpen || state.headingMenuOpen || !state.formatMenu.trigger.IsZero() ||
		state.slash.documentID != 0 || state.table.moreOpen || state.palette.query != nil || state.recentOpen ||
		state.fileAction != fileActionNone || state.imageInspector.open || state.mediaManager.open || state.diskWatch.confirm != nil {
		return false
	}
	switch menu.target {
	case richInputID:
		return state.rich.active && state.rich.documentID == current.ID && state.rich.input == menu.owner &&
			menu.owner != nil && menu.owner.String() == menu.value && menu.owner.Selection() == menu.selection &&
			state.rich.block.Start == menu.blockStart && state.rich.block.End == menu.blockEnd && state.rich.block.Kind == menu.blockKind &&
			!state.selection.active && state.pendingCompositionFocus().IsZero()
	case renderedSelectionID:
		return state.selection.active && state.selection.documentID == current.ID && state.selection.source == menu.source &&
			state.selection.start == menu.selection.Start && state.selection.end == menu.selection.End &&
			state.selection.visible == menu.value
	case tableInputID:
		table := &state.table
		return table.active && table.documentID == current.ID && table.source == menu.source && table.input == menu.owner &&
			menu.owner != nil && menu.owner.String() == menu.value && menu.owner.Selection() == menu.selection &&
			table.cell.Start == menu.blockStart && table.cell.End == menu.blockEnd &&
			table.row == menu.tableRow && table.column == menu.tableColumn && state.pendingCompositionFocus().IsZero()
	case codeInputID:
		code := &state.codeBlock
		return code.active && code.documentID == current.ID && code.source == menu.source && code.input == menu.owner &&
			menu.owner != nil && menu.owner.String() == menu.value && menu.owner.Selection() == menu.selection &&
			code.block.Code.Start == menu.blockStart && code.block.Code.End == menu.blockEnd && state.pendingCompositionFocus().IsZero()
	}
	if index, cell := menu.target.In(renderedTableCells); cell {
		blockIndex, localIndex, visible, ok := state.renderedContextCell(index)
		if !ok {
			return false
		}
		block := state.parsed.Blocks[blockIndex]
		return !state.selection.active && state.pendingCompositionFocus().IsZero() &&
			block.Start == menu.blockStart && block.End == menu.blockEnd &&
			localIndex/block.Columns == menu.tableRow && localIndex%block.Columns == menu.tableColumn && visible == menu.value
	}
	if index, row := menu.target.In(renderedRows); row {
		return !state.selection.active && state.pendingCompositionFocus().IsZero() &&
			index >= 0 && index < len(state.parsed.Blocks) &&
			state.parsed.Blocks[index].Start == menu.blockStart && state.parsed.Blocks[index].End == menu.blockEnd &&
			renderedPlain(&state.parsed, index) == menu.value
	}
	return false
}

func (state *model) onRenderedContextPointer(event gfx.PointerEvent) gfx.EventResult {
	menu := &state.renderedContext
	if menu.open {
		if !state.renderedContextValid() {
			state.closeRenderedContextMenu()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Target == renderedContextDismissID && event.Kind == gfx.PointerDown ||
			event.Button == gfx.PointerButtonSecondary && event.Kind == gfx.PointerDown {
			focus := menu.target
			state.closeRenderedContextMenu()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
		}
		if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary {
			if _, ok := event.Target.In(renderedContextItems); ok {
				return gfx.EventResult{Handled: true}
			}
			if _, ok := event.Target.In(renderedContextParagraphItems); ok {
				return gfx.EventResult{Handled: true}
			}
			if _, ok := event.Target.In(renderedContextTableItems); ok {
				return gfx.EventResult{Handled: true}
			}
		}
		point := gfx.Point{X: event.X, Y: event.Y}
		if event.Kind == gfx.PointerMove && menu.submenu.IsAnyOpen() &&
			!(menu.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)) && components.SubmenuSafe(menu.paragraphTrigger, menu.paragraphRect, point) ||
				menu.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) && components.SubmenuSafe(menu.tableTrigger, menu.tableRect, point)) {
			menu.submenu = menu.submenu.Close()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Target == renderedContextItems.At(renderedContextParagraph) &&
			(event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary) {
			if state.renderedContextCanParagraph(*menu) {
				menu.submenu = menu.submenu.Open(renderedContextItems.At(renderedContextParagraph))
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{Handled: true}
		}
		if event.Target == renderedContextItems.At(renderedContextTable) &&
			(event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary) {
			if state.renderedContextCanTable(*menu) {
				menu.submenu = menu.submenu.Open(renderedContextItems.At(renderedContextTable))
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{Handled: true}
		}
		if index, ok := event.Target.In(renderedContextParagraphItems); ok && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			context := *menu
			result := state.performRenderedContextParagraph(context, index)
			state.closeRenderedContextMenu()
			return result
		}
		if index, ok := event.Target.In(renderedContextTableItems); ok && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			context := *menu
			result := state.performRenderedContextTable(context, index)
			state.closeRenderedContextMenu()
			return result
		}
		if index, ok := event.Target.In(renderedContextItems); ok && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			context := *menu
			result := state.performRenderedContextAction(context, index)
			state.closeRenderedContextMenu()
			return result
		}
		return gfx.EventResult{}
	}
	if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonSecondary || state.mode != renderedMode ||
		state.session.Pending() != nil || state.settingsOpen || state.fileMenuOpen || state.findOpen || state.linkOpen ||
		state.headingMenuOpen || !state.formatMenu.trigger.IsZero() || state.slash.documentID != 0 || state.table.moreOpen ||
		state.palette.query != nil || state.recentOpen || state.fileAction != fileActionNone ||
		state.imageInspector.open || state.mediaManager.open || state.diskWatch.confirm != nil {
		return gfx.EventResult{}
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || !state.pendingCompositionFocus().IsZero() {
		return gfx.EventResult{}
	}
	rowIndex, renderedRow := event.Target.In(renderedRows)
	cellIndex, renderedCell := event.Target.In(renderedTableCells)
	switch {
	case (event.Target == renderedSelectionID || renderedRow) && state.selection.active && state.selection.documentID == current.ID &&
		state.selection.source == current.Text() && state.renderedSelectionContainsPoint(ui.Point{X: event.X, Y: event.Y}):
		menu.target, menu.value = renderedSelectionID, state.selection.visible
		menu.selection = text.Range{Start: state.selection.start, End: state.selection.end}
	case renderedRow:
		if state.rich.active && state.rich.input != nil {
			selection := state.rich.input.Selection()
			if selection.Start != selection.End {
				if state.rich.index == rowIndex {
					state.collapseRenderedContextSelection(ui.Point{X: event.X, Y: event.Y})
					return gfx.EventResult{}
				}
				state.rich.input.MoveTo(state.rich.input.Caret(), false)
			}
		}
		blocks := markdownedit.Parse([]byte(current.Text()))
		mapping := renderedMapping(&state.parsed, blocks)
		if rowIndex >= 0 && rowIndex < len(state.parsed.Blocks) && state.parsed.Blocks[rowIndex].Kind == markdown.Code {
			result := state.activateCodeBlock(rowIndex)
			if !state.codeBlock.active || state.codeBlock.input == nil {
				if result.Focus == renderedModeID {
					return state.openRenderedReadOnlyContext(rowIndex, event)
				}
				return result
			}
			menu.blockStart, menu.blockEnd = state.codeBlock.block.Code.Start, state.codeBlock.block.Code.End
			menu.target, menu.owner, menu.value, menu.selection = codeInputID, state.codeBlock.input, state.codeBlock.input.String(), state.codeBlock.input.Selection()
			menu.codePlaceCaret = true
			break
		}
		if rowIndex < 0 || rowIndex >= len(mapping) || mapping[rowIndex] < 0 {
			state.message = state.local("此块无法在排版模式编辑，请手动切换源码模式", "This block requires source-mode editing")
			return state.openRenderedReadOnlyContext(rowIndex, event)
		}
		switch blocks[mapping[rowIndex]].Kind {
		case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
		default:
			state.message = state.local("此块无法安全设置段落格式，请手动切换源码模式", "Set this block's format in source mode")
			return state.openRenderedReadOnlyContext(rowIndex, event)
		}
		result := state.activateRendered(rowIndex)
		if !state.rich.active || state.rich.index != rowIndex || state.rich.input == nil ||
			rowIndex < 0 || rowIndex >= len(state.preview.blocks) {
			return result
		}
		offset, ok := state.preview.blocks[rowIndex].view.OffsetAt(ui.Point{X: event.X, Y: event.Y})
		value := state.rich.input.String()
		if ok && offset >= 0 && offset <= len(value) {
			state.rich.input.MoveTo(utf8.RuneCountInString(value[:offset]), false)
		}
		menu.blockStart, menu.blockEnd, menu.blockKind = state.rich.block.Start, state.rich.block.End, state.rich.block.Kind
		menu.target, menu.owner, menu.value, menu.selection = richInputID, state.rich.input, value, state.rich.input.Selection()
	case event.Target == richInputID && state.rich.active && state.rich.documentID == current.ID && state.rich.input != nil:
		input := state.rich.input
		selection := input.Selection()
		if selection.Start != selection.End {
			value := input.String()
			start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
			if !state.rich.SelectionContains(gfx.Point{X: event.X, Y: event.Y}, start, end) {
				state.collapseRenderedContextSelection(ui.Point{X: event.X, Y: event.Y})
				selection = input.Selection()
			}
		}
		menu.blockStart, menu.blockEnd, menu.blockKind = state.rich.block.Start, state.rich.block.End, state.rich.block.Kind
		menu.target, menu.owner, menu.value, menu.selection = richInputID, input, input.String(), selection
		if selection.Start == selection.End {
			if !state.renderedContextParagraphCandidate(*menu) && menu.nativeTextMenu {
				return gfx.EventResult{}
			}
			offset, ok := state.rich.OffsetAt(ui.Point{X: event.X, Y: event.Y})
			if !ok || offset < 0 || offset > len(menu.value) {
				return gfx.EventResult{}
			}
			input.MoveTo(utf8.RuneCountInString(menu.value[:offset]), false)
			menu.selection = input.Selection()
		}
	case renderedCell:
		result := state.activateTableCell(cellIndex)
		if !state.table.active || state.table.documentID != current.ID || state.table.source != current.Text() || state.table.input == nil {
			if result.Focus == renderedModeID {
				return state.openRenderedReadOnlyTableCellContext(cellIndex, event)
			}
			return result
		}
		menu.blockStart, menu.blockEnd = state.table.cell.Start, state.table.cell.End
		menu.target, menu.owner, menu.value, menu.selection = tableInputID, state.table.input, state.table.input.String(), state.table.input.Selection()
		menu.tableRow, menu.tableColumn = state.table.row, state.table.column
		menu.tablePlaceCaret = true
	case event.Target == tableInputID && state.table.active &&
		state.table.documentID == current.ID && state.table.source == current.Text() && state.table.input != nil:
		input := state.table.input
		selection := input.Selection()
		point := ui.Point{X: event.X, Y: event.Y}
		if selection.Start != selection.End && !state.tableContextSelectionContains(point, input.String(), selection) {
			if offset, ok := state.table.OffsetAt(point); ok {
				input.MoveTo(utf8.RuneCountInString(input.String()[:min(max(offset, 0), len(input.String()))]), false)
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
		}
		if selection.Start == selection.End {
			if offset, ok := state.table.OffsetAt(point); ok {
				input.MoveTo(utf8.RuneCountInString(input.String()[:min(max(offset, 0), len(input.String()))]), false)
			}
		}
		menu.blockStart, menu.blockEnd = state.table.cell.Start, state.table.cell.End
		menu.target, menu.owner, menu.value, menu.selection = tableInputID, input, input.String(), input.Selection()
		menu.tableRow, menu.tableColumn = state.table.row, state.table.column
	case event.Target == codeInputID && state.codeBlock.active &&
		state.codeBlock.documentID == current.ID && state.codeBlock.source == current.Text() && state.codeBlock.input != nil:
		input := state.codeBlock.input
		selection := input.Selection()
		point := ui.Point{X: event.X, Y: event.Y}
		if selection.Start != selection.End && !state.codeContextSelectionContains(point, selection) {
			if offset, ok := state.codeBlock.view.OffsetAt(point); ok {
				input.MoveTo(utf8.RuneCountInString(input.String()[:min(max(offset, 0), len(input.String()))]), false)
			}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: codeInputID}
		}
		if selection.Start == selection.End {
			if offset, ok := state.codeBlock.view.OffsetAt(point); ok {
				input.MoveTo(utf8.RuneCountInString(input.String()[:min(max(offset, 0), len(input.String()))]), false)
			}
		}
		menu.blockStart, menu.blockEnd = state.codeBlock.block.Code.Start, state.codeBlock.block.Code.End
		menu.target, menu.owner, menu.value, menu.selection = codeInputID, input, input.String(), input.Selection()
	default:
		return gfx.EventResult{}
	}
	if menu.target == richInputID && state.rich.virtual {
		state.prepareInlineShortcut()
		menu.blockStart, menu.blockEnd, menu.blockKind = state.rich.block.Start, state.rich.block.End, state.rich.block.Kind
		menu.owner, menu.value, menu.selection = state.rich.input, state.rich.input.String(), state.rich.input.Selection()
	}
	menu.open, menu.point, menu.documentID, menu.source = true, ui.Point{X: event.X, Y: event.Y}, current.ID, current.Text()
	menu.markdown = ""
	if markdown, ok := state.renderedContextMarkdown(*menu); ok {
		menu.markdown = markdown
	}
	if menu.target == richInputID && menu.selection.Start != menu.selection.End && !state.renderedContextCanFormat(*menu) {
		for index, command := range renderedContextFormats {
			if command != cmdClear {
				menu.safeInline[index] = state.canSafeRenderedContextInline(*menu, command)
			}
		}
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: menu.target}
}

func (state *model) openRenderedReadOnlyContext(index int, event gfx.PointerEvent) gfx.EventResult {
	if index < 0 || index >= len(state.parsed.Blocks) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.formatFocus()}
	}
	current := state.session.Current()
	state.selection = renderedSelection{}
	menu := &state.renderedContext
	block := state.parsed.Blocks[index]
	menu.open, menu.target, menu.point = true, renderedRows.At(index), ui.Point{X: event.X, Y: event.Y}
	menu.documentID, menu.source, menu.value = current.ID, current.Text(), renderedPlain(&state.parsed, index)
	menu.markdown = ""
	menu.blockStart, menu.blockEnd = block.Start, block.End
	return gfx.EventResult{Handled: true, Repaint: true, Focus: state.formatFocus()}
}

func (state *model) renderedContextCell(index int) (blockIndex, localIndex int, visible string, ok bool) {
	base := 0
	for blockIndex := range state.parsed.Blocks {
		block := &state.parsed.Blocks[blockIndex]
		if block.Kind != markdown.Table {
			continue
		}
		cells := state.parsed.Cells(block)
		if index >= base && index < base+len(cells) && block.Columns > 0 {
			localIndex := index - base
			for _, span := range state.parsed.CellSpans(cells[localIndex]) {
				visible += span.Text
			}
			return blockIndex, localIndex, visible, true
		}
		base += len(cells)
	}
	return 0, 0, "", false
}

func (state *model) openRenderedReadOnlyTableCellContext(index int, event gfx.PointerEvent) gfx.EventResult {
	blockIndex, localIndex, visible, ok := state.renderedContextCell(index)
	if !ok {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.formatFocus()}
	}
	current := state.session.Current()
	block := state.parsed.Blocks[blockIndex]
	state.selection = renderedSelection{}
	menu := &state.renderedContext
	menu.open, menu.target, menu.point = true, renderedTableCells.At(index), ui.Point{X: event.X, Y: event.Y}
	menu.documentID, menu.source, menu.value = current.ID, current.Text(), visible
	menu.blockStart, menu.blockEnd = block.Start, block.End
	menu.tableRow, menu.tableColumn = localIndex/block.Columns, localIndex%block.Columns
	menu.markdown = ""
	if markdown, ok := state.renderedContextMarkdown(*menu); ok {
		menu.markdown = markdown
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: state.formatFocus()}
}

func (state *model) onRenderedContextKey(event gfx.KeyEvent) gfx.EventResult {
	if !state.renderedContext.open || event.Release {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape || event.Target == renderedContextDismissID {
		if state.renderedContext.submenu.IsAnyOpen() {
			trigger := renderedContextItems.At(renderedContextParagraph)
			if state.renderedContext.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) {
				trigger = renderedContextItems.At(renderedContextTable)
			}
			state.renderedContext.submenu = state.renderedContext.submenu.Close()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger, FocusVisible: true}
		}
		focus := state.renderedContext.target
		state.closeRenderedContextMenu()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: focus}
	}
	menu := &state.renderedContext
	forwardShortcut := event.Modifiers&^gfx.ModifierShift != 0
	if event.Modifiers == gfx.ModifierShift && event.Key != gfx.KeyTab {
		context := keybindings.ContextGlobal
		switch menu.target {
		case richInputID:
			context = keybindings.ContextRich
		case tableInputID:
			context = keybindings.ContextTable
		case codeInputID:
			context = keybindings.ContextCode
		}
		forwardShortcut = state.preferences.Shortcuts.Resolve(event, context) != keybindings.None
	}
	if forwardShortcut {
		target := menu.target
		state.closeRenderedContextMenu()
		state.invalidator.Invalidate()
		event.Target = target
		return state.onShortcut(event)
	}
	if command, ok := components.SubmenuCommandForKey(event.Key); ok {
		switch command {
		case components.SubmenuCommandOpen:
			if event.Target == renderedContextItems.At(renderedContextParagraph) && state.renderedContextCanParagraph(*menu) {
				menu.submenu = menu.submenu.Open(event.Target)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextParagraphItems.At(0), FocusVisible: true}
			}
			if event.Target == renderedContextItems.At(renderedContextTable) && state.renderedContextCanTable(*menu) {
				menu.submenu = menu.submenu.Open(event.Target)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextTableItems.At(0), FocusVisible: true}
			}
		case components.SubmenuCommandClose:
			if menu.submenu.IsAnyOpen() {
				trigger := renderedContextItems.At(renderedContextParagraph)
				if menu.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) {
					trigger = renderedContextItems.At(renderedContextTable)
				}
				menu.submenu = menu.submenu.Close()
				return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger, FocusVisible: true}
			}
		}
	}
	if index, ok := event.Target.In(renderedContextParagraphItems); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		context := *menu
		result := state.performRenderedContextParagraph(context, index)
		state.closeRenderedContextMenu()
		return result
	}
	if index, ok := event.Target.In(renderedContextTableItems); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		context := *menu
		result := state.performRenderedContextTable(context, index)
		state.closeRenderedContextMenu()
		return result
	}
	if index, ok := event.Target.In(renderedContextItems); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		if index == renderedContextParagraph {
			if !state.renderedContextCanParagraph(*menu) {
				return gfx.EventResult{Handled: true}
			}
			menu.submenu = menu.submenu.Open(event.Target)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextParagraphItems.At(0), FocusVisible: true}
		}
		if index == renderedContextTable {
			if !state.renderedContextCanTable(*menu) {
				return gfx.EventResult{Handled: true}
			}
			menu.submenu = menu.submenu.Open(event.Target)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextTableItems.At(0), FocusVisible: true}
		}
		context := state.renderedContext
		result := state.performRenderedContextAction(context, index)
		state.closeRenderedContextMenu()
		return result
	}
	navigationKey := event.Key
	if event.Key == gfx.KeyTab {
		navigationKey = gfx.KeyDown
		if event.Modifiers&gfx.ModifierShift != 0 {
			navigationKey = gfx.KeyUp
		}
	}
	if _, child := event.Target.In(renderedContextParagraphItems); child && menu.submenu.IsAnyOpen() {
		if next, ok := menu.paragraphScroll.Navigate(navigationKey, event.Target, true); ok {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: next, FocusVisible: true}
		}
	} else if _, child := event.Target.In(renderedContextTableItems); child && menu.submenu.IsAnyOpen() {
		if next, ok := menu.tableScroll.Navigate(navigationKey, event.Target, true); ok {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: next, FocusVisible: true}
		}
	} else if next, ok := menu.rootScroll.Navigate(navigationKey, event.Target, true); ok {
		menu.submenu = menu.submenu.Close()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: next, FocusVisible: true}
	}
	if event.Key == gfx.KeyTab {
		return gfx.EventResult{Handled: true}
	}
	if event.Modifiers != 0 {
		target := state.renderedContext.target
		state.closeRenderedContextMenu()
		state.invalidator.Invalidate()
		event.Target = target
		return state.onShortcut(event)
	}
	return gfx.EventResult{}
}

func (state *model) scrollRenderedContext(event gfx.ScrollEvent) gfx.EventResult {
	menu := &state.renderedContext
	point := ui.Point{X: event.X, Y: event.Y}
	if menu.submenu.IsAnyOpen() && contains(menu.tableRect, point) {
		return gfx.EventResult{Handled: true, Repaint: menu.tableScroll.Wheel(event)}
	}
	if menu.submenu.IsAnyOpen() && contains(menu.paragraphRect, point) {
		return gfx.EventResult{Handled: true, Repaint: menu.paragraphScroll.Wheel(event)}
	}
	if contains(menu.rootRect, point) {
		changed := menu.rootScroll.Wheel(event)
		if changed {
			menu.submenu = menu.submenu.Close()
		}
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

func (state *model) shortcutFromRenderedContext(event gfx.KeyEvent) (gfx.KeyEvent, gfx.EventResult, bool) {
	if !state.renderedContext.open || event.Release {
		return event, gfx.EventResult{}, false
	}
	context := state.renderedContext
	valid := state.renderedContextMatches(context)
	if !valid {
		state.closeRenderedContextMenu()
		state.invalidator.Invalidate()
		return event, gfx.EventResult{}, false
	}
	_, readOnlyRow := context.target.In(renderedRows)
	_, readOnlyCell := context.target.In(renderedTableCells)
	if event.Modifiers == primaryModifier() && (context.target == richInputID || context.target == tableInputID || context.target == codeInputID || readOnlyRow || readOnlyCell) {
		var action int
		switch event.Text {
		case "c", "C":
			action = renderedContextCopy
		case "x", "X":
			action = renderedContextCut
		case "v", "V":
			action = renderedContextPaste
		case "a", "A":
			action = renderedContextSelectAll
		default:
			action = -1
		}
		if action >= 0 {
			result := state.performRenderedContextAction(context, action)
			state.closeRenderedContextMenu()
			state.invalidator.Invalidate()
			return event, result, true
		}
	}
	state.closeRenderedContextMenu()
	state.invalidator.Invalidate()
	event.Target = context.target
	return event, gfx.EventResult{}, false
}

func (state *model) paintRenderedContextMenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	if menu := &state.renderedContext; menu.open && menu.codePlaceCaret {
		menu.codePlaceCaret = false
		if offset, ok := state.codeBlock.view.OffsetAt(menu.point); ok && offset >= 0 && offset <= len(menu.value) {
			menu.owner.MoveTo(utf8.RuneCountInString(menu.value[:offset]), false)
			menu.selection = menu.owner.Selection()
		}
	}
	state.captureCodeContextSelection(canvas, theme)
	if menu := &state.renderedContext; menu.open && menu.tablePlaceCaret {
		menu.tablePlaceCaret = false
		if offset, ok := state.table.OffsetAt(menu.point); ok && offset >= 0 && offset <= len(menu.value) {
			menu.owner.MoveTo(utf8.RuneCountInString(menu.value[:offset]), false)
			menu.selection = menu.owner.Selection()
		}
	}
	if !state.renderedContextValid() {
		state.closeRenderedContextMenu()
		return
	}
	theme.Metrics.FontSizeM = state.uiSize(14)
	const rowHeight = float32(26)
	context := state.renderedContext
	format := state.renderedContextCanFormat(context)
	paragraph := state.renderedContextCanParagraph(context)
	paragraphCandidate := state.renderedContextParagraphCandidate(context)
	copyLabel := state.local("复制", "Copy")
	if _, row := context.target.In(renderedRows); row {
		copyLabel = state.local("复制块", "Copy block")
	} else if _, cell := context.target.In(renderedTableCells); cell {
		copyLabel = state.local("复制单元格", "Copy cell")
	}
	canCopy, canCut, canPaste := state.renderedContextActions(context.target)
	items := make([]components.ContextMenuItem, 0, 4)
	if canCopy || context.selection.Start != context.selection.End {
		cutItem := components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCut), Label: state.local("剪切", "Cut"), Icon: icons.Scissors, Shortcut: shortcutLabel("X"), Disabled: !canCut}
		if !canCut && canCopy && context.selection.Start != context.selection.End {
			if current := state.session.Current(); current != nil && !current.ReadOnly() {
				cutItem.Label = state.local("剪切（需源码模式）", "Cut (source mode)")
				cutItem.Hint = state.local("请在源码模式修改", "Edit in source mode")
			}
		}
		items = append(items,
			components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopy), Label: copyLabel, Icon: icons.Copy, Shortcut: shortcutLabel("C"), Disabled: !canCopy},
			components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopyMarkdown), Label: state.local("复制 Markdown", "Copy Markdown"), Icon: icons.Copy, Disabled: !canCopy || context.markdown == ""},
			cutItem,
		)
	}
	items = append(items,
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextPaste), Label: state.local("粘贴", "Paste"), Icon: icons.ClipboardPaste, Shortcut: shortcutLabel("V"), Disabled: !canPaste},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextSelectAll), Label: state.local("全选", "Select All"), Icon: icons.TextSelect, Shortcut: shortcutLabel("A")},
	)
	paragraphItem := components.ContextMenuItem{
		ID: renderedContextItems.At(renderedContextParagraph), Label: state.local("段落格式", "Paragraph format"), Icon: icons.Pilcrow,
		Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)), Disabled: !paragraph,
	}
	if !paragraph {
		paragraphItem.Label = state.local("段落格式（需源码模式）", "Paragraph format (source mode)")
		paragraphItem.Hint = state.local("请在源码模式修改", "Edit in source mode")
	}
	tableCandidate := context.target == tableInputID
	tableEnabled := tableCandidate && state.renderedContextCanTable(context)
	tableItem := components.ContextMenuItem{
		ID: renderedContextItems.At(renderedContextTable), Label: state.local("表格操作", "Table operations"), Icon: tableToolIcon,
		Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(renderedContextItems.At(renderedContextTable)), Disabled: !tableEnabled,
	}
	if tableCandidate && !tableEnabled {
		tableItem.Label = state.local("表格操作（需源码模式）", "Table actions (source mode)")
		tableItem.Hint = state.local("请在源码模式修改", "Edit in source mode")
	}
	formatLabels := [...]string{
		state.local("加粗", "Bold"), state.local("斜体", "Italic"),
		state.local("行内代码", "Inline code"), state.local("链接", "Link"),
		state.local("清除格式", "Clear formatting"),
	}
	formatIcons := [...]gfx.Icon{icons.Bold, icons.Italic, icons.CodeXml, linkToolIcon, icons.Eraser}
	formatItems := make([]components.ContextMenuItem, 0, len(renderedContextFormats))
	for index, command := range renderedContextFormats {
		if !format && !context.safeInline[index] || format && !state.renderedContextCanFormatCommand(context, command) {
			continue
		}
		formatItems = append(formatItems, components.ContextMenuItem{
			ID: renderedContextItems.At(renderedContextBold + index), Label: formatLabels[index],
			Icon: formatIcons[index], Shortcut: state.keybindingLabel(formatCommandAction(command)),
		})
	}
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)
	measure := func(item components.ContextMenuItem) {
		width = max(width, components.ContextMenuItemWidth(canvas, theme, item))
		height += components.ContextMenuItemHeight(theme, item, rowHeight)
	}
	for _, item := range items {
		measure(item)
	}
	if paragraphCandidate {
		height += components.DropdownMenuSeparatorHeight
		measure(paragraphItem)
	}
	if tableCandidate {
		height += components.DropdownMenuSeparatorHeight
		measure(tableItem)
	}
	if len(formatItems) > 0 {
		height += components.DropdownMenuSeparatorHeight
		for _, item := range formatItems {
			measure(item)
		}
	}
	menu := components.BeginContextMenu(canvas, theme, ui.Rect{
		X: context.point.X, Y: context.point.Y, Width: width, Height: height,
	}, components.ContextMenuOptions{
		Layer: 12, Scope: renderedContextScope, DismissID: renderedContextDismissID,
		Viewport: viewport, RowHeight: rowHeight, Scroll: &state.renderedContext.rootScroll,
	})
	state.renderedContext.rootRect = menu.Bounds()
	state.renderedContext.paragraphTrigger = ui.Rect{}
	state.renderedContext.paragraphRect = ui.Rect{}
	state.renderedContext.tableTrigger = ui.Rect{}
	state.renderedContext.tableRect = ui.Rect{}
	for _, item := range items {
		menu.AddItem(item)
	}
	if paragraphCandidate {
		menu.AddSeparator()
		state.renderedContext.paragraphTrigger = menu.AddItem(paragraphItem)
	}
	if tableCandidate {
		menu.AddSeparator()
		state.renderedContext.tableTrigger = menu.AddItem(tableItem)
	}
	if len(formatItems) > 0 {
		menu.AddSeparator()
		for _, item := range formatItems {
			menu.AddItem(item)
		}
	}
	menu.End()
	if context.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)) && (!paragraph || state.renderedContext.paragraphTrigger.Width <= 0) ||
		context.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) && (!tableEnabled || state.renderedContext.tableTrigger.Width <= 0) {
		state.renderedContext.submenu = state.renderedContext.submenu.Close()
	}
	if paragraph && context.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)) && state.renderedContext.paragraphTrigger.Width > 0 {
		state.paintRenderedParagraphSubmenu(canvas, theme, viewport)
	}
	if tableEnabled && context.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) && state.renderedContext.tableTrigger.Width > 0 {
		state.paintRenderedTableSubmenu(canvas, theme, viewport)
	}
}

func (state *model) renderedContextParagraphCandidate(menu renderedContextMenu) bool {
	current := state.session.Current()
	if menu.target != richInputID || menu.owner == nil || current == nil || current.ReadOnly() || !state.rich.active ||
		state.rich.documentID != current.ID || !state.pendingFormatCompositionFocus().IsZero() {
		return false
	}
	switch state.rich.block.Kind {
	case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
		return true
	}
	return false
}

func (state *model) renderedContextCanTable(menu renderedContextMenu) bool {
	current := state.session.Current()
	return menu.target == tableInputID && state.renderedContextMatches(menu) && current != nil && !current.ReadOnly() &&
		state.table.structured && state.activeTableRowVisible() && state.pendingFormatCompositionFocus().IsZero()
}

func (state *model) performRenderedContextTable(menu renderedContextMenu, index int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	if index < 0 || index >= len(tableActionButtons) || !state.renderedContextCanTable(menu) {
		return result
	}
	return state.applyTableAction(markdownedit.TableAction(index), false)
}

func (state *model) paintRenderedTableSubmenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	menu := &state.renderedContext
	const rowHeight = float32(26)
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)+3*float32(components.DropdownMenuSeparatorHeight)
	var items [len(tableActionButtons)]components.ContextMenuItem
	for index := range items {
		action := markdownedit.TableAction(index)
		item := components.ContextMenuItem{
			ID: renderedContextTableItems.At(index), Label: state.tableActionLabel(action),
			Hint: state.tableActionHint(action), Shortcut: state.tableActionShortcut(action),
		}
		switch action {
		case markdownedit.AlignLeft, markdownedit.AlignCenter, markdownedit.AlignRight:
			item.Kind = components.ContextMenuRadio
			item.Selected = state.table.textAlignment == gfx.Alignment(action-markdownedit.AlignLeft)
		case markdownedit.RowDelete, markdownedit.ColumnDelete, markdownedit.TableDelete:
			item.Variant = components.ContextMenuItemDestructive
		}
		items[index] = item
		width = max(width, components.ContextMenuItemWidth(canvas, theme, item))
		height += components.ContextMenuItemHeight(theme, item, rowHeight)
	}
	menu.tableRect = components.SubmenuPlacement(menu.tableTrigger, gfx.Size{Width: width, Height: height}, viewport)
	child := components.BeginContextMenu(canvas, theme, menu.tableRect, components.ContextMenuOptions{
		Layer: 13, Scope: renderedContextScope, Viewport: viewport, Scroll: &menu.tableScroll,
		Submenu: true, RowHeight: rowHeight,
	})
	menu.tableRect = child.Bounds()
	for index, item := range items {
		if index == 3 || index == 6 || index == 9 {
			child.AddSeparator()
		}
		child.AddItem(item)
	}
	child.End()
}

func (state *model) paintRenderedParagraphSubmenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	menu := &state.renderedContext
	const rowHeight = float32(26)
	labels := [...]string{
		state.local("正文", "Paragraph"),
		state.local("一级标题", "Heading 1"), state.local("二级标题", "Heading 2"), state.local("三级标题", "Heading 3"),
		state.local("四级标题", "Heading 4"), state.local("五级标题", "Heading 5"), state.local("六级标题", "Heading 6"),
		state.local("引用", "Quote"), state.local("无序列表", "Bulleted list"),
		state.local("有序列表", "Numbered list"), state.local("任务列表", "Task list"),
		state.local("标题居中", "Center heading"),
	}
	current := state.renderedContextParagraphCurrent()
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)+components.DropdownMenuSeparatorHeight
	var items [len(renderedContextParagraphFormats)]components.ContextMenuItem
	for index, label := range labels {
		if index >= 1 && index <= 6 {
			label += fmt.Sprintf(" H%d", index)
		}
		command := renderedContextParagraphFormats[index]
		items[index] = components.ContextMenuItem{
			ID: renderedContextParagraphItems.At(index), Label: label, Kind: components.ContextMenuRadio,
			Selected: current == command, Shortcut: state.keybindingLabel(formatCommandAction(command)),
		}
		if command == cmdHeadingCenter {
			items[index].Kind = components.ContextMenuCheckbox
			items[index].Disabled = state.rich.block.Kind != markdownedit.Heading
			context := state.formatContext()
			if context.blockFound && context.block.Kind == markdownedit.Heading {
				_, _, items[index].Selected = markdownsyntax.CenterHeadingMarkerRange([]byte(context.source), context.start, context.end)
			}
		}
		width = max(width, components.ContextMenuItemWidth(canvas, theme, items[index]))
		height += components.ContextMenuItemHeight(theme, items[index], rowHeight)
	}
	menu.paragraphRect = components.SubmenuPlacement(menu.paragraphTrigger, gfx.Size{Width: width, Height: height}, viewport)
	child := components.BeginContextMenu(canvas, theme, menu.paragraphRect, components.ContextMenuOptions{
		Layer: 13, Scope: renderedContextScope, Viewport: viewport, Scroll: &menu.paragraphScroll,
		Submenu: true, RowHeight: rowHeight,
	})
	menu.paragraphRect = child.Bounds()
	for index, item := range items {
		if index == 7 || index == 11 {
			child.AddSeparator()
		}
		child.AddItem(item)
	}
	child.End()
}

func (state *model) renderedContextParagraphCurrent() formatCommand {
	block := state.rich.block
	switch block.Kind {
	case markdownedit.Heading:
		return cmdParagraph + formatCommand(state.currentFormatHeading())
	case markdownedit.Quote:
		return cmdQuote
	case markdownedit.ListItem:
		if block.Task {
			return cmdTask
		}
		if block.List != nil {
			line := state.session.Current().Text()[block.List.Line:]
			if len(line) > 0 && line[0] >= '0' && line[0] <= '9' {
				return cmdOrdered
			}
		}
		return cmdBullet
	}
	return cmdParagraph
}

func (state *model) renderedContextCanParagraph(menu renderedContextMenu) bool {
	current := state.session.Current()
	if !state.renderedContextParagraphCandidate(menu) || state.rich.virtual || state.rich.virtualLiteral || !state.rich.block.Editable {
		return false
	}
	block := state.rich.block
	switch block.Kind {
	case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
	default:
		return false
	}
	if block.List != nil && (block.List.Depth != 0 || block.List.Previous >= 0) {
		return false
	}
	if block.List != nil {
		for _, other := range markdownedit.Parse([]byte(current.Text())) {
			if other.List != nil && (other.List.Parent == block.List.Line || other.List.Previous == block.List.Line) {
				return false
			}
		}
	}
	context := state.formatContext()
	return context.blockFound && context.block.Start == block.Start && context.block.End == block.End &&
		context.start >= 0 && context.end <= len(context.source) && context.end >= context.start &&
		!strings.ContainsAny(context.source[context.start:context.end], "\r\n")
}

func (state *model) performRenderedContextParagraph(context renderedContextMenu, index int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if index < 0 || index >= len(renderedContextParagraphFormats) || !state.renderedContextMatches(context) ||
		!state.renderedContextCanParagraph(context) {
		return result
	}
	command := renderedContextParagraphFormats[index]
	if command == cmdHeadingCenter && state.rich.block.Kind != markdownedit.Heading {
		return result
	}
	if command != state.renderedContextParagraphCurrent() {
		state.runFormat(command)
		if !state.focusRequest.IsZero() {
			result.Focus = state.focusRequest
		}
	}
	return result
}

func (state *model) renderedContextCanFormat(menu renderedContextMenu) bool {
	current := state.session.Current()
	return menu.target == richInputID && menu.owner != nil && current != nil && !current.ReadOnly() &&
		state.rich.active && state.rich.documentID == current.ID && state.rich.block.Kind == markdownedit.Paragraph &&
		state.rich.block.Editable && !state.rich.virtual && !state.rich.virtualLiteral &&
		menu.selection.Start != menu.selection.End && state.pendingFormatCompositionFocus().IsZero()
}

func (state *model) renderedContextCanFormatCommand(menu renderedContextMenu, command formatCommand) bool {
	if !state.renderedContextCanFormat(menu) || menu.owner != state.rich.input || menu.owner.String() != state.rich.block.Visible ||
		menu.owner.Selection() != menu.selection || menu.selection.Start < 0 || menu.selection.End > utf8.RuneCountInString(menu.value) {
		return false
	}
	source := []byte(state.session.Current().Text())
	block := state.rich.block
	from, to := byteOffsetOfRune(block.Visible, menu.selection.Start), byteOffsetOfRune(block.Visible, menu.selection.End)
	if from >= to {
		return false
	}
	if from != 0 || to != len(block.Visible) {
		if _, err := markdownedit.CrossBlockBoundary(source, block, from, false); err != nil {
			return false
		}
		if _, err := markdownedit.CrossBlockBoundary(source, block, to, true); err != nil {
			return false
		}
	}
	switch command {
	case cmdClear:
		return true
	case cmdLink:
		next, err := markdownedit.LinkSelection(source, block, from, to, "https://example.com")
		if err != nil {
			return false
		}
		blocks := markdownedit.Parse(next)
		return state.rich.sourceIndex >= 0 && state.rich.sourceIndex < len(blocks) &&
			blocks[state.rich.sourceIndex].Editable && blocks[state.rich.sourceIndex].Visible == block.Visible
	default:
		marker := formatWrappers[command][0]
		if marker == "" {
			return false
		}
		_, err := markdownedit.ToggleInline(source, block, from, to, marker)
		return err == nil
	}
}

func (state *model) renderedContextActions(target gfx.ID) (canCopy, canCut, canPaste bool) {
	current := state.session.Current()
	if current == nil || !state.pendingCompositionFocus().IsZero() {
		return false, false, false
	}
	if _, row := target.In(renderedRows); row {
		return state.renderedContext.value != "", false, false
	}
	if _, cell := target.In(renderedTableCells); cell {
		return state.renderedContext.value != "", false, false
	}
	if current.ReadOnly() {
		return target == renderedSelectionID && state.selection.visible != "", false, false
	}
	if target == renderedSelectionID {
		return state.selection.visible != "", state.selection.editable && state.renderedSelectionEditSafe(state.selection, ""), state.selection.editable
	}
	if target == tableInputID || target == codeInputID {
		menu := state.renderedContext
		selected := menu.selection.Start != menu.selection.End
		candidate, safe := state.specialContextReplacement(menu, "")
		return selected, selected && safe && candidate != menu.source, true
	}
	if target == richInputID && state.rich.input != nil {
		if _, composing := state.rich.input.Composition(); composing {
			return false, false, false
		}
		selection := state.rich.input.Selection()
		return selection.Start != selection.End, state.renderedContextCanCut(state.renderedContext), state.rich.block.Editable
	}
	return false, false, false
}

func (state *model) renderedContextCanCut(menu renderedContextMenu) bool {
	if !state.renderedContextMatches(menu) || menu.target != richInputID || !state.rich.block.Editable ||
		menu.selection.Start >= menu.selection.End || menu.owner == nil || menu.owner.String() != state.rich.block.Visible {
		return false
	}
	block := state.rich.block
	start, end := byteOffsetOfRune(block.Visible, menu.selection.Start), byteOffsetOfRune(block.Visible, menu.selection.End)
	if markdownedit.EditableRange(block, start, end) {
		visible := block.Visible[:start] + block.Visible[end:]
		if visible == "" {
			_, ok := removableRenderedParagraph(menu.source, block, state.rich.sourceIndex)
			return ok
		}
		_, err := markdownedit.Replace([]byte(menu.source), block, visible)
		return err == nil
	}
	_, err := markdownedit.ReplaceSelection([]byte(menu.source), block, start, end, "")
	return err == nil
}

func (state *model) renderedContextMarkdown(menu renderedContextMenu) (string, bool) {
	if !state.renderedContextMatches(menu) || !state.pendingCompositionFocus().IsZero() {
		return "", false
	}
	source := []byte(menu.source)
	if index, cellTarget := menu.target.In(renderedTableCells); cellTarget {
		blockIndex, cellIndex, visible, ok := state.renderedContextCell(index)
		if !ok || visible != menu.value {
			return "", false
		}
		blocks := markdownedit.Parse(source)
		sourceIndex := specialSourceBlockIndex(menu.source, &state.parsed, blockIndex, blocks)
		if sourceIndex < 0 || blocks[sourceIndex].Kind != markdownedit.Table || cellIndex >= len(blocks[sourceIndex].Cells) {
			return "", false
		}
		cell := blocks[sourceIndex].Cells[cellIndex]
		if cell.Start < 0 || cell.End > len(source) || cell.Start >= cell.End {
			return "", false
		}
		fragment := string(source[cell.Start:cell.End])
		parsed := markdownedit.Parse([]byte(fragment + "\n"))
		if len(parsed) != 1 || parsed[0].Kind != markdownedit.Paragraph || parsed[0].Visible != visible {
			return "", false
		}
		return fragment, true
	}
	switch menu.target {
	case codeInputID:
		code := state.codeBlock.block.Code
		if menu.owner == nil || !code.Editable || code.Math || menu.value != code.Visible ||
			menu.selection.Start < 0 || menu.selection.Start >= menu.selection.End ||
			menu.selection.End > utf8.RuneCountInString(menu.value) || code.Start < 2 || code.End > len(source) {
			return "", false
		}
		start := byteOffsetOfRune(menu.value, menu.selection.Start)
		end := byteOffsetOfRune(menu.value, menu.selection.End)
		return copyFencedCodeMarkdown(source, code, menu.value[start:end])
	case tableInputID:
		cell := state.table.cell
		if menu.owner == nil || !cell.Editable || menu.selection.Start < 0 || menu.selection.Start >= menu.selection.End ||
			menu.selection.End > utf8.RuneCountInString(menu.value) || menu.value != cell.Visible ||
			cell.Start < 0 || cell.End > len(source) || cell.Start > cell.End || string(source[cell.Start:cell.End]) != menu.value {
			return "", false
		}
		start := byteOffsetOfRune(menu.value, menu.selection.Start)
		end := byteOffsetOfRune(menu.value, menu.selection.End)
		return menu.value[start:end], true
	case richInputID:
		if menu.owner == nil || menu.selection.Start >= menu.selection.End ||
			menu.value != state.rich.block.Visible || menu.selection.Start < 0 ||
			menu.selection.End > utf8.RuneCountInString(menu.value) {
			return "", false
		}
		if _, composing := menu.owner.Composition(); composing {
			return "", false
		}
		start := byteOffsetOfRune(menu.value, menu.selection.Start)
		end := byteOffsetOfRune(menu.value, menu.selection.End)
		fragment, err := markdownedit.CopyMarkdownRange(source, state.rich.block, start, end)
		return fragment, err == nil
	case renderedSelectionID:
		selection := state.selection
		if !selection.active || selection.source != menu.source || selection.visible != menu.value ||
			selection.first < 0 || selection.last < selection.first || selection.last >= len(state.parsed.Blocks) {
			return "", false
		}
		blocks := markdownedit.Parse(source)
		mapping := renderedMapping(&state.parsed, blocks)
		for row := selection.first; row <= selection.last; row++ {
			index := mapping[row]
			if index < 0 || index != mapping[selection.first]+row-selection.first ||
				!blocks[index].Editable || blocks[index].IsCard() || renderedPlain(&state.parsed, row) != blocks[index].Visible {
				return "", false
			}
		}
		first := blocks[mapping[selection.first]]
		last := blocks[mapping[selection.last]]
		if selection.first == selection.last {
			fragment, err := markdownedit.CopyMarkdownRange(source, first, selection.firstOffset, selection.lastOffset)
			return fragment, err == nil
		}
		if first.List != nil && selection.firstOffset != 0 {
			return "", false
		}
		start, startErr := markdownedit.CrossBlockEdgeAt(source, first, selection.firstOffset, false)
		end, endErr := markdownedit.CrossBlockEdgeAt(source, last, selection.lastOffset, true)
		if startErr != nil || endErr != nil || start.Retain != "" || end.Retain != "" ||
			selection.start != start.Offset || selection.end != end.Offset || selection.prefix != "" || selection.suffix != "" ||
			start.Offset < 0 || end.Offset > len(source) || start.Offset >= end.Offset {
			return "", false
		}
		markdownStart := start.Offset
		if selection.firstOffset == 0 {
			line := bytes.LastIndexByte(source[:first.Start], '\n') + 1
			if first.List != nil {
				line = first.List.Line
			}
			if line < first.Start && !(line == 0 && bytes.Equal(source[:first.Start], []byte("\xef\xbb\xbf"))) {
				whole, err := markdownedit.CopyMarkdownRange(source, first, 0, len(first.Visible))
				if err != nil || !strings.HasSuffix(whole, string(source[first.Start:first.End])) ||
					first.End-len(whole) < line {
					return "", false
				}
				markdownStart = first.End - len(whole)
			}
		}
		if selection.lastOffset == 0 {
			line := bytes.LastIndexByte(source[:last.Start], '\n') + 1
			if last.List != nil {
				line = last.List.Line
			}
			if line < last.Start {
				return "", false
			}
		}
		if markdownStart >= end.Offset {
			return "", false
		}
		if first.List != nil && first.List.Start > first.List.Line && selection.firstOffset == 0 {
			return nestedListMarkdownSelection(source, blocks, mapping, selection, markdownStart, end.Offset)
		}
		return string(source[markdownStart:end.Offset]), true
	}
	return "", false
}

func copyFencedCodeMarkdown(source []byte, code markdownedit.CodeBody, selected string) (string, bool) {
	lineEnd := code.Start - 1
	newline := "\n"
	if source[lineEnd] != '\n' {
		return "", false
	}
	if lineEnd > 0 && source[lineEnd-1] == '\r' {
		lineEnd--
		newline = "\r\n"
	}
	lineStart := bytes.LastIndexByte(source[:lineEnd], '\n') + 1
	if lineStart >= lineEnd || source[lineStart] != '`' && source[lineStart] != '~' {
		return "", false
	}
	marker := source[lineStart]
	longest, run := 2, 0
	for index := 0; index < len(selected); index++ {
		if selected[index] == marker {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat(string(marker), longest+1)
	body := strings.ReplaceAll(selected, "\n", newline)
	fragment := fence + code.Info + newline + body + newline + fence
	parsed := markdownedit.Parse([]byte(fragment + newline))
	if len(parsed) != 1 || parsed[0].Kind != markdownedit.FencedCode || !parsed[0].Code.Editable ||
		parsed[0].Code.Info != code.Info || parsed[0].Code.Visible != selected {
		return "", false
	}
	return fragment, true
}

func nestedListMarkdownSelection(source []byte, blocks []markdownedit.Block, mapping []int, selection renderedSelection, start, end int) (string, bool) {
	first := blocks[mapping[selection.first]]
	indent := first.List.Start - first.List.Line
	if indent <= 0 || start != first.List.Start {
		return "", false
	}
	var result bytes.Buffer
	cursor := start
	for row := selection.first + 1; row <= selection.last; row++ {
		block := blocks[mapping[row]]
		if block.List == nil || block.List.Line >= end {
			continue
		}
		lineIndent := block.List.Start - block.List.Line
		if lineIndent < indent || block.List.Line < cursor || block.List.Line+indent > end ||
			len(bytes.Trim(source[block.List.Line:block.List.Line+indent], " ")) != 0 {
			return "", false
		}
		result.Write(source[cursor:block.List.Line])
		cursor = block.List.Line + indent
	}
	result.Write(source[cursor:end])
	fragment := result.String()
	copied := markdownedit.Parse([]byte(fragment))
	count := selection.last - selection.first + 1
	if selection.lastOffset == 0 {
		count--
	}
	if len(copied) != count {
		return "", false
	}
	for index, block := range copied {
		original := blocks[mapping[selection.first+index]]
		visible := original.Visible
		if selection.first+index == selection.last {
			visible = visible[:selection.lastOffset]
		}
		if block.Kind != original.Kind || block.Visible != visible || block.Task != original.Task || block.Checked != original.Checked {
			return "", false
		}
		if original.List != nil && (block.List == nil || block.List.Depth != original.List.Depth-first.List.Depth) {
			return "", false
		}
	}
	return fragment, true
}

func (state *model) performRenderedContextAction(context renderedContextMenu, action int) gfx.EventResult {
	if !state.renderedContextMatches(context) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if action == renderedContextCopyMarkdown {
		result := gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
		if !state.pendingCompositionFocus().IsZero() {
			return result
		}
		fragment, ok := state.renderedContextMarkdown(context)
		if ok && fragment == context.markdown {
			result.ClipboardText = fragment
		}
		return result
	}
	_, row := context.target.In(renderedRows)
	_, cell := context.target.In(renderedTableCells)
	if row || cell {
		switch action {
		case renderedContextCopy:
			return gfx.EventResult{Handled: true, ClipboardText: context.value, Focus: state.formatFocus()}
		case renderedContextSelectAll:
			state.deactivateRenderedView(state.session.Current())
			result := state.selectAllRenderedFromContext()
			if state.selection.active {
				state.selection.history, state.selection.historyPosition = state.rich.renderedHistory, state.rich.sourceHistoryOffset
			}
			return result
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.formatFocus()}
	}
	if context.target == renderedSelectionID {
		if action == renderedContextSelectAll {
			return state.selectAllRenderedFromContext()
		}
		key := [...]string{"c", "x", "v"}
		if action >= renderedContextCopy && action <= renderedContextPaste {
			return state.renderedSelectionClipboard(key[action])
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	}
	if context.target == tableInputID || context.target == codeInputID {
		return state.performSpecialContextAction(context, action)
	}
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if context.target != richInputID || state.rich.input == nil || state.mode != renderedMode {
		return result
	}
	if action < renderedContextCopy || action > renderedContextClear {
		return result
	}
	input := state.rich.input
	if _, composing := input.Composition(); composing {
		return result
	}
	if !state.rich.block.Editable && action != renderedContextCopy && action != renderedContextSelectAll {
		state.message = state.local("此块无法安全编辑，请手动切换源码模式", "This block cannot be edited safely; switch to source mode")
		return result
	}
	if action >= renderedContextBold && action <= renderedContextClear {
		index := action - renderedContextBold
		command := renderedContextFormats[index]
		if state.renderedContextCanFormatCommand(context, command) {
			state.runFormat(command)
			if !state.focusRequest.IsZero() {
				result.Focus = state.focusRequest
			}
		} else if context.safeInline[index] {
			return state.performSafeRenderedContextInline(context, command)
		}
		return result
	}
	if action == renderedContextSelectAll {
		_, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll})
		if err != nil {
			state.message = err.Error()
		}
		if state.selection.active {
			result.Focus = renderedSelectionID
		}
		return result
	}
	if action == renderedContextCut && !state.renderedContextCanCut(context) {
		state.message = state.local("此选区无法安全剪切；原文未改，请手动切换源码模式", "Cannot safely cut this selection; edit it in source mode")
		return result
	}
	value := input.String()
	selection := input.Selection()
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	if action == renderedContextCopy || action == renderedContextCut {
		if start == end {
			return result
		}
		if action == renderedContextCut && !state.renderedContextCanCut(context) {
			state.message = state.local("此选区无法安全剪切；请在源码模式修改", "Cannot safely cut this selection; edit it in source mode")
			return result
		}
		result.ClipboardText = value[start:end]
		if action == renderedContextCopy {
			return result
		}
	}
	event := app.TextEvent{Kind: app.TextPaste}
	if action == renderedContextPaste {
		clipboard, err := app.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return result
		}
		if clipboard == "" {
			event.Kind = app.TextPasteNoText
		} else {
			event.Text = clipboard
		}
	}
	if _, err := state.onRenderedTextEvent(event); err != nil {
		state.message = err.Error()
	}
	if state.selection.active {
		result.Focus = renderedSelectionID
	}
	return result
}

func (state *model) specialContextReplacement(context renderedContextMenu, inserted string) (string, bool) {
	if !state.renderedContextMatches(context) || context.owner == nil {
		return "", false
	}
	start, end := byteOffsetOfRune(context.value, context.selection.Start), byteOffsetOfRune(context.value, context.selection.End)
	if start < 0 || end < start || end > len(context.value) {
		return "", false
	}
	value := context.value[:start] + inserted + context.value[end:]
	var next []byte
	var err error
	switch context.target {
	case tableInputID:
		table := &state.table
		if !table.cell.Editable {
			return "", false
		}
		next, err = markdownedit.ReplaceCell([]byte(context.source), table.block, table.row, table.column, value)
	case codeInputID:
		code := &state.codeBlock
		if !code.block.Code.Editable {
			return "", false
		}
		next, err = markdownedit.ReplaceCode([]byte(context.source), code.block, value)
	default:
		return "", false
	}
	return string(next), err == nil
}

func (state *model) performSpecialContextAction(context renderedContextMenu, action int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
	if !state.renderedContextMatches(context) || context.owner == nil {
		return result
	}
	if action == renderedContextSelectAll {
		command := app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}
		if context.target == tableInputID {
			_, _ = state.onTableCellTextEvent(command)
		} else {
			_, _ = state.onCodeBlockTextEvent(command)
			if state.selection.active {
				result.Focus = renderedSelectionID
			}
		}
		return result
	}
	if action != renderedContextCopy && action != renderedContextCut && action != renderedContextPaste {
		return result
	}
	start, end := byteOffsetOfRune(context.value, context.selection.Start), byteOffsetOfRune(context.value, context.selection.End)
	if action == renderedContextCopy || action == renderedContextCut {
		if start == end {
			return result
		}
		if action == renderedContextCopy {
			result.ClipboardText = context.value[start:end]
			return result
		}
	}
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		return result
	}
	inserted := ""
	if action == renderedContextPaste {
		var err error
		inserted, err = app.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return result
		}
		if inserted == "" {
			return result
		}
	}
	want, safe := state.specialContextReplacement(context, inserted)
	if !safe {
		state.message = state.local("此处无法安全剪贴；原文未改，请手动切换源码模式", "Cannot safely edit here; use source mode")
		return result
	}
	if want == context.source {
		return result
	}
	if context.target == tableInputID {
		_, _ = state.onTableCellTextEvent(app.TextEvent{Kind: app.TextPaste, Text: inserted})
		state.syncTableCell(current)
	} else {
		_, _ = state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextPaste, Text: inserted})
		state.syncCodeBlock(current)
	}
	if current.Text() == want && state.mode == renderedMode {
		if action == renderedContextCut {
			result.ClipboardText = context.value[start:end]
		}
	} else if state.message == "" {
		state.message = state.local("此处无法安全剪贴；原文未改，请手动切换源码模式", "Cannot safely edit here; use source mode")
	}
	return result
}

func (state *model) selectAllRenderedFromContext() gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind {
		return result
	}
	state.parseEditableMarkdown(current.Text())
	if len(state.parsed.Blocks) == 0 {
		return result
	}
	last := len(state.parsed.Blocks) - 1
	selection := renderedSelection{
		active: true, documentID: current.ID, source: current.Text(),
		first: 0, last: last, firstOffset: 0, lastOffset: len(renderedPlain(&state.parsed, last)),
		anchorIndex: 0, anchorOffset: 0, extentIndex: last,
		history: state.selection.history, historyPosition: state.selection.historyPosition,
	}
	blocks := markdownedit.Parse([]byte(selection.source))
	selection.refresh(&state.parsed, blocks, renderedMapping(&state.parsed, blocks))
	state.selection = selection
	return result
}

func (state *model) renderedSelectionClipboard(key string) gfx.EventResult {
	selection := state.selection
	current := state.session.Current()
	if !selection.active || state.mode != renderedMode || current == nil || current.ID != selection.documentID || current.Text() != selection.source {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	}
	if !state.pendingCompositionFocus().IsZero() {
		state.message = state.local("输入法选词尚未上屏，无法操作选区", "Finish composing text before editing the selection")
		return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	}
	switch key {
	case "c":
		return gfx.EventResult{Handled: true, ClipboardText: selection.visible, Focus: renderedSelectionID}
	case "x":
		if current.ReadOnly() {
			state.message = state.local("当前文件是只读预览，无法剪切", "This file is a read-only preview")
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		if !selection.editable {
			state.message = "选区包含只读块，请在 Markdown 源码模式编辑"
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		if !state.renderedSelectionEditSafe(selection, "") {
			state.message = "此选区无法在排版模式安全修改；原文未改，请手动切换源码模式"
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		if err := current.EditRange(selection.start, selection.end, selection.prefix+selection.suffix); err != nil {
			state.message = err.Error()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		result := state.finishRenderedSelection(selection, "")
		result.ClipboardText = selection.visible
		return result
	case "v":
		if current.ReadOnly() {
			state.message = state.local("当前文件是只读预览，无法粘贴", "This file is a read-only preview")
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		if !selection.editable {
			state.message = "选区包含只读块，请在 Markdown 源码模式编辑"
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		value, err := app.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		if value == "" {
			return gfx.EventResult{Handled: true, Focus: renderedSelectionID}
		}
		if !state.renderedSelectionEditSafe(selection, value) {
			state.message = "此选区无法在排版模式安全修改；原文未改，请手动切换源码模式"
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		if err := current.EditRange(selection.start, selection.end, selection.prefix+value+selection.suffix); err != nil {
			state.message = err.Error()
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
		}
		return state.finishRenderedSelection(selection, value)
	}
	return gfx.EventResult{}
}
