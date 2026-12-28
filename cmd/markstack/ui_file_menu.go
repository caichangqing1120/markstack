package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/workspace"
)

type fileMenuEntry struct {
	separator bool
	group     string
	keepOpen  bool
	option    components.DropdownMenuItem
	action    func()
}
type menuKbdSlot struct {
	rowRect     ui.Rect
	icon        gfx.Icon
	rect        ui.Rect
	label       string
	disabled    bool
	destructive bool
	active      bool
	hovered     bool
}

func addMenuEntryWithKbd(menu *components.DropdownMenu, canvas *gfx.Canvas, entry fileMenuEntry, palette colors, slots *[]menuKbdSlot) ui.Rect {
	return addDropdownItemWithKbd(menu, canvas, entry.option, palette, slots)
}
func prepareDropdownItemKbd(canvas *gfx.Canvas, opt components.DropdownMenuItem, palette colors) components.DropdownMenuItem {
	if opt.Icon.HasContent() {
		opt.Icon = gfx.Icon{}
		opt.Inset = true
	}
	if opt.Shortcut != "" {
		opt.TrailingWidth = kbdWidth(canvas, opt.Shortcut, true, palette) + 2
		opt.Shortcut = ""
	}
	return opt
}
func addDropdownItemWithKbd(menu *components.DropdownMenu, canvas *gfx.Canvas, opt components.DropdownMenuItem, palette colors, slots *[]menuKbdSlot) ui.Rect {
	icon, shortcut := opt.Icon, opt.Shortcut
	row, slot := menu.AddItemSlot(prepareDropdownItemKbd(canvas, opt, palette))
	if icon.HasContent() || (shortcut != "" && slot.Width > 0 && slot.Height > 0) {
		*slots = append(*slots, menuKbdSlot{
			rowRect:     row,
			icon:        icon,
			rect:        slot,
			label:       shortcut,
			disabled:    opt.Disabled,
			destructive: opt.Variant == components.DropdownMenuItemDestructive,
			active:      canvas.FocusVisible() == opt.ID,
			hovered:     canvas.Hovered() == opt.ID,
		})
	}
	return row
}
func prepareContextMenuItemKbd(canvas *gfx.Canvas, item components.ContextMenuItem, palette colors) components.ContextMenuItem {
	if item.Icon.HasContent() {
		item.Icon = gfx.Icon{}
		item.Inset = true
	}
	if item.Shortcut != "" {
		item.TrailingWidth = kbdWidth(canvas, item.Shortcut, true, palette) + 2
		item.Shortcut = ""
	}
	return item
}
func addContextMenuItemWithKbd(menu *components.ContextMenu, canvas *gfx.Canvas, item components.ContextMenuItem, palette colors, slots *[]menuKbdSlot) ui.Rect {
	icon, shortcut := item.Icon, item.Shortcut
	row, slot := menu.AddItemSlot(prepareContextMenuItemKbd(canvas, item, palette))
	if icon.HasContent() || (shortcut != "" && slot.Width > 0 && slot.Height > 0) {
		*slots = append(*slots, menuKbdSlot{
			rowRect:     row,
			icon:        icon,
			rect:        slot,
			label:       shortcut,
			disabled:    item.Disabled,
			destructive: item.Variant == components.ContextMenuItemDestructive,
			active:      canvas.FocusVisible() == item.ID,
			hovered:     canvas.Hovered() == item.ID,
		})
	}
	return row
}

// menuRowTop converts the next uncut row to the content coordinates used by Reveal.
func menuRowTop(menu *components.DropdownMenu, scroll *components.MenuScroll) float32 {
	return menu.NextItemBounds().Y - menuContentBounds(menu.Bounds()).Y + scroll.Offset
}

// Custom rows share the scrolled viewport of built-in dropdown items.
// Clipping covers both drawing and pointer/keyboard hit declarations.
func menuContentBounds(bounds ui.Rect) ui.Rect {
	return bounds.Inset(gfx.Insets{Top: components.DropdownMenuPadding, Bottom: components.DropdownMenuPadding})
}

