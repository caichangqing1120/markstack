package main

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
)

var (
	paragraphMenuID        = controlTree.ID(page, "paragraph-menu")
	formatMenuID           = controlTree.ID(page, "format-menu")
	viewMenuID             = controlTree.ID(page, "view-menu")
	themeMenuID            = controlTree.ID(page, "theme-menu")
	helpMenuID             = controlTree.ID(page, "help-menu")
	markdownMenuScope      = controlTree.ID(page, "markdown-menu-scope")
	markdownMenuBackdropID = controlTree.ID(page, "markdown-menu-backdrop")
	paragraphItems         = controlTree.Sub(page, controlTree.Name("paragraph-menu-item"))
	inlineFormatItems      = controlTree.Sub(page, controlTree.Name("format-menu-item"))
	viewMenuItems          = controlTree.Sub(page, controlTree.Name("view-menu-item"))
	themeMenuItems         = controlTree.Sub(page, controlTree.Name("theme-menu-item"))
	helpMenuItems          = controlTree.Sub(page, controlTree.Name("help-menu-item"))
	calloutItems           = controlTree.Sub(page, controlTree.Name("callout-item"))
	diagramItems           = controlTree.Sub(page, controlTree.Name("diagram-item"))
	tableGridCells         = controlTree.Sub(page, controlTree.Name("table-grid-cell"))
	tableMenuItems         = controlTree.Sub(page, controlTree.Name("table-menu-item"))
)

type markdownMenu struct {
	trigger   gfx.ID
	anchor    ui.Rect
	previous  gfx.ID
	scroll    components.MenuScroll
	gridIndex int
}

type markdownMenuItem struct {
	option components.DropdownMenuItem
	action func()
}

func (item markdownMenuItem) checked(active bool) markdownMenuItem {
	item.option.Kind = components.DropdownMenuCheckbox
	item.option.Checked = active
	return item
}

func (state *model) paintTopMenuTriggers(canvas *gfx.Canvas, palette colors, next func(float32) ui.Rect, widths [5]float32) {
	menuSize := palette.textSize(12)
	for i, trigger := range []struct {
		id     gfx.ID
		zh, en string
		icon   gfx.Icon
	}{
		{paragraphMenuID, "段落", "Paragraph", icons.Pilcrow},
		{formatMenuID, "格式", "Format", icons.Type},
		{viewMenuID, "显示", "View", icons.Columns2},
		{themeMenuID, "主题", "Themes", icons.Sun},
		{helpMenuID, "帮助", "Help", icons.Info},
	} {
		width := widths[i]
		bounds := next(width)
		label := state.local(trigger.zh, trigger.en)
		active := state.chrome.formatMenu.trigger == trigger.id
		if width < canvas.TextWidthWeight(label, menuSize, gfx.WeightMedium)+4 {
			iconButton(canvas, trigger.id, trigger.icon, "", label, bounds, active, false, palette, func() {
				id, anchor := trigger.id, bounds
				canvas.AfterPaint(func() { state.toggleMarkdownMenu(id, anchor) })
			})
			continue
		}
		ink := palette.inkSecondary
		if active {
			canvas.Rounded(bounds, radiusSM, palette.selected)
			ink = palette.accent
		} else if canvas.Pressed() == trigger.id {
			canvas.Rounded(bounds, radiusSM, palette.pressed)
			ink = palette.ink
		} else if canvas.Hovered() == trigger.id {
			canvas.Rounded(bounds, radiusSM, palette.hover)
			ink = palette.ink
		}
		canvas.LabelCenter(ellipsizeWeight(canvas, label, width-4, menuSize, gfx.WeightMedium), bounds, gfx.TextStyle{Size: menuSize, Weight: gfx.WeightMedium, Color: ink})
		if canvas.FocusVisible() == trigger.id {
			canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.HitWithOptions(trigger.id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Selected: active})
		if canvas.Clicked(trigger.id) {
			id, anchor := trigger.id, bounds
			canvas.AfterPaint(func() { state.toggleMarkdownMenu(id, anchor) })
		}
	}
}

func (state *model) toggleMarkdownMenu(trigger gfx.ID, anchor ui.Rect) {
	if state.refuseComposingFormat() {
		return
	}
	if state.chrome.formatMenu.trigger == trigger {
		state.dismissMarkdownMenu()
		return
	}
	state.chrome.fileMenuOpen, state.chrome.headingMenuOpen = false, false
	if state.chrome.linkOpen {
		state.dismissLinkEditor()
	}
	state.slash = slashMenu{}
	state.chrome.formatMenu = markdownMenu{trigger: trigger, anchor: anchor, previous: state.formatFocus()}
	state.invalidator.Invalidate()
}

func (state *model) dismissMarkdownMenu() gfx.ID {
	focus := state.chrome.formatMenu.previous
	if focus.IsZero() {
		focus = state.chrome.formatMenu.trigger
	}
	state.chrome.formatMenu = markdownMenu{}
	state.focusRequest = focus
	state.invalidator.Invalidate()
	return focus
}

