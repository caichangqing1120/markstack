package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var (
	topExportBinderID        = controlTree.ID(page, "top-export-binder")
	topExportImportCSVID     = controlTree.ID(page, "top-export-import-csv")
	topExportPNGID           = controlTree.ID(page, "top-export-png")
	topPrintPreviewID        = controlTree.ID(page, "top-print-preview")
	topExportShareCardID     = controlTree.ID(page, "top-export-share-card")
	topExportWeChatID        = controlTree.ID(page, "top-export-wechat")
	topExportZhihuID         = controlTree.ID(page, "top-export-zhihu")
	topExportRichGenericID   = controlTree.ID(page, "top-export-rich-generic")
	topExportRichHTMLID      = controlTree.ID(page, "top-export-rich-html")
	menuDailyNoteID          = controlTree.ID(page, "menu-daily-note")
	menuDailyTemplateID      = controlTree.ID(page, "menu-daily-template")
	menuTemplatesSubID       = controlTree.ID(page, "menu-templates-sub")
	menuWorkspaceTemplates   = controlTree.Sub(page, controlTree.Name("menu-workspace-template"))
	menuMoreExportSubID      = controlTree.ID(page, "menu-more-export-sub")
	menuManuscriptBinderID   = controlTree.ID(page, "menu-manuscript-binder")
	menuImportCSVID          = controlTree.ID(page, "menu-import-csv")
	menuExportPNGID          = controlTree.ID(page, "menu-export-png")
	menuExportShareCardID    = controlTree.ID(page, "menu-export-share-card")
	menuCopyWeChatID         = controlTree.ID(page, "menu-copy-wechat")
	menuCopyZhihuID          = controlTree.ID(page, "menu-copy-zhihu")
	menuCopyRichGenericID    = controlTree.ID(page, "menu-copy-rich-generic")
	menuCopyRichHTMLID       = controlTree.ID(page, "menu-copy-rich-html")
	menuRichStyleClassicID   = controlTree.ID(page, "menu-rich-style-classic")
	menuRichStyleBlueID      = controlTree.ID(page, "menu-rich-style-blue")
	menuRichStyleEditorialID = controlTree.ID(page, "menu-rich-style-editorial")
	menuRichStyleDarkID      = controlTree.ID(page, "menu-rich-style-dark")
	menuPDFTOCID             = controlTree.ID(page, "menu-pdf-toc")
	menuVaultHealthID        = controlTree.ID(page, "menu-vault-health")
	menuLabsID               = controlTree.ID(page, "menu-labs")
	menuFileAssocID          = controlTree.ID(page, "menu-file-assoc")
	menuHistoryID            = controlTree.ID(page, "menu-history")
	menuWelcomeID            = controlTree.ID(page, "menu-welcome")
	emptyWelcomeID           = controlTree.ID(page, "empty-sidebar-welcome")
)

