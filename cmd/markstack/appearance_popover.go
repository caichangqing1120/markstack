package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
)

var (
	appearancePopoverID    = controlTree.ID(page, "appearance-popover-trigger")
	appearanceScope        = controlTree.ID(page, "appearance-popover-scope")
	appearanceBackdropID   = controlTree.ID(page, "appearance-popover-backdrop")
	popLightID             = controlTree.ID(page, "pop-appearance-light")
	popDarkID              = controlTree.ID(page, "pop-appearance-dark")
	popSystemID            = controlTree.ID(page, "pop-appearance-system")
	popScrollbarID         = controlTree.ID(page, "pop-appearance-scrollbar")
	popThemeSwatches       = controlTree.Sub(page, controlTree.Name("pop-reading-themes"))
	popLineCompactID       = controlTree.ID(page, "pop-line-compact")
	popLineStandardID      = controlTree.ID(page, "pop-line-standard")
	popLineRelaxedID       = controlTree.ID(page, "pop-line-relaxed")
	popWidthStandardID     = controlTree.ID(page, "pop-width-standard")
	popWidthWideID         = controlTree.ID(page, "pop-width-wide")
	popWidthFullID         = controlTree.ID(page, "pop-width-full")
	popFormatBarToggleID   = controlTree.ID(page, "pop-format-bar-toggle")
	popTypewriterToggleID  = controlTree.ID(page, "pop-typewriter-toggle")
	popFocusToggleID       = controlTree.ID(page, "pop-focus-toggle")
	popCJKSpacingToggleID  = controlTree.ID(page, "pop-cjk-spacing-toggle")
	statusStatsID          = controlTree.ID(page, "status-stats-trigger")
	statusStatsBackdropID  = controlTree.ID(page, "status-stats-backdrop")
	statusSaveID           = controlTree.ID(page, "status-save-indicator")
	statusFormatRestoreID  = controlTree.ID(page, "status-format-restore")
	statusTypewriterChipID = controlTree.ID(page, "status-typewriter-chip")
	statusFocusChipID      = controlTree.ID(page, "status-focus-chip")

	appearancePopoverScroll float32
)

func currentAppearanceMode(state *model) string {
	if state != nil {
		switch state.preferences.AppearanceMode {
		case "light", "dark", "system":
			return state.preferences.AppearanceMode
		}
		if effectiveDarkMode(state) {
			return "dark"
		}
	}
	return "light"
}

func resolveSystemDark(fallback bool) bool {
	switch app.SystemAppearance() {
	case app.AppearanceDark:
		return true
	case app.AppearanceLight:
		return false
	default:
		return fallback
	}
}

func applyAppearanceMode(state *model, next *session.Preferences, mode string) {
	switch mode {
	case "dark":
		next.AppearanceMode = "dark"
		next.Dark = true
	case "system":
		next.AppearanceMode = "system"
		fallback := next.Dark
		if state != nil {
			fallback = state.dark
		}
		next.Dark = resolveSystemDark(fallback)
	default:
		next.AppearanceMode = "light"
		next.Dark = false
	}
}

func (state *model) toggleAppearancePopover(anchor ui.Rect) {
	if state.chrome.appearanceOpen {
		state.chrome.appearanceOpen = false
		return
	}
	state.chrome.fileMenuOpen = false
	state.chrome.formatMenu = markdownMenu{}
	state.chrome.statsOpen = false
	state.chrome.appearanceOpen = true
	state.chrome.appearanceAnchor = anchor
	appearancePopoverScroll = 0
	state.invalidator.Invalidate()
}

