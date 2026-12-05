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

	"markstack/internal/editing"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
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
	renderedContextInsert
	renderedContextAI
	renderedContextCopyRichHTML
	renderedContextPasteMarkdown
)

var (
	renderedContextTableItems  = controlTree.Sub(page, controlTree.Name("rendered-context-table-items"))
	renderedContextInsertItems = controlTree.Sub(page, controlTree.Name("rendered-context-insert-items"))
	renderedContextAIItems     = controlTree.Sub(page, controlTree.Name("rendered-context-ai-items"))
)

type renderedContextInsertEntry struct {
	zh, en  string
	icon    gfx.Icon
	command formatCommand
}

var renderedContextInsertEntries = [...]renderedContextInsertEntry{
	{"表格 (3×3)", "Table (3×3)", icons.Table, cmdTable},
	{"代码块", "Code Block", icons.SquareCode, cmdCodeBlock},
	{"公式块 ($$)", "Math Block ($$)", icons.Sigma, cmdMathBlock},
	{"本地图片…", "Local Image…", icons.Image, cmdImage},
	{"提示框 [!NOTE]", "Callout [!NOTE]", icons.Info, cmdNote},
	{"Mermaid 流程图", "Mermaid Flowchart", icons.Workflow, cmdFlowchart},
	{"Mermaid 时序图", "Mermaid Sequence", icons.Workflow, cmdSequence},
	{"水平分割线", "Horizontal Rule", icons.SeparatorHorizontal, cmdRule},
	{"内容目录 [TOC]", "Table of Contents [TOC]", icons.ListTree, cmdTOC},
	{"YAML Front Matter", "YAML Front Matter", icons.FileText, cmdFrontMatter},
	{"脚注 [^1]", "Footnote [^1]", icons.Pilcrow, cmdFootnote},
}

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
	insertScroll         components.MenuScroll
	aiScroll             components.MenuScroll
	rootRect             ui.Rect
	paragraphTrigger     ui.Rect
	paragraphRect        ui.Rect
	tableTrigger         ui.Rect
	tableRect            ui.Rect
	insertTrigger        ui.Rect
	insertRect           ui.Rect
	aiTrigger, aiRect    ui.Rect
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
	state.renderedContext.insertScroll = components.MenuScroll{}
	state.renderedContext.rootRect = ui.Rect{}
	state.renderedContext.paragraphTrigger = ui.Rect{}
	state.renderedContext.paragraphRect = ui.Rect{}
	state.renderedContext.tableTrigger = ui.Rect{}
	state.renderedContext.tableRect = ui.Rect{}
	state.renderedContext.insertTrigger = ui.Rect{}
	state.renderedContext.insertRect = ui.Rect{}
	state.renderedContext.aiTrigger, state.renderedContext.aiRect = ui.Rect{}, ui.Rect{}
	state.renderedContext.aiScroll = components.MenuScroll{}
	state.renderedContext.tablePlaceCaret = false
	state.renderedContext.codePlaceCaret = false
}

func (state *model) renderedContextValid() bool {
	return state.renderedContextMatches(state.renderedContext)
}

