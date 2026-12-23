package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
)

type settingsView struct {
	state   *model
	canvas  *gfx.Canvas
	theme   ui.Theme
	palette colors
}

func softCardBorder(p colors) ui.Color {
	if p.border.Alpha >= 0.99 {
		return p.elevated.Mix(p.border, 0.45)
	}
	return p.border.WithAlpha(p.border.Alpha * 0.55)
}

func softRowDivider(p colors) ui.Color {
	if p.border.Alpha >= 0.99 {
		return p.elevated.Mix(p.border, 0.40)
	}
	return p.border.WithAlpha(p.border.Alpha * 0.48)
}

func (view settingsView) label(text string, bounds ui.Rect, size, weight float32, color ui.Color) {
	size = view.state.preferences.UISize(size)
	view.canvas.Label(ellipsizeWeight(view.canvas, text, bounds.Width, size, weight), bounds, gfx.TextStyle{Size: size, Weight: weight, Color: color})
}

const (
	settingsNavMargin    = 10
	settingsNavTextInset = 40
	settingsNavTextEnd   = 8
	settingsNavTextSize  = 13
)

func (view settingsView) navigation(id gfx.ID, icon gfx.Icon, title string, bounds ui.Rect, active, enabled bool) {
	color, weight := view.palette.inkSecondary, float32(gfx.WeightRegular)
	iconColor := view.palette.muted
	if active {
		view.canvas.Rounded(bounds, radiusMD, view.palette.elevated)
		// A short tab also marks the current section when viewed without color.
		h := min(float32(14), bounds.Height/2)
		view.canvas.Rounded(ui.Rect{X: bounds.X + 1, Y: bounds.Y + (bounds.Height-h)/2, Width: 2.5, Height: h}, 1.25, view.palette.accent)
		color, weight = view.palette.ink, gfx.WeightSemibold
		iconColor = view.palette.accent
	} else if enabled && view.canvas.Hovered() == id {
		view.canvas.Rounded(bounds, radiusMD, view.palette.hover)
		color = view.palette.ink
		iconColor = view.palette.inkSecondary
	}
	if !enabled {
		color = view.palette.inkDisabled
		iconColor = view.palette.inkDisabled
	}
	const iconSize = iconSizeMD
	view.canvas.DrawIcon(icon, ui.Rect{X: bounds.X + 12, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, iconColor)
	view.label(title, bounds.Inset(gfx.Insets{Left: settingsNavTextInset, Right: settingsNavTextEnd}), settingsNavTextSize, weight, color)
	view.tabControl(id, title, bounds, radiusMD, active, enabled)
}

func (view settingsView) tabControl(id gfx.ID, label string, bounds ui.Rect, radius float32, selected, enabled bool) {
	if enabled && view.canvas.FocusVisible() == id {
		view.canvas.RoundedBorder(bounds, radius, 1.5, view.palette.accent, ui.Color{})
	}
	view.canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{
		Role:     gfx.RoleTab,
		Hint:     label,
		Value:    label,
		Disabled: !enabled,
		Selected: selected,
	})
}

func (view settingsView) control(id gfx.ID, label string, bounds ui.Rect, radius float32, selected, enabled bool, action func()) {
	if enabled && view.canvas.FocusVisible() == id {
		view.canvas.RoundedBorder(bounds, radius, 1.5, view.palette.accent, ui.Color{})
	}
	view.canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Disabled: !enabled, Selected: selected})
	if enabled && action != nil && view.canvas.Clicked(id) {
		action()
	}
}

func (view settingsView) center(text string, bounds ui.Rect, size, weight float32, color ui.Color) {
	size = view.state.preferences.UISize(size)
	view.canvas.LabelCenter(ellipsizeWeight(view.canvas, text, bounds.Width-10, size, weight), bounds, gfx.TextStyle{Size: size, Weight: weight, Color: color})
}

