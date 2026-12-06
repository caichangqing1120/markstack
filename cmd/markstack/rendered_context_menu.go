package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
	"unicode/utf8"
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
	state.aux.spellMenuTarget = spellContextTarget{}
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
		return (state.aiEnabled() || state.aux.spellMenuTarget.active) && (state.mode == editMode || state.mode == splitMode) && !current.ReadOnly() && !current.Composing() && current.Editor.Selection() == menu.selection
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
		if index, ok := event.Target.In(renderedSpellItems); ok && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			target := state.aux.spellMenuTarget
			if target.active && index >= 0 && index < len(target.suggestions) {
				applySpellReplacement(state, target, target.suggestions[index])
			}
			state.closeRenderedContextMenu()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Target == renderedSpellLearnID && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			if target := state.aux.spellMenuTarget; target.active {
				_ = ensureSpellChecker(state).Learn(target.word)
				invalidateSpellCache(state)
			}
			state.closeRenderedContextMenu()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if event.Target == renderedSpellIgnoreID && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			if target := state.aux.spellMenuTarget; target.active {
				ensureSpellChecker(state).Ignore(target.word)
				invalidateSpellCache(state)
			}
			state.closeRenderedContextMenu()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if index, ok := event.Target.In(renderedContextItems); ok && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary {
			context := *menu
			result := state.performRenderedContextAction(context, index)
			state.closeRenderedContextMenu()
			return result
		}
		return gfx.EventResult{}
	}
	if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonSecondary || state.mode != renderedMode && !(event.Target == sourceID && (state.aiEnabled() || state.preferences.SpellCheckEnabled())) ||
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
		offset, ok := state.source.OffsetAt(point)
		if selected && ok && offset >= start && offset <= end && state.aiEnabled() {
			menu.open, menu.point, menu.documentID, menu.source = true, point, current.ID, current.Text()
			menu.target, menu.owner, menu.value, menu.selection = sourceID, current.Editor, current.Text(), current.Editor.Selection()
			menu.markdown = menu.value[start:end]
			state.aux.spellMenuTarget = resolveSourceSpellTarget(state, current.Text(), offset)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
		}
		if ok && state.preferences.SpellCheckEnabled() && !current.ReadOnly() && !current.Composing() {
			if target := resolveSourceSpellTarget(state, current.Text(), offset); target.active {
				menu.open, menu.point, menu.documentID, menu.source = true, point, current.ID, current.Text()
				menu.target, menu.owner, menu.value, menu.selection = sourceID, current.Editor, current.Text(), current.Editor.Selection()
				state.aux.spellMenuTarget = target
				return gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
			}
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
	state.aux.spellMenuTarget = resolveSpellMenuTarget(state, *menu)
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