func (state *model) onMarkdownMenuKey(event gfx.KeyEvent) gfx.EventResult {
	if state.chrome.formatMenu.trigger.IsZero() || event.Release || !state.pendingFormatCompositionFocus().IsZero() {
		return gfx.EventResult{}
	}
	if result := state.topMenuShortcut(event, state.chrome.formatMenu.previous); result.Handled {
		return result
	}
	if event.Key == gfx.KeyEscape {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.dismissMarkdownMenu()}
	}
	if event.Modifiers&^gfx.ModifierShift != 0 {
		return gfx.EventResult{Handled: true}
	}
	if state.chrome.formatMenu.trigger == formatTableTriggerID {
		index := state.chrome.formatMenu.gridIndex
		row, column := index/6, index%6
		switch event.Key {
		case gfx.KeyUp:
			row = max(0, row-1)
		case gfx.KeyDown:
			row = min(5, row+1)
		case gfx.KeyLeft:
			column = max(0, column-1)
		case gfx.KeyRight:
			column = min(5, column+1)
		default:
			return gfx.EventResult{}
		}
		state.chrome.formatMenu.gridIndex = row*6 + column
		return gfx.EventResult{Handled: true, Repaint: true, Focus: tableGridCells.At(state.chrome.formatMenu.gridIndex)}
	}
	if target, handled := state.chrome.formatMenu.scroll.Navigate(event.Key, event.Target, true); handled {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: target}
	}
	return gfx.EventResult{}
}

func (state *model) formatMenuItem(id gfx.ID, zh, en string, command formatCommand) markdownMenuItem {
	key := state.keybindingLabel(formatCommandAction(command))
	return markdownMenuItem{components.DropdownMenuItem{ID: id, Label: state.local(zh, en), Shortcut: key, Disabled: !state.canFormatMarkdown()}, func() { state.runFormat(command) }}
}

func (state *model) headingMenuItems(legacy bool) []markdownMenuItem {
	var items []markdownMenuItem
	level := state.currentFormatHeading()
	for index, label := range []string{"正文", "一级标题", "二级标题", "三级标题", "四级标题", "五级标题", "六级标题"} {
		id := paragraphItems.At(index)
		if legacy {
			id = headingLevels.At(index)
		}
		en := "Paragraph"
		if index > 0 {
			label += fmt.Sprintf(" H%d", index)
			en = fmt.Sprintf("Heading %d", index)
		}
		items = append(items, state.formatMenuItem(id, label, en, cmdParagraph+formatCommand(index)).checked(level == index))
	}
	items = append(items, state.formatMenuItem(paragraphItems.At(7), "提升标题级别", "Promote heading", cmdPromote), state.formatMenuItem(paragraphItems.At(8), "降低标题级别", "Demote heading", cmdDemote))
	centered := false
	center := state.formatMenuItem(paragraphItems.At(30), "标题居中", "Center heading", cmdHeadingCenter)
	center.option.Disabled = true
	if state.canFormatMarkdown() && state.mode == renderedMode {
		context := state.formatContext()
		if context.blockFound && context.block.Kind == markdownedit.Heading {
			center.option.Disabled = false
			_, _, centered = markdownsyntax.CenterHeadingMarkerRange([]byte(context.source), context.start, context.end)
		}
	}
	return append(items, markdownMenuItem{}, center.checked(centered))
}

func (state *model) calloutMenuItems() []markdownMenuItem {
	var items []markdownMenuItem
	for index, zh := range []string{"提示", "技巧", "重要", "警告", "注意"} {
		name := formatCallouts[index]
		items = append(items, state.formatMenuItem(calloutItems.At(index), zh+" [!"+name+"]", "Callout [!"+name+"]", cmdNote+formatCommand(index)))
	}
	return items
}

func (state *model) legacyHeadingItems() []markdownMenuItem {
	items := append(state.headingMenuItems(true), markdownMenuItem{})
	for index, item := range []struct {
		zh, en  string
		command formatCommand
	}{{"引用", "Block quote", cmdQuote}, {"无序列表", "Bullet list", cmdBullet}, {"有序列表", "Ordered list", cmdOrdered}, {"任务列表", "Task list", cmdTask}, {"代码块", "Code block", cmdCodeBlock}, {"插入表格", "Insert table", cmdLegacyTable}} {
		items = append(items, state.formatMenuItem(blockFormats.At(index), item.zh, item.en, item.command))
	}
	return items
}