func (view settingsView) value(bounds ui.Rect, value string) {
	size := view.state.preferences.UISize(12)
	value = ellipsizeWeight(view.canvas, value, bounds.Width, size, gfx.WeightRegular)
	width := view.canvas.TextWidthWeight(value, size, gfx.WeightRegular)
	bounds.X += max(0, bounds.Width-width-1)
	bounds.Width = width + 1
	view.canvas.Label(value, bounds, gfx.TextStyle{Size: size, Weight: gfx.WeightRegular, Color: view.palette.muted})
}

func (view settingsView) button(id gfx.ID, caption string, bounds ui.Rect, primary, enabled bool, action func()) {
	view.buttonNamed(id, caption, caption, bounds, primary, enabled, action)
}

func (view settingsView) buttonNamed(id gfx.ID, caption, label string, bounds ui.Rect, primary, enabled bool, action func()) {
	variant := btnSecondary
	if primary {
		variant = btnPrimary
	}
	paintStyledButton(view.canvas, id, caption, label, gfx.Icon{}, bounds, variant, false, !enabled, view.palette, action)
}

func (view settingsView) buttonVariant(id gfx.ID, caption string, icon gfx.Icon, bounds ui.Rect, variant buttonVariant, enabled bool, action func()) {
	paintStyledButton(view.canvas, id, caption, caption, icon, bounds, variant, false, !enabled, view.palette, action)
}

const (
	settingsRowHeight    = float32(43)
	settingsInset        = float32(18)
	settingsShortControl = float32(156)
	settingsLongControl  = float32(244)
)

func (view settingsView) rowH() float32 { return view.palette.scaled(settingsRowHeight) }

func (view settingsView) subRowH() float32 { return view.palette.scaled(55) }

func (view settingsView) btnH() float32 { return view.palette.scaled(30) }

func (view settingsView) headingH() float32 { return view.palette.scaled(22) }

func (view settingsView) groupGap() float32 { return view.palette.scaled(18) }

func (view settingsView) paintSearchInput(bounds ui.Rect, id gfx.ID, label, placeholder, value string) {
	focused := view.canvas.Focused() == id
	iconCol := view.palette.muted
	if focused {
		iconCol = view.palette.accent
		view.canvas.RoundedBorder(bounds, radiusMD, 1.5, view.palette.accent, view.palette.elevated)
	} else {
		idleFill := view.palette.sidebar.Mix(view.palette.ink, 0.045)
		if view.canvas.Hovered() == id {
			idleFill = view.palette.sidebar.Mix(view.palette.ink, 0.07)
		}
		view.canvas.Rounded(bounds, radiusMD, idleFill)
	}
	const iconSize = float32(13)
	view.canvas.DrawIcon(icons.Search, ui.Rect{
		X: bounds.X + 10, Y: bounds.Y + (bounds.Height-iconSize)/2,
		Width: iconSize, Height: iconSize,
	}, iconCol)
	inputTheme := view.theme
	inputTheme.Metrics.FontSizeM = view.state.preferences.UISize(12)
	contentRect := ui.Rect{X: bounds.X + 28, Y: bounds.Y, Width: max(40, bounds.Width-36), Height: bounds.Height}
	components.PaintInputContent(view.canvas, inputTheme, bounds, contentRect, components.InputSnapshot{
		ID:              id,
		Label:           label,
		Placeholder:     placeholder,
		Value:           value,
		Focused:         focused,
		PlatformEditing: focused && value != "",
		ShowCaret:       focused && value == "",
		NavigationKeys:  id == fontPickerSearchID,
	})
}

func (view settingsView) themeCardH() float32 { return view.palette.scaled(58) }

func (view settingsView) swatchesH() float32 {
	customCount := len(view.state.chrome.workspaceThemes(view.state.session.Root, view.state.settingsStore))
	totalCards := len(builtinThemeFamilies) + customCount
	rows := (totalCards + 3) / 4
	const gap = float32(8)
	return float32(rows)*view.themeCardH() + float32(max(0, rows-1))*gap
}