func (state *model) paintAppearancePopover(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if !state.chrome.appearanceOpen {
		return
	}
	local := state.local
	prefs := state.preferences
	dark := effectiveDarkMode(state)

	const (
		width        = float32(312)
		pad          = float32(12)
		themeCols    = 4
		themeGap     = float32(6)
		themeCardH   = float32(48)
		innerNatural = float32(418)
		naturalH     = innerNatural + 2*pad // 442px
	)

	x := max(8, min(state.chrome.appearanceAnchor.X+state.chrome.appearanceAnchor.Width-width, viewport.Width-width-8))
	y := state.chrome.appearanceAnchor.Y + state.chrome.appearanceAnchor.Height + 6
	height := naturalH
	if y+height > viewport.Height-8 {
		if viewport.Height-16 >= naturalH {
			y = max(8, viewport.Height-naturalH-8)
		} else {
			y = max(8, min(y, 44))
			height = max(160, viewport.Height-y-8)
		}
	}
	box := ui.Rect{X: x, Y: y, Width: min(width, max(220, viewport.Width-16)), Height: height}

	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	canvas.PushFocusScope(appearanceScope)
	defer canvas.PopFocusScope()

	canvas.HitWithOptions(appearanceBackdropID, viewport, local("关闭外观面板", "Close appearance panel"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, PassSecondary: true, SkipFocus: true})
	if canvas.Clicked(appearanceBackdropID) {
		state.chrome.appearanceOpen = false
		state.focusRequest = appearancePopoverID
		return
	}
	paintPopoverSurface(canvas, palette, box)
	canvas.SetEscapeTarget(appearanceBackdropID)

	needsScroll := box.Height < naturalH
	bodyRect := ui.Rect{X: box.X + pad, Y: box.Y + pad, Width: max(120, box.Width-2*pad), Height: max(80, box.Height-2*pad)}
	innerW := bodyRect.Width
	var endScroll func()
	curX, curY := bodyRect.X, bodyRect.Y
	if needsScroll {
		const gutter = float32(5)
		innerW = max(100, bodyRect.Width-gutter-4)
		scrollTheme := theme
		scrollTheme.Border = palette.scrollbar
		area := components.BeginScrollArea(canvas, scrollTheme, bodyRect, ui.Size{Width: innerW, Height: innerNatural}).
			Offset(0, appearancePopoverScroll).ScrollbarSize(gutter).ReserveScrollbars().
			VerticalScrollbar(popScrollbarID, local("滚动外观设置", "Scroll appearance"), "")
		geom := area.BeginContent()
		appearancePopoverScroll = geom.OffsetY
		curY = bodyRect.Y - appearancePopoverScroll
		endScroll = func() { area.EndContent() }
	} else {
		appearancePopoverScroll = 0
	}

	sectionLabel := func(title string) {
		canvas.Label(title, ui.Rect{X: curX, Y: curY, Width: innerW, Height: 15}, gfx.TextStyle{
			Size:   palette.textSize(11),
			Weight: gfx.WeightSemibold,
			Color:  palette.muted,
		})
		curY += 19
	}

	// 1. 3-way Appearance Mode (Light / Dark / System)
	sectionLabel(local("外观模式", "Appearance"))
	paintSegmentedControl(canvas, ui.Rect{X: curX, Y: curY, Width: innerW, Height: 28}, currentAppearanceMode(state), []settingOption{
		{popLightID, "light", local("浅色", "Light"), local("浅色模式", "Light appearance")},
		{popDarkID, "dark", local("深色", "Dark"), local("深色模式", "Dark appearance")},
		{popSystemID, "system", local("跟随系统", "System"), local("跟随系统外观", "Follow system appearance")},
	}, true, palette, func(value string) {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) {
			applyAppearanceMode(state, next, value)
		})
	})
	curY += 36

	// 2. 2x4 Miniature Workbench Theme Preview Cards across all 8 builtinThemeFamilies
	sectionLabel(local("配色主题", "Theme"))
	activeTheme := canonicalThemeKey(prefs.ReadingTheme)
	cardW := (innerW - float32(themeCols-1)*themeGap) / float32(themeCols)
	for index, spec := range builtinThemeFamilies {
		col := index % themeCols
		row := index / themeCols
		cell := ui.Rect{
			X:      curX + float32(col)*(cardW+themeGap),
			Y:      curY + float32(row)*(themeCardH+themeGap),
			Width:  cardW,
			Height: themeCardH,
		}
		key := spec.Key
		active := activeTheme == key
		title := local(spec.Zh, spec.En)
		paintThemePreviewCard(canvas, popThemeSwatches.At(index), cell, spec, dark, active, true, title, palette, func() {
			state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.ReadingTheme = key })
		})
	}
	curY += 2*themeCardH + themeGap + 11

	// 3. Typography, Line Spacing & Column Width
	fontTitle := local("正文字号", "Font size")
	if state.usesSourceFont() {
		fontTitle = local("源码字号", "Source size")
	}
	size := state.activeFontSize()
	canvas.Label(fontTitle, ui.Rect{X: curX, Y: curY, Width: max(40, innerW-126), Height: 28}, gfx.TextStyle{
		Size:   palette.textSize(12),
		Weight: gfx.WeightRegular,
		Color:  palette.ink,
	})
	stepper := ui.Rect{X: curX + innerW - 122, Y: curY, Width: 122, Height: 28}
	canvas.Rounded(stepper, radiusMD, palette.well)
	step := func(delta int) func() {
		return func() { state.runFileMenuEditingAction(func() { state.zoomFont(delta) }) }
	}
	minusHint := state.keybindingHint(local("减小字号", "Decrease font size"), keybindings.FontDecrease)
	plusHint := state.keybindingHint(local("增大字号", "Increase font size"), keybindings.FontIncrease)
	resetHint := state.keybindingHint(local("重置字号 (16px)", "Reset font size (16px)"), keybindings.FontReset)
	iconButton(canvas, topFontDecreaseID, icons.Minus, "", minusHint, ui.Rect{X: stepper.X + 2, Y: stepper.Y + 2, Width: 26, Height: 24}, false, size <= session.MinFontSize, palette, step(-2))
	center := ui.Rect{X: stepper.X + 28, Y: stepper.Y + 2, Width: stepper.Width - 56, Height: 24}
	paintStyledButton(canvas, topFontResetID, strconv.Itoa(size)+" px", resetHint, gfx.Icon{}, center, btnGhost, false, false, palette, step(0))
	iconButton(canvas, topFontIncreaseID, icons.Plus, "", plusHint, ui.Rect{X: stepper.X + stepper.Width - 28, Y: stepper.Y + 2, Width: 26, Height: 24}, false, size >= session.MaxFontSize, palette, step(2))
	curY += 34

	segW := min(float32(186), max(140, innerW-76))
	canvas.Label(local("行距", "Line spacing"), ui.Rect{X: curX, Y: curY, Width: max(40, innerW-segW-8), Height: 28}, gfx.TextStyle{
		Size:   palette.textSize(12),
		Weight: gfx.WeightRegular,
		Color:  palette.ink,
	})
	paintSegmentedControl(canvas, ui.Rect{X: curX + innerW - segW, Y: curY, Width: segW, Height: 28}, prefs.LineSpacing, []settingOption{
		{popLineCompactID, "compact", local("紧凑", "Tight"), ""},
		{popLineStandardID, "standard", local("标准", "Normal"), ""},
		{popLineRelaxedID, "relaxed", local("宽松", "Loose"), ""},
	}, true, palette, func(value string) {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.LineSpacing = value })
	})
	curY += 34

	canvas.Label(local("栏宽", "Column width"), ui.Rect{X: curX, Y: curY, Width: max(40, innerW-segW-8), Height: 28}, gfx.TextStyle{
		Size:   palette.textSize(12),
		Weight: gfx.WeightRegular,
		Color:  palette.ink,
	})
	paintSegmentedControl(canvas, ui.Rect{X: curX + innerW - segW, Y: curY, Width: segW, Height: 28}, prefs.EditorWidth, []settingOption{
		{popWidthStandardID, "standard", local("标准", "Standard"), ""},
		{popWidthWideID, "wide", local("宽屏", "Wide"), ""},
		{popWidthFullID, "full", local("全宽", "Full"), ""},
	}, true, palette, func(value string) {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.EditorWidth = value })
	})
	curY += 36

	// Divider
	canvas.Fill(ui.Rect{X: curX, Y: curY, Width: innerW, Height: 1}, palette.border)
	curY += 8

	// 4. Quick Writing Toggles
	quickToggle := func(id gfx.ID, label string, checked bool, toggle func()) {
		row := ui.Rect{X: curX, Y: curY, Width: innerW, Height: 29}
		canvas.Label(label, ui.Rect{X: row.X, Y: row.Y, Width: max(40, row.Width-48), Height: row.Height}, gfx.TextStyle{
			Size:   palette.textSize(12),
			Weight: gfx.WeightRegular,
			Color:  palette.ink,
		})
		if paintSwitchControl(canvas, theme, id, row, label, checked, true, palette) {
			toggle()
		}
		curY += 30
	}
	quickToggle(popFormatBarToggleID, local("格式工具栏", "Formatting toolbar"), !prefs.HideFormatBar, func() {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.HideFormatBar = !next.HideFormatBar })
	})
	quickToggle(popTypewriterToggleID, local("打字机模式", "Typewriter mode"), prefs.TypewriterMode, func() {
		state.toggleWritingMode(true)
	})
	quickToggle(popFocusToggleID, local("专注模式", "Focus mode"), prefs.FocusMode, func() {
		state.toggleWritingMode(false)
	})
	quickToggle(popCJKSpacingToggleID, local("中西文微间距", "CJK micro-spacing"), prefs.CJKVisualSpacing, func() {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.CJKVisualSpacing = !next.CJKVisualSpacing })
	})

	if endScroll != nil {
		endScroll()
	}
}