func (state *model) renderedContextMatches(menu renderedContextMenu) bool {
	current := state.session.Current()
	if !menu.open || !state.renderedContext.open || menu.generation != state.renderedContext.generation ||
		current == nil || current.Kind != workspace.MarkdownKind || state.mode != renderedMode && menu.target != sourceID ||
		current.ID != menu.documentID || current.Text() != menu.source || state.settingsOpen || state.session.Pending() != nil ||
		state.fileMenuOpen || state.findOpen || state.linkOpen || state.headingMenuOpen || !state.formatMenu.trigger.IsZero() ||
		state.slash.documentID != 0 || state.table.moreOpen || state.palette.query != nil || state.recentOpen ||
		state.fileAction != fileActionNone || state.imageInspector.open || state.mediaManager.open || state.diskWatch.confirm != nil {
		return false
	}
	switch menu.target {
	case sourceID:
		return state.aiEnabled() && (state.mode == editMode || state.mode == splitMode) && !current.ReadOnly() && !current.Composing() && current.Editor.Selection() == menu.selection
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
			if _, ok := event.Target.In(renderedContextInsertItems); ok {
				return gfx.EventResult{Handled: true}
			}
			if _, ok := event.Target.In(renderedContextAIItems); ok {
				return gfx.EventResult{Handled: true}
			}
		}
		point := gfx.Point{X: event.X, Y: event.Y}
		if event.Kind == gfx.PointerMove && menu.submenu.IsAnyOpen() &&
			!(menu.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)) && components.SubmenuSafe(menu.paragraphTrigger, menu.paragraphRect, point) ||
				menu.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) && components.SubmenuSafe(menu.tableTrigger, menu.tableRect, point) ||
				menu.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)) && components.SubmenuSafe(menu.insertTrigger, menu.insertRect, point) ||
				menu.submenu.IsOpen(renderedContextItems.At(renderedContextAI)) && components.SubmenuSafe(menu.aiTrigger, menu.aiRect, point)) {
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
		if event.Target == renderedContextItems.At(renderedContextInsert) &&
			(event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary) {
			if state.renderedContextCanInsert(*menu) {
				menu.submenu = menu.submenu.Open(renderedContextItems.At(renderedContextInsert))
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{Handled: true}
		}
		if event.Target == renderedContextItems.At(renderedContextAI) && (event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary) {
			if state.renderedContextCanAI(*menu) {
				menu.submenu = menu.submenu.Open(event.Target)
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{Handled: true}
		}
		if index, ok := event.Target.In(renderedContextAIItems); ok && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			return state.performContextAI(*menu, index)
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
		if index, ok := event.Target.In(renderedContextInsertItems); ok && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			context := *menu
			result := state.performRenderedContextInsert(context, index)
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
	if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonSecondary || state.mode != renderedMode && !(event.Target == sourceID && state.aiEnabled()) ||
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
	if event.Target == sourceID {
		start, end, selected := state.aiSelectionRange(sourceID)
		point := ui.Point{X: event.X, Y: event.Y}
		if offset, ok := state.source.OffsetAt(point); selected && ok && offset >= start && offset <= end {
			menu.open, menu.point, menu.documentID, menu.source = true, point, current.ID, current.Text()
			menu.target, menu.owner, menu.value, menu.selection = sourceID, current.Editor, current.Text(), current.Editor.Selection()
			menu.markdown = menu.value[start:end]
			return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
		}
		return gfx.EventResult{}
	}
	rowIndex, renderedRow := event.Target.In(renderedRows)
	if !renderedRow {
		if index, technical := event.Target.In(technicalPreviewRows); technical {
			return state.openRenderedReadOnlyContext(index, event)
		}
	}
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
		if rowIndex < 0 || rowIndex >= len(mapping) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if mapping[rowIndex] < 0 {
			state.explainMarkdownRawBlock(state.parsed.Blocks[rowIndex].Start, state.parsed.Blocks[rowIndex].End)
			return state.openRenderedReadOnlyContext(rowIndex, event)
		}
		switch blocks[mapping[rowIndex]].Kind {
		case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
		default:
			state.explainMarkdownRawBlock(blocks[mapping[rowIndex]].Start, blocks[mapping[rowIndex]].End)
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
			if !state.renderedContextParagraphCandidate(*menu) && !state.renderedContextCanInsert(*menu) && menu.nativeTextMenu {
				return gfx.EventResult{}
			}
			if menu.value == "" {
				input.MoveTo(0, false)
				menu.selection = input.Selection()
			} else if offset, ok := state.rich.OffsetAt(ui.Point{X: event.X, Y: event.Y}); ok && offset >= 0 && offset <= len(menu.value) {
				input.MoveTo(utf8.RuneCountInString(menu.value[:offset]), false)
				menu.selection = input.Selection()
			} else if !state.renderedContextCanInsert(*menu) {
				return gfx.EventResult{}
			}
		}
	case (event.Target == renderedTrailingID || event.Target.IsZero() && contains(state.previewRect, ui.Point{X: event.X, Y: event.Y})) &&
		!state.selection.active && !current.ReadOnly():
		state.activateDocumentEnd()
		if !state.rich.active || state.rich.documentID != current.ID || state.rich.input == nil {
			return gfx.EventResult{}
		}
		menu.blockStart, menu.blockEnd, menu.blockKind = state.rich.block.Start, state.rich.block.End, state.rich.block.Kind
		menu.target, menu.owner, menu.value, menu.selection = richInputID, state.rich.input, state.rich.input.String(), state.rich.input.Selection()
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
		if markdownedit.CellHasInline(state.table.cell) {
			state.table.input.SetSelection(text.Range{End: state.table.input.RuneCount()})
			menu.selection = state.table.input.Selection()
			menu.tablePlaceCaret = false
		}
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
			} else if state.renderedContext.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)) {
				trigger = renderedContextItems.At(renderedContextInsert)
			} else if state.renderedContext.submenu.IsOpen(renderedContextItems.At(renderedContextAI)) {
				trigger = renderedContextItems.At(renderedContextAI)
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
	if trigger := renderedContextItems.At(renderedContextAI); state.renderedContextCanAI(*menu) {
		if event.Target == trigger && (event.Key == gfx.KeyRight || event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
			menu.submenu = menu.submenu.Open(trigger)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextAIItems.At(0), FocusVisible: true}
		}
		if index, child := event.Target.In(renderedContextAIItems); child && menu.submenu.IsOpen(trigger) {
			switch event.Key {
			case gfx.KeyEnter, gfx.KeySpace:
				return state.performContextAI(*menu, index)
			case gfx.KeyLeft:
				menu.submenu = menu.submenu.Close()
				return gfx.EventResult{Handled: true, Repaint: true, Focus: trigger, FocusVisible: true}
			case gfx.KeyUp, gfx.KeyDown, gfx.KeyTab:
				step := 1
				if event.Key == gfx.KeyUp || event.Modifiers == gfx.ModifierShift {
					step = -1
				}
				next := (index + step + len(aiSelectionActions)) % len(aiSelectionActions)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextAIItems.At(next), FocusVisible: true}
			}
		}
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
			if event.Target == renderedContextItems.At(renderedContextInsert) && state.renderedContextCanInsert(*menu) {
				menu.submenu = menu.submenu.Open(event.Target)
				return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextInsertItems.At(0), FocusVisible: true}
			}
		case components.SubmenuCommandClose:
			if menu.submenu.IsAnyOpen() {
				trigger := renderedContextItems.At(renderedContextParagraph)
				if menu.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) {
					trigger = renderedContextItems.At(renderedContextTable)
				} else if menu.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)) {
					trigger = renderedContextItems.At(renderedContextInsert)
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
	if index, ok := event.Target.In(renderedContextInsertItems); ok && (event.Key == gfx.KeyEnter || event.Key == gfx.KeySpace) {
		context := *menu
		result := state.performRenderedContextInsert(context, index)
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
		if index == renderedContextInsert {
			if !state.renderedContextCanInsert(*menu) {
				return gfx.EventResult{Handled: true}
			}
			menu.submenu = menu.submenu.Open(event.Target)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedContextInsertItems.At(0), FocusVisible: true}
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
	} else if _, child := event.Target.In(renderedContextInsertItems); child && menu.submenu.IsAnyOpen() {
		if next, ok := menu.insertScroll.Navigate(navigationKey, event.Target, true); ok {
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
	if menu.submenu.IsAnyOpen() && contains(menu.insertRect, point) {
		return gfx.EventResult{Handled: true, Repaint: menu.insertScroll.Wheel(event)}
	}
	if menu.submenu.IsAnyOpen() && contains(menu.aiRect, point) {
		return gfx.EventResult{Handled: true, Repaint: menu.aiScroll.Wheel(event)}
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
	aiCandidate := state.renderedContextCanAI(context)
	aiTrigger := renderedContextItems.At(renderedContextAI)
	aiItem := components.ContextMenuItem{ID: aiTrigger, Label: state.local("AI 助手", "AI Assistant"), Icon: icons.Workflow, Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(aiTrigger)}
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
	if canCopy || canCut || context.selection.Start != context.selection.End {
		cutItem := components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCut), Label: state.local("剪切", "Cut"), Icon: icons.Scissors, Shortcut: shortcutLabel("X"), Disabled: !canCut}

		items = append(items,
			components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopy), Label: copyLabel, Icon: icons.Copy, Shortcut: shortcutLabel("C"), Disabled: !canCopy},
			components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopyMarkdown), Label: state.local("复制 Markdown", "Copy Markdown"), Icon: icons.Copy, Disabled: !canCopy || context.markdown == ""},
			components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopyRichHTML), Label: state.local("复制为富文本 HTML", "Copy as Rich Text HTML"), Icon: icons.Copy, Disabled: !canCopy || context.markdown == ""},
			cutItem,
		)
	}
	items = append(items,
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextPaste), Label: state.local("粘贴", "Paste"), Icon: icons.ClipboardPaste, Shortcut: shortcutLabel("V"), Disabled: !canPaste},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextPasteMarkdown), Label: state.local("粘贴为 Markdown", "Paste as Markdown"), Icon: icons.ClipboardPaste, Disabled: !canPaste},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextSelectAll), Label: state.local("全选", "Select All"), Icon: icons.TextSelect, Shortcut: shortcutLabel("A")},
	)
	paragraphItem := components.ContextMenuItem{
		ID: renderedContextItems.At(renderedContextParagraph), Label: state.local("段落格式", "Paragraph format"), Icon: icons.Pilcrow,
		Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)), Disabled: !paragraph,
	}

	tableCandidate := context.target == tableInputID
	tableEnabled := tableCandidate && state.renderedContextCanTable(context)
	tableItem := components.ContextMenuItem{
		ID: renderedContextItems.At(renderedContextTable), Label: state.local("表格操作", "Table operations"), Icon: icons.Table,
		Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(renderedContextItems.At(renderedContextTable)), Disabled: !tableEnabled,
	}

	insertCandidate := state.renderedContextCanInsert(context)
	insertItem := components.ContextMenuItem{
		ID: renderedContextItems.At(renderedContextInsert), Label: state.local("插入", "Insert"), Icon: icons.Plus,
		Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)),
	}

	formatLabels := [...]string{
		state.local("加粗", "Bold"), state.local("斜体", "Italic"),
		state.local("行内代码", "Inline code"), state.local("链接", "Link"),
		state.local("清除格式", "Clear formatting"),
	}
	formatIcons := [...]gfx.Icon{icons.Bold, icons.Italic, icons.CodeXml, icons.Link2, icons.Eraser}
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
	if insertCandidate {
		height += components.DropdownMenuSeparatorHeight
		measure(insertItem)
	}
	if paragraphCandidate {
		if !insertCandidate {
			height += components.DropdownMenuSeparatorHeight
		}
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
	if aiCandidate {
		height += components.DropdownMenuSeparatorHeight
		measure(aiItem)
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
	state.renderedContext.insertTrigger = ui.Rect{}
	state.renderedContext.insertRect = ui.Rect{}
	for _, item := range items {
		menu.AddItem(item)
	}
	if insertCandidate {
		menu.AddSeparator()
		state.renderedContext.insertTrigger = menu.AddItem(insertItem)
	}
	if paragraphCandidate {
		if !insertCandidate {
			menu.AddSeparator()
		}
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
	state.renderedContext.aiTrigger, state.renderedContext.aiRect = ui.Rect{}, ui.Rect{}
	if aiCandidate {
		menu.AddSeparator()
		state.renderedContext.aiTrigger = menu.AddItem(aiItem)
	}
	menu.End()
	if context.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)) && (!paragraph || state.renderedContext.paragraphTrigger.Width <= 0) ||
		context.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) && (!tableEnabled || state.renderedContext.tableTrigger.Width <= 0) ||
		context.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)) && (!insertCandidate || state.renderedContext.insertTrigger.Width <= 0) {
		state.renderedContext.submenu = state.renderedContext.submenu.Close()
	}
	if paragraph && context.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)) && state.renderedContext.paragraphTrigger.Width > 0 {
		state.paintRenderedParagraphSubmenu(canvas, theme, viewport)
	}
	if tableEnabled && context.submenu.IsOpen(renderedContextItems.At(renderedContextTable)) && state.renderedContext.tableTrigger.Width > 0 {
		state.paintRenderedTableSubmenu(canvas, theme, viewport)
	}
	if insertCandidate && context.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)) && state.renderedContext.insertTrigger.Width > 0 {
		state.paintRenderedInsertSubmenu(canvas, theme, viewport)
	}
	if aiCandidate && context.submenu.IsOpen(aiTrigger) && state.renderedContext.aiTrigger.Width > 0 {
		state.paintContextAISubmenu(canvas, theme, viewport)
	}
}

