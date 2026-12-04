package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
)

var (
	lineSpacingCompactID      = controlTree.ID(page, "line-spacing-compact")
	lineSpacingStandardID     = controlTree.ID(page, "line-spacing-standard")
	lineSpacingRelaxedID      = controlTree.ID(page, "line-spacing-relaxed")
	editorWidthStandardID     = controlTree.ID(page, "editor-width-standard")
	editorWidthWideID         = controlTree.ID(page, "editor-width-wide")
	editorWidthFullID         = controlTree.ID(page, "editor-width-full")
	typewriterToggleID        = controlTree.ID(page, "typewriter-toggle")
	focusModeToggleID         = controlTree.ID(page, "focus-mode-toggle")
	menuTypewriterID          = controlTree.ID(page, "menu-typewriter")
	menuFocusModeID           = controlTree.ID(page, "menu-focus-mode")
	settingsGeneralID         = controlTree.ID(page, "settings-general")
	settingsWritingID         = controlTree.ID(page, "settings-writing")
	settingsShortcutsID       = controlTree.ID(page, "settings-shortcuts")
	settingsAboutID           = controlTree.ID(page, "settings-about")
	settingsAIID              = controlTree.ID(page, "settings-ai")
	settingsMCPID             = controlTree.ID(page, "settings-mcp")
	settingsScrollbarID       = controlTree.ID(page, "settings-scrollbar")
	shortcutBindingButtons    = controlTree.Sub(page, controlTree.Name("shortcut-binding"))
	shortcutResetButtons      = controlTree.Sub(page, controlTree.Name("shortcut-reset"))
	resetShortcutsID          = controlTree.ID(page, "reset-shortcuts")
	cancelResetShortcutsID    = controlTree.ID(page, "cancel-reset-shortcuts")
	confirmResetShortcutsID   = controlTree.ID(page, "confirm-reset-shortcuts")
	languageSystemID          = controlTree.ID(page, "language-system")
	languageChineseID         = controlTree.ID(page, "language-chinese")
	languageEnglishID         = controlTree.ID(page, "language-english")
	textSmallID               = controlTree.ID(page, "ui-text-small")
	textMediumID              = controlTree.ID(page, "ui-text-medium")
	textLargeID               = controlTree.ID(page, "ui-text-large")
	tabNumbersID              = controlTree.ID(page, "tab-numbers")
	alwaysShowTabsID          = controlTree.ID(page, "always-show-tabs")
	pdfHeaderID               = controlTree.ID(page, "pdf-header")
	pdfFooterID               = controlTree.ID(page, "pdf-footer")
	pdfTOCID                  = controlTree.ID(page, "pdf-toc")
	pdfStandardID             = controlTree.ID(page, "pdf-standard")
	pdfCompactID              = controlTree.ID(page, "pdf-compact")
	pdfAcademicID             = controlTree.ID(page, "pdf-academic")
	configDirectoryID         = controlTree.ID(page, "config-directory")
	resetPreferencesID        = controlTree.ID(page, "reset-preferences")
	cancelResetPreferencesID  = controlTree.ID(page, "reset-preferences-cancel")
	confirmResetPreferencesID = controlTree.ID(page, "reset-preferences-confirm")
	readingGitHubID           = controlTree.ID(page, "reading-github")
	readingParchmentID        = controlTree.ID(page, "reading-parchment")
	readingAcademicID         = controlTree.ID(page, "reading-academic")
	readingNordID             = controlTree.ID(page, "reading-nord")
)

type settingsSection uint8

const (
	settingsGeneral settingsSection = iota
	settingsWriting
	settingsShortcuts
	settingsImageHost
	settingsAbout
	settingsAI
	settingsMCP
)

type settingsPanel struct {
	section           settingsSection
	reset             bool
	capturing         keybindings.Action
	shortcutsResetAll bool
	feedback          string
	scroll            float32
	scrollbar         components.ScrollAreaGeometry
	dragging          bool
	thumbGrab         float32
}

func (state *model) local(zh, english string) string {
	if state.preferences.Language == "en" || state.preferences.Language == "system" && state.systemEnglish {
		return english
	}
	return zh
}

func prefersEnglish(languages []string) bool {
	for _, language := range languages {
		base, _, _ := strings.Cut(strings.ToLower(language), "-")
		switch base {
		case "en":
			return true
		case "zh":
			return false
		}
	}
	return len(languages) != 0
}

func (state *model) uiSize(size float32) float32 {
	switch state.preferences.UITextSize {
	case "small":
		return size * 0.92
	case "large":
		return size * 1.12
	default:
		return size
	}
}

func (state *model) toggleWritingMode(typewriter bool) {
	next := state.preferences
	if typewriter {
		next.TypewriterMode = !next.TypewriterMode
	} else {
		next.FocusMode = !next.FocusMode
	}
	state.changeSettings(next)
}

func (state *model) enablePreferences(store session.PreferencesStore) error {
	state.settingsStore = &store
	loaded, err := store.Load()
	if err != nil {
		return err
	}
	state.preferences = loaded
	state.dark = loaded.Dark
	state.applyNativeAppearance()
	syncNativeLocale(state.preferences.Language)
	return nil
}