func (state *model) paintStatsPopover(canvas *gfx.Canvas, palette colors, viewport ui.Rect, statusHeight float32) {
	if !state.chrome.statsOpen {
		return
	}
	current := state.session.Current()
	if current == nil {
		state.chrome.statsOpen = false
		return
	}
	source := current.Editor.CommittedString()
	state.stats.update(source)
	stats := &state.stats
	local := state.local

	nonSpaceChars := 0
	for _, r := range source {
		if !unicode.IsSpace(r) {
			nonSpaceChars++
		}
	}
	paragraphs := 0
	for _, block := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n\n") {
		if strings.TrimSpace(block) != "" {
			paragraphs++
		}
	}
	reading := local("0 分钟", "0 min")
	if stats.wordCount > 0 {
		units := stats.cjk*5 + (stats.wordCount-stats.cjk)*8
		if units < 2000 {
			reading = local("< 1 分钟", "< 1 min")
		} else {
			mins := (units + 1000) / 2000
			reading = fmt.Sprintf(local("约 %d 分钟", "~%d min"), mins)
		}
	}
	selected := state.selectedWordCount(stats)

	rows := []struct{ label, value string }{
		{local("总字数", "Words"), strconv.Itoa(stats.wordCount)},
		{local("中文字数", "CJK characters"), strconv.Itoa(stats.cjk)},
		{local("字符数（含空白）", "Characters"), strconv.Itoa(stats.characters)},
		{local("字符数（不含空白）", "Chars (no spaces)"), strconv.Itoa(nonSpaceChars)},
		{local("行数 / 段落", "Lines / Paragraphs"), fmt.Sprintf("%d / %d", stats.lines, paragraphs)},
		{local("预计阅读时长", "Reading time"), reading},
	}
	if selected >= 0 {
		rows = append([]struct{ label, value string }{{local("已选中字数", "Selected words"), strconv.Itoa(selected)}}, rows...)
	}

	const width = float32(276)
	const rowH = float32(26)
	goalSectionH := float32(66)
	if state.labEnabled(labFocusTimer) {
		goalSectionH = 98
	}
	height := float32(len(rows))*rowH + 44 + goalSectionH
	anchor := state.chrome.statsAnchor
	x := max(8, min(anchor.X+anchor.Width-width, viewport.Width-width-12))
	y := max(8, viewport.Height-statusHeight-height-8)
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}

	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	canvas.HitWithOptions(statusStatsBackdropID, viewport, local("关闭统计浮层", "Close statistics"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, PassSecondary: true, SkipFocus: true})
	if canvas.Clicked(statusStatsBackdropID) {
		state.chrome.statsOpen = false
		return
	}
	paintPopoverSurface(canvas, palette, box)
	canvas.Label(local("文档统计", "Document Statistics"), ui.Rect{X: box.X + 14, Y: box.Y + 10, Width: width - 28, Height: 20}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Fill(ui.Rect{X: box.X + 14, Y: box.Y + 34, Width: width - 28, Height: 1}, palette.border)
	for i, item := range rows {
		ry := box.Y + 40 + float32(i)*rowH
		canvas.Label(item.label, ui.Rect{X: box.X + 14, Y: ry, Width: width - 92, Height: rowH}, gfx.TextStyle{Size: palette.textSize(11.5), Color: palette.inkSecondary})
		vw := canvas.TextWidthWeight(item.value, palette.textSize(11.5), gfx.WeightSemibold)
		canvas.Label(item.value, ui.Rect{X: box.X + width - 14 - vw - 1, Y: ry, Width: vw + 1, Height: rowH}, gfx.TextStyle{Size: palette.textSize(11.5), Weight: gfx.WeightSemibold, Color: palette.ink})
	}
	state.paintWritingGoalSection(canvas, palette, ui.Rect{X: box.X + 14, Y: box.Y + 44 + float32(len(rows))*rowH, Width: width - 28, Height: goalSectionH - 8}, stats.wordCount)
}