func (state *model) paragraphMenuItems() []markdownMenuItem {
	items := append(state.headingMenuItems(false), markdownMenuItem{}, state.formatMenuItem(paragraphItems.At(9), "插入表格 (3×3)", "Insert table (3×3)", cmdTable))
	var context formatContext
	if state.canFormatMarkdown() {
		context = state.formatContext()
	}
	_, _, canEdit := state.formatTableCell(context)
	for index, option := range []struct {
		zh, en string
		action markdownedit.TableAction
	}{
		{"在上方插入表格行", "Insert table row above", markdownedit.RowAbove}, {"在下方插入表格行", "Insert table row below", markdownedit.RowBelow},
		{"在左侧插入表格列", "Insert table column left", markdownedit.ColumnLeft}, {"在右侧插入表格列", "Insert table column right", markdownedit.ColumnRight},
		{"删除当前表格行", "Delete table row", markdownedit.RowDelete}, {"删除当前表格列", "Delete table column", markdownedit.ColumnDelete},
		{"表格列左对齐", "Align table column left", markdownedit.AlignLeft}, {"表格列居中", "Center table column", markdownedit.AlignCenter},
		{"表格列右对齐", "Align table column right", markdownedit.AlignRight}, {"删除整张表格", "Delete table", markdownedit.TableDelete},
		{"格式化整张表格", "Format table", markdownedit.TableFormat},
		{"按当前列升序排序", "Sort column ascending", markdownedit.ColumnSortAsc},
		{"按当前列降序排序", "Sort column descending", markdownedit.ColumnSortDesc},
		{"插入数值合计行 (SUM)", "Append SUM summary row", markdownedit.TableAppendSumRow},
		{"插入数值均值行 (AVG)", "Append AVG summary row", markdownedit.TableAppendAvgRow},
	} {
		shortcut := ""
		if option.action <= markdownedit.TableDelete {
			shortcut = state.keybindingLabel(keybindings.TableRowAbove + keybindings.Action(option.action))
		}
		items = append(items, markdownMenuItem{components.DropdownMenuItem{ID: tableMenuItems.At(index), Label: state.local(option.zh, option.en), Shortcut: shortcut, Disabled: !canEdit}, func() { state.runFormatTableAction(option.action) }})
	}
	items = append(items, markdownMenuItem{},
		state.formatMenuItem(paragraphItems.At(10), "公式块", "Math block", cmdMathBlock),
		state.formatMenuItem(paragraphItems.At(11), "代码块", "Code block", cmdCodeBlock),
		state.formatMenuItem(paragraphItems.At(31), "Mermaid 流程图", "Mermaid Flowchart", cmdFlowchart),
		state.formatMenuItem(paragraphItems.At(32), "Mermaid 时序图", "Mermaid Sequence Diagram", cmdSequence),
	)
	items = append(items, state.calloutMenuItems()...)
	items = append(items, markdownMenuItem{})
	for index, option := range []struct {
		zh, en  string
		command formatCommand
	}{
		{"引用", "Block quote", cmdQuote}, {"有序列表", "Ordered list", cmdOrdered},
		{"无序列表", "Bullet list", cmdBullet}, {"任务列表", "Task list", cmdTask},
		{"切换任务完成状态", "Toggle completed task", cmdToggleTask}, {"增加列表缩进", "Indent list", cmdIndent}, {"减少列表缩进", "Outdent list", cmdOutdent},
		{}, {"在上方插入段落", "Insert paragraph above", cmdAbove}, {"在下方插入段落", "Insert paragraph below", cmdBelow},
		{"水平分割线", "Horizontal rule", cmdRule}, {"内容目录 [TOC]", "Table of contents [TOC]", cmdTOC},
		{"YAML Front Matter", "YAML Front Matter", cmdFrontMatter}, {"插入脚注 [^1]", "Insert footnote [^1]", cmdFootnote},
	} {
		if option.zh == "" {
			items = append(items, markdownMenuItem{})
			continue
		}
		item := state.formatMenuItem(paragraphItems.At(12+index), option.zh, option.en, option.command)
		if option.command == cmdToggleTask {
			item.option.Disabled = !context.block.Task
		} else if option.command == cmdIndent || option.command == cmdOutdent {
			item.option.Disabled = context.block.List == nil
		}
		items = append(items, item)
	}
	quickInsert := markdownMenuItem{
		option: components.DropdownMenuItem{
			ID:       paragraphItems.At(33),
			Label:    state.local("快速插入菜单…", "Quick Insert Menu…"),
			Shortcut: state.keybindingLabel(keybindings.SlashOpen),
			Disabled: !state.canFormatMarkdown() || state.mode != renderedMode,
		},
		action: func() { state.startSlashMenu(true) },
	}
	return append(items, markdownMenuItem{}, quickInsert)
}