func (state *model) renderedContextCanAI(menu renderedContextMenu) bool {
	if !state.aiEnabled() {
		return false
	}
	_, _, ok := state.aiContextRange(menu)
	return ok
}

func (state *model) performContextAI(menu renderedContextMenu, index int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: menu.target}
	if !state.renderedContextMatches(menu) || !state.renderedContextCanAI(menu) {
		return result
	}
	start, end, ok := state.aiContextRange(menu)
	if !ok {
		return result
	}
	state.closeRenderedContextMenu()
	state.runAIContextAction(menu.target, start, end, index)
	if state.visibleAIBar() != nil {
		result.Focus = aiInputID
	}
	return result
}

func (state *model) paintContextAISubmenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	context := &state.renderedContext
	const rowHeight = float32(26)
	width, height := float32(170), 2*float32(components.DropdownMenuPadding)
	var items [len(aiSelectionActions)]components.ContextMenuItem
	for index, action := range aiSelectionActions {
		item := components.ContextMenuItem{ID: renderedContextAIItems.At(index), Label: state.local(action.zh, action.en)}
		items[index] = item
		width = max(width, components.ContextMenuItemWidth(canvas, theme, item))
		height += components.ContextMenuItemHeight(theme, item, rowHeight)
	}
	context.aiRect = components.SubmenuPlacement(context.aiTrigger, gfx.Size{Width: width, Height: height}, viewport)
	menu := components.BeginContextMenu(canvas, theme, context.aiRect, components.ContextMenuOptions{
		Layer: 13, Scope: renderedContextScope, Viewport: viewport, Scroll: &context.aiScroll, Submenu: true, RowHeight: rowHeight,
	})
	context.aiRect = menu.Bounds()
	for _, item := range items {
		menu.AddItem(item)
	}
	menu.End()
}

