package main

import (
	"fmt"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownsyntax"
)

// Index by action so optional rows keep their own artwork as the menu changes.
var renderedContextIcons = [...]gfx.Icon{
	renderedContextCut:           icons.Scissors,
	renderedContextCopy:          icons.Copy,
	renderedContextCopyMarkdown:  icons.FileText,
	renderedContextCopyRichHTML:  icons.FileCode2,
	renderedContextCopyPlain:     icons.FileType2,
	renderedContextPaste:         icons.ClipboardPaste,
	renderedContextPasteMarkdown: icons.FileInput,
	renderedContextPastePlain:    icons.ClipboardText,
	renderedContextPasteSafe:     icons.ClipboardCheck,
	renderedContextPasteMatch:    icons.ClipboardAlign,
	renderedContextSelectAll:     icons.TextSelect,
	renderedContextSentence:      icons.ParagraphFocus,
	renderedContextProof:         icons.Search,
	renderedContextProofApply:    icons.CircleCheck,
	renderedContextDictionary:    icons.BookOpen,
	renderedContextParagraph:     icons.Pilcrow,
	renderedContextTable:         icons.Table,
	renderedContextInsert:        icons.Plus,
	renderedContextAI:            icons.AIAssistant,
	renderedContextBold:          icons.Bold,
	renderedContextItalic:        icons.Italic,
	renderedContextInlineCode:    icons.CodeXml,
	renderedContextLink:          icons.Link2,
	renderedContextClear:         icons.Eraser,
}