func (state *model) inlineFormatMenuItems() []markdownMenuItem {
	var items []markdownMenuItem
	for index, option := range []struct {
		zh, en  string
		command formatCommand
	}{
		{"加粗", "Bold", cmdBold}, {"斜体", "Italic", cmdItalic}, {"下划线", "Underline", cmdUnderline},
		{"删除线", "Strikethrough", cmdStrike}, {"行内代码", "Inline code", cmdInlineCode}, {"行内公式 ($…$)", "Inline math ($…$)", cmdInlineMath},
		{"高亮 (==…==)", "Highlight (==…==)", cmdHighlight}, {"上标", "Superscript", cmdSuperscript}, {"下标", "Subscript", cmdSubscript},
		{"超链接", "Link", cmdLink}, {"插入图片…", "Insert image…", cmdImage}, {}, {"清除格式", "Clear formatting", cmdClear},
	} {
		if option.zh == "" {
			items = append(items,
				markdownMenuItem{
					option: components.DropdownMenuItem{
						ID:       inlineFormatItems.At(13),
						Label:    state.local("粘贴为 Markdown", "Paste as Markdown"),
						Disabled: !state.canFormatMarkdown(),
					},
					action: func() { _ = state.pasteClipboardAsMarkdown() },
				},
				markdownMenuItem{},
			)
		} else {
			items = append(items, state.formatMenuItem(inlineFormatItems.At(index), option.zh, option.en, option.command))
		}
	}
	return items
}

func (state *model) viewMenuOptions() []markdownMenuItem {
	item := func(index int, zh, en, key string, action func()) markdownMenuItem {
		return markdownMenuItem{components.DropdownMenuItem{ID: viewMenuItems.At(index), Label: state.local(zh, en), Shortcut: key}, action}
	}
	var items []markdownMenuItem
	for index, option := range []struct {
		mode   viewMode
		zh, en string
	}{{renderedMode, "排版模式", "Rendered mode"}, {splitMode, "分栏模式", "Split mode"}, {editMode, "源码模式", "Source mode"}, {readMode, "阅读模式", "Read mode"}} {
		shortcut := keybindings.None
		switch option.mode {
		case renderedMode:
			shortcut = keybindings.ViewRendered
		case splitMode:
			shortcut = keybindings.ViewSplit
		case editMode:
			shortcut = keybindings.ViewSource
		case readMode:
			shortcut = keybindings.ViewRead
		}
		entry := item(index, option.zh, option.en, state.keybindingLabel(shortcut), func() { state.setViewMode(option.mode) }).checked(state.mode == option.mode)
		entry.option.Disabled = !state.canUseViewMode(option.mode)
		items = append(items, entry)
	}
	canFormat := state.canFormatMarkdown()
	items = append(items, markdownMenuItem{},
		item(4, "显示侧边栏", "Show sidebar", state.keybindingLabel(keybindings.ViewSidebar), func() { state.sidebar = !state.sidebar }).checked(state.sidebar),
		item(5, "显示格式工具栏", "Show formatting toolbar", "", func() {
			state.changeFormatPreference(func(next *session.Preferences) { next.HideFormatBar = !next.HideFormatBar })
		}).checked(!state.preferences.HideFormatBar),
		item(6, "显示大纲与反向链接", "Show outline and backlinks", state.keybindingLabel(keybindings.ViewOutline), state.toggleOutlinePane).checked(state.outline && !state.aiChat.selected),
		item(14, "灵感速记窗…", "Quick Capture…", "", state.openQuickCaptureModal),
		item(12, "AI 快捷写作", "AI quick writing", state.keybindingLabel(keybindings.AIQuickPrompt), state.openAIQuickPrompt),
		item(13, "AI 助手面板", "AI assistant panel", state.keybindingLabel(keybindings.ViewAIChat), state.toggleAIChatPanel).checked(state.outline && state.aiChat.selected),
	)
	if state.labEnabled(labGraph) {
		items = append(items, item(15, "全库知识图谱…", "Knowledge Graph…", "", state.openVaultGraphModal))
	}
	if state.labEnabled(labGhostText) {
		items = append(items, item(16, "AI 行内幽灵续写", "Inline AI Ghost Completion", "", func() {
			state.changeFormatPreference(func(next *session.Preferences) {
				next.Labs.GhostText = false
				next.AIGhostText = false
			})
			state.clearAIGhost()
		}).checked(true))
	}
	slideItem := item(18, "演示放映模式", "Slide Presentation Mode", "", state.startPresentation)
	slideItem.option.Disabled = !state.canUseViewMode(readMode)
	extractItem := item(21, "将当前章节拆分为独立笔记", "Extract Section to Note", "", state.extractCurrentSectionToNote)
	extractItem.option.Disabled = !canFormat
	lintItem := item(22, "中英排版精修检查", "Check CJK/Latin Typography", "", state.runLocalTypographyLint)
	lintItem.option.Disabled = !canFormat
	backItem := item(27, "返回上一位置", "Navigate Back", "", func() { state.navigateBack() })
	backItem.option.Disabled = !state.navHistory.canNavigateBack()
	fwdItem := item(28, "前进下一位置", "Navigate Forward", "", func() { state.navigateForward() })
	fwdItem.option.Disabled = !state.navHistory.canNavigateForward()
	return append(items, markdownMenuItem{},
		item(7, "打字机模式", "Typewriter mode", state.keybindingLabel(keybindings.WritingTypewriter), func() { state.toggleWritingMode(true) }).checked(state.preferences.TypewriterMode),
		item(8, "专注模式", "Focus mode", state.keybindingLabel(keybindings.WritingFocus), func() { state.toggleWritingMode(false) }).checked(state.preferences.FocusMode),
		item(17, "沉浸写作", "Distraction-Free Mode", "", state.toggleZen).checked(state.zen.active),
		slideItem,
		item(19, "固定当前文档到对照栏", "Pin Document to Reference Split", "", state.pinCurrentToReferencePane),
		item(20, "在独立新窗口打开当前文档", "Open Active Note in New Window", "", state.openActiveTabInNewWindow),
		extractItem,
		lintItem,
		markdownMenuItem{},
		item(23, "命令面板…", "Command Palette…", state.keybindingLabel(keybindings.PaletteCommands), func() { state.openPalette(false, gfx.ID{}) }),
		item(24, "快速打开文件…", "Quick Open File…", state.keybindingLabel(keybindings.PaletteFiles), func() { state.openPalette(true, gfx.ID{}) }),
		item(25, "文内查找…", "Find in Document…", state.keybindingLabel(keybindings.SearchDocument), state.openDocumentFind),
		item(26, "工作区全文搜索…", "Search Workspace…", state.keybindingLabel(keybindings.SearchWorkspace), state.openWorkspaceSearch),
		markdownMenuItem{},
		backItem,
		fwdItem,
		markdownMenuItem{},
		item(9, "增大字号", "Increase font size", state.keybindingLabel(keybindings.FontIncrease), func() { state.zoomFont(2) }),
		item(10, "减小字号", "Decrease font size", state.keybindingLabel(keybindings.FontDecrease), func() { state.zoomFont(-2) }),
		item(11, "重置默认字号", "Reset font size", state.keybindingLabel(keybindings.FontReset), func() { state.zoomFont(0) }),
	)
}