func (state *model) applyPreferences(next session.Preferences) error {
	if !next.Valid() {
		return session.ErrCorruptPreferences
	}
	channelChanged := next.UpdateChannel != state.preferences.UpdateChannel
	if channelChanged && (state.updates.busy() || state.updates.refreshCancel != nil) {
		return errors.New("update channel cannot change while an update is running")
	}
	if state.settingsStore != nil {
		if err := state.settingsStore.Save(next); err != nil {
			return err
		}
	}
	if next.Dark != state.dark || next.ReadingSize != state.preferences.ReadingSize || next.LineSpacing != state.preferences.LineSpacing || next.EditorWidth != state.preferences.EditorWidth || next.ReadingTheme != state.preferences.ReadingTheme || next.HideFormatBar != state.preferences.HideFormatBar {
		state.captureTableLayoutAnchor()
	}
	autoUpdateChanged := next.AutoUpdate != state.preferences.AutoUpdate
	state.preferences = next
	syncNativeLocale(next.Language)
	if channelChanged {
		state.switchUpdateChannel()
	} else if autoUpdateChanged {
		if next.AutoUpdate {
			state.armAutomaticUpdate(state.updates.firstDelay())
			if state.updates.offer != nil && state.updates.prepared == nil && !state.updates.busy() {
				state.updates.automatic = true
				state.startUpdateDownload()
			}
		} else {
			state.stopAutomaticUpdates()
		}
	}
	if !next.TypewriterMode {
		state.writing = writingMotion{}
		state.sourceShift = 0
	}
	if !next.AutoSave {
		state.stopAutoSave()
	}
	state.dark = next.Dark
	state.applyNativeAppearance()
	state.invalidator.Invalidate()
	return nil
}

func (state *model) applyNativeAppearance() {
	appearance := app.AppearanceLight
	if state.dark {
		appearance = app.AppearanceDark
	}
	app.SetNativeAppearance(appearance)
}

func defaultPreferencesStore() (session.PreferencesStore, error) {
	if path := os.Getenv("MARKSTACK_SETTINGS_PATH"); path != "" {
		return session.PreferencesStore{Path: path}, nil
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return session.PreferencesStore{}, err
	}
	return session.PreferencesStore{Path: filepath.Join(root, "MarkStack", "settings.json")}, nil
}

func preferencesEnabled() bool {
	return os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_SETTINGS_PATH") != ""
}

func (state *model) sourceSize() float32 {
	return float32(state.preferences.SourceSize)
}

func (state *model) readingSize() float32 {
	return float32(state.preferences.ReadingSize)
}

func (state *model) markdownBodyLineHeight(size float32) float32 {
	switch state.preferences.LineSpacing {
	case "compact":
		return size * 1.45
	case "relaxed":
		return size * 1.85
	}
	if state.preferences.ReadingTheme == "academic" {
		return size * (29.0 / 16)
	}
	return size * (26.0 / 16)
}

func (state *model) readingPalette(palette colors) colors {
	if (state.mode != readMode && state.mode != splitMode) || state.preferences.ReadingTheme != "soft" {
		return palette
	}
	if state.dark {
		palette.background = ui.RGB(41, 47, 46)
		palette.ink = ui.RGB(233, 238, 235)
		palette.muted = ui.RGB(171, 184, 178)
	} else {
		palette.background = ui.RGB(241, 246, 244)
		palette.ink = ui.RGB(43, 55, 53)
		palette.muted = ui.RGB(107, 126, 120)
	}
	return palette
}

func (state *model) openSettings() {
	state.openSettingsSection(settingsGeneral)
}

func (state *model) openSettingsSection(section settingsSection) {
	state.closeAISwitcher(false)
	state.fileMenuOpen = false
	state.recentOpen = false
	state.selectSettingsSection(section)
	state.settingsOpen = true
	state.invalidator.Invalidate()
}

func (state *model) selectSettingsSection(section settingsSection) {
	state.imageHost.closeForm()
	state.closeAIMCPForm()
	state.settings = settingsPanel{section: section}
	if section == settingsImageHost {
		state.initImageHostForm()
	} else if section == settingsAI || section == settingsMCP {
		state.initAIMCPForm()
	}
}

func (state *model) changeSettings(next session.Preferences) {
	if err := state.applyPreferences(next); err != nil {
		state.settingsError = state.settingsErrorText(err)
		state.message = state.settingsError
		return
	}
	if state.message == state.settingsError {
		state.message = ""
	}
	state.settingsError = ""
}

func (state *model) settingsErrorText(err error) string {
	switch {
	case errors.Is(err, session.ErrUnsafePreferencesPath):
		return state.local("设置文件路径或权限不安全，未更改", "Settings path or permissions are unsafe; no changes made")
	case errors.Is(err, session.ErrCorruptPreferences):
		return state.local("设置文件已损坏，未覆盖原文件", "Settings file is corrupt; the original was not overwritten")
	default:
		return state.local("设置保存失败：", "Couldn't save settings: ") + err.Error()
	}
}