func (state *model) paintRenderedContextMenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	if menu := &state.renderedContext; menu.open && menu.codePlaceCaret {
		menu.codePlaceCaret = false
		if offset, ok := state.codeBlock.view.OffsetAt(menu.point); ok && offset >= 0 && offset <= len(menu.value) {
			menu.owner.MoveTo(utf8.RuneCountInString(menu.value[:offset]), false)
			menu.selection = menu.owner.Selection()
		}
	}
	state.renderedContext.captureCodeSelection(&state.codeBlock, canvas, theme)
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
	_, palette := state.look()
	theme.Metrics.FontSizeM = state.preferences.UISize(13)
	const rowHeight = float32(26)
	context := state.renderedContext
	aiCandidate := state.renderedContextCanAI(context)
	aiTrigger := renderedContextItems.At(renderedContextAI)
	aiItem := components.ContextMenuItem{ID: aiTrigger, Label: state.local("AI 助手", "AI Assistant"), Icon: renderedContextIcons[renderedContextAI], Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(aiTrigger)}
	format := state.renderedContextCanFormat(context)
	paragraph := state.renderedContextCanParagraph(context)
	paragraphCandidate := state.renderedContextParagraphCandidate(context)
	copyLabel := state.local("复制", "Copy")
	if _, row := context.target.In(renderedRows); row {
		copyLabel = state.local("复制块", "Copy block")
	} else if _, cell := context.target.In(renderedTableCells); cell {
		copyLabel = state.local("复制单元格", "Copy cell")
	}
	canCopy, canCut, canPaste := renderedContextActions(state, context.target)
	items := make([]components.ContextMenuItem, 0, 4)
	if canCopy || canCut || context.selection.Start != context.selection.End {
		cutItem := components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCut), Label: state.local("剪切", "Cut"), Icon: renderedContextIcons[renderedContextCut], Shortcut: shortcutLabel("X"), Disabled: !canCut}

		items = append(items,
			components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopy), Label: copyLabel, Icon: renderedContextIcons[renderedContextCopy], Shortcut: shortcutLabel("C"), Disabled: !canCopy},
			components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopyMarkdown), Label: state.local("复制 Markdown", "Copy Markdown"), Icon: renderedContextIcons[renderedContextCopyMarkdown], Disabled: !canCopy || context.markdown == ""},
			components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopyRichHTML), Label: state.local("复制为富文本 HTML", "Copy as Rich Text HTML"), Icon: renderedContextIcons[renderedContextCopyRichHTML], Disabled: !canCopy || context.markdown == ""},
			cutItem,
		)
	}
	items = append(items,
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextCopyPlain), Label: state.local("复制为纯文本", "Copy as Plain Text"), Icon: renderedContextIcons[renderedContextCopyPlain], Shortcut: state.preferences.Shortcuts.Label(keybindings.CopyPlain), Disabled: !canCopy && !canCopyPlain(state)},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextPaste), Label: state.local("粘贴", "Paste"), Icon: renderedContextIcons[renderedContextPaste], Shortcut: shortcutLabel("V"), Disabled: !canPaste},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextPasteMarkdown), Label: state.local("粘贴为 Markdown", "Paste as Markdown"), Icon: renderedContextIcons[renderedContextPasteMarkdown], Disabled: !canPaste},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextPastePlain), Label: state.local("粘贴纯文本", "Paste as Plain Text"), Icon: renderedContextIcons[renderedContextPastePlain], Shortcut: state.preferences.Shortcuts.Label(keybindings.PastePlain), Disabled: !canPaste || !canPasteClipboardPlain(state)},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextPasteSafe), Label: state.local("粘贴并保留安全格式", "Paste Keeping Safe Formatting"), Icon: renderedContextIcons[renderedContextPasteSafe], Disabled: !canPaste || !canPasteClipboardPlain(state)},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextPasteMatch), Label: state.local("粘贴并匹配正文排版", "Paste Matching Document Style"), Icon: renderedContextIcons[renderedContextPasteMatch], Disabled: !canPaste || !canPasteClipboardPlain(state)},
		components.ContextMenuItem{ID: renderedContextItems.At(renderedContextSelectAll), Label: state.local("全选", "Select All"), Icon: renderedContextIcons[renderedContextSelectAll], Shortcut: shortcutLabel("A")},
	)
	sentenceLabel := state.local("启用句级专注", "Enable Sentence Focus")
	if state.writing.sentence {
		sentenceLabel = state.local("关闭句级专注", "Disable Sentence Focus")
	}
	writingItems := []components.ContextMenuItem{
		{ID: renderedContextItems.At(renderedContextSentence), Label: sentenceLabel, Icon: renderedContextIcons[renderedContextSentence]},
		{ID: renderedContextItems.At(renderedContextProof), Label: state.local("定位下一处术语或标点问题", "Locate Next Terminology or Punctuation Issue"), Icon: renderedContextIcons[renderedContextProof]},
		{ID: renderedContextItems.At(renderedContextProofApply), Label: state.local("替换当前校对建议", "Apply Current Proofreading Suggestion"), Icon: renderedContextIcons[renderedContextProofApply], Disabled: state.writing.proof.id != context.documentID || state.writing.proof.source != context.source || state.session.Current().ReadOnly() || state.mode == readMode},
		{ID: renderedContextItems.At(renderedContextDictionary), Label: state.local("编辑本地术语词典", "Edit Local Terminology Dictionary"), Icon: renderedContextIcons[renderedContextDictionary]},
	}
	paragraphItem := components.ContextMenuItem{
		ID: renderedContextItems.At(renderedContextParagraph), Label: state.local("段落格式", "Paragraph format"), Icon: renderedContextIcons[renderedContextParagraph],
		Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(renderedContextItems.At(renderedContextParagraph)), Disabled: !paragraph,
	}

	tableCandidate := context.target == tableInputID
	tableEnabled := tableCandidate && state.renderedContextCanTable(context)
	tableItem := components.ContextMenuItem{
		ID: renderedContextItems.At(renderedContextTable), Label: state.local("表格操作", "Table operations"), Icon: renderedContextIcons[renderedContextTable],
		Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(renderedContextItems.At(renderedContextTable)), Disabled: !tableEnabled,
	}

	insertCandidate := state.renderedContextCanInsert(context)
	insertItem := components.ContextMenuItem{
		ID: renderedContextItems.At(renderedContextInsert), Label: state.local("插入", "Insert"), Icon: renderedContextIcons[renderedContextInsert],
		Kind: components.ContextMenuSubmenu, Expanded: context.submenu.IsOpen(renderedContextItems.At(renderedContextInsert)),
	}

	formatLabels := [...]string{
		state.local("加粗", "Bold"), state.local("斜体", "Italic"),
		state.local("行内代码", "Inline code"), state.local("链接", "Link"),
		state.local("清除格式", "Clear formatting"),
	}
	formatItems := make([]components.ContextMenuItem, 0, len(renderedContextFormats))
	for index, command := range renderedContextFormats {
		if !format && !context.safeInline[index] || format && !state.renderedContextCanFormatCommand(context, command) {
			continue
		}
		formatItems = append(formatItems, components.ContextMenuItem{
			ID: renderedContextItems.At(renderedContextBold + index), Label: formatLabels[index],
			Icon: renderedContextIcons[renderedContextBold+index], Shortcut: state.preferences.Shortcuts.Label(formatCommandAction(command)),
		})
	}
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)+4
	measure := func(item components.ContextMenuItem) {
		width = max(width, components.ContextMenuItemWidth(canvas, theme, prepareContextMenuItemKbd(canvas, item, palette)))
		height += components.ContextMenuItemHeight(theme, item, rowHeight)
	}
	var spellItems []components.ContextMenuItem
	if target := state.aux.spellMenuTarget; target.active {
		for i, sugg := range target.suggestions {
			spellItems = append(spellItems, components.ContextMenuItem{
				ID: renderedSpellItems.At(i), Label: sugg, Icon: icons.Check,
			})
		}
		spellItems = append(spellItems,
			components.ContextMenuItem{ID: renderedSpellLearnID, Label: state.local("加入词典", "Add to Dictionary"), Icon: icons.BookMarked},
			components.ContextMenuItem{ID: renderedSpellIgnoreID, Label: state.local("忽略此词", "Ignore Word"), Icon: icons.X},
		)
	}
	for _, item := range spellItems {
		measure(item)
	}
	if len(spellItems) > 0 {
		height += components.DropdownMenuSeparatorHeight
	}
	for _, item := range items {
		measure(item)
	}
	height += components.DropdownMenuSeparatorHeight
	for _, item := range writingItems {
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
	// Keep the open submenu anchored if the window shrinks past its row.
	if context.submenu.IsAnyOpen() {
		scroll := &state.renderedContext.rootScroll
		view := max(0, min(height, viewport.Height-2*components.DropdownMenuPadding)-2*components.DropdownMenuPadding)
		if view < scroll.View {
			scroll.MaxValue += scroll.View - view
			scroll.View = view
			scroll.Reveal(context.submenu.Trigger())
		}
	}
	menu := components.BeginContextMenu(canvas, theme, ui.Rect{
		X: context.point.X, Y: context.point.Y, Width: width, Height: height,
	}, components.ContextMenuOptions{
		Layer: layerRenderedContext, Scope: renderedContextScope, DismissID: renderedContextDismissID,
		Viewport: viewport, RowHeight: rowHeight, Scroll: &state.renderedContext.rootScroll,
	})
	state.renderedContext.rootRect = menu.Bounds()
	state.renderedContext.paragraphTrigger = ui.Rect{}
	state.renderedContext.paragraphRect = ui.Rect{}
	state.renderedContext.tableTrigger = ui.Rect{}
	state.renderedContext.tableRect = ui.Rect{}
	state.renderedContext.insertTrigger = ui.Rect{}
	state.renderedContext.insertRect = ui.Rect{}
	var slots []menuKbdSlot
	if len(spellItems) > 0 {
		for _, item := range spellItems {
			addContextMenuItemWithKbd(&menu, canvas, item, palette, &slots)
		}
		menu.AddSeparator()
	}
	for _, item := range items {
		addContextMenuItemWithKbd(&menu, canvas, item, palette, &slots)
	}
	menu.AddSeparator()
	for _, item := range writingItems {
		addContextMenuItemWithKbd(&menu, canvas, item, palette, &slots)
	}
	if insertCandidate {
		menu.AddSeparator()
		state.renderedContext.insertTrigger = addContextMenuItemWithKbd(&menu, canvas, insertItem, palette, &slots)
	}
	if paragraphCandidate {
		if !insertCandidate {
			menu.AddSeparator()
		}
		state.renderedContext.paragraphTrigger = addContextMenuItemWithKbd(&menu, canvas, paragraphItem, palette, &slots)
	}
	if tableCandidate {
		menu.AddSeparator()
		state.renderedContext.tableTrigger = addContextMenuItemWithKbd(&menu, canvas, tableItem, palette, &slots)
	}
	if len(formatItems) > 0 {
		menu.AddSeparator()
		for _, item := range formatItems {
			addContextMenuItemWithKbd(&menu, canvas, item, palette, &slots)
		}
	}
	state.renderedContext.aiTrigger, state.renderedContext.aiRect = ui.Rect{}, ui.Rect{}
	if aiCandidate {
		menu.AddSeparator()
		state.renderedContext.aiTrigger = addContextMenuItemWithKbd(&menu, canvas, aiItem, palette, &slots)
	}
	menu.AddContent(4)
	menu.BeginContent()
	paintMenuKbdSlots(canvas, slots, palette)
	menu.EndContent()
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
	if !state.ai.aiEnabled() {
		return false
	}
	_, _, ok := state.aiCtrl().aiContextRange(menu)
	return ok
}