func (m menuBarController) buildTopExportMenuEntries() []fileMenuEntry {
	reg := m.registry()
	local := m.state.local
	entries := []fileMenuEntry{
		reg.fileEntry(publicationOpenID, cmdIDPublication),
		reg.fileEntry(topPrintPreviewID, cmdIDFilePrintPreview),
		reg.fileEntry(topExportPNGID, cmdIDFileExportPNG),
		reg.fileEntry(topExportShareCardID, cmdIDFileExportShareCard),
		reg.fileEntry(topExportBinderID, cmdIDFileManuscriptBinder),
	}
	if reg.visible(cmdIDFileImportCSV) {
		entries = append(entries, reg.fileEntry(topExportImportCSVID, cmdIDFileImportCSV))
	}
	return append(entries,
		fileMenuEntry{separator: true},
		fileMenuEntry{group: local("发布与富文本复制", "Publish & Rich Copy")},
		reg.fileEntry(topExportWeChatID, cmdIDFileCopyWeChat),
		reg.fileEntry(topExportZhihuID, cmdIDFileCopyZhihu),
		reg.fileEntry(topExportRichGenericID, cmdIDFileCopyRichGeneric),
		reg.fileEntry(topExportRichHTMLID, cmdIDFileCopyRichHTML),
		fileMenuEntry{separator: true},
		reg.fileEntry(topExportTOCID, cmdIDFileTogglePDFTOC),
		reg.fileEntry(topExportSettingsID, cmdIDFileExportSettings),
	)
}
func (m menuBarController) paintTopExportMenu(canvas *gfx.Canvas, viewport ui.Rect) {
	state := m.state
	reg := m.registry()
	local := state.local
	theme, palette := state.look()
	theme.Metrics.FontSizeM = state.preferences.UISize(12.5)
	entries := m.buildTopExportMenuEntries()
	// Scale both label rows independently of the format glyph. The dropdown
	// uses the same section heights for measuring, painting and scrolling.
	const tileIcon = float32(20)
	titleH, captionH := max(15, palette.scaled(16)), max(13, palette.scaled(14))
	headerH := max(19, palette.scaled(19))
	tileSectionH := headerH + tileIcon + titleH + captionH + 25
	chipH := max(24, palette.scaled(24))
	chipSectionH := 2*chipH + 14
	const bottomPadH = float32(4)
	availH := max(140, viewport.Height-topBarHeight-12)
	cardMinW := min(float32(300), max(224, viewport.Width-8))
	width, height, rowH := measureFileMenuWithExtra(canvas, theme, entries, palette, cardMinW, max(cardMinW, min(320, viewport.Width-8)), max(27, palette.scaled(25)), max(20, palette.scaled(18)), availH, tileSectionH+chipSectionH+bottomPadH, true)
	anchor := state.chrome.fileMenuAnchor
	box := ui.Rect{X: max(4, min(anchor.X+anchor.Width-width, viewport.Width-width-4)), Y: topBarHeight + 4, Width: width, Height: height}
	compositionFocus := state.pendingCompositionFocus()
	options := components.DropdownMenuOptions{
		ID:        topExportMenuID,
		Layer:     layerDropdownMenu,
		DismissID: fileMenuBackdropID,
		Viewport:  viewport,
		Scroll:    &state.chrome.fileMenuScroll,
		RowHeight: rowH,
	}
	if compositionFocus.IsZero() {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	state.chrome.fileMenuRect = menu.Bounds()
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.chrome.fileMenuOpen = false
		state.chrome.clearFileSubmenu()
		state.focusRequest = topExportMenuID
		if !compositionFocus.IsZero() {
			state.focusRequest = compositionFocus
		}
	}

	type exportTileSpec struct {
		entry fileMenuEntry
		title string
		subZh string
		subEn string
	}
	tiles := [3]exportTileSpec{
		{entry: reg.fileEntry(topExportPDFID, cmdIDFileExportPDF), title: "PDF", subZh: "排版文档", subEn: "Print"},
		{entry: reg.fileEntry(topExportDOCXID, cmdIDFileExportDOCX), title: "DOCX", subZh: "Word 文档", subEn: "Word"},
		{entry: reg.fileEntry(topExportHTMLID, cmdIDFileExportHTML), title: "HTML", subZh: "网页文件", subEn: "Web"},
	}
	type richChipSpec struct {
		id    gfx.ID
		cmd   commandID
		label string
		color ui.Color
	}
	richChips := [4]richChipSpec{
		{id: menuRichStyleClassicID, cmd: cmdIDRichStyleClassic, label: local("经典简约", "Classic"), color: palette.inkSecondary},
		{id: menuRichStyleBlueID, cmd: cmdIDRichStyleWeChatBlue, label: local("科技蓝", "WeChat Blue"), color: hexRGB(0x2563EB)},
		{id: menuRichStyleEditorialID, cmd: cmdIDRichStyleEditorial, label: local("雅致社论红", "Editorial"), color: hexRGB(0xB91C1C)},
		{id: menuRichStyleDarkID, cmd: cmdIDRichStyleDarkCode, label: local("暗夜代码框", "Dark Code"), color: hexRGB(0x334155)},
	}

	// AddContent reserves space but does not register keyboard stops. Keep each
	// button in visual order even when its row has scrolled out of the viewport.
	scroll := options.Scroll
	tileTop, tileH := headerH+5, tileSectionH-headerH-11
	var first gfx.ID
	for _, tile := range tiles {
		opt := tile.entry.option
		scroll.Items = append(scroll.Items, components.MenuScrollItem{
			ID: opt.ID, Label: opt.Label, Disabled: opt.Disabled, Top: tileTop, Height: tileH,
		})
		if first.IsZero() && !opt.Disabled {
			first = opt.ID
		}
	}
	tilesRect := menu.AddContent(tileSectionH)
	const rowGap = float32(4)
	chipInset := (chipSectionH - (2*chipH + rowGap)) / 2
	chipPrefix := local("富文本风格：", "Rich copy style: ")
	var chipsRect ui.Rect
	var kbdSlots []menuKbdSlot
	for _, entry := range entries {
		switch {
		case entry.separator:
			menu.AddSeparator()
		case entry.group != "":
			menu.AddLabel(entry.group, false)
		default:
			if first.IsZero() && !entry.option.Disabled {
				first = entry.option.ID
			}
			addMenuEntryWithKbd(&menu, canvas, entry, palette, &kbdSlots)
			if !entry.option.Disabled && canvas.Clicked(entry.option.ID) && entry.action != nil {
				if !entry.keepOpen {
					state.chrome.fileMenuOpen = false
					state.chrome.clearFileSubmenu()
				}
				entry.action()
			}
			if entry.option.ID == topExportRichHTMLID {
				top := menuRowTop(&menu, scroll) + chipInset
				for i, chip := range richChips {
					scroll.Items = append(scroll.Items, components.MenuScrollItem{
						ID: chip.id, Label: chipPrefix + chip.label,
						Top: top + float32(i/2)*(chipH+rowGap), Height: chipH,
					})
				}
				chipsRect = menu.AddContent(chipSectionH)
			}
		}
	}
	menu.AddContent(bottomPadH)

	menu.BeginContent()
	canvas.Clip(menuContentBounds(menu.Bounds()))
	if tilesRect.Height > 0 && tilesRect.Width > 0 {
		padX := float32(6)
		canvas.Label(local("导出与发布", "Export & Publish"), ui.Rect{X: tilesRect.X + padX + 2, Y: tilesRect.Y + 2, Width: max(0, tilesRect.Width-2*padX-4), Height: headerH}, gfx.TextStyle{
			Size:   palette.textSize(10.5),
			Weight: gfx.WeightSemibold,
			Color:  palette.muted,
		})
		const tileGap = float32(6)
		tileW := max(48, (tilesRect.Width-2*padX-2*tileGap)/3)
		tileY := tilesRect.Y + tileTop
		for i, t := range tiles {
			entry := t.entry
			id, disabled := entry.option.ID, entry.option.Disabled
			tr := ui.Rect{X: tilesRect.X + padX + float32(i)*(tileW+tileGap), Y: tileY, Width: tileW, Height: tileH}
			hovered := !disabled && canvas.Hovered() == id
			pressed := !disabled && canvas.Pressed() == id
			bg := palette.elevated.Mix(palette.ink, 0.035)
			border := palette.border
			iconCol := palette.inkSecondary
			titleCol := palette.ink
			subCol := palette.muted
			switch {
			case disabled:
				bg = palette.well.WithAlpha(0.35)
				iconCol, titleCol, subCol = palette.inkDisabled, palette.inkDisabled, palette.inkDisabled
			case pressed:
				bg = palette.elevated.Mix(palette.accent, 0.15)
				border = palette.elevated.Mix(palette.accent, 0.5)
				iconCol = palette.accent
			case hovered:
				bg = palette.elevated.Mix(palette.accent, 0.07)
				border = palette.elevated.Mix(palette.accent, 0.35)
				iconCol = palette.accent
			}
			canvas.RoundedBorder(tr, radiusMD, 1, border, bg)
			if canvas.FocusVisible() == id {
				canvas.RoundedBorder(tr, radiusMD, 1.5, palette.accent, ui.Color{})
			}
			canvas.DrawIcon(entry.option.Icon, ui.Rect{X: tr.X + (tr.Width-tileIcon)/2, Y: tr.Y + 6, Width: tileIcon, Height: tileIcon}, iconCol)
			canvas.LabelCenter(t.title, ui.Rect{X: tr.X + 2, Y: tr.Y + 9 + tileIcon, Width: tr.Width - 4, Height: titleH}, gfx.TextStyle{
				Size:   palette.textSize(11.5),
				Weight: gfx.WeightSemibold,
				Color:  titleCol,
			})
			canvas.LabelCenter(local(t.subZh, t.subEn), ui.Rect{X: tr.X + 2, Y: tr.Y + 9 + tileIcon + titleH, Width: tr.Width - 4, Height: captionH}, gfx.TextStyle{
				Size:  palette.textSize(10),
				Color: subCol,
			})
			hint := entry.option.Label
			if entry.option.Shortcut != "" {
				hint += " (" + entry.option.Shortcut + ")"
			}
			canvas.HitWithOptions(id, tr, entry.option.Label, gfx.HitOptions{
				Role:     gfx.RoleMenuItem,
				Disabled: disabled,
				Hint:     hint,
			})
			if !disabled && canvas.Clicked(id) && entry.action != nil {
				state.chrome.fileMenuOpen = false
				state.chrome.clearFileSubmenu()
				entry.action()
			}
		}
	}

	if chipsRect.Height > 0 && chipsRect.Width > 0 {
		padX := float32(8)
		const colGap = float32(6)
		chipW := max(60, (chipsRect.Width-2*padX-colGap)/2)
		baseY := chipsRect.Y + chipInset
		chipFont := palette.textSize(10.5)
		for i, chip := range richChips {
			col, row := i%2, i/2
			active := reg.checked(chip.cmd)
			cr := ui.Rect{
				X:      chipsRect.X + padX + float32(col)*(chipW+colGap),
				Y:      baseY + float32(row)*(chipH+rowGap),
				Width:  chipW,
				Height: chipH,
			}
			hovered := canvas.Hovered() == chip.id
			bg := palette.elevated.Mix(palette.ink, 0.035)
			border := palette.border
			fg := palette.inkSecondary
			if active {
				bg = palette.elevated.Mix(palette.accent, 0.08)
				border = palette.elevated.Mix(palette.accent, 0.42)
				fg = palette.ink
			} else if hovered {
				bg = palette.elevated.Mix(palette.ink, 0.07)
				fg = palette.ink
			}
			canvas.RoundedBorder(cr, radiusSM, 1, border, bg)
			if canvas.FocusVisible() == chip.id {
				canvas.RoundedBorder(cr, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			label := chip.label
			tw := canvas.TextWidthWeight(label, chipFont, gfx.WeightMedium)
			totalW := 10 + tw
			sx := cr.X + max(4, (cr.Width-totalW)/2)
			canvas.Rounded(ui.Rect{X: sx, Y: cr.Y + (cr.Height-6)/2, Width: 6, Height: 6}, 3, chip.color)
			canvas.Label(ellipsizeWeight(canvas, label, max(0, cr.Right()-sx-12), chipFont, gfx.WeightMedium), ui.Rect{X: sx + 10, Y: cr.Y, Width: max(0, cr.Right()-sx-12), Height: cr.Height}, gfx.TextStyle{
				Size:   chipFont,
				Weight: gfx.WeightMedium,
				Color:  fg,
			})
			canvas.HitWithOptions(chip.id, cr, chipPrefix+label, gfx.HitOptions{
				Role:     gfx.RoleMenuItem,
				Selected: active,
				Checked:  active,
			})
			if canvas.Clicked(chip.id) {
				reg.executeFromMenu(chip.cmd)
			}
		}
	}

	paintMenuKbdSlots(canvas, kbdSlots, palette)
	canvas.Unclip()
	menu.EndContent()

	if !compositionFocus.IsZero() {
		canvas.RequestFocus(compositionFocus)
		if !state.chrome.fileMenuOpen && state.focusRequest == compositionFocus {
			state.focusRequest = gfx.ID{}
		}
		return
	}
	if state.chrome.fileMenuOpen && !first.IsZero() {
		canvas.PushFocusScope(fileMenuScope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}