func (state *model) renderedContextCanInsert(menu renderedContextMenu) bool {
	current := state.session.Current()
	return menu.target == richInputID && current != nil && !current.ReadOnly() &&
		state.rich.active && state.rich.documentID == current.ID && state.rich.input != nil &&
		state.pendingCompositionFocus().IsZero() && (state.rich.block.Editable || state.rich.virtual)
}

func (state *model) performRenderedContextInsert(context renderedContextMenu, index int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if index < 0 || index >= len(renderedContextInsertEntries) || !state.renderedContextMatches(context) || !state.renderedContextCanInsert(context) {
		return result
	}
	state.runFormat(renderedContextInsertEntries[index].command)
	if !state.focusRequest.IsZero() {
		result.Focus = state.focusRequest
	}
	return result
}

func (state *model) paintRenderedInsertSubmenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	menu := &state.renderedContext
	const rowHeight = float32(26)
	width, height := float32(196), 2*float32(components.DropdownMenuPadding)+2*float32(components.DropdownMenuSeparatorHeight)
	var items [len(renderedContextInsertEntries)]components.ContextMenuItem
	for index, entry := range renderedContextInsertEntries {
		item := components.ContextMenuItem{
			ID:       renderedContextInsertItems.At(index),
			Label:    state.local(entry.zh, entry.en),
			Icon:     entry.icon,
			Shortcut: state.keybindingLabel(formatCommandAction(entry.command)),
		}
		items[index] = item
		width = max(width, components.ContextMenuItemWidth(canvas, theme, item))
		height += components.ContextMenuItemHeight(theme, item, rowHeight)
	}
	menu.insertRect = components.SubmenuPlacement(menu.insertTrigger, gfx.Size{Width: width, Height: height}, viewport)
	child := components.BeginContextMenu(canvas, theme, menu.insertRect, components.ContextMenuOptions{
		Layer: 13, Scope: renderedContextScope, Viewport: viewport, Scroll: &menu.insertScroll,
		Submenu: true, RowHeight: rowHeight,
	})
	menu.insertRect = child.Bounds()
	for index, item := range items {
		if index == 4 || index == 7 {
			child.AddSeparator()
		}
		child.AddItem(item)
	}
	child.End()
}