func (state *model) performContextAI(menu renderedContextMenu, index int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: menu.target}
	if !state.renderedContextMatches(menu) || !state.renderedContextCanAI(menu) {
		return result
	}
	start, end, ok := state.aiCtrl().aiContextRange(menu)
	if !ok {
		return result
	}
	state.closeRenderedContextMenu()
	state.aiCtrl().runAIContextAction(menu.target, start, end, index)
	if state.aiCtrl().visibleAIBar() != nil {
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
		Layer: layerContextSubmenu, Scope: renderedContextScope, Viewport: viewport, Scroll: &context.aiScroll, Submenu: true, RowHeight: rowHeight,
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
	_, palette := state.look()
	menu := &state.renderedContext
	const rowHeight = float32(26)
	width, height := float32(196), 2*float32(components.DropdownMenuPadding)+2*float32(components.DropdownMenuSeparatorHeight)+4
	var items [len(renderedContextInsertEntries)]components.ContextMenuItem
	for index, entry := range renderedContextInsertEntries {
		item := components.ContextMenuItem{
			ID:       renderedContextInsertItems.At(index),
			Label:    state.local(entry.zh, entry.en),
			Icon:     entry.icon,
			Shortcut: state.preferences.Shortcuts.Label(formatCommandAction(entry.command)),
		}
		items[index] = item
		width = max(width, components.ContextMenuItemWidth(canvas, theme, prepareContextMenuItemKbd(canvas, item, palette)))
		height += components.ContextMenuItemHeight(theme, item, rowHeight)
	}
	menu.insertRect = components.SubmenuPlacement(menu.insertTrigger, gfx.Size{Width: width, Height: height}, viewport)
	child := components.BeginContextMenu(canvas, theme, menu.insertRect, components.ContextMenuOptions{
		Layer: layerContextSubmenu, Scope: renderedContextScope, Viewport: viewport, Scroll: &menu.insertScroll,
		Submenu: true, RowHeight: rowHeight,
	})
	menu.insertRect = child.Bounds()
	var slots []menuKbdSlot
	for index, item := range items {
		if index == 4 || index == 7 {
			child.AddSeparator()
		}
		addContextMenuItemWithKbd(&child, canvas, item, palette, &slots)
	}
	child.AddContent(4)
	child.BeginContent()
	paintMenuKbdSlots(canvas, slots, palette)
	child.EndContent()
	child.End()
}

