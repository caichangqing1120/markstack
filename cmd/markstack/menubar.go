package main

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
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

var dropdownTableMenuCommandIDs = [...]commandID{
	cmdIDTableRowAbove,
	cmdIDTableRowBelow,
	cmdIDTableColumnLeft,
	cmdIDTableColumnRight,
	cmdIDTableRowDelete,
	cmdIDTableColumnDelete,
	cmdIDTableAlignLeft,
	cmdIDTableAlignCenter,
	cmdIDTableAlignRight,
	cmdIDTableDelete,
	cmdIDTableFormat,
	cmdIDTableSortAsc,
	cmdIDTableSortDesc,
	cmdIDTableAppendSum,
	cmdIDTableAppendAvg,
}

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

func (m menuBarController) paintTopMenuTriggers(canvas *gfx.Canvas, palette colors, next func(float32) ui.Rect, widths [5]float32) {
	state := m.state
	menuSize := palette.textSize(12)
	for i, trigger := range topMenuSpecs[1:] {
		width := widths[i]
		bounds := next(width)
		label := state.local(trigger.zh, trigger.en)
		active := state.chrome.formatMenu.trigger == trigger.id
		if width < canvas.TextWidthWeight(label, menuSize, gfx.WeightMedium)+4 {
			iconButton(canvas, trigger.id, trigger.icon, "", label, bounds, active, false, palette, func() {
				id, anchor := trigger.id, bounds
				canvas.AfterPaint(func() { m.toggleMarkdownMenu(id, anchor) })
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
			canvas.AfterPaint(func() { m.toggleMarkdownMenu(id, anchor) })
		}
	}
}

func (m menuBarController) toggleMarkdownMenu(trigger gfx.ID, anchor ui.Rect) {
	state := m.state
	if state.refuseComposingFormat() {
		return
	}
	if state.chrome.formatMenu.trigger == trigger {
		m.dismissMarkdownMenu()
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

func (m menuBarController) dismissMarkdownMenu() gfx.ID {
	state := m.state
	focus := state.chrome.formatMenu.previous
	if focus.IsZero() {
		focus = state.chrome.formatMenu.trigger
	}
	state.chrome.formatMenu = markdownMenu{}
	state.focusRequest = focus
	state.invalidator.Invalidate()
	return focus
}

func (m menuBarController) onMarkdownMenuKey(event gfx.KeyEvent) gfx.EventResult {
	state := m.state
	if state.chrome.formatMenu.trigger.IsZero() || event.Release || !state.pendingFormatCompositionFocus().IsZero() {
		return gfx.EventResult{}
	}
	if result := state.topMenuShortcut(event, state.chrome.formatMenu.previous); result.Handled {
		return result
	}
	if event.Key == gfx.KeyEscape {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: m.dismissMarkdownMenu()}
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

func (m menuBarController) formatMenuItem(id gfx.ID, zh, en string, command formatCommand) markdownMenuItem {
	state := m.state
	key := state.preferences.Shortcuts.Label(formatCommandAction(command))
	return markdownMenuItem{
		option: components.DropdownMenuItem{ID: id, Label: state.local(zh, en), Shortcut: key, Disabled: !state.canFormatMarkdown()},
		action: func() { state.runFormat(command) },
	}
}

func (m menuBarController) headingMenuItems(legacy bool) []markdownMenuItem {
	state := m.state
	reg := m.registry()
	disabled := !reg.canFormat()
	items := make([]markdownMenuItem, 0, len(headingCommandIDs)+4)
	level := state.currentFormatHeading()
	for index, cmdID := range headingCommandIDs {
		id := paragraphItems.At(index)
		if legacy {
			id = headingLevels.At(index)
		}
		items = append(items, reg.dropdownItemDisabled(id, cmdID, disabled).checked(level == index))
	}
	items = append(items,
		reg.dropdownItemDisabled(paragraphItems.At(7), cmdIDFormatPromote, disabled),
		reg.dropdownItemDisabled(paragraphItems.At(8), cmdIDFormatDemote, disabled),
	)
	centered := false
	center := reg.dropdownItemDisabled(paragraphItems.At(30), cmdIDFormatHeadingCenter, true)
	if !disabled && state.mode == renderedMode {
		context := state.formatContext()
		if context.blockFound && context.block.Kind == markdownedit.Heading {
			center.option.Disabled = false
			_, _, centered = markdownsyntax.CenterHeadingMarkerRange([]byte(context.source), context.start, context.end)
		}
	}
	return append(items, markdownMenuItem{}, center.checked(centered))
}

func (m menuBarController) calloutMenuItems() []markdownMenuItem {
	reg := m.registry()
	disabled := !reg.canFormat()
	items := make([]markdownMenuItem, 0, len(calloutCommandIDs))
	for index, cmdID := range calloutCommandIDs {
		items = append(items, reg.dropdownItemDisabled(calloutItems.At(index), cmdID, disabled))
	}
	return items
}

func (m menuBarController) legacyHeadingItems() []markdownMenuItem {
	reg := m.registry()
	disabled := !reg.canFormat()
	items := append(m.headingMenuItems(true), markdownMenuItem{})
	for index, cmdID := range [...]commandID{
		cmdIDFormatQuote,
		cmdIDFormatBullet,
		cmdIDFormatOrdered,
		cmdIDFormatTask,
		cmdIDFormatCodeBlock,
		cmdIDFormatLegacyTable,
	} {
		items = append(items, reg.dropdownItemDisabled(blockFormats.At(index), cmdID, disabled))
	}
	return items
}

func (m menuBarController) paragraphMenuItems() []markdownMenuItem {
	state := m.state
	reg := m.registry()
	canFormat := reg.canFormat()
	items := append(m.headingMenuItems(false), markdownMenuItem{}, reg.dropdownItemDisabled(paragraphItems.At(9), cmdIDFormatTable, !canFormat))
	var context formatContext
	if canFormat {
		context = state.formatContext()
	}
	_, _, canEdit := reg.formatTableCell(context)
	for index, cmdID := range dropdownTableMenuCommandIDs {
		items = append(items, reg.dropdownItemDisabled(tableMenuItems.At(index), cmdID, !canEdit))
	}
	items = append(items, markdownMenuItem{},
		reg.dropdownItemDisabled(paragraphItems.At(10), cmdIDFormatMathBlock, !canFormat),
		reg.dropdownItemDisabled(paragraphItems.At(11), cmdIDFormatCodeBlock, !canFormat),
		reg.dropdownItemDisabled(paragraphItems.At(31), cmdIDFormatFlowchart, !canFormat),
		reg.dropdownItemDisabled(paragraphItems.At(32), cmdIDFormatSequence, !canFormat),
	)
	items = append(items, m.calloutMenuItems()...)
	items = append(items, markdownMenuItem{})
	for index, cmdID := range [...]commandID{
		cmdIDFormatQuote, cmdIDFormatOrdered,
		cmdIDFormatBullet, cmdIDFormatTask,
		cmdIDFormatToggleTask, cmdIDFormatIndent, cmdIDFormatOutdent,
		"", cmdIDFormatAbove, cmdIDFormatBelow,
		cmdIDFormatRule, cmdIDFormatTOC,
		cmdIDFormatFrontMatter, cmdIDFormatFootnote,
	} {
		if cmdID == "" {
			items = append(items, markdownMenuItem{})
			continue
		}
		item := reg.dropdownItemDisabled(paragraphItems.At(12+index), cmdID, !canFormat)
		if cmdID == cmdIDFormatToggleTask {
			item.option.Disabled = !context.block.Task
		} else if cmdID == cmdIDFormatIndent || cmdID == cmdIDFormatOutdent {
			item.option.Disabled = context.block.List == nil
		}
		items = append(items, item)
	}
	quickInsert := reg.dropdownItemDisabled(paragraphItems.At(33), cmdIDFormatSlashOpen, !canFormat || state.mode != renderedMode)
	return append(items, markdownMenuItem{}, quickInsert)
}

func (m menuBarController) inlineFormatMenuItems() []markdownMenuItem {
	reg := m.registry()
	disabled := !reg.canFormat()
	var items []markdownMenuItem
	for index, cmdID := range [...]commandID{
		cmdIDFormatBold, cmdIDFormatItalic, cmdIDFormatUnderline,
		cmdIDFormatStrike, cmdIDFormatInlineCode, cmdIDFormatInlineMath,
		cmdIDFormatHighlight, cmdIDFormatSuperscript, cmdIDFormatSubscript,
		cmdIDFormatLink, cmdIDFormatImage, "", cmdIDFormatClear,
	} {
		if cmdID == "" {
			items = append(items,
				reg.dropdownItemDisabled(inlineFormatItems.At(22), cmdIDFormatCopyPlain, !canCopyPlain(reg.state)),
				reg.dropdownItemDisabled(inlineFormatItems.At(13), cmdIDFormatPasteAsMarkdown, disabled),
				reg.dropdownItemDisabled(inlineFormatItems.At(14), cmdIDFormatPastePlain, !reg.canPastePlain()),
				markdownMenuItem{},
			)
			continue
		}
		items = append(items, reg.dropdownItemDisabled(inlineFormatItems.At(index), cmdID, disabled))
		if cmdID == cmdIDFormatHighlight {
			for offset, color := range []commandID{cmdIDFormatForegroundColor, cmdIDFormatBackgroundColor, cmdIDFormatClearColors} {
				items = append(items, reg.dropdownItemDisabled(inlineFormatItems.At(15+offset), color, !reg.canColorSelection()))
			}
		}
	}
	return items
}

func (m menuBarController) viewMenuOptions() []markdownMenuItem {
	reg := m.registry()
	item := func(index int, id commandID) markdownMenuItem {
		return reg.dropdownItem(viewMenuItems.At(index), id)
	}
	items := []markdownMenuItem{
		item(0, cmdIDViewRendered),
		item(1, cmdIDViewSplit),
		item(2, cmdIDViewSource),
		item(3, cmdIDViewRead),
		{},
		item(4, cmdIDViewSidebar),
		item(5, cmdIDViewFormatBar),
		item(6, cmdIDViewOutline),
		item(14, cmdIDViewQuickCapture),
		item(12, cmdIDAIQuickPrompt),
		item(13, cmdIDViewAIChat),
	}
	if reg.visible(cmdIDViewVaultGraph) {
		items = append(items, item(15, cmdIDViewVaultGraph))
	}
	if reg.visible(cmdIDViewGhostText) {
		items = append(items, item(16, cmdIDViewGhostText))
	}
	canFormat := reg.canFormat()
	return append(items, markdownMenuItem{},
		item(7, cmdIDViewTypewriter),
		item(8, cmdIDViewFocus),
		item(17, cmdIDViewZen),
		item(18, cmdIDViewPresentation),
		item(19, cmdIDViewPinReference),
		item(20, cmdIDViewNewWindow),
		reg.dropdownItemDisabled(viewMenuItems.At(21), cmdIDViewExtractSection, !canFormat),
		reg.dropdownItemDisabled(viewMenuItems.At(22), cmdIDViewTypographyLint, !canFormat),
		markdownMenuItem{},
		item(23, cmdIDPaletteCommands),
		item(24, cmdIDPaletteFiles),
		item(25, cmdIDSearchDocument),
		item(26, cmdIDSearchWorkspace),
		markdownMenuItem{},
		item(27, cmdIDNavBack),
		item(28, cmdIDNavForward),
		markdownMenuItem{},
		item(9, cmdIDFontIncrease),
		item(10, cmdIDFontDecrease),
		item(11, cmdIDFontReset),
	)
}

func (m menuBarController) themeMenuOptions() []markdownMenuItem {
	state := m.state
	reg := m.registry()
	items := []markdownMenuItem{
		reg.dropdownItem(themeMenuItems.At(0), cmdIDThemeLight),
		reg.dropdownItem(themeMenuItems.At(1), cmdIDThemeDark),
		{},
	}
	for index, theme := range readingThemeSpecs {
		items = append(items, reg.dropdownItem(themeMenuItems.At(index+2), theme.id))
	}
	if custom := state.chrome.workspaceThemes(state.session.Root, state.settingsStore); len(custom) > 0 {
		items = append(items, markdownMenuItem{})
		baseOffset := 2 + len(readingThemeSpecs)
		for index, ct := range custom {
			ctKey := ct.Key
			items = append(items, (markdownMenuItem{
				option: components.DropdownMenuItem{ID: themeMenuItems.At(index + baseOffset), Label: ct.Name},
				action: func() { reg.setReadingTheme(ctKey) },
			}).checked(state.preferences.ReadingTheme == ctKey))
		}
	}
	return items
}

func (m menuBarController) helpMenuOptions() []markdownMenuItem {
	reg := m.registry()
	return []markdownMenuItem{
		reg.dropdownItemWithIcon(helpMenuItems.At(0), cmdIDFileOpenWelcome),
		{},
		reg.dropdownItemWithIcon(helpMenuItems.At(1), cmdIDHelpFeedback),
		reg.dropdownItemWithIcon(helpMenuItems.At(2), cmdIDHelpDiagnostics),
		{},
		reg.dropdownItemWithIcon(helpMenuItems.At(3), cmdIDAppCheckUpdates),
	}
}

func (m menuBarController) diagramMenuItems() []markdownMenuItem {
	state := m.state
	reg := m.registry()
	disabled := !reg.canFormat()
	flow := reg.dropdownItemDisabled(diagramItems.At(0), cmdIDFormatFlowchart, disabled)
	flow.option.Label = state.local("流程图 Flowchart", "Flowchart")
	seq := reg.dropdownItemDisabled(diagramItems.At(1), cmdIDFormatSequence, disabled)
	seq.option.Label = state.local("时序图 Sequence", "Sequence diagram")
	return []markdownMenuItem{
		flow,
		seq,
		reg.dropdownItemDisabled(diagramItems.At(2), cmdIDFormatStateDiagram, disabled),
		reg.dropdownItemDisabled(diagramItems.At(3), cmdIDFormatClassDiagram, disabled),
		reg.dropdownItemDisabled(diagramItems.At(4), cmdIDFormatERDiagram, disabled),
		reg.dropdownItemDisabled(diagramItems.At(5), cmdIDFormatPieChart, disabled),
	}
}

func (m menuBarController) paintMarkdownMenu(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	state := m.state
	popup := &state.chrome.formatMenu
	var items []markdownMenuItem
	switch popup.trigger {
	case paragraphMenuID:
		items = m.paragraphMenuItems()
	case formatMenuID:
		items = m.inlineFormatMenuItems()
	case viewMenuID:
		items = m.viewMenuOptions()
	case themeMenuID:
		items = m.themeMenuOptions()
	case helpMenuID:
		items = m.helpMenuOptions()
	case formatHeadingTriggerID:
		items = m.legacyHeadingItems()
	case formatMoreInlineID:
		items = m.moreInlineMenuItems()
	case formatInsertMenuID:
		m.paintInsertPopover(canvas, palette, viewport)
		return
	case formatCalloutTriggerID:
		items = m.calloutMenuItems()
	case formatDiagramTriggerID:
		items = m.diagramMenuItems()
	case formatTableTriggerID:
		m.paintFormatTableGrid(canvas, palette, viewport)
		return
	case formatBulletListID:
		m.paintListStylePopover(canvas, palette, viewport, false)
		return
	case formatOrderedListID:
		m.paintListStylePopover(canvas, palette, viewport, true)
		return
	default:
		return
	}
	const rowHeight = 25
	theme.Metrics.FontSizeM = state.preferences.UISize(13)
	width, height := float32(172), 2*float32(components.DropdownMenuPadding)+4
	for _, item := range items {
		if item.action == nil {
			height += components.DropdownMenuSeparatorHeight
		} else {
			height += rowHeight
			width = max(width, components.DropdownMenuItemWidth(canvas, theme, prepareDropdownItemKbd(canvas, item.option, palette)))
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
	options := components.DropdownMenuOptions{ID: popup.trigger, Layer: layerDropdownMenu, Scope: markdownMenuScope, DismissID: markdownMenuBackdropID, Viewport: viewport, Scroll: &popup.scroll, RowHeight: rowHeight}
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
		canvas.AfterPaint(func() { m.dismissMarkdownMenu() })
	}
	var first gfx.ID
	var kbdSlots []menuKbdSlot
	for _, item := range items {
		if item.action == nil {
			menu.AddSeparator()
			continue
		}
		addDropdownItemWithKbd(&menu, canvas, item.option, palette, &kbdSlots)
		if first.IsZero() && !item.option.Disabled {
			first = item.option.ID
		}
		if !item.option.Disabled && canvas.Clicked(item.option.ID) {
			action := item.action
			canvas.AfterPaint(func() {
				if !state.refuseComposingFormat() {
					m.dismissMarkdownMenu()
					action()
				}
			})
		}
	}
	menu.AddContent(4)
	menu.BeginContent()
	paintMenuKbdSlots(canvas, kbdSlots, palette)
	menu.EndContent()
	if !options.Scope.IsZero() && !first.IsZero() {
		canvas.PushFocusScope(options.Scope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}

func (m menuBarController) paintListStylePopover(canvas *gfx.Canvas, palette colors, viewport ui.Rect, ordered bool) {
	state := m.state
	styles := []listStyle{listStyleDisc, listStyleCircle, listStyleSquare, listStyleTriangle, listStyleDiamond, listStyleStar, listStyleDash, listStyleCheck}
	if ordered {
		styles = []listStyle{listStyleOrderedDot, listStyleOrderedParen, listStyleLowerDot, listStyleLowerParen, listStyleUpperDot, listStyleUpperParen, listStyleChinese, listStyleChineseParen}
	}
	const cols, cardW, cardH, gap, pad = 4, float32(92), float32(54), float32(6), float32(8)
	rows := (len(styles) + cols - 1) / cols
	width := float32(cols)*cardW + float32(cols-1)*gap + 2*pad
	height := float32(rows)*cardH + float32(rows-1)*gap + 2*pad + 24
	box := ui.Rect{X: max(6, min(state.chrome.formatMenu.anchor.X, viewport.Width-width-6)), Y: state.chrome.formatMenu.anchor.Y + state.chrome.formatMenu.anchor.Height + 5, Width: width, Height: height}
	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	canvas.HitWithOptions(markdownMenuBackdropID, viewport, state.local("关闭列表样式", "Close list styles"), gfx.HitOptions{SkipFocus: true})
	paintPopoverSurface(canvas, palette, box)
	title := state.local("无序列表样式", "Bullet list style")
	if ordered {
		title = state.local("有序列表样式", "Ordered list style")
	}
	canvas.Label(title, ui.Rect{X: box.X + pad, Y: box.Y + 4, Width: width - 2*pad, Height: 18}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.muted})
	cardIDs := controlTree.Sub(page, controlTree.Name("list-style-card"))
	for i, style := range styles {
		r, c := i/cols, i%cols
		card := ui.Rect{X: box.X + pad + float32(c)*(cardW+gap), Y: box.Y + 25 + float32(r)*(cardH+gap), Width: cardW, Height: cardH}
		selected := (ordered && listMarkerStyle(state, true) == style) || (!ordered && listMarkerStyle(state, false) == style)
		if selected {
			canvas.RoundedBorder(card, radiusSM, 1.5, palette.accent.WithAlpha(.55), palette.selected)
		} else {
			canvas.RoundedBorder(card, radiusSM, 1, palette.border, palette.elevated)
		}
		if canvas.Hovered() == cardIDs.At(i) {
			canvas.Rounded(card, radiusSM, palette.hover)
		}
		for sample := 0; sample < 3; sample++ {
			marker := unorderedMarker(style, sample)
			if ordered {
				marker = orderedMarker(style, sample+1, sample)
			}
			markerStyle := gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightMedium, Color: palette.ink}
			markerW := canvas.TextWidthStyle(marker, markerStyle)
			canvas.Label(marker, ui.Rect{X: card.X + 8 - markerW, Y: card.Y + 7 + float32(sample)*13, Width: markerW + 2, Height: 13}, markerStyle)
			lineX := card.X + 13
			lineW := card.Width - 23 - float32(sample)*5
			canvas.Rounded(ui.Rect{X: lineX, Y: card.Y + 11 + float32(sample)*13, Width: max(8, lineW), Height: 4}, 2, palette.borderControl.WithAlpha(.75))
		}
		id := cardIDs.At(i)
		canvas.HitWithOptions(id, card, string(style), gfx.HitOptions{Role: gfx.RoleButton, Hint: string(style), Selected: selected})
		if canvas.Clicked(id) {
			chosen := style
			canvas.AfterPaint(func() {
				next := state.preferences
				if ordered {
					next.OrderedListStyle = string(chosen)
				} else {
					next.UnorderedListStyle = string(chosen)
				}
				state.changeSettings(next)
				m.dismissMarkdownMenu()
			})
		}
	}
}

func (m menuBarController) moreInlineMenuItems() []markdownMenuItem {
	state := m.state
	reg := m.registry()
	disabled := !reg.canFormat()
	sup := reg.dropdownItemDisabled(formatSuperscriptID, cmdIDFormatSuperscript, disabled)
	sup.option.Label = state.local("上标 (X²)", "Superscript")
	sub := reg.dropdownItemDisabled(formatSubscriptID, cmdIDFormatSubscript, disabled)
	sub.option.Label = state.local("下标 (X₂)", "Subscript")
	return []markdownMenuItem{
		sup,
		sub,
		reg.dropdownItemDisabled(inlineFormatItems.At(20), cmdIDFormatInlineMath, disabled),
		{},
		reg.dropdownItemDisabled(inlineFormatItems.At(21), cmdIDFormatClear, disabled),
	}
}

func (m menuBarController) paintInsertPopover(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state := m.state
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
		{formatTableTriggerID, icons.Table, "表格", "Table", local("6×6 网格 ▸", "6×6 grid ▸"), formatTableTriggerID, 0},
		{formatCodeBlockID, icons.SquareCode, "代码块", "Code block", "```", gfx.ID{}, cmdCodeBlock},
		{formatImageID, icons.Image, "本地图片", "Local image", "PNG/JPG", gfx.ID{}, cmdImage},
		{formatCalloutTriggerID, icons.Info, "警告框", "Callout", "[!NOTE] ▸", formatCalloutTriggerID, 0},
		{formatMathBlockID, icons.Sigma, "数学公式", "Math block", "$$…$$", gfx.ID{}, cmdMathBlock},
		{formatDiagramTriggerID, icons.Workflow, "Mermaid 图表", "Diagram", local("6 种图表 ▸", "6 chart types ▸"), formatDiagramTriggerID, 0},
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
	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	canvas.HitWithOptions(markdownMenuBackdropID, viewport, local("关闭插入面板", "Close insert menu"), gfx.HitOptions{SkipFocus: true})
	paintPopoverSurface(canvas, palette, box)
	if canvas.Clicked(markdownMenuBackdropID) {
		canvas.AfterPaint(func() { m.dismissMarkdownMenu() })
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
				m.dismissMarkdownMenu()
				state.runFormat(chosen.command)
			})
		}
	}
}

func (m menuBarController) paintFormatTableGrid(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state := m.state
	const pitch, pad = 25, 10
	const width, height = 6*pitch + 2*pad, 6*pitch + 2*pad + 24
	popup := &state.chrome.formatMenu
	box := ui.Rect{X: max(8, min(popup.anchor.X, viewport.Width-width-8)), Y: popup.anchor.Y + popup.anchor.Height + 6, Width: width, Height: height}
	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	canvas.HitWithOptions(markdownMenuBackdropID, viewport, state.local("关闭菜单", "Close menu"), gfx.HitOptions{SkipFocus: true})
	paintPopoverSurface(canvas, palette, box)
	if canvas.Clicked(markdownMenuBackdropID) {
		canvas.AfterPaint(func() { m.dismissMarkdownMenu() })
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
				m.dismissMarkdownMenu()
				state.insertFormatTable(row+1, column+1)
			})
		}
	}
}

func (state *model) menuCtrl() menuBarController {
	return menuBarController{state: state}
}