func typographyPreviewMetrics(prefs session.Preferences) (titleSize, bodySize, codeSize, quoteSize, lineGap, bodyH float32) {
	bodySize = float32(prefs.ReadingSize)
	if bodySize <= 0 {
		bodySize = 16
	}
	bodySize = max(12, min(22, bodySize))
	titleSize = max(14, min(25, bodySize*1.16))
	codeSize = float32(prefs.SourceSize)
	if prefs.CodeSize != 0 {
		codeSize = float32(prefs.CodeSize)
	}
	if codeSize <= 0 {
		codeSize = 14
	}
	codeSize = max(11, min(20, codeSize))
	quoteSize = max(11, min(18, bodySize*0.88))
	switch prefs.LineSpacing {
	case "compact":
		lineGap = 4
	case "relaxed":
		lineGap = 13
	default:
		lineGap = 8
	}
	titleH := titleSize * 1.32
	textH := bodySize * 1.38
	codeH := codeSize*1.35 + 8
	quoteH := quoteSize * 1.35
	bodyH = 34 + 18 + titleH + lineGap + textH + lineGap + codeH + lineGap + quoteH + 14
	return titleSize, bodySize, codeSize, quoteSize, lineGap, bodyH
}

func (view settingsView) typographyPreviewH() float32 {
	_, _, _, _, _, bodyH := typographyPreviewMetrics(view.state.preferences)
	return bodyH
}

func (view settingsView) aboutColophonH() float32 { return view.palette.scaled(148) }

func (view settingsView) aboutLinksH() float32 { return view.palette.scaled(168) }

func (view settingsView) aboutUpdateStatusH() float32 { return view.palette.scaled(72) }

func (view settingsView) groupHeight(rows, subRows int) float32 {
	return view.headingH() + float32(rows)*view.rowH() + float32(subRows)*view.subRowH()
}

func (view settingsView) contentHeight() float32 {
	const bottomPad = float32(20)
	switch view.state.settings.section {
	case settingsExport:
		return view.templateHeight() + bottomPad
	case settingsWriting:
		return view.groupHeight(8, 2) + view.groupGap() +
			view.headingH() + view.typographyPreviewH() + view.groupGap() +
			view.groupHeight(3, 0) + view.groupGap() +
			view.groupHeight(4, 0) + view.groupGap() +
			view.groupHeight(6, 0) + view.groupGap() +
			view.groupHeight(0, 2) + view.groupGap() +
			view.groupHeight(2, 0) + view.groupGap() +
			view.groupHeight(0, 3) + bottomPad
	case settingsShortcuts:
		return view.shortcutsContentHeight() + bottomPad
	case settingsImageHost:
		return view.credentialStorageHeight() + view.groupGap() + view.groupHeight(view.imageHostRows(), 0) + bottomPad
	case settingsSync:
		return view.syncSectionContentHeight() + bottomPad
	case settingsAI:
		return view.aiSectionContentHeight() + bottomPad
	case settingsMCP:
		if view.state.labEnabled(labMCPServer) {
			return view.mcpSectionContentHeight() + bottomPad
		}
		return view.labsSectionContentHeight() + bottomPad
	case settingsLabs:
		return view.labsSectionContentHeight() + bottomPad
	case settingsAbout:
		updatesH := view.headingH() + 3*view.rowH() + view.subRowH() + view.aboutUpdateStatusH() + view.aboutUpdateNotesPreviewH()
		return view.aboutColophonH() + view.groupGap() +
			updatesH + view.groupGap() +
			releaseHistoryHeight(view) + view.groupGap() +
			view.headingH() + view.aboutLinksH() + bottomPad
	default:
		return view.groupHeight(1, 0) + 10 + view.swatchesH() + view.groupGap() +
			view.groupHeight(3, 3) + view.groupGap() +
			view.groupHeight(3, 3) + view.groupGap() + view.groupHeight(0, 4) + view.groupGap() +
			view.groupHeight(2, 2) + view.groupGap() +
			view.groupHeight(integrationRows(), 0) + bottomPad
	}
}