func paintMenuKbdSlots(canvas *gfx.Canvas, slots []menuKbdSlot, palette colors) {
	const iconSize = float32(16)
	for _, s := range slots {
		if s.icon.HasContent() && s.rowRect.Height > 0 {
			iconCol := palette.muted
			switch {
			case s.disabled:
				iconCol = palette.inkDisabled
			case s.destructive:
				iconCol = palette.danger
			case s.active:
				iconCol = palette.accent
			case s.hovered:
				iconCol = palette.inkSecondary
			}
			canvas.DrawIcon(s.icon, ui.Rect{
				X:      s.rowRect.X + 8,
				Y:      s.rowRect.Y + (s.rowRect.Height-iconSize)/2,
				Width:  iconSize,
				Height: iconSize,
			}, iconCol)
		}
		if s.label != "" && s.rect.Width > 0 && s.rect.Height > 0 {
			p := palette
			if s.disabled {
				p.inkSecondary = palette.inkDisabled
				p.borderControl = palette.border
			}
			paintKbdRight(canvas, s.label, s.rect.X+s.rect.Width, s.rect.Y+s.rect.Height/2, true, s.active, p)
		}
	}
}
func measureFileMenu(canvas *gfx.Canvas, theme ui.Theme, entries []fileMenuEntry, minW, maxW, prefRowH, minRowH, maxH float32) (width, height, rowH float32) {
	return measureFileMenuWithExtra(canvas, theme, entries, colors{}, minW, maxW, prefRowH, minRowH, maxH, 0, false)
}
func measureFileMenuWithExtra(canvas *gfx.Canvas, theme ui.Theme, entries []fileMenuEntry, palette colors, minW, maxW, prefRowH, minRowH, maxH, extraH float32, useKbd bool) (width, height, rowH float32) {
	width = minW
	rows := 0
	fixed := 2*float32(components.DropdownMenuPadding) + extraH
	for _, entry := range entries {
		switch {
		case entry.separator:
			fixed += components.DropdownMenuSeparatorHeight
		case entry.group != "":
			fixed += components.DropdownMenuLabelHeight
			width = max(width, canvas.TextWidth(entry.group, theme.Metrics.FontSizeS)+40+2*float32(components.DropdownMenuPadding))
		default:
			rows++
			opt := entry.option
			if useKbd {
				opt = prepareDropdownItemKbd(canvas, opt, palette)
			}
			width = max(width, components.DropdownMenuItemWidth(canvas, theme, opt))
		}
	}
	if maxW > 0 {
		width = min(width, maxW)
	}
	rowH = prefRowH
	natural := fixed + float32(rows)*rowH
	if maxH > 0 && natural > maxH && rows > 0 && minRowH < prefRowH {
		fit := float32(int((maxH - fixed) / float32(rows)))
		rowH = max(minRowH, min(prefRowH, fit))
		natural = fixed + float32(rows)*rowH
	}
	height = natural
	if maxH > 0 {
		height = min(height, maxH)
	}
	return width, height, rowH
}

