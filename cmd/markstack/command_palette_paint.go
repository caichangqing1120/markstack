package main

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/chromestate"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
)

func besideKeyLabel() string {
	if keybindings.CurrentPlatform() == keybindings.PlatformDarwin {
		return "⌥↵"
	}
	return "Alt+Enter"
}

func paintPaletteFooter(canvas *gfx.Canvas, box ui.Rect, footerY, footerH float32, local func(string, string) string, palette colors, beside bool) {
	type action struct {
		key, label string
	}
	items := []action{
		{"↑↓", local("选择", "Select")},
		{"↵", local("执行", "Run")},
	}
	if beside {
		items = append(items, action{besideKeyLabel(), local("在旁边打开", "Open to the Side")})
	}
	items = append(items, action{"Esc", local("关闭", "Close")})
	capH, _, _ := kbdMetrics(true, palette)
	centerY := footerY + footerH/2
	labelFont := palette.textSize(11)
	x := box.X + 14
	rightLimit := box.X + box.Width - 14
	for idx, item := range items {
		if idx > 0 {
			dotW := canvas.TextWidthWeight("·", labelFont, gfx.WeightRegular)
			if x+dotW+16 > rightLimit {
				break
			}
			canvas.LabelCenter("·", ui.Rect{X: x, Y: footerY, Width: dotW + 12, Height: footerH}, gfx.TextStyle{
				Size:  labelFont,
				Color: palette.muted.WithAlpha(0.65),
			})
			x += dotW + 12
		}
		capW := kbdWidth(canvas, item.key, true, palette)
		textW := canvas.TextWidthWeight(item.label, labelFont, gfx.WeightRegular)
		if x+capW+5+textW > rightLimit {
			break
		}
		paintKbd(canvas, item.key, ui.Rect{
			X:      x,
			Y:      centerY - capH/2,
			Width:  capW,
			Height: capH,
		}, true, false, palette)
		x += capW + 5
		canvas.Label(item.label, ui.Rect{
			X:      x,
			Y:      footerY,
			Width:  textW + 2,
			Height: footerH,
		}, gfx.TextStyle{
			Size:   labelFont,
			Weight: gfx.WeightRegular,
			Color:  palette.muted,
		})
		x += textW + 2
	}
}
func (p paletteController) paint(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	state := p.state
	panel := &state.palette
	if panel.query == nil {
		return
	}
	p.filter()
	local := state.local
	title := local("命令面板", "Command Palette")
	placeholder := local("搜索命令、文档、大纲或主题…", "Search commands, files, headings, or themes…")
	switch panel.mode {
	case paletteModeReference:
		title = local("在参考栏中查找", "Find in reference")
		placeholder = local("输入正文，留空查看章节…", "Find text or leave blank for headings…")
	case paletteModeFiles:
		title = local("快速打开文件", "Quick Open File")
	case paletteModeHeadings:
		title = local("跳转文档标题", "Jump to Heading")
		placeholder = local("过滤当前文档大纲标题…", "Filter headings in current document…")
	}

	rows := min(paletteVisibleRows, max(1, len(panel.results)))
	maxAvailRows := max(1, int((viewport.Height-24-paletteHeaderH-paletteFooterH-12)/paletteRowHeight))
	rows = min(rows, maxAvailRows)

	width := min(paletteModalWidth, max(240, viewport.Width-32))
	height := paletteHeaderH + paletteFooterH + float32(rows*paletteRowHeight) + 12
	maxY := max(12, viewport.Height-height-12)
	// Anchor the field while the result list shrinks as the user types.
	fullHeight := paletteHeaderH + paletteFooterH + float32(min(paletteVisibleRows, maxAvailRows)*paletteRowHeight) + 12
	box := ui.Rect{
		X:      viewport.X + (viewport.Width-width)/2,
		Y:      min(maxY, max(36, (viewport.Height-fullHeight)*0.34)),
		Width:  width,
		Height: height,
	}

	canvas.PushLayer(layerCommandPalette)
	defer canvas.PopLayer()
	canvas.PushFocusScope(paletteScope)
	defer canvas.PopFocusScope()
	canvas.TrapFocus(paletteScope)
	canvas.Fill(viewport, palette.backdrop)
	canvas.HitWithOptions(paletteBackdrop, viewport, local("关闭面板", "Close palette"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
	_, composing := panel.query.Composition()
	if !composing && canvas.Clicked(paletteBackdrop) {
		canvas.AfterPaint(func() { p.finish(-1) })
	}
	canvas.Elevate(box, radiusLG, gfx.ShadowLG)
	canvas.RoundedBorder(box, radiusLG, 1, palette.borderControl, palette.elevated)
	canvas.Block(box)

	// Spotlight / Linear unified search header
	searchIcon := icons.Search
	if panel.mode == paletteModeReference {
		searchIcon = icons.FindInPage
	}
	canvas.DrawIcon(searchIcon, ui.Rect{X: box.X + 14, Y: box.Y + (paletteHeaderH-16)/2, Width: 16, Height: 16}, palette.muted)
	escW := paintKbdRight(canvas, "Esc", box.X+width-14, box.Y+paletteHeaderH/2, false, false, palette)

	field := ui.Rect{X: box.X + 38, Y: box.Y + 8, Width: max(60, width-38-escW-22), Height: paletteHeaderH - 16}
	inputTheme := theme
	inputTheme.Input = ui.Color{}
	inputTheme.Border = ui.Color{}
	inputTheme.Ring = ui.Color{}
	inputTheme.Metrics.FontSizeM = palette.textSize(14)
	focused := canvas.Focused() == paletteInputID
	components.PaintInput(canvas, inputTheme, field, components.InputSnapshot{
		ID: paletteInputID, Label: title, Placeholder: placeholder, Value: panel.query.String(),
		Focused: focused, PlatformEditing: focused && panel.query.String() != "", ShowCaret: focused, NavigationKeys: true,
	})
	canvas.SetInitialFocus(paletteInputID)
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + paletteHeaderH, Width: width - 2, Height: 1}, palette.border)

	panel.list = ui.Rect{X: box.X + 8, Y: box.Y + paletteHeaderH + 6, Width: width - 16, Height: float32(rows * paletteRowHeight)}
	if len(panel.results) == 0 {
		canvas.LabelCenter(local("无匹配结果", "No matches"), ui.Rect{X: box.X + 12, Y: panel.list.Y, Width: width - 24, Height: paletteRowHeight}, gfx.TextStyle{Size: palette.textSize(13), Color: palette.muted})
	}
	for index := panel.first; index < min(len(panel.results), panel.first+rows); index++ {
		entry := panel.entries[panel.results[index]]
		id := paletteRows.At(index)
		rowSlot := ui.Rect{X: panel.list.X, Y: panel.list.Y + float32(index-panel.first)*paletteRowHeight, Width: panel.list.Width, Height: paletteRowHeight}
		row := ui.Rect{X: rowSlot.X, Y: rowSlot.Y + 1, Width: rowSlot.Width, Height: paletteRowHeight - 2}
		selected := index == panel.selected
		hovered := canvas.Hovered() == id
		if selected {
			canvas.Rounded(row, radiusMD, palette.selected)
		} else if hovered {
			canvas.Rounded(row, radiusMD, palette.hover)
		}

		if entry.beside != nil {
			row.Width -= 31
		}
		// 6px inner horizontal padding inside the 8px-radius row
		inner := row.Inset(gfx.Insets{Left: 6, Right: 6})
		curX := inner.X
		rightX := inner.Right()
		centerY := row.Y + row.Height/2

		// Prefer the action icon to the category fallback.
		const iconSize = float32(17)
		ic := entry.icon
		if !ic.HasContent() {
			ic = paletteCategoryDefaultIcon(entry.category)
		}
		iconColor := palette.muted
		if selected {
			iconColor = palette.accent
		} else if hovered {
			iconColor = palette.inkSecondary
		}
		canvas.DrawIcon(ic, ui.Rect{
			X:      curX,
			Y:      centerY - iconSize/2,
			Width:  iconSize,
			Height: iconSize,
		}, iconColor)
		curX += iconSize + 8

		// 2. Quiet soft-tinted category badge
		catText := paletteCategoryBadge(entry.category, local)
		if entry.frequent && panel.lastQuery == "" {
			catText = local("常用", "Frequent")
		}
		catFont := palette.textSize(10.5)
		catW := canvas.TextWidthWeight(catText, catFont, gfx.WeightMedium) + 12
		catRect := ui.Rect{
			X:      curX,
			Y:      centerY - 9,
			Width:  catW,
			Height: 18,
		}
		catFill, catFg := palette.well.WithAlpha(0.68), palette.inkSecondary
		if selected {
			catFill, catFg = palette.elevated.Mix(palette.accent, 0.15), palette.accent
		}
		canvas.Rounded(catRect, 4.5, catFill)
		canvas.LabelCenter(catText, catRect, gfx.TextStyle{
			Size:   catFont,
			Weight: gfx.WeightMedium,
			Color:  catFg,
		})
		curX += catW + 8

		// 3. Trailing tactile shortcut badge or subtle Current badge on active open document
		if entry.current {
			curLabel := local("当前", "Current")
			curFont := palette.textSize(10.5)
			curW := canvas.TextWidthWeight(curLabel, curFont, gfx.WeightMedium) + 12
			curRect := ui.Rect{
				X:      rightX - curW,
				Y:      centerY - 9,
				Width:  curW,
				Height: 18,
			}
			canvas.Rounded(curRect, 4.5, palette.selected)
			canvas.LabelCenter(curLabel, curRect, gfx.TextStyle{
				Size:   curFont,
				Weight: gfx.WeightMedium,
				Color:  palette.accent,
			})
			rightX -= curW + 8
		} else if entry.shortcut != "" {
			kbdW := paintKbdRight(canvas, entry.shortcut, rightX, centerY, true, selected, palette)
			if kbdW > 0 {
				rightX -= kbdW + 8
			}
		}

		// 4. Crisp Regular/Medium primary title + muted detail/path when present
		if entry.indent > 0 {
			indentPx := float32(min(entry.indent, 4)) * 10
			if curX+indentPx < rightX-48 {
				curX += indentPx
			}
		}
		label := local(entry.zh, entry.en)
		if entry.category == paletteCatFile {
			label = state.preferences.NavigationDocumentTitle(label)
		}
		availW := max(24, rightX-curX)
		titleFont := palette.textSize(13)
		titleWeight := float32(gfx.WeightRegular)
		if selected {
			titleWeight = gfx.WeightMedium
		}
		titleSpace := availW
		if entry.category == paletteCatFile && entry.detail != "" {
			titleSpace = max(24, availW-min(170, availW*.46))
		}
		titleStr := ellipsizeWeight(canvas, label, titleSpace, titleFont, titleWeight)
		titleW := min(availW, canvas.TextWidthWeight(titleStr, titleFont, titleWeight)+2)
		paintPaletteMatch(canvas, panel.lastQuery, palette.accent, titleStr, ui.Rect{
			X:      curX,
			Y:      row.Y,
			Width:  titleW,
			Height: row.Height,
		}, gfx.TextStyle{
			Size:   titleFont,
			Weight: titleWeight,
			Color:  palette.ink,
		})

		detail := entry.detail
		if query := []rune(panel.lastQuery); len(query) > 0 && chromestate.PaletteScore(query, label) == 0 && chromestate.PaletteScore(query, detail) == 0 {
			if chromestate.PaletteScore(query, entry.en) > 0 {
				detail = entry.en
			} else if chromestate.PaletteScore(query, entry.zh) > 0 {
				detail = entry.zh
			}
		}
		if detail == "" && entry.badge != "" && panel.mode != paletteModeHeadings {
			detail = entry.badge
		} else if detail == "" && panel.mode == paletteModeHeadings && entry.indent >= 3 {
			detail = entry.badge
		}
		if detail != "" {
			detailX := curX + titleW + 8
			detailW := rightX - detailX
			if detailW >= 42 {
				detailFont := palette.textSize(11.5)
				if entry.category == paletteCatFile && strings.HasSuffix(detail, entry.en) && len(detail) > len(entry.en) {
					detail = strings.TrimSuffix(detail, entry.en)
				}
				paintPaletteMatch(canvas, panel.lastQuery, palette.accent, ellipsize(canvas, detail, detailW, detailFont), ui.Rect{
					X:      detailX,
					Y:      row.Y,
					Width:  detailW,
					Height: row.Height,
				}, gfx.TextStyle{
					Size:   detailFont,
					Weight: gfx.WeightRegular,
					Color:  palette.muted,
				})
			}
		}

		canvas.HitWithOptions(id, rowSlot, label, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Selected: selected, Hint: entry.detail})
		if entry.beside != nil {
			paintSideAction(canvas, palette, refPaletteButtons.At(index), rowSlot.Inset(gfx.Insets{Right: 5}), local("在旁边打开", "Open to the Side")+" · "+besideKeyLabel(), !composing, func() { p.finishBeside(index) })
		}
		if !composing && canvas.Clicked(id) {
			chosen := index
			canvas.AfterPaint(func() { p.finish(chosen) })
		}
	}

	footerY := box.Y + height - paletteFooterH
	canvas.Fill(ui.Rect{X: box.X + 1, Y: footerY, Width: width - 2, Height: 1}, palette.border)
	beside := panel.selected >= 0 && panel.selected < len(panel.results) && panel.entries[panel.results[panel.selected]].beside != nil && !composing
	paintPaletteFooter(canvas, box, footerY, paletteFooterH, local, palette, beside)
}
func (state *model) paletteCtrl() paletteController {
	return paletteController{state: state}
}

// shortcutStylePaletteEntries switch the shortcut style from the palette.
func shortcutStylePaletteEntries(state *model) []paletteEntry {
	current := state.preferences.Shortcuts.Style()
	entry := func(style keybindings.Style, zh, en string) paletteEntry {
		return paletteEntry{
			zh:       zh,
			en:       en,
			category: paletteCatCommand,
			icon:     icons.Keyboard,
			current:  current == style,
			run:      func() { state.shortcutCtrl().switchFromPalette(style) },
		}
	}
	return []paletteEntry{
		entry(keybindings.StyleDefault, "快捷键风格：MarkStack 默认", "Shortcut Style: MarkStack Default"),
		entry(keybindings.StyleTypora, "快捷键风格：Typora", "Shortcut Style: Typora"),
		entry(keybindings.StyleVSCode, "快捷键风格：VS Code", "Shortcut Style: VS Code"),
	}
}