func (view settingsView) heading(bounds ui.Rect, title string) {
	view.label(title, ui.Rect{X: bounds.X + 4, Y: bounds.Y, Width: bounds.Width - 8, Height: view.headingH() - 4}, 11.5, gfx.WeightSemibold, view.palette.inkSecondary)
}

func (view settingsView) groupSized(bounds ui.Rect, title string, bodyHeight float32) ui.Rect {
	view.heading(bounds, title)
	bounds.Y += view.headingH()
	bounds.Height = bodyHeight
	view.canvas.RoundedBorder(bounds, radiusCard, 1, softCardBorder(view.palette), view.palette.elevated)
	return bounds
}

func (view settingsView) group(bounds ui.Rect, title string, rows int) ui.Rect {
	return view.groupSized(bounds, title, float32(rows)*view.rowH())
}

func (view settingsView) cardRowAt(card ui.Rect, y, height float32, divider bool) ui.Rect {
	row := ui.Rect{X: card.X + settingsInset, Y: y, Width: card.Width - 2*settingsInset, Height: height}
	if divider {
		view.canvas.Fill(ui.Rect{X: row.X, Y: row.Y, Width: row.Width, Height: 1}, softRowDivider(view.palette))
	}
	return row
}

func (view settingsView) cardRow(card ui.Rect, index int) ui.Rect {
	return view.cardRowAt(card, card.Y+float32(index)*view.rowH(), view.rowH(), index > 0)
}

func (view settingsView) rowAt(card ui.Rect, y, height float32, divider bool, label, subtitle string, controlWidth float32) ui.Rect {
	row := view.cardRowAt(card, y, height, divider)
	controlWidth = min(controlWidth, row.Width)
	textW := max(0, row.Width-controlWidth-16)
	if label != "" {
		if subtitle == "" {
			view.label(label, ui.Rect{X: row.X, Y: row.Y, Width: textW, Height: row.Height}, 13, gfx.WeightRegular, view.palette.ink)
		} else {
			top := row.Y + (row.Height-view.palette.scaled(36))/2
			view.label(label, ui.Rect{X: row.X, Y: top, Width: textW, Height: view.palette.scaled(19)}, 13, gfx.WeightRegular, view.palette.ink)
			view.label(subtitle, ui.Rect{X: row.X, Y: top + view.palette.scaled(19), Width: textW, Height: view.palette.scaled(17)}, 11, gfx.WeightRegular, view.palette.muted)
		}
	}
	btnH := view.btnH()
	return ui.Rect{X: row.X + row.Width - controlWidth, Y: row.Y + (row.Height-btnH)/2, Width: controlWidth, Height: btnH}
}

func (view settingsView) row(card ui.Rect, index int, label string, controlWidth float32) ui.Rect {
	return view.rowAt(card, card.Y+float32(index)*view.rowH(), view.rowH(), index > 0, label, "", controlWidth)
}

type settingOption struct {
	id                    gfx.ID
	value, caption, label string
}

func (view settingsView) options(bounds ui.Rect, current string, options []settingOption, apply func(*session.Preferences, string)) {
	view.segments(bounds, current, options, true, func(value string) {
		view.change(func(next *session.Preferences) { apply(next, value) })
	})
}

func (view settingsView) segments(bounds ui.Rect, current string, options []settingOption, enabled bool, apply func(string)) {
	paintSegmentedControl(view.canvas, bounds, current, options, enabled, view.palette, apply)
}

func (view settingsView) change(apply func(*session.Preferences)) {
	next := view.state.preferences
	apply(&next)
	view.state.changeSettings(next)
}

func (view settingsView) toggle(id gfx.ID, bounds ui.Rect, label string, checked bool, apply func(*session.Preferences)) {
	if view.switchControl(id, bounds, label, checked, true) {
		view.change(apply)
	}
}

func (view settingsView) switchControl(id gfx.ID, bounds ui.Rect, label string, checked, enabled bool) bool {
	return paintSwitchControl(view.canvas, view.theme, id, bounds, label, checked, enabled, view.palette)
}
