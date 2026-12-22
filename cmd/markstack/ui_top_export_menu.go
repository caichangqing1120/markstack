package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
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
	const (
		tileSectionH = float32(76)
		chipSectionH = float32(56)
		bottomPadH   = float32(4)
	)
	availH := max(140, viewport.Height-topBarHeight-12)
	cardMinW := min(float32(288), max(224, viewport.Width-8))
	width, height, rowH := measureFileMenuWithExtra(canvas, theme, entries, palette, cardMinW, max(cardMinW, min(320, viewport.Width-8)), 27, 20, availH, tileSectionH+chipSectionH+bottomPadH, true)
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

	tilesRect := menu.AddContent(tileSectionH)
	var chipsRect ui.Rect
	var first gfx.ID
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
				chipsRect = menu.AddContent(chipSectionH)
			}
		}
	}
	menu.AddContent(bottomPadH)

	// Custom card regions: top 3 tactile format tiles + 2x2 rich-copy style chip grid + kbd badges.
	type exportTileSpec struct {
		id     gfx.ID
		cmd    commandID
		icon   gfx.Icon
		title  string
		subZh  string
		subEn  string
		active bool
	}
	tiles := [3]exportTileSpec{
		{id: topExportPDFID, cmd: cmdIDFileExportPDF, icon: icons.FileDown, title: "PDF", subZh: "排版文档", subEn: "Print"},
		{id: topExportDOCXID, cmd: cmdIDFileExportDOCX, icon: icons.FileType2, title: "DOCX", subZh: "Word 文档", subEn: "Word"},
		{id: topExportHTMLID, cmd: cmdIDFileExportHTML, icon: icons.FileCode2, title: "HTML", subZh: "网页文件", subEn: "Web"},
	}
	type richChipSpec struct {
		id    gfx.ID
		cmd   commandID
		zh    string
		en    string
		color ui.Color
	}
	richChips := [4]richChipSpec{
		{id: menuRichStyleClassicID, cmd: cmdIDRichStyleClassic, zh: "经典简约", en: "Classic", color: palette.inkSecondary},
		{id: menuRichStyleBlueID, cmd: cmdIDRichStyleWeChatBlue, zh: "科技蓝", en: "WeChat Blue", color: hexRGB(0x2563EB)},
		{id: menuRichStyleEditorialID, cmd: cmdIDRichStyleEditorial, zh: "雅致社论红", en: "Editorial", color: hexRGB(0xB91C1C)},
		{id: menuRichStyleDarkID, cmd: cmdIDRichStyleDarkCode, zh: "暗夜代码框", en: "Dark Code", color: hexRGB(0x334155)},
	}

	menu.BeginContent()
	if tilesRect.Height > 0 && tilesRect.Width > 0 {
		padX := float32(6)
		canvas.Label(local("导出与发布", "Export & Publish"), ui.Rect{X: tilesRect.X + padX + 2, Y: tilesRect.Y + 2, Width: max(0, tilesRect.Width-2*padX-4), Height: 16}, gfx.TextStyle{
			Size:   palette.textSize(10.5),
			Weight: gfx.WeightSemibold,
			Color:  palette.muted,
		})
		const tileGap = float32(6)
		tileW := max(48, (tilesRect.Width-2*padX-2*tileGap)/3)
		tileY := tilesRect.Y + 21
		tileH := max(40, tilesRect.Height-25)
		for i, t := range tiles {
			entry := reg.fileEntry(t.id, t.cmd)
			disabled := entry.option.Disabled
			if first.IsZero() && !disabled {
				first = t.id
			}
			tr := ui.Rect{X: tilesRect.X + padX + float32(i)*(tileW+tileGap), Y: tileY, Width: tileW, Height: tileH}
			hovered := !disabled && canvas.Hovered() == t.id
			pressed := !disabled && canvas.Pressed() == t.id
			bg := palette.background.Mix(palette.well, 0.5)
			border := palette.border
			iconCol := palette.accent
			titleCol := palette.ink
			subCol := palette.muted
			switch {
			case disabled:
				bg = palette.well.WithAlpha(0.35)
				iconCol, titleCol, subCol = palette.inkDisabled, palette.inkDisabled, palette.inkDisabled
			case pressed:
				bg = palette.pressed
				border = palette.accent.WithAlpha(0.45)
			case hovered:
				bg = palette.hover
				border = palette.borderControl
			}
			canvas.RoundedBorder(tr, radiusMD, 1, border, bg)
			if canvas.FocusVisible() == t.id {
				canvas.RoundedBorder(tr, radiusMD, 1.5, palette.accent, ui.Color{})
			}
			canvas.DrawIcon(t.icon, ui.Rect{X: tr.X + (tr.Width-16)/2, Y: tr.Y + 7, Width: 16, Height: 16}, iconCol)
			canvas.LabelCenter(t.title, ui.Rect{X: tr.X + 2, Y: tr.Y + 25, Width: tr.Width - 4, Height: 13}, gfx.TextStyle{
				Size:   palette.textSize(11),
				Weight: gfx.WeightSemibold,
				Color:  titleCol,
			})
			canvas.LabelCenter(local(t.subZh, t.subEn), ui.Rect{X: tr.X + 2, Y: tr.Y + 37, Width: tr.Width - 4, Height: 11}, gfx.TextStyle{
				Size:  palette.textSize(9.5),
				Color: subCol,
			})
			hint := entry.option.Label
			if entry.option.Shortcut != "" {
				hint += " (" + entry.option.Shortcut + ")"
			}
			canvas.HitWithOptions(t.id, tr, entry.option.Label, gfx.HitOptions{
				Role:     gfx.RoleMenuItem,
				Disabled: disabled,
				Hint:     hint,
			})
			if !disabled && canvas.Clicked(t.id) && entry.action != nil {
				state.chrome.fileMenuOpen = false
				state.chrome.clearFileSubmenu()
				entry.action()
			}
		}
	}

	if chipsRect.Height > 0 && chipsRect.Width > 0 {
		padX := float32(8)
		const colGap = float32(6)
		const rowGap = float32(4)
		chipW := max(60, (chipsRect.Width-2*padX-colGap)/2)
		chipH := float32(22)
		baseY := chipsRect.Y + max(2, (chipsRect.Height-(2*chipH+rowGap))/2)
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
			bg := palette.well.WithAlpha(0.55)
			border := palette.border
			fg := palette.inkSecondary
			if active {
				bg = palette.selected
				border = palette.accent.WithAlpha(0.42)
				fg = palette.accent
			} else if hovered {
				bg = palette.hover
				fg = palette.ink
			}
			canvas.RoundedBorder(cr, radiusSM, 1, border, bg)
			if canvas.FocusVisible() == chip.id {
				canvas.RoundedBorder(cr, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			label := local(chip.zh, chip.en)
			tw := canvas.TextWidthWeight(label, chipFont, gfx.WeightMedium)
			totalW := 10 + tw
			sx := cr.X + max(4, (cr.Width-totalW)/2)
			canvas.Rounded(ui.Rect{X: sx, Y: cr.Y + (cr.Height-6)/2, Width: 6, Height: 6}, 3, chip.color)
			canvas.Label(ellipsizeWeight(canvas, label, max(0, cr.Right()-sx-12), chipFont, gfx.WeightMedium), ui.Rect{X: sx + 10, Y: cr.Y, Width: max(0, cr.Right()-sx-12), Height: cr.Height}, gfx.TextStyle{
				Size:   chipFont,
				Weight: gfx.WeightMedium,
				Color:  fg,
			})
			canvas.HitWithOptions(chip.id, cr, local("富文本风格：", "Rich copy style: ")+label, gfx.HitOptions{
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
