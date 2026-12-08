package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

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
)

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
	state.invalidator.Invalidate()
}

func (state *model) paintAppearancePopover(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if !state.chrome.appearanceOpen {
		return
	}
	local := state.local
	prefs := state.preferences
	const width = float32(288)
	const pad = float32(14)
	const height = float32(428)
	x := max(8, min(state.chrome.appearanceAnchor.X+state.chrome.appearanceAnchor.Width-width, viewport.Width-width-8))
	y := state.chrome.appearanceAnchor.Y + state.chrome.appearanceAnchor.Height + 6
	if y+height > viewport.Height-8 {
		y = max(8, viewport.Height-height-8)
	}
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}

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

	innerW := width - 2*pad
	curX, curY := box.X+pad, box.Y+pad
	sectionLabel := func(title string) {
		canvas.Label(title, ui.Rect{X: curX, Y: curY, Width: innerW, Height: 16}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.muted})
		curY += 20
	}

	// 1. Light / Dark Appearance
	sectionLabel(local("外观模式", "Appearance"))
	paintSegmentedControl(canvas, ui.Rect{X: curX, Y: curY, Width: innerW, Height: 30}, strconv.FormatBool(state.dark), []settingOption{
		{popLightID, "false", local("浅色", "Light"), local("浅色模式", "Light appearance")},
		{popDarkID, "true", local("深色", "Dark"), local("深色模式", "Dark appearance")},
	}, true, palette, func(value string) {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.Dark = value == "true" })
	})
	curY += 40

	// 2. Reading Themes (2x3 swatches)
	sectionLabel(local("阅读与写作主题", "Theme"))
	themes := [...]struct{ key, zh, en string }{
		{"standard", "标准", "Standard"}, {"soft", "柔和", "Soft"}, {"github", "GitHub", "GitHub"},
		{"parchment", "羊皮纸", "Parchment"}, {"academic", "典雅", "Classic"}, {"nord", "Nord", "Nord"},
	}
	const gap = float32(6)
	cardW := (innerW - 2*gap) / 3
	const cardH = float32(30)
	for index, item := range themes {
		cell := ui.Rect{X: curX + float32(index%3)*(cardW+gap), Y: curY + float32(index/3)*(cardH+gap), Width: cardW, Height: cardH}
		appStyle := readingAppearance(item.key, state.dark, palette)
		active := prefs.ReadingTheme == item.key
		id := popThemeSwatches.At(index)
		border, stroke := palette.border, float32(1)
		if active {
			border, stroke = palette.accent, 1.5
		} else if canvas.Hovered() == id {
			border = palette.borderControl
		}
		canvas.RoundedBorder(cell, radiusSM, stroke, border, appStyle.palette.background)
		dot := ui.Rect{X: cell.X + 7, Y: cell.Y + (cardH-10)/2, Width: 10, Height: 10}
		canvas.Rounded(dot, 5, appStyle.palette.accent)
		textRect := ui.Rect{X: cell.X + 21, Y: cell.Y, Width: cell.Width - 25, Height: cardH}
		weight := float32(gfx.WeightMedium)
		if active {
			weight = gfx.WeightSemibold
		}
		canvas.Label(ellipsizeWeight(canvas, local(item.zh, item.en), textRect.Width, palette.textSize(11), weight), textRect, gfx.TextStyle{Size: palette.textSize(11), Weight: weight, Color: appStyle.palette.ink})
		canvas.HitWithOptions(id, cell, local(item.zh, item.en), gfx.HitOptions{Role: gfx.RoleButton, Selected: active})
		if canvas.Clicked(id) {
			key := item.key
			state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.ReadingTheme = key })
		}
	}
	curY += 2*cardH + gap + 12

	// 3. Font Size Stepper
	fontTitle := local("正文字号", "Editor font size")
	if state.usesSourceFont() {
		fontTitle = local("源码字号", "Source font size")
	}
	size := state.activeFontSize()
	canvas.Label(fontTitle, ui.Rect{X: curX, Y: curY, Width: innerW - 126, Height: 28}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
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
	curY += 38

	// 4. Line Spacing & Page Width
	canvas.Label(local("行距", "Line height"), ui.Rect{X: curX, Y: curY, Width: 64, Height: 28}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
	paintSegmentedControl(canvas, ui.Rect{X: curX + innerW - 186, Y: curY, Width: 186, Height: 28}, prefs.LineSpacing, []settingOption{
		{popLineCompactID, "compact", local("紧凑", "Tight"), ""},
		{popLineStandardID, "standard", local("标准", "Normal"), ""},
		{popLineRelaxedID, "relaxed", local("宽松", "Loose"), ""},
	}, true, palette, func(value string) {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.LineSpacing = value })
	})
	curY += 36

	canvas.Label(local("页宽", "Page width"), ui.Rect{X: curX, Y: curY, Width: 64, Height: 28}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
	paintSegmentedControl(canvas, ui.Rect{X: curX + innerW - 186, Y: curY, Width: 186, Height: 28}, prefs.EditorWidth, []settingOption{
		{popWidthStandardID, "standard", local("标准", "Standard"), ""},
		{popWidthWideID, "wide", local("宽屏", "Wide"), ""},
		{popWidthFullID, "full", local("全宽", "Full"), ""},
	}, true, palette, func(value string) {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.EditorWidth = value })
	})
	curY += 38

	// Divider
	canvas.Fill(ui.Rect{X: curX, Y: curY, Width: innerW, Height: 1}, palette.border)
	curY += 10

	// 5. Quick Writing Toggles
	quickToggle := func(id gfx.ID, label string, checked bool, toggle func()) {
		row := ui.Rect{X: curX, Y: curY, Width: innerW, Height: 30}
		canvas.Label(label, ui.Rect{X: row.X, Y: row.Y, Width: row.Width - 46, Height: row.Height}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
		if paintSwitchControl(canvas, theme, id, row, label, checked, true, palette) {
			toggle()
		}
		curY += 32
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
	quickToggle(popCJKSpacingToggleID, local("中英微字距", "CJK micro-spacing"), prefs.CJKVisualSpacing, func() {
		state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.CJKVisualSpacing = !next.CJKVisualSpacing })
	})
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