func (state *model) paintSettings(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if !state.settingsOpen {
		return
	}
	canvas.PushLayer(11)
	canvas.PushFocusScope(settingsScope)
	defer canvas.PopLayer()
	defer canvas.PopFocusScope()
	canvas.TrapFocus(settingsScope)
	view := settingsView{state: state, canvas: canvas, theme: theme, palette: palette}
	canDismiss := !state.updates.installing
	closeLabel := state.local("关闭设置", "Close Settings")
	const sidebarWidth = float32(192)
	width, height := min(float32(780), viewport.Width-48), min(float32(548), viewport.Height-48)
	box, dismissed := paintModalSurface(canvas, palette, viewport, settingsBackdropID, closeLabel, canDismiss, width, height, palette.bar)
	if dismissed {
		state.dismissSettings()
		return
	}
	// Sidebar surface clipped neatly to the modal's rounded left edge
	canvas.Clip(ui.Rect{X: box.X, Y: box.Y, Width: sidebarWidth, Height: box.Height})
	canvas.Rounded(box, radiusLG, palette.sidebar)
	canvas.Unclip()
	canvas.RoundedBorder(box, radiusLG, 1, palette.borderControl, ui.Color{})
	canvas.Fill(ui.Rect{X: box.X + sidebarWidth, Y: box.Y + 1, Width: 1, Height: height - 2}, palette.border)
	panel := &state.settings
	local := state.local
	view.label(local("设置", "Settings"), ui.Rect{X: box.X + 20, Y: box.Y + 18, Width: sidebarWidth - 40, Height: 28}, 15, gfx.WeightSemibold, palette.ink)
	closeBounds := ui.Rect{X: box.X + width - 44, Y: box.Y + 16, Width: 28, Height: 28}
	iconButton(canvas, settingsCloseID, icons.X, "", closeLabel, closeBounds, false, !canDismiss, palette, state.dismissSettings)
	if canDismiss {
		canvas.SetInitialFocus(settingsCloseID)
		canvas.SetEscapeTarget(settingsCloseID)
	}
	tabs := [...]struct {
		id             gfx.ID
		icon           gfx.Icon
		name, subtitle string
	}{
		{settingsGeneralID, icons.Settings2, local("外观与通用", "General"), local("外观、语言与应用偏好", "Appearance, language, and app preferences")},
		{settingsWritingID, icons.Pencil, local("写作与导出", "Writing & Export"), local("编辑体验、阅读主题与 PDF 排版", "Editor behavior, reading themes, and PDF layout")},
		{settingsShortcutsID, icons.Keyboard, local("快捷键", "Keyboard Shortcuts"), local("查看与自定义快捷键", "View and customize keyboard shortcuts")},
		{settingsImageHostID, icons.CloudUpload, local("图片上传", "Image Upload"), local("本地保存与云端对象存储配置", "Local saving and cloud upload settings")},
		{settingsAboutID, icons.Info, local("关于与更新", "About & Updates"), local("版本、诊断信息与软件更新", "Version, diagnostics, and software updates")},
		{settingsAIID, icons.NotebookPen, local("AI 助手", "AI Assistant"), local("模型服务商与默认模型配置", "Model providers and default model")},
		{settingsMCPID, icons.Workflow, "MCP", local("本地 MCP 服务与外部只读资源", "Local MCP server and external read-only resources")},
	}
	navEnabled := canDismiss && !panel.reset && !panel.shortcutsResetAll
	if navEnabled {
		for index, item := range tabs {
			if section := settingsSection(index); section != panel.section && canvas.Clicked(item.id) {
				state.selectSettingsSection(section)
				break
			}
		}
	}
	navStep := palette.scaled(38)
	navHeight := palette.scaled(34)
	for index, item := range tabs {
		bounds := ui.Rect{X: box.X + 12, Y: box.Y + 58 + float32(index)*navStep, Width: sidebarWidth - 24, Height: navHeight}
		view.navigation(item.id, item.icon, item.name, bounds, panel.section == settingsSection(index), navEnabled)
	}
	headerX := box.X + sidebarWidth + 24
	headerW := closeBounds.X - headerX - 12
	active := tabs[panel.section]
	view.label(active.name, ui.Rect{X: headerX, Y: box.Y + 15, Width: headerW, Height: 26}, 16, gfx.WeightSemibold, palette.ink)
	view.label(active.subtitle, ui.Rect{X: headerX, Y: box.Y + 41, Width: headerW, Height: 18}, 12, gfx.WeightRegular, palette.muted)
	canvas.Fill(ui.Rect{X: box.X + sidebarWidth + 1, Y: box.Y + 68, Width: width - sidebarWidth - 2, Height: 1}, palette.border)
	feedback := panel.feedback
	if panel.section == settingsImageHost && state.imageHost.form != nil {
		feedback = state.imageHost.form.feedback
	} else if (panel.section == settingsAI || panel.section == settingsMCP) && state.aiForm != nil {
		feedback = state.aiForm.feedback
	} else if state.settingsError != "" {
		feedback = state.settingsError
	}
	body := ui.Rect{X: headerX, Y: box.Y + 80, Width: width - sidebarWidth - 34, Height: height - 92}
	if feedback != "" {
		body.Height -= 30
		barRect := ui.Rect{X: body.X, Y: body.Y + body.Height + 6, Width: body.Width - 10, Height: 24}
		view.label(feedback, barRect, 12, gfx.WeightMedium, palette.inkSecondary)
	}
	const gutter = float32(6)
	contentWidth := body.Width - gutter - 10
	if panel.reset {
		panel.scrollbar = components.ScrollAreaGeometry{}
		body.Width = contentWidth
		view.paintReset(body)
		return
	}
	if panel.shortcutsResetAll {
		panel.scrollbar = components.ScrollAreaGeometry{}
		body.Width = contentWidth
		view.paintResetShortcuts(body)
		return
	}
	scrollTheme := theme
	scrollTheme.Border = palette.scrollbar
	if panel.dragging || canvas.Hovered() == settingsScrollbarID {
		scrollTheme.Border = palette.scrollbarHot
	}
	area := components.BeginScrollArea(canvas, scrollTheme, body, ui.Size{Width: contentWidth, Height: view.contentHeight()}).
		Offset(0, panel.scroll).ScrollbarSize(gutter).ReserveScrollbars().
		VerticalScrollbar(settingsScrollbarID, local("滚动设置", "Scroll settings"), "")
	geometry := area.BeginContent()
	panel.scrollbar, panel.scroll = geometry, geometry.OffsetY
	content := ui.Rect{X: body.X, Y: body.Y - panel.scroll, Width: contentWidth}
	switch panel.section {
	case settingsGeneral:
		view.paintGeneral(content)
	case settingsWriting:
		view.paintWriting(content)
	case settingsShortcuts:
		view.paintShortcuts(content)
	case settingsImageHost:
		view.paintImageHost(content)
	case settingsAbout:
		view.paintAbout(content)
	case settingsAI:
		view.paintAISection(content)
	case settingsMCP:
		view.paintMCPSection(content)
	}
	area.EndContent()
	if (panel.section == settingsAI || panel.section == settingsMCP) && state.aiForm != nil {
		view.paintAIMCPPopover(viewport)
	}
}

func (panel *settingsPanel) scrollTo(offset float32) gfx.EventResult {
	next := max(0, min(offset, panel.scrollbar.MaxOffsetY))
	changed := next != panel.scroll
	panel.scroll = next
	return gfx.EventResult{Handled: true, Repaint: changed}
}