func (state *model) changeFormatPreference(update func(*session.Preferences)) {
	next := state.preferences
	update(&next)
	state.changeSettings(next)
}

func (state *model) themeMenuOptions() []markdownMenuItem {
	makeItem := func(index int, zh, en string, active bool, update func(*session.Preferences)) markdownMenuItem {
		return (markdownMenuItem{components.DropdownMenuItem{ID: themeMenuItems.At(index), Label: state.local(zh, en)}, func() { state.changeFormatPreference(update) }}).checked(active)
	}
	items := []markdownMenuItem{
		makeItem(0, "浅色外观", "Light appearance", !state.dark, func(next *session.Preferences) { next.Dark = false }),
		makeItem(1, "深色外观", "Dark appearance", state.dark, func(next *session.Preferences) { next.Dark = true }), {},
	}
	for index, theme := range []struct{ key, zh, en string }{
		{"standard", "标准", "Standard"}, {"soft", "柔和", "Soft"}, {"github", "GitHub", "GitHub"},
		{"parchment", "羊皮纸", "Parchment"}, {"academic", "典雅", "Academic"}, {"nord", "Nord", "Nord"},
	} {
		items = append(items, makeItem(index+2, theme.zh, theme.en, state.preferences.ReadingTheme == theme.key, func(next *session.Preferences) { next.ReadingTheme = theme.key }))
	}
	if custom := state.workspaceCustomThemes(); len(custom) > 0 {
		items = append(items, markdownMenuItem{})
		for index, ct := range custom {
			ctKey := ct.Key
			items = append(items, makeItem(index+8, ct.Name, ct.Name, state.preferences.ReadingTheme == ctKey, func(next *session.Preferences) { next.ReadingTheme = ctKey }))
		}
	}
	return items
}

func helpMenuOptions(state *model) []markdownMenuItem {
	local := state.local
	return []markdownMenuItem{
		{option: components.DropdownMenuItem{ID: helpMenuItems.At(0), Label: local("打开欢迎指南", "Open Welcome Guide"), Icon: icons.Info}, action: state.openWelcomeGuide},
		{},
		{option: components.DropdownMenuItem{ID: helpMenuItems.At(1), Label: local("反馈问题…", "Send Feedback…"), Icon: icons.ExternalLink}, action: func() { openFeedbackIssuePage(state) }},
		{option: components.DropdownMenuItem{ID: helpMenuItems.At(2), Label: local("导出本地诊断报告…", "Export Diagnostic Report…"), Icon: icons.FileDown}, action: func() { exportDiagnosticReport(state) }},
		{},
		{option: components.DropdownMenuItem{ID: helpMenuItems.At(3), Label: local("检查更新…", "Check for Updates…"), Icon: icons.RefreshCw}, action: func() { state.openSettingsSection(settingsAbout) }},
	}
}