func (state *model) renderedContextParagraphCandidate(menu renderedContextMenu) bool {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if menu.target == richInputID && state.rich.active && state.rich.documentID == current.ID &&
		state.rich.virtual && !state.rich.virtualBlock.literal && state.rich.input != nil {
		return true
	}
	_, ok := contextBlockCommandSelection(state, menu)
	return ok
}

func (state *model) renderedContextCanTable(menu renderedContextMenu) bool {
	current := state.session.Current()
	return menu.target == tableInputID && state.renderedContextMatches(menu) && current != nil && !current.ReadOnly() &&
		state.table.structured && activeTableRowVisible(state) && state.pendingFormatCompositionFocus().IsZero()
}

func (state *model) performRenderedContextTable(menu renderedContextMenu, index int) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: tableInputID}
	if index < 0 || index > int(markdownedit.TableAppendAvgRow) || !state.renderedContextCanTable(menu) {
		return result
	}
	return applyTableAction(state, markdownedit.TableAction(index), false)
}

func (state *model) paintRenderedTableSubmenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	_, palette := state.look()
	menu := &state.renderedContext
	const rowHeight = float32(26)
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)+4*float32(components.DropdownMenuSeparatorHeight)+4
	tableSubActions := []markdownedit.TableAction{
		markdownedit.RowAbove, markdownedit.RowBelow, markdownedit.RowDelete,
		markdownedit.ColumnLeft, markdownedit.ColumnRight, markdownedit.ColumnDelete,
		markdownedit.AlignLeft, markdownedit.AlignCenter, markdownedit.AlignRight,
		markdownedit.TableDelete,
		markdownedit.RowDuplicate, markdownedit.RowMoveUp, markdownedit.RowMoveDown,
		markdownedit.ColumnSortAsc, markdownedit.ColumnSortDesc, markdownedit.TableAppendSumRow, markdownedit.TableAppendAvgRow,
		markdownedit.TableFormat,
	}
	items := make([]components.ContextMenuItem, 0, len(tableSubActions))
	for _, action := range tableSubActions {
		item := components.ContextMenuItem{
			ID: renderedContextTableItems.At(int(action)), Label: tableActionLabel(state.effectiveLocale(), action),
			Hint: tableActionHint(state.effectiveLocale(), &state.preferences.Shortcuts, action), Shortcut: tableActionShortcut(&state.preferences.Shortcuts, action),
		}
		switch action {
		case markdownedit.AlignLeft, markdownedit.AlignCenter, markdownedit.AlignRight:
			item.Kind = components.ContextMenuRadio
			item.Selected = state.table.textAlignment == gfx.Alignment(action-markdownedit.AlignLeft)
		case markdownedit.RowDelete, markdownedit.ColumnDelete, markdownedit.TableDelete:
			item.Variant = components.ContextMenuItemDestructive
		}
		items = append(items, item)
		width = max(width, components.ContextMenuItemWidth(canvas, theme, prepareContextMenuItemKbd(canvas, item, palette)))
		height += components.ContextMenuItemHeight(theme, item, rowHeight)
	}
	menu.tableRect = components.SubmenuPlacement(menu.tableTrigger, gfx.Size{Width: width, Height: height}, viewport)
	child := components.BeginContextMenu(canvas, theme, menu.tableRect, components.ContextMenuOptions{
		Layer: layerContextSubmenu, Scope: renderedContextScope, Viewport: viewport, Scroll: &menu.tableScroll,
		Submenu: true, RowHeight: rowHeight,
	})
	menu.tableRect = child.Bounds()
	var slots []menuKbdSlot
	for index, item := range items {
		if index == 3 || index == 6 || index == 9 || index == 10 {
			child.AddSeparator()
		}
		addContextMenuItemWithKbd(&child, canvas, item, palette, &slots)
	}
	child.AddContent(4)
	child.BeginContent()
	paintMenuKbdSlots(canvas, slots, palette)
	child.EndContent()
	child.End()
}