func (state *model) renderedContextParagraphCandidate(menu renderedContextMenu) bool {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if menu.target == richInputID && state.rich.active && state.rich.documentID == current.ID &&
		state.rich.virtual && !state.rich.virtualLiteral && state.rich.input != nil {
		return true
	}
	_, ok := state.contextBlockCommandSelection(menu)
	return ok
}

func (state *model) renderedContextCanTable(menu renderedContextMenu) bool {
	current := state.session.Current()
	return menu.target == tableInputID && state.renderedContextMatches(menu) && current != nil && !current.ReadOnly() &&
		state.table.structured && state.activeTableRowVisible() && state.pendingFormatCompositionFocus().IsZero()
}

func (state *model) performRenderedContextTable(menu renderedContextMenu, index int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	if index < 0 || index > int(markdownedit.RowMoveDown) || !state.renderedContextCanTable(menu) {
		return result
	}
	return state.applyTableAction(markdownedit.TableAction(index), false)
}

func (state *model) paintRenderedTableSubmenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	menu := &state.renderedContext
	const rowHeight = float32(26)
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)+4*float32(components.DropdownMenuSeparatorHeight)
	tableSubActions := []markdownedit.TableAction{
		markdownedit.RowAbove, markdownedit.RowBelow, markdownedit.RowDelete,
		markdownedit.ColumnLeft, markdownedit.ColumnRight, markdownedit.ColumnDelete,
		markdownedit.AlignLeft, markdownedit.AlignCenter, markdownedit.AlignRight,
		markdownedit.TableDelete,
		markdownedit.RowDuplicate, markdownedit.RowMoveUp, markdownedit.RowMoveDown, markdownedit.TableFormat,
	}
	items := make([]components.ContextMenuItem, 0, len(tableSubActions))
	for _, action := range tableSubActions {
		item := components.ContextMenuItem{
			ID: renderedContextTableItems.At(int(action)), Label: state.tableActionLabel(action),
			Hint: state.tableActionHint(action), Shortcut: state.tableActionShortcut(action),
		}
		switch action {
		case markdownedit.AlignLeft, markdownedit.AlignCenter, markdownedit.AlignRight:
			item.Kind = components.ContextMenuRadio
			item.Selected = state.table.textAlignment == gfx.Alignment(action-markdownedit.AlignLeft)
		case markdownedit.RowDelete, markdownedit.ColumnDelete, markdownedit.TableDelete:
			item.Variant = components.ContextMenuItemDestructive
		}
		items = append(items, item)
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
		if index == 3 || index == 6 || index == 9 || index == 10 {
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
	if !state.renderedContextParagraphCandidate(menu) {
		return false
	}
	if menu.target == richInputID && state.rich.active && state.rich.virtual && !state.rich.virtualLiteral {
		return true
	}
	sel, ok := state.contextBlockCommandSelection(menu)
	if !ok {
		return false
	}
	r := command.SetBlockKind([]byte(state.session.Current().Text()), sel, markdownedit.Paragraph, 0, state.session.Current().Newline())
	return r.Err == nil
}

func (state *model) performRenderedContextParagraph(context renderedContextMenu, index int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if index < 0 || index >= len(renderedContextParagraphFormats) || !state.renderedContextMatches(context) ||
		!state.renderedContextCanParagraph(context) {
		return result
	}
	action := renderedContextParagraphFormats[index]
	if action == cmdHeadingCenter {
		if state.rich.block.Kind == markdownedit.Heading {
			state.runFormat(action)
			if !state.focusRequest.IsZero() {
				result.Focus = state.focusRequest
			}
		}
		return result
	}
	if state.rich.active && state.rich.virtual {
		state.runFormat(action)
		if !state.focusRequest.IsZero() {
			result.Focus = state.focusRequest
		}
		return result
	}
	if renderedCommandBlockKind {
		sel, ok := state.contextBlockCommandSelection(context)
		if !ok {
			return result
		}
		kind, level := markdownedit.Paragraph, 0
		switch {
		case action >= cmdHeading1 && action <= cmdHeading6:
			kind, level = markdownedit.Heading, int(action-cmdHeading1)+1
		case action == cmdQuote:
			kind = markdownedit.Quote
		case action == cmdBullet:
			kind = markdownedit.ListItem
		case action == cmdOrdered:
			kind, level = markdownedit.ListItem, 1
		case action == cmdTask:
			kind, level = markdownedit.ListItem, 2
		}
		return state.applyMarkdownCommand(sel, command.SetBlockKind([]byte(state.session.Current().Text()), sel, kind, level, state.session.Current().Newline()))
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
	if target == sourceID {
		_, _, selected := state.aiSelectionRange(sourceID)
		return selected, selected, true
	}
	if row, ok := target.In(renderedRows); ok {
		_, atomic := state.renderedAtomicRange(row)
		known := false
		if sel, ok := state.contextBlockCommandSelection(state.renderedContext); ok {
			known = command.DeleteRange([]byte(current.Text()), sel, current.Newline()).Err == nil
		}
		return state.renderedContext.value != "", (atomic || known) && !current.ReadOnly(), false
	}
	if _, cell := target.In(renderedTableCells); cell {
		return state.renderedContext.value != "", false, false
	}
	if current.ReadOnly() {
		return target == renderedSelectionID && state.selection.visible != "", false, false
	}
	if target == renderedSelectionID {
		return state.selection.visible != "", state.renderedSelectionEditSafe(state.selection, ""), state.selection.editable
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
		return selection.Start != selection.End, state.renderedContextCanCut(state.renderedContext), state.rich.block.Editable || state.rich.virtual
	}
	return false, false, false
}

func (state *model) renderedContextCanCut(menu renderedContextMenu) bool {
	if !state.renderedContextMatches(menu) || menu.target != richInputID || menu.owner == nil || menu.selection.Start == menu.selection.End {
		return false
	}
	sel, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok {
		return false
	}
	r := command.DeleteRange([]byte(menu.source), sel, state.session.Current().Newline())
	return r.Err == nil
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
		if menu.owner == nil || !cell.Editable || menu.selection.Start < 0 || menu.selection.Start >= menu.selection.End || menu.selection.End > utf8.RuneCountInString(menu.value) || menu.value != cell.Visible {
			return "", false
		}
		a, b := byteOffsetOfRune(menu.value, menu.selection.Start), byteOffsetOfRune(menu.value, menu.selection.End)
		raw := string(source[cell.Start:cell.End])
		if a == 0 && b == len(menu.value) {
			parsed := markdownedit.Parse([]byte(raw + "\n"))
			if len(parsed) == 1 && parsed[0].Kind == markdownedit.Paragraph && parsed[0].Editable && parsed[0].Visible == menu.value {
				return raw, true
			}
			return "", false
		}
		local := []byte(raw + "\n")
		if blocks := markdownedit.Parse(local); len(blocks) == 1 && blocks[0].Editable && blocks[0].Visible == menu.value {
			returnValue, err := markdownedit.CopyMarkdownRange(local, blocks[0], a, b)
			if err == nil {
				return returnValue, true
			}
		}
		return markdownedit.CellText(menu.value[a:b]), true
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
	if context.target == sourceID {
		return state.performSourceContextAction(context, action)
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
	if action == renderedContextCopyRichHTML {
		result := gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
		if !state.pendingCompositionFocus().IsZero() {
			return result
		}
		fragment, ok := state.renderedContextMarkdown(context)
		if ok && fragment == context.markdown {
			state.copyMarkdownAsRichHTML(fragment)
		}
		return result
	}
	if action == renderedContextPasteMarkdown {
		if !state.pendingCompositionFocus().IsZero() {
			return gfx.EventResult{Handled: true, Repaint: true, Focus: context.target}
		}
		return state.pasteClipboardAsMarkdown()
	}
	rowIndex, row := context.target.In(renderedRows)
	_, cell := context.target.In(renderedTableCells)
	if row || cell {
		switch action {
		case renderedContextCut:
			if row && !state.session.Current().ReadOnly() {
				if _, selected := state.selectRenderedCard(rowIndex); selected {
					return state.renderedSelectionClipboard("x")
				}
				if sel, ok := state.contextBlockCommandSelection(context); ok {
					before := state.session.Current().Text()
					result := state.applyMarkdownCommand(sel, command.DeleteRange([]byte(before), sel, state.session.Current().Newline()), true)
					if state.session.Current().Text() != before {
						result.ClipboardText = context.value
					}
					return result
				}
			}
		case renderedContextCopy:
			return gfx.EventResult{Handled: true, ClipboardText: context.value, Focus: state.formatFocus()}
		case renderedContextSelectAll:
			state.deactivateRenderedView(state.session.Current())
			result := state.selectAllRenderedFromContext()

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
	if !state.rich.block.Editable && !state.rich.virtual && action != renderedContextCopy && action != renderedContextSelectAll {
		state.explainMarkdownRawBlock(state.rich.block.Start, state.rich.block.End)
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
		if !state.selectAllRenderedDocument() {
			_, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll})
			if err != nil {
				state.message = err.Error()
			}
		}
		if state.selection.active {
			result.Focus = renderedSelectionID
		}
		return result
	}

	value := input.String()
	selection := input.Selection()
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	if action == renderedContextCopy || action == renderedContextCut {
		if start == end {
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

func (state *model) performSourceContextAction(menu renderedContextMenu, action int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
	var event app.TextEvent
	switch action {
	case renderedContextCopy, renderedContextCopyMarkdown:
		result.ClipboardText = menu.markdown
		return result
	case renderedContextCopyRichHTML:
		state.copyMarkdownAsRichHTML(menu.markdown)
		return result
	case renderedContextPasteMarkdown:
		return state.pasteClipboardAsMarkdown()
	case renderedContextCut:
		result.ClipboardText = menu.markdown
		event = app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextDeleteBackward}
	case renderedContextPaste:
		clipboard, err := app.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return result
		}
		event = app.TextEvent{Kind: app.TextPaste, Text: clipboard}
		if clipboard == "" {
			event.Kind = app.TextPasteNoText
		}
	case renderedContextSelectAll:
		event = app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}
	default:
		return result
	}
	if _, err := state.onMarkdownSourceTextEvent(event); err != nil {
		state.message = err.Error()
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
		r := command.ReplaceTableCell([]byte(context.source), table.block, table.row, table.column, value, state.session.Current().Newline())
		next, err = command.Apply([]byte(context.source), r.Patches), r.Err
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
			if !state.selectAllRenderedDocument() {
				_, _ = state.onTableCellTextEvent(command)
			}
			if state.selection.active {
				result.Focus = renderedSelectionID
			}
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
	before := current.Text()
	if context.target == tableInputID {
		_, _ = state.onTableCellTextEvent(app.TextEvent{Kind: app.TextPaste, Text: inserted})
		state.syncTableCell(current)
	} else {
		_, _ = state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextPaste, Text: inserted})
		state.syncCodeBlock(current)
	}
	if current.Text() != before && state.mode == renderedMode && action == renderedContextCut {
		result.ClipboardText = context.value[start:end]
	}
	return result
}

// selectAllRenderedDocument turns a native "select all" from a single block
// editor into a whole-document rendered selection. It reports false when the
// command must stay with the block editor, such as during IME composition.
func (state *model) selectAllRenderedDocument() bool {
	return state.selectAllRenderedDocumentIf(true)
}

// expandSelectAllRendered is the keyboard path: the first Select All selects
// the current block through the native editor, and the next one, issued while
// that block is already fully selected, widens to the whole document.
func (state *model) expandSelectAllRendered(input *text.Editor) bool {
	if input == nil {
		return false
	}
	count := input.RuneCount()
	whole := input.Selection() == (text.Range{End: count})
	return state.selectAllRenderedDocumentIf(whole && (count > 0 || len(state.parsed.Blocks) > 1))
}

func (state *model) selectAllRenderedDocumentIf(expand bool) bool {
	if !expand {
		return false
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || state.mode != renderedMode || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if !state.flushCardDraft() {
		return true
	}
	state.deactivateRenderedView(current)
	state.table = tableEditor{}
	state.selectAllRenderedFromContext()
	state.focusRequest = renderedSelectionID
	state.invalidator.Invalidate()
	return true
}

func (state *model) selectAllRenderedFromContext() gfx.EventResult {
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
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
	}
	blocks := markdownedit.Parse([]byte(selection.source))
	selection.refresh(&state.parsed, blocks, renderedMapping(&state.parsed, blocks))
	state.selection = selection
	return result
}

func (state *model) renderedSelectionClipboard(key string) gfx.EventResult {
	selection := state.selection
	current := state.session.Current()
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: renderedSelectionID}
	if !selection.active || state.mode != renderedMode || current == nil || current.ID != selection.documentID || current.Text() != selection.source {
		return result
	}
	if !state.pendingCompositionFocus().IsZero() {
		state.message = state.local("输入法选词尚未上屏，无法操作选区", "Finish composing text before editing the selection")
		return result
	}
	if key == "c" {
		result.ClipboardText = selection.visible
		return result
	}
	if current.ReadOnly() {
		state.message = state.local("当前文件是只读预览，无法修改", "This file is a read-only preview")
		return result
	}
	switch key {
	case "x":
		result = state.applyRenderedSelectionCommand("", false)
		if current.Text() != selection.source {
			result.ClipboardText = selection.visible
		}
		return result
	case "v":
		value, err := app.ClipboardText()
		if err != nil {
			state.message = err.Error()
			return result
		}
		if value != "" {
			return state.applyRenderedSelectionCommand(value, false)
		}
	}
	return result
}

// Read-only text projections can still run structural commands using their
// parser-proven source range. Raw/unknown payloads stay atomic.
func (state *model) contextBlockCommandSelection(menu renderedContextMenu) (editing.Selection, bool) {
	if menu.target == richInputID {
		return state.markdownCommandSelection(app.TextEvent{})
	}
	if menu.target == renderedSelectionID && state.selection.active && state.selection.editable {
		return editing.TextSelection(state.selection.start, state.selection.end), true
	}
	row, ok := menu.target.In(renderedRows)
	current := state.session.Current()
	if !ok || current == nil || row < 0 || row >= len(state.parsed.Blocks) {
		return editing.Selection{}, false
	}
	rendered := state.parsed.Blocks[row]
	for _, b := range markdownedit.Parse([]byte(current.Text())) {
		if b.Start < rendered.Start || b.End > rendered.End+len(current.Newline()) {
			continue
		}
		switch b.Kind {
		case markdownedit.Paragraph, markdownedit.Heading, markdownedit.Quote, markdownedit.ListItem:
			return editing.TextSelection(b.Start, b.End), true
		}
	}
	return editing.Selection{}, false
}
