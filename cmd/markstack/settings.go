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
	"github.com/vivaui/viva/text"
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
	bodyFontSystemID          = controlTree.ID(page, "body-font-system")
	bodyFontMonoID            = controlTree.ID(page, "body-font-mono")
	settingsSearchID          = controlTree.ID(page, "settings-search")
	settingsBackID            = controlTree.ID(page, "settings-back")
	settingsSearchHits        = controlTree.Sub(page, controlTree.Name("settings-search-hits"))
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
	settingsSync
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
	search            *text.Editor
	searchInput       app.TextInput
}

func (panel *settingsPanel) ensureSearch() {
	if panel.search == nil {
		panel.search = text.NewEditor("")
		panel.searchInput = app.TextInput{}
	}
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
	state.sync.closeForm()
	state.closeAIMCPForm()
	state.settings = settingsPanel{section: section}
	if section == settingsImageHost {
		state.initImageHostForm()
	} else if section == settingsSync {
		state.initSyncForm()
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

	// Full-canvas Editorial Studio surface: declare top MoveRegion under Backdrop so window dragging works cleanly.
	leading, trailing := canvas.TitlebarInsets()
	topSafe := max(float32(topBarHeight), 38)
	canvas.Fill(viewport, palette.bar)
	if dragW := viewport.Width - leading - trailing; dragW > 0 {
		canvas.MoveRegion(ui.Rect{X: viewport.X + leading, Y: viewport.Y, Width: dragW, Height: topSafe})
	}
	canvas.HitWithOptions(settingsBackdropID, viewport, closeLabel, gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})

	sidebarWidth := min(float32(224), max(float32(174), viewport.Width*0.24))
	canvas.Fill(ui.Rect{X: viewport.X, Y: viewport.Y, Width: sidebarWidth, Height: viewport.Height}, palette.sidebar)
	canvas.Fill(ui.Rect{X: viewport.X + sidebarWidth, Y: viewport.Y, Width: 1, Height: viewport.Height}, palette.border)

	panel := &state.settings
	panel.ensureSearch()
	local := state.local
	view.label(local("设置", "Settings"), ui.Rect{X: viewport.X + 18, Y: viewport.Y + topSafe + 4, Width: sidebarWidth - 36, Height: 26}, 16, gfx.WeightSemibold, palette.ink)

	searchRect := ui.Rect{X: viewport.X + 12, Y: viewport.Y + topSafe + 34, Width: sidebarWidth - 24, Height: 30}
	view.paintSearchInput(searchRect, settingsSearchID, local("搜索设置", "Search settings"), local("搜索设置…", "Search settings…"), panel.search.String())

	rightX := viewport.X + sidebarWidth + 1
	rightW := max(0, viewport.Width-sidebarWidth-1)
	colW := min(float32(720), max(float32(320), rightW-36))
	const gutter = float32(6)
	bodyW := min(rightW-8, colW+gutter+10)
	colX := rightX + max(4, (rightW-bodyW)/2)
	contentWidth := max(0, bodyW-gutter-10)

	closeX := min(colX+contentWidth-30, viewport.X+viewport.Width-max(float32(46), trailing+16))
	closeBounds := ui.Rect{X: max(colX+80, closeX), Y: viewport.Y + topSafe + 3, Width: 30, Height: 30}
	iconButton(canvas, settingsCloseID, icons.X, "", closeLabel, closeBounds, false, !canDismiss, palette, state.dismissSettings)
	if canDismiss {
		canvas.SetInitialFocus(settingsCloseID)
		canvas.SetEscapeTarget(settingsCloseID)
	}

	tabs := [...]struct {
		section        settingsSection
		id             gfx.ID
		icon           gfx.Icon
		name, subtitle string
	}{
		{settingsGeneral, settingsGeneralID, icons.Settings2, local("外观与通用", "General"), local("外观、语言与应用偏好", "Appearance, language, and app preferences")},
		{settingsWriting, settingsWritingID, icons.Pencil, local("写作与导出", "Writing & Export"), local("编辑体验、阅读主题与 PDF 排版", "Editor behavior, reading themes, and PDF layout")},
		{settingsShortcuts, settingsShortcutsID, icons.Keyboard, local("快捷键", "Keyboard Shortcuts"), local("查看与自定义快捷键", "View and customize keyboard shortcuts")},
		{settingsImageHost, settingsImageHostID, icons.CloudUpload, local("图片上传", "Image Upload"), local("本地保存与云端对象存储配置", "Local saving and cloud upload settings")},
		{settingsSync, settingsSyncID, icons.RefreshCw, local("备份与同步", "Backup & Sync"), local("端到端加密备份与多端同步", "Encrypted backups and remote sync")},
		{settingsAI, settingsAIID, icons.NotebookPen, local("AI 助手", "AI Assistant"), local("模型服务商与默认模型配置", "Model providers and default model")},
		{settingsMCP, settingsMCPID, icons.Workflow, "MCP", local("本地 MCP 服务与外部只读资源", "Local MCP server and external read-only resources")},
		{settingsAbout, settingsAboutID, icons.Info, local("关于与更新", "About & Updates"), local("版本、诊断信息与软件更新", "Version, diagnostics, and software updates")},
	}
	navEnabled := canDismiss && !panel.reset && !panel.shortcutsResetAll
	if navEnabled {
		for _, item := range tabs {
			if item.section != panel.section && canvas.Clicked(item.id) {
				state.selectSettingsSection(item.section)
				panel.ensureSearch()
				break
			}
		}
	}
	panel.ensureSearch()
	navStep := palette.scaled(32)
	navHeight := palette.scaled(30)
	searching := strings.TrimSpace(panel.search.String()) != ""
	activeTab := tabs[0]
	for index, item := range tabs {
		if item.section == panel.section {
			activeTab = item
		}
		bounds := ui.Rect{X: viewport.X + 12, Y: viewport.Y + topSafe + 72 + float32(index)*navStep, Width: sidebarWidth - 24, Height: navHeight}
		view.navigation(item.id, item.icon, item.name, bounds, !searching && panel.section == item.section, navEnabled)
	}

	canvas.Fill(ui.Rect{X: viewport.X + 12, Y: viewport.Y + viewport.Height - 48, Width: sidebarWidth - 24, Height: 1}, palette.border)
	backRect := ui.Rect{X: viewport.X + 12, Y: viewport.Y + viewport.Height - 40, Width: sidebarWidth - 24, Height: 30}
	view.navigation(settingsBackID, icons.ArrowLeft, local("返回写作", "Back to Editor"), backRect, false, canDismiss)
	if canDismiss && canvas.Clicked(settingsBackID) {
		state.dismissSettings()
	}

	headerTitle := activeTab.name
	if searching {
		headerTitle = local("搜索设置", "Search Settings")
	}
	view.label(headerTitle, ui.Rect{X: colX, Y: viewport.Y + topSafe + 2, Width: max(80, closeBounds.X-colX-12), Height: 32}, 21, gfx.WeightSemibold, palette.ink)

	feedback := panel.feedback
	if panel.section == settingsImageHost && state.imageHost.form != nil {
		feedback = state.imageHost.form.feedback
	} else if panel.section == settingsSync && state.sync.form != nil {
		feedback = state.sync.form.feedback
	} else if (panel.section == settingsAI || panel.section == settingsMCP) && state.aiForm != nil {
		feedback = state.aiForm.feedback
	} else if state.settingsError != "" {
		feedback = state.settingsError
	}
	body := ui.Rect{X: colX, Y: viewport.Y + topSafe + 46, Width: bodyW, Height: max(80, viewport.Height-topSafe-58)}
	if feedback != "" {
		body.Height -= 30
		barRect := ui.Rect{X: body.X, Y: body.Y + body.Height + 6, Width: body.Width - 10, Height: 24}
		view.label(feedback, barRect, 12, gfx.WeightMedium, palette.inkSecondary)
	}
	contentWidth = max(0, body.Width-gutter-10)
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
	if searching {
		panel.scrollbar = components.ScrollAreaGeometry{}
		body.Width = contentWidth
		view.paintSettingsSearch(body, panel.search.String())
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
	case settingsSync:
		view.paintSyncSection(content)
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
		state.sync.closeForm()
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
		view.canvas.Rounded(bounds, radiusMD, view.palette.navSelected)
		color, weight = view.palette.ink, gfx.WeightSemibold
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
	settingsRowHeight    = float32(42)
	settingsInset        = float32(18)
	settingsShortControl = float32(156)
	settingsLongControl  = float32(240)
)

func (view settingsView) rowH() float32     { return view.palette.scaled(settingsRowHeight) }
func (view settingsView) subRowH() float32  { return view.palette.scaled(56) }
func (view settingsView) btnH() float32     { return view.palette.scaled(30) }
func (view settingsView) headingH() float32 { return view.palette.scaled(22) }
func (view settingsView) groupGap() float32 { return view.palette.scaled(14) }
func (view settingsView) paintSearchInput(bounds ui.Rect, id gfx.ID, label, placeholder, value string) {
	focused := view.canvas.Focused() == id
	borderCol, stroke := view.palette.borderControl, float32(1)
	iconCol := view.palette.muted
	if focused {
		borderCol, stroke = view.palette.accent, 1.5
		iconCol = view.palette.accent
	}
	view.canvas.RoundedBorder(bounds, radiusMD, stroke, borderCol, view.palette.elevated)
	const iconSize = float32(13)
	view.canvas.DrawIcon(icons.Search, ui.Rect{
		X: bounds.X + 10, Y: bounds.Y + (bounds.Height-iconSize)/2,
		Width: iconSize, Height: iconSize,
	}, iconCol)
	inputTheme := view.theme
	inputTheme.Metrics.FontSizeM = view.state.uiSize(12)
	contentRect := ui.Rect{X: bounds.X + 28, Y: bounds.Y, Width: max(40, bounds.Width-36), Height: bounds.Height}
	components.PaintInputContent(view.canvas, inputTheme, bounds, contentRect, components.InputSnapshot{
		ID:              id,
		Label:           label,
		Placeholder:     placeholder,
		Value:           value,
		Focused:         focused,
		PlatformEditing: focused && value != "",
		ShowCaret:       focused && value == "",
	})
}

func (view settingsView) typographyPreviewH() float32 { return view.palette.scaled(82) }
func (view settingsView) swatchesH() float32          { return view.palette.scaled(90) }
func (view settingsView) aboutHeroH() float32         { return view.palette.scaled(72) }
func (view settingsView) aboutGridH() float32         { return view.palette.scaled(124) }
func (view settingsView) aboutLinksH() float32        { return view.palette.scaled(68) }
func (view settingsView) aboutUpdateStatusH() float32 { return view.palette.scaled(72) }

func (view settingsView) groupHeight(rows, subRows int) float32 {
	return view.headingH() + float32(rows)*view.rowH() + float32(subRows)*view.subRowH()
}

func (view settingsView) contentHeight() float32 {
	const bottomPad = float32(14)
	switch view.state.settings.section {
	case settingsWriting:
		return view.groupHeight(5, 0) + view.groupGap() +
			view.typographyPreviewH() + view.groupGap() +
			view.headingH() + view.swatchesH() + view.groupGap() +
			view.groupHeight(3, 0) + view.groupGap() +
			view.groupHeight(4, 0) + bottomPad
	case settingsShortcuts:
		height := view.groupHeight(1, 0) + view.groupGap() + bottomPad
		for _, group := range shortcutGroups() {
			height += view.groupHeight(len(group.actions), 0) + view.groupGap()
		}
		return height
	case settingsImageHost:
		return view.groupHeight(view.imageHostRows(), 0) + bottomPad
	case settingsSync:
		return view.syncSectionContentHeight() + bottomPad
	case settingsAI:
		return view.aiSectionContentHeight() + bottomPad
	case settingsMCP:
		return view.mcpSectionContentHeight() + bottomPad
	case settingsAbout:
		updatesH := view.headingH() + 2*view.rowH() + view.subRowH() + view.aboutUpdateStatusH()
		return view.aboutHeroH() + view.groupGap() +
			view.headingH() + view.aboutGridH() + view.groupGap() +
			updatesH + view.groupGap() +
			view.headingH() + view.aboutLinksH() + bottomPad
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
	view.paintTypographyPreview(bounds)
	bounds.Y += view.typographyPreviewH() + view.groupGap()
	view.paintReadingThemes(bounds)
	bounds.Y += view.headingH() + view.swatchesH() + view.groupGap()
	card = view.group(bounds, local("Markdown 排版", "Markdown layout"), 3)
	bodyFont := prefs.BodyFont
	if bodyFont == "" {
		bodyFont = "system"
	}
	view.options(view.row(card, 0, local("正文字体", "Body font"), settingsShortControl), bodyFont, []settingOption{
		{bodyFontSystemID, "system", local("系统默认", "System"), local("使用系统默认正文字体", "Use system proportional font")},
		{bodyFontMonoID, "mono", local("等宽打字机", "Monospace"), local("使用等宽字体阅读与导出", "Use monospace font for reading and export")},
	}, func(next *session.Preferences, value string) {
		if value == "system" {
			value = ""
		}
		next.BodyFont = value
	})
	view.options(view.row(card, 1, local("行距", "Line spacing"), settingsLongControl), prefs.LineSpacing, []settingOption{
		{lineSpacingCompactID, "compact", local("紧凑", "Compact"), ""},
		{lineSpacingStandardID, "standard", local("标准", "Standard"), ""},
		{lineSpacingRelaxedID, "relaxed", local("宽松", "Relaxed"), ""},
	}, func(next *session.Preferences, value string) { next.LineSpacing = value })
	view.options(view.row(card, 2, local("页面宽度", "Page width"), settingsLongControl), prefs.EditorWidth, []settingOption{
		{editorWidthStandardID, "standard", local("标准", "Standard"), ""},
		{editorWidthWideID, "wide", local("宽屏", "Wide"), ""},
		{editorWidthFullID, "full", local("全宽", "Full"), ""},
	}, func(next *session.Preferences, value string) { next.EditorWidth = value })
	bounds.Y += view.groupHeight(3, 0) + view.groupGap()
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
			keycapRect := ui.Rect{X: row.X, Y: row.Y + 1, Width: 146, Height: row.Height - 2}
			view.paintKeycapButton(shortcutBindingButtons.At(int(action)), caption, local(zh, en)+": "+caption, keycapRect, capturing, func() {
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

func (view settingsView) paintTypographyPreview(bounds ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences
	appearance := readingAppearance(prefs.ReadingTheme, state.dark, view.palette)
	card := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: view.typographyPreviewH()}
	view.canvas.RoundedBorder(card, radiusCard, 1, view.palette.border, appearance.palette.background)

	lineLabel := local("标准行距", "Standard")
	switch prefs.LineSpacing {
	case "compact":
		lineLabel = local("紧凑行距", "Compact")
	case "relaxed":
		lineLabel = local("宽松行距", "Relaxed")
	}
	widthLabel := local("标准页宽", "Standard")
	switch prefs.EditorWidth {
	case "wide":
		widthLabel = local("宽屏页宽", "Wide")
	case "full":
		widthLabel = local("全宽", "Full")
	}
	fontTag := ""
	if prefs.BodyFont == "mono" {
		fontTag = local(" · 等宽", " · Mono")
	}
	meta := strconv.Itoa(prefs.ReadingSize) + "px · " + lineLabel + " · " + widthLabel + fontTag

	mono := prefs.BodyFont == "mono"
	sampleTitle := local("墨栈 · 沉浸式排印工作台", "MarkStack · Editorial Studio")
	sampleBody := local("在纯文本之上保持优雅基线，标题、引文与脚注皆可从容阅读。", "Book-grade typography on plain text — headings, quotes, and footnotes in harmony.")
	padX := float32(18)
	quoteRect := ui.Rect{X: card.X + padX, Y: card.Y + 15, Width: 3, Height: card.Height - 30}
	view.canvas.Rounded(quoteRect, 1.5, appearance.link)

	metaSize := state.uiSize(11)
	metaW := min(card.Width*0.44, view.canvas.TextWidthWeight(meta, metaSize, gfx.WeightMedium)+16)
	metaRect := ui.Rect{X: card.X + card.Width - padX - metaW, Y: card.Y + 14, Width: metaW, Height: view.palette.scaled(20)}
	view.canvas.RoundedBorder(metaRect, radiusPill, 1, appearance.tableBorder, appearance.palette.bar)
	view.canvas.LabelCenter(ellipsizeWeight(view.canvas, meta, metaW-10, metaSize, gfx.WeightMedium), metaRect, gfx.TextStyle{
		Size: metaSize, Weight: gfx.WeightMedium, Color: appearance.palette.muted,
	})

	textX := card.X + padX + 14
	titleW := max(60, metaRect.X-textX-12)
	titleRect := ui.Rect{X: textX, Y: card.Y + 14, Width: titleW, Height: view.palette.scaled(22)}
	view.canvas.Label(ellipsizeWeight(view.canvas, sampleTitle, titleRect.Width, state.uiSize(14.5), gfx.WeightSemibold), titleRect, gfx.TextStyle{
		Size: state.uiSize(14.5), Weight: gfx.WeightSemibold, Color: appearance.palette.ink, Mono: mono,
	})
	bodyRect := ui.Rect{X: textX, Y: titleRect.Y + titleRect.Height + 6, Width: max(80, card.Width-padX*2-14), Height: view.palette.scaled(22)}
	view.canvas.Label(ellipsize(view.canvas, sampleBody, bodyRect.Width, state.uiSize(12)), bodyRect, gfx.TextStyle{
		Size: state.uiSize(12), Weight: gfx.WeightRegular, Color: appearance.palette.muted, Mono: mono,
	})
}

func (view settingsView) paintKeycapButton(id gfx.ID, caption, label string, bounds ui.Rect, capturing bool, action func()) {
	fill, border, color := view.palette.bar, view.palette.borderControl, view.palette.ink
	if capturing {
		fill, border, color = view.palette.selected, view.palette.accent, view.palette.accent
	} else if view.canvas.Hovered() == id {
		fill = view.palette.hover
	}
	view.canvas.RoundedBorder(bounds, radiusSM, 1, border, fill)
	textSize := view.palette.textSize(11.5)
	view.canvas.LabelCenter(ellipsizeWeight(view.canvas, caption, bounds.Width-12, textSize, gfx.WeightSemibold), bounds, gfx.TextStyle{
		Size: textSize, Weight: gfx.WeightSemibold, Color: color, Mono: true,
	})
	view.control(id, label, bounds, radiusSM, capturing, true, action)
}

type settingsSearchItem struct {
	section      settingsSection
	zh, en, keys string
}

func (view settingsView) paintSettingsSearch(bounds ui.Rect, query string) {
	state := view.state
	local := state.local
	q := strings.ToLower(strings.TrimSpace(query))
	catalog := []settingsSearchItem{
		{settingsGeneral, "外观（浅色/深色）", "Appearance (Light / Dark)", "theme dark light skin 外观 浅色 深色"},
		{settingsGeneral, "界面语言与字号", "Language & UI Text Size", "language chinese english font size 语言 中文 英文 缩放"},
		{settingsGeneral, "标签栏与编号", "Tabs & Tab Numbers", "tab numbers always show 标签 序号"},
		{settingsWriting, "正文字号与字体", "Editor Size & Body Font", "font mono reading source size 字体 字号 等宽"},
		{settingsWriting, "阅读主题风格", "Reading Themes", "theme standard soft github parchment nord 主题 羊皮纸"},
		{settingsWriting, "自动保存 / 打字机 / 专注模式", "Auto-save / Typewriter / Focus Mode", "autosave typewriter focus 保存 打字机 专注"},
		{settingsWriting, "PDF 导出与目录", "PDF Export & TOC", "pdf header footer toc academic 页眉 页脚 目录"},
		{settingsShortcuts, "自定义键盘快捷键", "Customize Keyboard Shortcuts", "shortcut keybinding keymap 快捷键 键位"},
		{settingsImageHost, "图床配置（HTTP / S3 / 本地）", "Image Hosting (HTTP / S3 / Local)", "image s3 http oss r2 minio 图床 上传"},
		{settingsSync, "加密备份与多端同步（WebDAV / S3 / Git）", "Encrypted Backup & Sync (WebDAV / S3 / Git)", "sync backup webdav s3 git aes 备份 同步 加密"},
		{settingsAI, "AI 助手与模型服务商", "AI Assistant & Providers", "ai openai anthropic claude codex model 模型"},
		{settingsMCP, "本地 MCP 服务与外部源", "Local MCP Server & Sources", "mcp server token stdio claude cursor 工具"},
		{settingsAbout, "版本信息、诊断与软件更新", "About, Diagnostics & Updates", "about version update channel diagnostics 关于 更新 版本"},
	}
	var matches []settingsSearchItem
	for _, item := range catalog {
		hay := strings.ToLower(item.zh + " " + item.en + " " + item.keys)
		if strings.Contains(hay, q) {
			matches = append(matches, item)
		}
	}
	if len(matches) == 0 {
		card := view.group(bounds, local("未找到匹配设置", "No matching settings"), 1)
		view.label(local("请尝试其他关键词，如“主题”“字体”“AI”“PDF”。", "Try another keyword such as theme, font, AI, or PDF."), view.cardRow(card, 0), 12, gfx.WeightRegular, view.palette.muted)
		return
	}
	card := view.group(bounds, local("匹配结果", "Matches"), len(matches))
	for index, item := range matches {
		title := local(item.zh, item.en)
		btn := view.row(card, index, title, 86)
		targetSection := item.section
		view.buttonNamed(settingsSearchHits.At(index), local("前往", "Open"), title, btn, false, true, func() {
			state.selectSettingsSection(targetSection)
		})
	}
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
			border, stroke, fill, color, weight = view.palette.ink, 1.5, view.palette.elevated, view.palette.ink, gfx.WeightSemibold
		} else if view.canvas.Hovered() == option.id {
			border = view.palette.borderControl
			fill = view.palette.elevated.Mix(view.palette.ink, 0.03)
		}
		view.canvas.RoundedBorder(box, radiusMD, stroke, border, fill)
		miniPage := ui.Rect{X: box.X + 8, Y: box.Y + (box.Height-28)/2, Width: 38, Height: 28}
		view.canvas.RoundedBorder(miniPage, radiusSM, 1, appearance.tableBorder, appearance.palette.background)
		view.canvas.Rounded(ui.Rect{X: miniPage.X + 4, Y: miniPage.Y + 5, Width: 2.5, Height: 18}, 1, appearance.link)
		view.canvas.Label("Aa", ui.Rect{X: miniPage.X + 9, Y: miniPage.Y + 4, Width: 18, Height: 13}, gfx.TextStyle{
			Size: 10.5, Weight: gfx.WeightSemibold, Color: appearance.palette.ink,
		})
		view.canvas.Rounded(ui.Rect{X: miniPage.X + 9, Y: miniPage.Y + 19, Width: 22, Height: 2}, 1, appearance.palette.muted.WithAlpha(0.45))
		view.canvas.Rounded(ui.Rect{X: miniPage.X + 9, Y: miniPage.Y + 23, Width: 15, Height: 2}, 1, appearance.palette.muted.WithAlpha(0.28))
		rightInset := float32(8)
		if active {
			view.canvas.DrawIcon(icons.Check, ui.Rect{X: box.X + box.Width - 22, Y: box.Y + (box.Height-13)/2, Width: 13, Height: 13}, view.palette.ink)
			rightInset = 26
		}
		view.label(option.caption, box.Inset(gfx.Insets{Left: 54, Right: rightInset}), 12, weight, color)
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