func (panel *settingsPanel) scrollPointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Target != settingsScrollbarID || event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		thumb := panel.scrollbar.VerticalThumb
		panel.dragging = true
		panel.thumbGrab = thumb.Height / 2
		if event.Y >= thumb.Y && event.Y < thumb.Y+thumb.Height {
			panel.thumbGrab = event.Y - thumb.Y
		}
	case gfx.PointerMove:
		if !panel.dragging {
			return gfx.EventResult{}
		}
	default:
		panel.dragging = false
		return gfx.EventResult{}
	}
	return panel.scrollTo(panel.scrollbar.VerticalOffsetForThumb(event.Y - panel.thumbGrab))
}

func (state *model) dismissSettings() {
	if state.updates.installing {
		return
	}
	if state.aiForm != nil && state.aiForm.openSelect != "" {
		state.aiForm.openSelect = ""
		return
	}
	if state.aiForm != nil && state.aiForm.subview != aiSubviewNone {
		state.closeAIMCPSubview()
		return
	}
	if state.settings.reset {
		state.settings.reset = false
	} else if state.settings.shortcutsResetAll {
		state.settings.shortcutsResetAll = false
	} else {
		state.imageHost.closeForm()
		state.closeAIMCPForm()
		state.settings.capturing = keybindings.None
		state.settingsOpen = false
	}
}

type settingsView struct {
	state   *model
	canvas  *gfx.Canvas
	theme   ui.Theme
	palette colors
}

func (view settingsView) label(text string, bounds ui.Rect, size, weight float32, color ui.Color) {
	size = view.state.uiSize(size)
	view.canvas.Label(ellipsizeWeight(view.canvas, text, bounds.Width, size, weight), bounds, gfx.TextStyle{Size: size, Weight: weight, Color: color})
}