func (state *model) paintRenderedParagraphSubmenu(canvas *gfx.Canvas, theme ui.Theme, viewport ui.Rect) {
	_, palette := state.look()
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
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)+components.DropdownMenuSeparatorHeight+4
	var items [len(renderedContextParagraphFormats)]components.ContextMenuItem
	for index, label := range labels {
		if index >= 1 && index <= 6 {
			label += fmt.Sprintf(" H%d", index)
		}
		command := renderedContextParagraphFormats[index]
		items[index] = components.ContextMenuItem{
			ID: renderedContextParagraphItems.At(index), Label: label, Kind: components.ContextMenuRadio,
			Selected: current == command, Shortcut: state.preferences.Shortcuts.Label(formatCommandAction(command)),
		}
		if command == cmdHeadingCenter {
			items[index].Kind = components.ContextMenuCheckbox
			items[index].Disabled = state.rich.block.Kind != markdownedit.Heading
			context := state.formatContext()
			if context.blockFound && context.block.Kind == markdownedit.Heading {
				_, _, items[index].Selected = markdownsyntax.CenterHeadingMarkerRange([]byte(context.source), context.start, context.end)
			}
		}
		width = max(width, components.ContextMenuItemWidth(canvas, theme, prepareContextMenuItemKbd(canvas, items[index], palette)))
		height += components.ContextMenuItemHeight(theme, items[index], rowHeight)
	}
	menu.paragraphRect = components.SubmenuPlacement(menu.paragraphTrigger, gfx.Size{Width: width, Height: height}, viewport)
	child := components.BeginContextMenu(canvas, theme, menu.paragraphRect, components.ContextMenuOptions{
		Layer: layerContextSubmenu, Scope: renderedContextScope, Viewport: viewport, Scroll: &menu.paragraphScroll,
		Submenu: true, RowHeight: rowHeight,
	})
	menu.paragraphRect = child.Bounds()
	var slots []menuKbdSlot
	for index, item := range items {
		if index == 7 || index == 11 {
			child.AddSeparator()
		}
		addContextMenuItemWithKbd(&child, canvas, item, palette, &slots)
	}
	child.AddContent(4)
	child.BeginContent()
	paintMenuKbdSlots(canvas, slots, palette)
	child.EndContent()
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
	if menu.target == richInputID && state.rich.active && state.rich.virtual && !state.rich.virtualBlock.literal {
		return true
	}
	sel, ok := contextBlockCommandSelection(state, menu)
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
		sel, ok := contextBlockCommandSelection(state, context)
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
		return applyMarkdownCommandWithSelection(state, sel, command.SetBlockKind([]byte(state.session.Current().Text()), sel, kind, level, state.session.Current().Newline()), false)
	}

	return result
}

func (state *model) renderedContextCanFormat(menu renderedContextMenu) bool {
	current := state.session.Current()
	return menu.target == richInputID && menu.owner != nil && current != nil && !current.ReadOnly() &&
		state.rich.active && state.rich.documentID == current.ID && state.rich.block.Kind == markdownedit.Paragraph &&
		state.rich.block.Editable && !state.rich.virtual && !state.rich.virtualBlock.literal &&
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