// paintDocTitleActionMenu paints the compact Document Action Popover opened by
// right-clicking the optically centered single-document title in the topbar.
func paintDocTitleActionMenu(state *model, canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if !state.chrome.docTitleMenuOpen {
		return
	}
	if state.showTabBar() || len(state.session.Tabs) == 0 {
		state.chrome.docTitleMenuOpen = false
		return
	}
	doc := state.session.Tabs[0]
	local := state.local
	reg := state.cmdReg()
	renameDisabled := doc.Path != "" && !workspace.RenameAvailable()
	entries := []fileMenuEntry{
		{
			option: components.DropdownMenuItem{
				ID:       fileCtxRenameID,
				Label:    local("重命名…", "Rename…"),
				Icon:     icons.Pencil,
				Disabled: renameDisabled,
			},
			action: func() { openTabRenameModal(state, 0) },
		},
	}
	if doc.Path != "" {
		docPath := doc.Path
		entries = append(entries,
			fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxCopyPathID, Label: local("复制完整路径", "Copy Full Path"), Icon: icons.Copy},
				action: func() { copyPathWithToast(state, docPath) },
			},
			fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxRevealID, Label: revealInFileManagerLabel(state.local), Icon: icons.ExternalLink},
				action: func() { revealPathWithToast(state, docPath) },
			},
		)
	}
	entries = append(entries,
		fileMenuEntry{separator: true},
		reg.fileEntry(docTitleSaveID, cmdIDFileSave),
		fileMenuEntry{
			option: components.DropdownMenuItem{
				ID:       docTitleReloadID,
				Label:    local("重新载入", "Reload from Disk"),
				Icon:     icons.RefreshCw,
				Disabled: doc.Path == "",
			},
			action: func() {
				entry := state.observeDisk(doc, false)
				state.persistence.diskWatch.openReload(state, doc, entry.observed)
			},
		},
		fileMenuEntry{separator: true},
		fileMenuEntry{
			option: components.DropdownMenuItem{
				ID:    fileCtxCloseTabID,
				Label: local("关闭文档", "Close Document"),
				Icon:  icons.X,
			},
			action: func() {
				if state.prepareDocumentNavigation() {
					state.session.RequestClose(0)
					state.resetDocumentView()
				}
			},
		},
	)
	const bottomPadH = float32(4)
	theme.Metrics.FontSizeM = state.preferences.UISize(12.5)
	availH := max(100, viewport.Height-topBarHeight-12)
	width, height, rowH := measureFileMenuWithExtra(canvas, theme, entries, palette, 208, max(208, min(280, viewport.Width-8)), 26, 22, availH, bottomPadH, true)
	anchor := state.chrome.docTitleMenuAnchor
	if anchor.Width <= 0 {
		anchor = state.tree.singleDocTitleRect
	}
	x := max(4, min(anchor.X+(anchor.Width-width)/2, viewport.Width-width-4))
	box := ui.Rect{X: x, Y: topBarHeight + 4, Width: width, Height: height}
	options := components.DropdownMenuOptions{
		ID:        docTitleMenuScope,
		Layer:     layerContextMenu,
		Scope:     docTitleMenuScope,
		DismissID: docTitleMenuBackdropID,
		Viewport:  viewport,
		Scroll:    &state.chrome.fileMenuScroll,
		RowHeight: rowH,
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(docTitleMenuBackdropID) {
		state.chrome.docTitleMenuOpen = false
		state.focusRequest = (eventRouter{state: state}).activeEditorFocus()
		return
	}
	var first gfx.ID
	var kbdSlots []menuKbdSlot
	for _, entry := range entries {
		if entry.separator {
			menu.AddSeparator()
			continue
		}
		if first.IsZero() && !entry.option.Disabled {
			first = entry.option.ID
		}
		addMenuEntryWithKbd(&menu, canvas, entry, palette, &kbdSlots)
		if !entry.option.Disabled && canvas.Clicked(entry.option.ID) && entry.action != nil {
			act := entry.action
			state.chrome.docTitleMenuOpen = false
			act()
		}
	}
	menu.AddContent(bottomPadH)
	if len(kbdSlots) > 0 {
		menu.BeginContent()
		canvas.Clip(menuContentBounds(menu.Bounds()))
		paintMenuKbdSlots(canvas, kbdSlots, palette)
		canvas.Unclip()
		menu.EndContent()
	}
	if state.chrome.docTitleMenuOpen && !first.IsZero() {
		canvas.PushFocusScope(docTitleMenuScope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}
func (m menuBarController) buildFileMenuEntries() []fileMenuEntry {
	reg := m.registry()
	entries := []fileMenuEntry{
		reg.fileEntry(menuNewID, cmdIDFileNew),
		reg.fileEntry(controlTree.ID(page, "menu-new-window"), cmdIDFileNewWindow),
		reg.fileEntry(menuDailyNoteID, cmdIDFileDailyNote),
		{separator: true},
		reg.fileEntry(openFileID, cmdIDFileOpen),
		reg.fileEntry(openFolderID, cmdIDFileOpenFolder),
		reg.fileEntry(menuCloseWorkspaceID, cmdIDFileCloseWorkspace),
		reg.fileEntry(recentMenuID, cmdIDFileOpenRecent),
		{separator: true},
		reg.fileEntry(saveID, cmdIDFileSave),
		reg.fileEntry(saveAsID, cmdIDFileSaveAs),
		reg.fileEntry(menuHistoryID, cmdIDFileLocalHistory),
		reg.fileEntry(controlTree.ID(page, "menu-document-encoding"), cmdIDFileEncoding),
		reg.fileEntry(controlTree.ID(page, "menu-retry-backup"), cmdIDFileRetryBackup),
		{separator: true},
		reg.fileEntry(splitModeID, cmdIDViewSplit),
		reg.fileEntry(refPaneMenuToggleID, cmdIDViewPinReference),
		reg.fileEntry(mediaMenuID, cmdIDFileManageImages),
		reg.fileEntry(menuVaultHealthID, cmdIDFileVaultHealth),
	}
	if reg.visible(cmdIDFileRegisterAssociations) {
		entries = append(entries, reg.fileEntry(menuFileAssocID, cmdIDFileRegisterAssociations))
	}
	entries = append(entries,
		fileMenuEntry{separator: true},
		reg.fileEntry(menuSettingsID, cmdIDAppSettings),
	)
	return entries
}

// buildFileSubmenuEntries is retained as a stub for overlay_stack.go after
// slimming the File menu into a clean single-level popover.
func (m menuBarController) buildFileSubmenuEntries(trigger gfx.ID) []fileMenuEntry {
	return nil
}
func (m menuBarController) firstFileSubmenuItemID(trigger gfx.ID) gfx.ID {
	return gfx.ID{}
}
func (m menuBarController) paintFileMenu(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state := m.state
	reg := m.registry()
	local := state.local
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.preferences.UISize(12.5)
	entries := m.buildFileMenuEntries()
	const (
		templateStripH = float32(28)
		bottomPadH     = float32(4)
	)
	availH := max(120, viewport.Height-topBarHeight-12)
	width, height, rowH := measureFileMenuWithExtra(canvas, theme, entries, palette, 248, max(248, min(336, viewport.Width-8)), 26, 18, availH, templateStripH+bottomPadH, true)
	anchor := state.chrome.fileMenuAnchor
	box := ui.Rect{X: max(4, min(anchor.X, viewport.Width-width-4)), Y: topBarHeight + 4, Width: width, Height: height}
	compositionFocus := state.pendingCompositionFocus()
	options := components.DropdownMenuOptions{
		ID:        fileMenuID,
		Layer:     layerDropdownMenu,
		DismissID: fileMenuBackdropID,
		Viewport:  viewport,
		Scroll:    &state.chrome.fileMenuScroll,
		RowHeight: rowH,
	}
	if compositionFocus == (gfx.ID{}) {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	state.chrome.fileMenuRect = menu.Bounds()
	state.chrome.clearFileSubmenu()
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.chrome.fileMenuOpen = false
		state.chrome.clearFileSubmenu()
		state.focusRequest = fileMenuID
		if compositionFocus != (gfx.ID{}) {
			state.focusRequest = compositionFocus
		}
	}
	pills := [...]struct {
		entry fileMenuEntry
		label string
	}{
		{reg.fileEntry(noteTemplateID, cmdIDFileTemplateNote), local("笔记模板", "Note")},
		{reg.fileEntry(proposalTemplateID, cmdIDFileTemplateProposal), local("方案模板", "Proposal")},
	}
	const pillInset = float32(3)
	pillH := templateStripH - 2*pillInset
	var templateStripRect ui.Rect
	var kbdSlots []menuKbdSlot
	var first gfx.ID
	for _, entry := range entries {
		if entry.separator {
			menu.AddSeparator()
			continue
		}
		if first.IsZero() && !entry.option.Disabled {
			first = entry.option.ID
		}
		addMenuEntryWithKbd(&menu, canvas, entry, palette, &kbdSlots)
		id := entry.option.ID
		if !entry.option.Disabled && canvas.Clicked(id) && entry.action != nil {
			state.chrome.fileMenuOpen = false
			state.chrome.clearFileSubmenu()
			entry.action()
		}
		if id == menuDailyNoteID {
			top := menuRowTop(&menu, options.Scroll) + pillInset
			for _, pill := range pills {
				opt := pill.entry.option
				options.Scroll.Items = append(options.Scroll.Items, components.MenuScrollItem{
					ID: opt.ID, Label: opt.Label, Disabled: opt.Disabled, Top: top, Height: pillH,
				})
			}
			templateStripRect = menu.AddContent(templateStripH)
		}
	}
	menu.AddContent(bottomPadH)

	menu.BeginContent()
	canvas.Clip(menuContentBounds(menu.Bounds()))
	if templateStripRect.Height > 0 && templateStripRect.Width > 0 {
		padX := float32(8)
		const pillGap = float32(6)
		pillW := max(60, (templateStripRect.Width-2*padX-pillGap)/2)
		pillY := templateStripRect.Y + pillInset
		tplFont := palette.textSize(11)
		for i, p := range pills {
			opt := p.entry.option
			pr := ui.Rect{X: templateStripRect.X + padX + float32(i)*(pillW+pillGap), Y: pillY, Width: pillW, Height: pillH}
			hovered := canvas.Hovered() == opt.ID
			bg := palette.well.WithAlpha(0.48)
			fg := palette.inkSecondary
			if hovered {
				bg = palette.hover
				fg = palette.ink
			}
			canvas.RoundedBorder(pr, radiusSM, 1, palette.border, bg)
			if canvas.FocusVisible() == opt.ID {
				canvas.RoundedBorder(pr, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			label := p.label
			tw := canvas.TextWidthWeight(label, tplFont, gfx.WeightMedium)
			sx := pr.X + max(6, (pr.Width-(15+tw))/2)
			canvas.DrawIcon(opt.Icon, ui.Rect{X: sx, Y: pr.Y + (pr.Height-11.5)/2, Width: 11.5, Height: 11.5}, fg)
			canvas.Label(ellipsizeWeight(canvas, label, max(0, pr.Right()-sx-18), tplFont, gfx.WeightMedium), ui.Rect{X: sx + 15, Y: pr.Y, Width: max(0, pr.Right()-sx-18), Height: pr.Height}, gfx.TextStyle{
				Size:   tplFont,
				Weight: gfx.WeightMedium,
				Color:  fg,
			})
			canvas.HitWithOptions(opt.ID, pr, opt.Label, gfx.HitOptions{Role: gfx.RoleMenuItem, Disabled: opt.Disabled})
			if !opt.Disabled && canvas.Clicked(opt.ID) {
				state.chrome.fileMenuOpen = false
				state.chrome.clearFileSubmenu()
				p.entry.action()
			}
		}
	}
	paintMenuKbdSlots(canvas, kbdSlots, palette)
	canvas.Unclip()
	menu.EndContent()

	if compositionFocus != (gfx.ID{}) {
		canvas.RequestFocus(compositionFocus)
		if !state.chrome.fileMenuOpen && state.focusRequest == compositionFocus {
			state.focusRequest = gfx.ID{}
		}
		return
	}
	if state.chrome.fileMenuOpen {
		if first.IsZero() {
			first = menuNewID
		}
		canvas.PushFocusScope(fileMenuScope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}