func (view settingsView) navigation(id gfx.ID, icon gfx.Icon, title string, bounds ui.Rect, active, enabled bool) {
	color, weight := view.palette.inkSecondary, float32(gfx.WeightMedium)
	if active {
		view.canvas.Rounded(bounds, radiusMD, view.palette.selected)
		color, weight = view.palette.accent, gfx.WeightSemibold
	} else if enabled && view.canvas.Hovered() == id {
		view.canvas.Rounded(bounds, radiusMD, view.palette.hover)
		color = view.palette.ink
	}
	if !enabled {
		color = view.palette.inkDisabled
	}
	const iconSize = float32(15)
	view.canvas.DrawIcon(icon, ui.Rect{X: bounds.X + 11, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, color)
	view.label(title, bounds.Inset(gfx.Insets{Left: 34, Right: 8}), 13, weight, color)
	view.control(id, title, bounds, radiusMD, active, enabled, nil)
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
	size = view.state.uiSize(size)
	view.canvas.LabelCenter(ellipsizeWeight(view.canvas, text, bounds.Width-10, size, weight), bounds, gfx.TextStyle{Size: size, Weight: weight, Color: color})
}

func (view settingsView) value(bounds ui.Rect, value string) {
	size := view.state.uiSize(12)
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
	settingsRowHeight    = float32(40)
	settingsInset        = float32(16)
	settingsShortControl = float32(156)
	settingsLongControl  = float32(240)
)

func (view settingsView) rowH() float32               { return view.palette.scaled(settingsRowHeight) }
func (view settingsView) subRowH() float32            { return view.palette.scaled(54) }
func (view settingsView) btnH() float32               { return view.palette.scaled(30) }
func (view settingsView) headingH() float32           { return view.palette.scaled(22) }
func (view settingsView) groupGap() float32           { return view.palette.scaled(14) }
func (view settingsView) swatchesH() float32          { return view.palette.scaled(86) }
func (view settingsView) aboutHeroH() float32         { return view.palette.scaled(68) }
func (view settingsView) aboutUpdateStatusH() float32 { return view.palette.scaled(72) }

func (view settingsView) groupHeight(rows, subRows int) float32 {
	return view.headingH() + float32(rows)*view.rowH() + float32(subRows)*view.subRowH()
}

func (view settingsView) contentHeight() float32 {
	const bottomPad = float32(14)
	switch view.state.settings.section {
	case settingsWriting:
		return view.groupHeight(5, 0) + view.groupGap() +
			view.headingH() + view.swatchesH() + view.groupGap() +
			view.groupHeight(2, 0) + view.groupGap() +
			view.groupHeight(4, 0) + bottomPad
	case settingsShortcuts:
		height := view.groupHeight(1, 0) + view.groupGap() + bottomPad
		for _, group := range shortcutGroups() {
			height += view.groupHeight(len(group.actions), 0) + view.groupGap()
		}
		return height
	case settingsImageHost:
		return view.groupHeight(view.imageHostRows(), 0) + bottomPad
	case settingsAI:
		return view.aiSectionContentHeight() + bottomPad
	case settingsMCP:
		return view.mcpSectionContentHeight() + bottomPad
	case settingsAbout:
		updatesH := view.headingH() + 2*view.rowH() + view.subRowH() + view.aboutUpdateStatusH()
		return view.aboutHeroH() + view.groupGap() +
			view.groupHeight(3, 0) + view.groupGap() +
			updatesH + view.groupGap() +
			view.groupHeight(1, 0) + bottomPad
	default:
		return view.groupHeight(3, 2) + view.groupGap() + view.groupHeight(2, 0) + bottomPad
	}
}

func (view settingsView) heading(bounds ui.Rect, title string) {
	view.label(title, ui.Rect{X: bounds.X + 4, Y: bounds.Y, Width: bounds.Width - 8, Height: view.headingH() - 4}, 12, gfx.WeightSemibold, view.palette.inkSecondary)
}

func (view settingsView) groupSized(bounds ui.Rect, title string, bodyHeight float32) ui.Rect {
	view.heading(bounds, title)
	bounds.Y += view.headingH()
	bounds.Height = bodyHeight
	view.canvas.Elevate(bounds, radiusCard, gfx.ShadowXS)
	view.canvas.RoundedBorder(bounds, radiusCard, 1, view.palette.border, view.palette.elevated)
	return bounds
}

func (view settingsView) group(bounds ui.Rect, title string, rows int) ui.Rect {
	return view.groupSized(bounds, title, float32(rows)*view.rowH())
}

func (view settingsView) cardRowAt(card ui.Rect, y, height float32, divider bool) ui.Rect {
	row := ui.Rect{X: card.X + settingsInset, Y: y, Width: card.Width - 2*settingsInset, Height: height}
	if divider {
		view.canvas.Fill(ui.Rect{X: row.X, Y: row.Y, Width: row.Width, Height: 1}, view.palette.border)
	}
	return row
}

func (view settingsView) cardRow(card ui.Rect, index int) ui.Rect {
	return view.cardRowAt(card, card.Y+float32(index)*view.rowH(), view.rowH(), index > 0)
}

func (view settingsView) rowAt(card ui.Rect, y, height float32, divider bool, label, subtitle string, controlWidth float32) ui.Rect {
	row := view.cardRowAt(card, y, height, divider)
	controlWidth = min(controlWidth, row.Width)
	textW := max(0, row.Width-controlWidth-14)
	if label != "" {
		if subtitle == "" {
			view.label(label, ui.Rect{X: row.X, Y: row.Y, Width: textW, Height: row.Height}, 13, gfx.WeightMedium, view.palette.ink)
		} else {
			top := row.Y + (row.Height-view.palette.scaled(36))/2
			view.label(label, ui.Rect{X: row.X, Y: top, Width: textW, Height: view.palette.scaled(20)}, 13, gfx.WeightMedium, view.palette.ink)
			view.label(subtitle, ui.Rect{X: row.X, Y: top + view.palette.scaled(20), Width: textW, Height: view.palette.scaled(16)}, 11, gfx.WeightRegular, view.palette.muted)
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

func (view settingsView) paintGeneral(bounds ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences
	rowH, subRowH := view.rowH(), view.subRowH()
	card := view.groupSized(bounds, local("界面", "Interface"), 3*rowH+2*subRowH)
	y := card.Y
	view.options(view.rowAt(card, y, rowH, false, local("外观", "Appearance"), "", settingsShortControl), strconv.FormatBool(prefs.Dark), []settingOption{
		{appearanceLightID, "false", local("浅色", "Light"), local("使用浅色外观", "Use light appearance")},
		{appearanceDarkID, "true", local("深色", "Dark"), local("使用深色外观", "Use dark appearance")},
	}, func(next *session.Preferences, value string) { next.Dark = value == "true" })
	y += rowH
	view.options(view.rowAt(card, y, rowH, true, local("界面语言", "Language"), "", settingsLongControl), prefs.Language, []settingOption{
		{languageSystemID, "system", local("跟随系统", "System"), ""}, {languageChineseID, "zh-CN", "简体中文", ""}, {languageEnglishID, "en", "English", ""},
	}, func(next *session.Preferences, value string) { next.Language = value })
	y += rowH
	view.options(view.rowAt(card, y, rowH, true, local("界面字号", "UI text size"), "", settingsLongControl), prefs.UITextSize, []settingOption{
		{textSmallID, "small", local("小", "Small"), ""}, {textMediumID, "medium", local("中", "Medium"), ""}, {textLargeID, "large", local("大", "Large"), ""},
	}, func(next *session.Preferences, value string) { next.UITextSize = value })
	y += rowH
	alwaysTabsLabel := local("始终显示标签栏", "Always show tab bar")
	view.toggle(alwaysShowTabsID, view.rowAt(card, y, subRowH, true, alwaysTabsLabel, local("仅打开 1 篇文档时也保持标签栏常驻", "Keep the tab bar visible even for a single open document"), 48), alwaysTabsLabel, prefs.AlwaysShowTabs, func(next *session.Preferences) { next.AlwaysShowTabs = !next.AlwaysShowTabs })
	y += subRowH
	tabNumLabel := local("显示标签编号", "Show tab numbers")
	view.toggle(tabNumbersID, view.rowAt(card, y, subRowH, true, tabNumLabel, local("在标签标题前显示序号，配合 Alt+1..9 快捷切换", "Display 1–9 tab indices for Alt+1..9 switching"), 48), tabNumLabel, prefs.ShowTabNumbers, func(next *session.Preferences) { next.ShowTabNumbers = !next.ShowTabNumbers })

	bounds.Y += view.groupHeight(3, 2) + view.groupGap()
	card = view.group(bounds, local("数据与偏好", "Data & Preferences"), 2)
	openLabel, resetLabel := local("打开配置目录", "Open settings folder"), local("恢复默认设置", "Restore defaults")
	view.buttonVariant(configDirectoryID, openLabel, icons.ExternalLink, view.row(card, 0, local("配置文件", "Configuration files"), settingsShortControl), btnSecondary, true, state.openConfigDirectory)
	view.buttonVariant(resetPreferencesID, resetLabel, gfx.Icon{}, view.row(card, 1, local("重置偏好设置", "Reset preferences"), settingsShortControl), btnDangerSubtle, true, func() { state.settings.reset = true })
}

func (view settingsView) paintWriting(bounds ui.Rect) {
	local := view.state.local
	prefs := view.state.preferences
	card := view.group(bounds, local("写作与编辑", "Writing & Editing"), 5)
	stepper := func(index int, size int, label, minus, plus string, decrease, increase gfx.ID, apply func(*session.Preferences, int)) {
		row := view.row(card, index, label, 116)
		view.canvas.Rounded(row, radiusMD, view.palette.well)
		button := ui.Rect{X: row.X + 2, Y: row.Y + 2, Width: 28, Height: row.Height - 4}
		iconButton(view.canvas, decrease, icons.Minus, "", minus, button, false, size <= session.MinFontSize, view.palette, func() {
			view.change(func(next *session.Preferences) { apply(next, max(session.MinFontSize, size-2)) })
		})
		value := ui.Rect{X: row.X + 30, Y: row.Y, Width: row.Width - 60, Height: row.Height}
		view.center(strconv.Itoa(size)+" px", value, 12, gfx.WeightSemibold, view.palette.ink)
		button.X = row.X + row.Width - 30
		iconButton(view.canvas, increase, icons.Plus, "", plus, button, false, size >= session.MaxFontSize, view.palette, func() {
			view.change(func(next *session.Preferences) { apply(next, min(session.MaxFontSize, size+2)) })
		})
	}
	stepper(0, prefs.SourceSize, local("源码字号", "Source text size"), local("减小源码字号", "Decrease source text size"), local("增大源码字号", "Increase source text size"), sourceSizeDecreaseID, sourceSizeIncreaseID, func(next *session.Preferences, size int) { next.SourceSize = size })
	stepper(1, prefs.ReadingSize, local("正文字号", "Editor & reading size"), local("减小正文字号", "Decrease editor & reading size"), local("增大正文字号", "Increase editor & reading size"), readingSizeDecreaseID, readingSizeIncreaseID, func(next *session.Preferences, size int) { next.ReadingSize = size })
	label := local("自动保存", "Auto-save")
	view.toggle(autoSaveToggleID, view.row(card, 2, label, 48), label, prefs.AutoSave, func(next *session.Preferences) { next.AutoSave = !next.AutoSave })
	label = local("打字机模式", "Typewriter mode")
	view.toggle(typewriterToggleID, view.row(card, 3, label, 48), label, prefs.TypewriterMode, func(next *session.Preferences) { next.TypewriterMode = !next.TypewriterMode })
	label = local("专注模式", "Focus mode")
	view.toggle(focusModeToggleID, view.row(card, 4, label, 48), label, prefs.FocusMode, func(next *session.Preferences) { next.FocusMode = !next.FocusMode })
	bounds.Y += view.groupHeight(5, 0) + view.groupGap()
	view.paintReadingThemes(bounds)
	bounds.Y += view.headingH() + view.swatchesH() + view.groupGap()
	card = view.group(bounds, local("Markdown 排版", "Markdown layout"), 2)
	view.options(view.row(card, 0, local("行距", "Line spacing"), settingsLongControl), prefs.LineSpacing, []settingOption{
		{lineSpacingCompactID, "compact", local("紧凑", "Compact"), ""},
		{lineSpacingStandardID, "standard", local("标准", "Standard"), ""},
		{lineSpacingRelaxedID, "relaxed", local("宽松", "Relaxed"), ""},
	}, func(next *session.Preferences, value string) { next.LineSpacing = value })
	view.options(view.row(card, 1, local("页面宽度", "Page width"), settingsLongControl), prefs.EditorWidth, []settingOption{
		{editorWidthStandardID, "standard", local("标准", "Standard"), ""},
		{editorWidthWideID, "wide", local("宽屏", "Wide"), ""},
		{editorWidthFullID, "full", local("全宽", "Full"), ""},
	}, func(next *session.Preferences, value string) { next.EditorWidth = value })
	bounds.Y += view.groupHeight(2, 0) + view.groupGap()
	view.paintPDFExport(bounds)
}

type shortcutGroup struct {
	category string
	actions  []keybindings.Action
}

func shortcutGroups() []shortcutGroup {
	var groups []shortcutGroup
	indices := make(map[string]int)
	for _, action := range keybindings.Actions() {
		_, _, category := action.Labels()
		index, found := indices[category]
		if !found {
			index = len(groups)
			indices[category] = index
			groups = append(groups, shortcutGroup{category: category})
		}
		groups[index].actions = append(groups[index].actions, action)
	}
	return groups
}

func (view settingsView) shortcutCategory(category string) string {
	switch category {
	case "palette":
		return view.state.local("命令面板", "Command Palette")
	case "file":
		return view.state.local("文件", "File")
	case "search":
		return view.state.local("搜索", "Search")
	case "navigation":
		return view.state.local("标签导航", "Tab Navigation")
	case "view":
		return view.state.local("视图", "View")
	case "source":
		return view.state.local("源码选区", "Source Selection")
	case "writing":
		return view.state.local("写作", "Writing")
	case "format":
		return view.state.local("Markdown 格式", "Markdown Formatting")
	case "table":
		return view.state.local("表格", "Table")
	case "insert":
		return view.state.local("插入", "Insert")
	case "code":
		return view.state.local("代码块", "Code Block")
	case "ai":
		return view.state.local("AI 助手", "AI Assistant")
	default:
		return category
	}
}

func (view settingsView) paintShortcuts(bounds ui.Rect) {
	state := view.state
	local := state.local
	for _, group := range shortcutGroups() {
		card := view.group(bounds, view.shortcutCategory(group.category), len(group.actions))
		for index, action := range group.actions {
			zh, en, _ := action.Labels()
			row := view.row(card, index, local(zh, en), 210)
			var labels []string
			for _, chord := range state.preferences.Shortcuts.Chords(action) {
				labels = append(labels, chord.Label())
			}
			caption := strings.Join(labels, " / ")
			if caption == "" {
				caption = local("未设置", "Not set")
			}
			capturing := state.settings.capturing == action
			if capturing {
				caption = local("请按快捷键…", "Press shortcut…")
			}
			view.buttonNamed(shortcutBindingButtons.At(int(action)), caption, local(zh, en)+": "+caption, ui.Rect{X: row.X, Y: row.Y, Width: 146, Height: row.Height}, capturing, true, func() {
				if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
					state.settings.feedback = local("请先完成文字输入", "Finish typing first")
					return
				}
				state.settings.capturing = action
				state.settings.feedback = local("按新快捷键，Esc 取消", "Press a shortcut, Esc to cancel")
			})
			changed := state.preferences.Shortcuts != state.preferences.Shortcuts.Reset(action)
			view.buttonNamed(shortcutResetButtons.At(int(action)), local("重置", "Reset"), local("重置 ", "Reset ")+local(zh, en), ui.Rect{X: row.X + 154, Y: row.Y, Width: 56, Height: row.Height}, false, changed, func() {
				defaults := state.preferences.Shortcuts.Reset(action)
				if err := defaults.Validate(); err != nil {
					for _, chord := range defaults.Chords(action) {
						_, bindErr := state.preferences.Shortcuts.Bind(action, chord)
						var conflict *keybindings.ConflictError
						if errors.As(bindErr, &conflict) {
							ownerZH, ownerEN, _ := conflict.With.Labels()
							state.settings.feedback = local("与“"+ownerZH+"”冲突，未修改", "Conflicts with "+ownerEN+"; unchanged")
							return
						}
					}
					state.settings.feedback = local("无法恢复默认快捷键，未修改", "Cannot restore shortcut; unchanged")
					return
				}
				if state.changeShortcutSettings(defaults) {
					state.settings.capturing = keybindings.None
					state.settings.feedback = local("已恢复默认快捷键", "Shortcut restored")
				}
			})
		}
		bounds.Y += view.groupHeight(len(group.actions), 0) + view.groupGap()
	}
	card := view.group(bounds, local("默认快捷键", "Default Shortcuts"), 1)
	view.buttonVariant(resetShortcutsID, local("全部重置", "Reset All"), gfx.Icon{}, view.row(card, 0, local("恢复出厂快捷键", "Restore default keybindings"), settingsShortControl), btnDangerSubtle, !state.preferences.Shortcuts.IsZero(), func() {
		state.settings.capturing = keybindings.None
		state.settings.shortcutsResetAll = true
		state.settings.feedback = ""
	})
}

func (state *model) changeShortcutSettings(shortcuts keybindings.Overrides) bool {
	next := state.preferences
	next.Shortcuts = shortcuts
	state.changeSettings(next)
	return state.settingsError == ""
}

func (state *model) onSettingsShortcut(event gfx.KeyEvent) gfx.EventResult {
	if !state.settingsOpen || state.settings.section != settingsShortcuts || state.settings.capturing == keybindings.None {
		return gfx.EventResult{Handled: state.settingsOpen}
	}
	return state.captureSettingsShortcut(event)
}

func (state *model) onSettingsKey(event gfx.KeyEvent) gfx.EventResult {
	if !state.settingsOpen || state.settings.section != settingsShortcuts || state.settings.capturing == keybindings.None {
		return gfx.EventResult{}
	}
	if event.Release {
		return gfx.EventResult{Handled: true}
	}
	if event.Key == gfx.KeyEscape {
		state.settings.capturing = keybindings.None
		state.settings.feedback = ""
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return state.captureSettingsShortcut(event)
}

func (state *model) captureSettingsShortcut(event gfx.KeyEvent) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if event.Release {
		return result
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	chord, ok := keymap.FromEvent(event)
	if !ok || chord.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta|gfx.ModifierAlt) == 0 && (chord.Key < gfx.KeyF1 || chord.Key > gfx.KeyF12) {
		state.settings.feedback = state.local("请使用组合键或功能键", "Use a modified shortcut or function key")
		return result
	}
	updated, err := state.preferences.Shortcuts.Bind(state.settings.capturing, chord)
	if err != nil {
		var conflict *keybindings.ConflictError
		if errors.As(err, &conflict) {
			zh, en, _ := conflict.With.Labels()
			state.settings.feedback = state.local("与“"+zh+"”冲突，未修改", "Conflicts with "+en+"; unchanged")
		} else {
			state.settings.feedback = state.local("此快捷键不可使用", "This shortcut is unavailable")
		}
		return result
	}
	if state.changeShortcutSettings(updated) {
		state.settings.capturing = keybindings.None
		state.settings.feedback = state.local("快捷键已更新", "Shortcut updated")
	}
	return result
}

func (view settingsView) paintResetShortcuts(bounds ui.Rect) {
	state := view.state
	local := state.local
	card := view.group(bounds, local("恢复默认快捷键？", "Restore default shortcuts?"), 2)
	view.label(local("只重置快捷键，不修改其他设置或文档。", "Only shortcuts are reset; other settings and documents stay unchanged."), view.cardRow(card, 0), 12, gfx.WeightRegular, view.palette.muted)
	actions := view.row(card, 1, "", 244)
	view.button(cancelResetShortcutsID, local("取消", "Cancel"), ui.Rect{X: actions.X, Y: actions.Y, Width: 90, Height: actions.Height}, false, true, func() {
		state.settings.shortcutsResetAll = false
	})
	actions.X, actions.Width = actions.X+98, 146
	view.buttonVariant(confirmResetShortcutsID, local("全部重置", "Reset All"), gfx.Icon{}, actions, btnDanger, true, func() {
		if state.changeShortcutSettings(keybindings.Overrides{}) {
			state.settings.shortcutsResetAll = false
			state.settings.feedback = local("已恢复默认快捷键", "Default shortcuts restored")
		}
	})
	view.canvas.SetInitialFocus(cancelResetShortcutsID)
	view.canvas.SetEscapeTarget(cancelResetShortcutsID)
}

func (view settingsView) paintReadingThemes(bounds ui.Rect) {
	local := view.state.local
	view.heading(bounds, local("阅读主题", "Reading Themes"))
	const gap = float32(10)
	height := (view.swatchesH() - gap) / 2
	width := (bounds.Width - 2*gap) / 3
	for index, option := range []settingOption{
		{readingStandardID, "standard", local("标准", "Standard"), local("标准阅读主题", "Standard reading theme")},
		{readingSoftID, "soft", local("柔和", "Soft"), local("柔和阅读主题", "Soft reading theme")},
		{readingGitHubID, "github", "GitHub", local("GitHub 阅读主题", "GitHub reading theme")},
		{readingParchmentID, "parchment", local("羊皮纸", "Parchment"), local("羊皮纸阅读主题", "Parchment reading theme")},
		{readingAcademicID, "academic", local("典雅", "Classic"), local("典雅阅读主题", "Classic reading theme")},
		{readingNordID, "nord", "Nord", local("Nord 阅读主题", "Nord reading theme")},
	} {
		box := ui.Rect{X: bounds.X + float32(index%3)*(width+gap), Y: bounds.Y + view.headingH() + float32(index/3)*(height+gap), Width: width, Height: height}
		appearance := readingAppearance(option.value, view.state.dark, view.palette)
		active := view.state.preferences.ReadingTheme == option.value
		border, stroke, fill, color, weight := view.palette.border, float32(1), view.palette.elevated, view.palette.ink, float32(gfx.WeightMedium)
		if active {
			border, stroke, fill, color, weight = view.palette.accent, 1.5, view.palette.elevated, view.palette.accent, gfx.WeightSemibold
		} else if view.canvas.Hovered() == option.id {
			border = view.palette.borderControl
			fill = view.palette.elevated.Mix(view.palette.ink, 0.03)
		}
		view.canvas.Elevate(box, radiusMD, gfx.ShadowXS)
		view.canvas.RoundedBorder(box, radiusMD, stroke, border, fill)
		swatch := ui.Rect{X: box.X + 10, Y: box.Y + (box.Height-24)/2, Width: 28, Height: 24}
		view.canvas.RoundedBorder(swatch, radiusSM, 1, appearance.tableBorder, appearance.palette.background)
		view.canvas.LabelCenter("Aa", swatch, gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold, Color: appearance.palette.ink})
		rightInset := float32(8)
		if active {
			view.canvas.DrawIcon(icons.Check, ui.Rect{X: box.X + box.Width - 22, Y: box.Y + (box.Height-13)/2, Width: 13, Height: 13}, view.palette.accent)
			rightInset = 26
		}
		view.label(option.caption, box.Inset(gfx.Insets{Left: 46, Right: rightInset}), 12, weight, color)
		view.control(option.id, option.label, box, radiusMD, active, true, func() {
			view.change(func(next *session.Preferences) { next.ReadingTheme = option.value })
		})
	}
}

func (view settingsView) paintPDFExport(bounds ui.Rect) {
	local := view.state.local
	prefs := view.state.preferences
	card := view.group(bounds, local("PDF 导出", "PDF Export"), 4)
	label := local("自动生成正文目录", "Auto table of contents")
	view.toggle(pdfTOCID, view.row(card, 0, label, 48), label, !prefs.HidePDFTOC, func(next *session.Preferences) { next.HidePDFTOC = !next.HidePDFTOC })
	label = local("文档页眉", "Running header")
	view.toggle(pdfHeaderID, view.row(card, 1, label, 48), label, prefs.PDFHeader, func(next *session.Preferences) { next.PDFHeader = !next.PDFHeader })
	label = local("页脚页码", "Page numbers")
	view.toggle(pdfFooterID, view.row(card, 2, label, 48), label, prefs.PDFFooter, func(next *session.Preferences) { next.PDFFooter = !next.PDFFooter })
	view.options(view.row(card, 3, local("排版样式", "Layout preset"), settingsLongControl), prefs.PDFPreset, []settingOption{
		{pdfStandardID, "standard", local("标准", "Standard"), local("标准 PDF 排版", "Standard PDF layout")},
		{pdfCompactID, "compact", local("紧凑", "Compact"), local("紧凑 PDF 排版", "Compact PDF layout")},
		{pdfAcademicID, "academic", local("正式", "Formal"), local("正式 PDF 排版", "Formal PDF layout")},
	}, func(next *session.Preferences, value string) { next.PDFPreset = value })
}

func (view settingsView) paintReset(bounds ui.Rect) {
	state := view.state
	local := state.local
	card := view.group(bounds, local("恢复默认设置？", "Restore default settings?"), 2)
	view.label(local("只重置偏好设置，不修改文档或草稿。", "Only preferences are reset. Documents and drafts are unchanged."), view.cardRow(card, 0), 12, gfx.WeightRegular, view.palette.muted)
	cancel, confirm := local("取消", "Cancel"), local("恢复默认设置", "Restore defaults")
	actions := view.row(card, 1, "", 244)
	view.button(cancelResetPreferencesID, cancel, ui.Rect{X: actions.X, Y: actions.Y, Width: 90, Height: actions.Height}, false, true, state.dismissSettings)
	actions.X, actions.Width = actions.X+98, 146
	view.buttonVariant(confirmResetPreferencesID, confirm, gfx.Icon{}, actions, btnDanger, true, func() {
		state.settings.reset = false
		state.changeSettings(session.DefaultPreferences())
		if state.settingsError == "" {
			state.showToast("已恢复默认设置", "Settings restored")
		}
	})
	view.canvas.SetInitialFocus(cancelResetPreferencesID)
	view.canvas.SetEscapeTarget(cancelResetPreferencesID)
}

func (state *model) openConfigDirectory() {
	var store session.PreferencesStore
	var err error
	if state.settingsStore == nil {
		store, err = defaultPreferencesStore()
	} else {
		store = *state.settingsStore
	}
	if err == nil {
		var directory string
		directory, err = store.Directory()
		if err == nil {
			target := directory
			if info, statErr := os.Lstat(store.Path); statErr == nil && info.Mode().IsRegular() {
				target = filepath.Join(directory, filepath.Base(store.Path))
			}
			err = app.RevealPath(target)
		}
	}
	state.settings.feedback = ""
	if err != nil {
		state.settings.feedback = state.local("无法打开配置目录：", "Couldn't open settings folder: ") + err.Error()
	}
}