func (state *model) paintMarkdownMenu(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	popup := &state.chrome.formatMenu
	var items []markdownMenuItem
	switch popup.trigger {
	case paragraphMenuID:
		items = state.paragraphMenuItems()
	case formatMenuID:
		items = state.inlineFormatMenuItems()
	case viewMenuID:
		items = state.viewMenuOptions()
	case themeMenuID:
		items = state.themeMenuOptions()
	case helpMenuID:
		items = helpMenuOptions(state)
	case formatHeadingTriggerID:
		items = state.legacyHeadingItems()
	case formatMoreInlineID:
		items = state.moreInlineMenuItems()
	case formatInsertMenuID:
		state.paintInsertPopover(canvas, palette, viewport)
		return
	case formatCalloutTriggerID:
		items = state.calloutMenuItems()
	case formatDiagramTriggerID:
		items = []markdownMenuItem{
			state.formatMenuItem(diagramItems.At(0), "流程图 Flowchart", "Flowchart", cmdFlowchart),
			state.formatMenuItem(diagramItems.At(1), "时序图 Sequence", "Sequence diagram", cmdSequence),
			state.formatMenuItem(diagramItems.At(2), "状态图 State", "State diagram", cmdStateDiagram),
			state.formatMenuItem(diagramItems.At(3), "类图 Class", "Class diagram", cmdClassDiagram),
			state.formatMenuItem(diagramItems.At(4), "实体关系 ER 图", "ER diagram", cmdERDiagram),
			state.formatMenuItem(diagramItems.At(5), "饼图 Pie", "Pie chart", cmdPieChart),
		}
	case formatTableTriggerID:
		state.paintFormatTableGrid(canvas, palette, viewport)
		return
	default:
		return
	}
	const rowHeight = 25
	theme.Metrics.FontSizeM = state.uiSize(13)
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)
	for _, item := range items {
		if item.action == nil {
			height += components.DropdownMenuSeparatorHeight
		} else {
			height += rowHeight
			width = max(width, components.DropdownMenuItemWidth(canvas, theme, item.option))
		}
	}
	anchor := popup.anchor
	y := anchor.Y + anchor.Height + 3
	switch popup.trigger {
	case paragraphMenuID, formatMenuID, viewMenuID, themeMenuID, helpMenuID:
		y = topBarHeight + 4
	}
	box := ui.Rect{X: max(4, min(anchor.X, viewport.Width-width-4)), Y: y, Width: width, Height: min(height, viewport.Height-y-5)}
	if popup.trigger == formatHeadingTriggerID && state.rich.active && state.rich.block.Kind == markdownedit.Heading && state.rich.rect.Width > 0 {
		hRect := state.rich.rect
		if state.rich.wrapCache.x > hRect.X {
			hRect.X = state.rich.wrapCache.x
		}
		if state.rich.input != nil {
			hSize, hWeight := state.rich.wrapSize, state.rich.wrapCache.weight
			if hSize <= 0 {
				hSize, hWeight = hRect.Height*0.86, gfx.WeightBold
			}
			sample := state.rich.input.String()
			if state.rich.index >= 0 && state.rich.index < len(state.parsed.Blocks) {
				b := state.parsed.Blocks[state.rich.index]
				if b.Start >= 0 && b.End <= len(state.rich.source) && b.End > b.Start {
					sample = state.rich.source[b.Start:b.End]
				}
			}
			w := canvas.TextWidthWeight(sample, hSize, hWeight)
			if w > 0 && w < hRect.Width {
				hRect.Width = w
			}
		}
		if box.X < hRect.X+hRect.Width && box.X+box.Width > hRect.X && box.Y < hRect.Y+hRect.Height && box.Y+box.Height > hRect.Y {
			rightX := hRect.X + hRect.Width + 12
			leftX := hRect.X - box.Width - 12
			switch {
			case rightX+box.Width <= viewport.Width-4:
				box.X = rightX
			case leftX >= 4:
				box.X = leftX
			default:
				belowY := hRect.Y + hRect.Height + 6
				box.Y = belowY
				box.Height = min(height, max(80, viewport.Height-belowY-5))
			}
		}
	}
	options := components.DropdownMenuOptions{ID: popup.trigger, Layer: 9, Scope: markdownMenuScope, DismissID: markdownMenuBackdropID, Viewport: viewport, Scroll: &popup.scroll, RowHeight: rowHeight}
	if popup.trigger == formatHeadingTriggerID {
		options.DismissID = gfx.ID{}
		options.Scope = gfx.ID{}
	}
	if !state.pendingFormatCompositionFocus().IsZero() {
		options.Scope = gfx.ID{}
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(markdownMenuBackdropID) {
		canvas.AfterPaint(func() { state.dismissMarkdownMenu() })
	}
	var first gfx.ID
	for _, item := range items {
		if item.action == nil {
			menu.AddSeparator()
			continue
		}
		menu.AddItem(item.option)
		if first.IsZero() && !item.option.Disabled {
			first = item.option.ID
		}
		if !item.option.Disabled && canvas.Clicked(item.option.ID) {
			canvas.AfterPaint(func() {
				if !state.refuseComposingFormat() {
					state.dismissMarkdownMenu()
					item.action()
				}
			})
		}
	}
	if !options.Scope.IsZero() && !first.IsZero() {
		canvas.PushFocusScope(options.Scope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}

func (state *model) moreInlineMenuItems() []markdownMenuItem {
	return []markdownMenuItem{
		state.formatMenuItem(formatSuperscriptID, "上标 (X²)", "Superscript", cmdSuperscript),
		state.formatMenuItem(formatSubscriptID, "下标 (X₂)", "Subscript", cmdSubscript),
		state.formatMenuItem(inlineFormatItems.At(20), "行内公式 ($…$)", "Inline math ($…$)", cmdInlineMath),
		{},
		state.formatMenuItem(inlineFormatItems.At(21), "清除格式", "Clear formatting", cmdClear),
	}
}

func (state *model) paintInsertPopover(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	popup := &state.chrome.formatMenu
	local := state.local
	type insertEntry struct {
		id      gfx.ID
		icon    gfx.Icon
		zh, en  string
		hint    string
		submenu gfx.ID
		command formatCommand
	}
	entries := []insertEntry{
		{formatTableTriggerID, icons.Table, "表格", "Table", "6×6 网格 ▸", formatTableTriggerID, 0},
		{formatCodeBlockID, icons.SquareCode, "代码块", "Code block", "```", gfx.ID{}, cmdCodeBlock},
		{formatImageID, icons.Image, "本地图片", "Local image", "PNG/JPG", gfx.ID{}, cmdImage},
		{formatCalloutTriggerID, icons.Info, "警告框", "Callout", "[!NOTE] ▸", formatCalloutTriggerID, 0},
		{formatMathBlockID, icons.Sigma, "数学公式", "Math block", "$$…$$", gfx.ID{}, cmdMathBlock},
		{formatDiagramTriggerID, icons.Workflow, "Mermaid 图表", "Diagram", "6 种图表 ▸", formatDiagramTriggerID, 0},
		{formatRuleID, icons.SeparatorHorizontal, "水平分割线", "Divider", "---", gfx.ID{}, cmdRule},
		{formatTOCID, icons.ListTree, "内容目录", "TOC", "[TOC]", gfx.ID{}, cmdTOC},
		{insertGridItems.At(0), icons.FileText, "YAML 属性", "Front Matter", "---", gfx.ID{}, cmdFrontMatter},
		{insertGridItems.At(1), icons.Pilcrow, "脚注", "Footnote", "[^1]", gfx.ID{}, cmdFootnote},
	}
	const cols = 2
	const cellW, cellH, gap, pad = float32(150), float32(38), float32(6), float32(10)
	rows := (len(entries) + cols - 1) / cols
	width := float32(cols)*cellW + float32(cols-1)*gap + 2*pad
	height := float32(rows)*cellH + float32(rows-1)*gap + 2*pad + 22
	x := max(8, min(popup.anchor.X, viewport.Width-width-8))
	y := popup.anchor.Y + popup.anchor.Height + 6
	if y+height > viewport.Height-8 {
		y = max(8, popup.anchor.Y-height-6)
	}
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.PushLayer(9)
	defer canvas.PopLayer()
	canvas.HitWithOptions(markdownMenuBackdropID, viewport, local("关闭插入面板", "Close insert menu"), gfx.HitOptions{SkipFocus: true})
	paintPopoverSurface(canvas, palette, box)
	if canvas.Clicked(markdownMenuBackdropID) {
		canvas.AfterPaint(func() { state.dismissMarkdownMenu() })
	}
	canvas.PushFocusScope(markdownMenuScope)
	defer canvas.PopFocusScope()
	canvas.SetInitialFocus(entries[0].id)
	canvas.Label(local("插入块元素", "Insert block"), ui.Rect{X: box.X + pad + 2, Y: box.Y + pad - 2, Width: width - 2*pad, Height: 18}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.muted})
	gridTop := box.Y + pad + 22
	for idx, entry := range entries {
		r, c := idx/cols, idx%cols
		cell := ui.Rect{X: box.X + pad + float32(c)*(cellW+gap), Y: gridTop + float32(r)*(cellH+gap), Width: cellW, Height: cellH}
		hovered := canvas.Hovered() == entry.id
		if hovered {
			canvas.Rounded(cell, radiusSM, palette.hover)
		}
		if canvas.FocusVisible() == entry.id {
			canvas.RoundedBorder(cell, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		iconBg := ui.Rect{X: cell.X + 7, Y: cell.Y + (cellH-24)/2, Width: 24, Height: 24}
		canvas.Rounded(iconBg, radiusSM, palette.bar)
		iconColor := palette.inkSecondary
		if hovered {
			iconColor = palette.accent
		}
		canvas.DrawIcon(entry.icon, iconBg.Inset(gfx.All(5)), iconColor)
		title := local(entry.zh, entry.en)
		textX := iconBg.X + iconBg.Width + 8
		textW := max(0, cell.X+cell.Width-textX-6)
		canvas.Label(ellipsizeWeight(canvas, title, textW, palette.textSize(12), gfx.WeightMedium), ui.Rect{X: textX, Y: cell.Y + 4, Width: textW, Height: 16}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
		canvas.Label(entry.hint, ui.Rect{X: textX, Y: cell.Y + 20, Width: textW, Height: 14}, gfx.TextStyle{Size: palette.textSize(10), Color: palette.muted})
		canvas.HitWithOptions(entry.id, cell, title, gfx.HitOptions{Role: gfx.RoleButton, Hint: title})
		if canvas.Clicked(entry.id) {
			chosen := entry
			anchor := popup.anchor
			canvas.AfterPaint(func() {
				if chosen.submenu != (gfx.ID{}) {
					state.chrome.formatMenu = markdownMenu{trigger: chosen.submenu, anchor: anchor, previous: popup.previous}
					state.invalidator.Invalidate()
					return
				}
				state.dismissMarkdownMenu()
				state.runFormat(chosen.command)
			})
		}
	}
}

func (state *model) paintFormatTableGrid(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	const pitch, pad = 25, 10
	const width, height = 6*pitch + 2*pad, 6*pitch + 2*pad + 24
	popup := &state.chrome.formatMenu
	box := ui.Rect{X: max(8, min(popup.anchor.X, viewport.Width-width-8)), Y: popup.anchor.Y + popup.anchor.Height + 6, Width: width, Height: height}
	canvas.PushLayer(9)
	defer canvas.PopLayer()
	canvas.HitWithOptions(markdownMenuBackdropID, viewport, state.local("关闭菜单", "Close menu"), gfx.HitOptions{SkipFocus: true})
	paintPopoverSurface(canvas, palette, box)
	if canvas.Clicked(markdownMenuBackdropID) {
		canvas.AfterPaint(func() { state.dismissMarkdownMenu() })
	}
	canvas.PushFocusScope(markdownMenuScope)
	defer canvas.PopFocusScope()
	canvas.SetInitialFocus(tableGridCells.At(0))
	index := popup.gridIndex
	if hovered, ok := canvas.Hovered().In(tableGridCells); ok && hovered < 36 {
		index = hovered
	}
	canvas.LabelCenter(fmt.Sprintf("%s · %d × %d", state.local("插入表格", "Table"), index/6+1, index%6+1), ui.Rect{X: box.X, Y: box.Y + 6, Width: width, Height: 20}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightSemibold, Color: palette.ink})
	for cell := range 36 {
		row, column := cell/6, cell%6
		bounds := ui.Rect{X: box.X + pad + float32(column*pitch), Y: box.Y + pad + 22 + float32(row*pitch), Width: pitch - 3, Height: pitch - 3}
		ink, fill := palette.border, palette.well
		active := row <= index/6 && column <= index%6
		if active {
			ink, fill = palette.accent, palette.selected
		}
		canvas.RoundedBorder(bounds, 4, 1, ink, fill)
		id := tableGridCells.At(cell)
		label := fmt.Sprintf("%s %d × %d", state.local("插入表格", "Insert table"), row+1, column+1)
		canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Selected: active})
		if canvas.Clicked(id) {
			canvas.AfterPaint(func() {
				state.dismissMarkdownMenu()
				state.insertFormatTable(row+1, column+1)
			})
		}
	}
}

func (state *model) formatTableCell(context formatContext) (row, column int, ok bool) {
	if context.block.Kind != markdownedit.Table || !markdownedit.CanEditTable([]byte(context.source), context.block) {
		return 0, 0, false
	}
	if state.mode == renderedMode && state.table.active {
		return state.table.row, state.table.column, state.table.structured
	}
	start := formatLineStart(context.source, context.caret)
	for _, cell := range context.block.Cells {
		if cell.Start < start || cell.Start > formatLineEnd(context.source, start) {
			continue
		}
		if cell.Start > context.caret {
			if cell.Column == 0 {
				return cell.Row, 0, true
			}
			break
		}
		row, column = cell.Row, cell.Column
	}
	return row, column, true
}

func (state *model) runFormatTableAction(action markdownedit.TableAction) {
	if !state.canFormatMarkdown() || state.refuseComposingFormat() {
		return
	}
	if state.mode == renderedMode && state.table.active {
		state.focusRequest = state.applyTableAction(action, false).Focus
		return
	}
	context := state.formatContext()
	row, column, ok := state.formatTableCell(context)
	if !ok {
		return
	}
	patch, err := markdownedit.PatchTable([]byte(context.source), context.block, row, column, action)
	if err != nil {
		state.message = err.Error()
		return
	}
	caret := patch.Cell.Start
	if patch.Text == "" {
		caret = patch.Start
	}
	state.commitFormat(context, patch.Start, patch.End, patch.Text, caret, patch.Start, "", -1)
}
