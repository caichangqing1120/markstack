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
	richCopyClassicID         = controlTree.ID(page, "rich-copy-classic")
	richCopyBlueID            = controlTree.ID(page, "rich-copy-blue")
	richCopyEditorialID       = controlTree.ID(page, "rich-copy-editorial")
	richCopyDarkID            = controlTree.ID(page, "rich-copy-dark")
	configDirectoryID         = controlTree.ID(page, "config-directory")
	resetPreferencesID        = controlTree.ID(page, "reset-preferences")
	cancelResetPreferencesID  = controlTree.ID(page, "reset-preferences-cancel")
	confirmResetPreferencesID = controlTree.ID(page, "reset-preferences-confirm")
	readingGitHubID           = controlTree.ID(page, "reading-github")
	readingParchmentID        = controlTree.ID(page, "reading-parchment")
	readingAcademicID         = controlTree.ID(page, "reading-academic")
	readingNordID             = controlTree.ID(page, "reading-nord")
	bodyFontSystemID          = controlTree.ID(page, "body-font-system")
	bodyFontSerifID           = controlTree.ID(page, "body-font-serif")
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
	state.syncNativeBodyFont()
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
	if next.Dark != state.dark || next.ReadingSize != state.preferences.ReadingSize || next.LineSpacing != state.preferences.LineSpacing || next.EditorWidth != state.preferences.EditorWidth || next.ReadingTheme != state.preferences.ReadingTheme || next.HideFormatBar != state.preferences.HideFormatBar || next.BodyFont != state.preferences.BodyFont {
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
	state.syncNativeBodyFont()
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
	state.scheduleAutoSync()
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

	sidebarWidth := min(float32(228), max(float32(178), viewport.Width*0.245))
	canvas.Fill(ui.Rect{X: viewport.X, Y: viewport.Y, Width: sidebarWidth, Height: viewport.Height}, palette.sidebar)
	canvas.Fill(ui.Rect{X: viewport.X + sidebarWidth, Y: viewport.Y, Width: 1, Height: viewport.Height}, palette.border)

	panel := &state.settings
	panel.ensureSearch()
	local := state.local

	// Quiet sidebar header clear of macOS traffic lights (no loud blue emblem box).
	view.canvas.DrawIcon(icons.MarkstackMark, ui.Rect{X: viewport.X + 14, Y: viewport.Y + topSafe + 7, Width: 16, Height: 16}, palette.inkSecondary)
	view.label(local("墨栈设置", "Settings"), ui.Rect{X: viewport.X + 36, Y: viewport.Y + topSafe + 2, Width: sidebarWidth - 48, Height: 26}, 15, gfx.WeightSemibold, palette.ink)

	searchRect := ui.Rect{X: viewport.X + 12, Y: viewport.Y + topSafe + 32, Width: sidebarWidth - 24, Height: 28}
	view.paintSearchInput(searchRect, settingsSearchID, local("搜索设置", "Search settings"), local("搜索偏好与快捷键…", "Search settings…"), panel.search.String())

	rightX := viewport.X + sidebarWidth + 1
	rightW := max(0, viewport.Width-sidebarWidth-1)
	colW := min(float32(720), max(float32(320), rightW-36))
	const gutter = float32(6)
	bodyW := min(rightW-8, colW+gutter+10)
	colX := rightX + max(4, (rightW-bodyW)/2)
	contentWidth := max(0, bodyW-gutter-10)

	closeX := min(colX+contentWidth-32, viewport.X+viewport.Width-max(float32(48), trailing+16))
	closeBounds := ui.Rect{X: max(colX+80, closeX), Y: viewport.Y + topSafe + 4, Width: 30, Height: 30}
	if canvas.Hovered() == settingsCloseID {
		canvas.Rounded(closeBounds, radiusMD, palette.hover)
	}
	canvas.DrawIcon(icons.X, closeBounds.Inset(gfx.All(7.5)), palette.muted)
	if canDismiss && canvas.FocusVisible() == settingsCloseID {
		canvas.RoundedBorder(closeBounds, radiusMD, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(settingsCloseID, closeBounds, closeLabel, gfx.HitOptions{Role: gfx.RoleButton, Hint: closeLabel, Disabled: !canDismiss})
	if canDismiss && canvas.Clicked(settingsCloseID) {
		state.dismissSettings()
	}
	if canDismiss {
		canvas.SetInitialFocus(settingsCloseID)
		canvas.SetEscapeTarget(settingsCloseID)
	}

	tabs := [...]struct {
		section        settingsSection
		group          uint8
		id             gfx.ID
		icon           gfx.Icon
		name, subtitle string
	}{
		{settingsGeneral, 0, settingsGeneralID, icons.Settings2, local("外观与通用", "General"), local("挑选日夜纸张配色、界面语言与工作台标签行为", "Choose light or dark desk atmosphere, language, and workspace tabs")},
		{settingsWriting, 0, settingsWritingID, icons.Pencil, local("写作与导出", "Typography & Export"), local("正文字体与实时排版预览、阅读主题、PDF 导出与富文本复制", "Body font, live preview, reading themes, PDF export & rich copy")},
		{settingsShortcuts, 0, settingsShortcutsID, icons.Keyboard, local("快捷键", "Shortcuts"), local("为写作、格式与命令面板定制高效键位", "Customize tactile keyboard shortcuts for writing and commands")},
		{settingsImageHost, 1, settingsImageHostID, icons.CloudUpload, local("图片上传", "Image Upload"), local("管理本地 assets/ 保存，或配置自定义 HTTP / S3 对象存储自动上传", "Save images locally in assets/ or auto-upload to HTTP / S3 storage")},
		{settingsSync, 1, settingsSyncID, icons.RefreshCw, local("备份与同步", "Vault & Sync"), local("端到端 AES-256-GCM 本地加密保险库与多端云同步", "End-to-end encrypted vault backups and multi-device sync")},
		{settingsAI, 2, settingsAIID, icons.NotebookPen, local("AI 助手", "AI Assistant"), local("连接本地 CLI 与云端模型，作为你的写作搭档", "AI writing partner powered by local CLIs or model APIs")},
		{settingsMCP, 2, settingsMCPID, icons.Workflow, "MCP", local("向外部工具开放当前工作区或接入只读资料源", "Expose workspace over MCP or connect external read-only sources")},
		{settingsAbout, 2, settingsAboutID, icons.Info, local("关于与更新", "About & Updates"), local("版本印记、运行环境诊断与静默增量更新通道", "Edition colophon, diagnostics, and delta updates")},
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
	navY := viewport.Y + topSafe + 66
	groupLabels := [3]string{
		local("写作空间", "STUDIO"),
		local("资产与同步", "LIBRARY"),
		local("智能与版本", "SYSTEM"),
	}
	microH := palette.scaled(16)
	navHeight := palette.scaled(28)
	navStep := palette.scaled(29)
	groupGap := palette.scaled(6)
	searching := strings.TrimSpace(panel.search.String()) != ""
	activeTab := tabs[0]
	var prevGroup uint8 = 255
	for _, item := range tabs {
		if item.section == panel.section {
			activeTab = item
		}
		if item.group != prevGroup {
			if prevGroup != 255 {
				navY += groupGap
			}
			view.label(groupLabels[item.group], ui.Rect{X: viewport.X + 18, Y: navY, Width: sidebarWidth - 32, Height: microH}, 10.5, gfx.WeightSemibold, palette.muted)
			navY += microH
			prevGroup = item.group
		}
		bounds := ui.Rect{X: viewport.X + 12, Y: navY, Width: sidebarWidth - 24, Height: navHeight}
		view.navigation(item.id, item.icon, item.name, bounds, !searching && panel.section == item.section, navEnabled)
		navY += navStep
	}

	canvas.Fill(ui.Rect{X: viewport.X + 12, Y: viewport.Y + viewport.Height - 48, Width: sidebarWidth - 24, Height: 1}, palette.border)
	backLabel := local("返回写作", "Back to Editor")
	if doc := state.session.Current(); doc != nil && doc.Title != "" {
		backLabel = local("返回 · ", "Back · ") + doc.Title
	}
	backRect := ui.Rect{X: viewport.X + 12, Y: viewport.Y + viewport.Height - 40, Width: sidebarWidth - 24, Height: 30}
	view.navigation(settingsBackID, icons.ArrowLeft, backLabel, backRect, false, canDismiss)
	if canDismiss && canvas.Clicked(settingsBackID) {
		state.dismissSettings()
	}

	headerTitle := activeTab.name
	headerSub := activeTab.subtitle
	if searching {
		headerTitle = local("搜索偏好", "Search Studio")
		headerSub = local("快速跳转至匹配的写作偏好与工具配置", "Jump directly to matching settings and preferences")
	}
	headerW := max(80, closeBounds.X-colX-14)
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
	body := ui.Rect{X: colX, Y: viewport.Y + topSafe + 46, Width: bodyW, Height: max(80, viewport.Height-topSafe-52)}
	inlineBanner := false
	var bannerRect ui.Rect
	if feedback != "" {
		pillW := min(max(float32(220), canvas.TextWidthWeight(feedback, state.uiSize(12), gfx.WeightMedium)+48), max(float32(220), closeBounds.X-colX-200))
		if closeBounds.X-colX >= 480 {
			inlineBanner = true
			bannerRect = ui.Rect{X: closeBounds.X - pillW - 12, Y: viewport.Y + topSafe + 2, Width: pillW, Height: palette.scaled(32)}
			headerW = min(headerW, max(80, bannerRect.X-colX-12))
		} else {
			w := min(body.Width-24, pillW)
			bannerRect = ui.Rect{X: body.X + (body.Width-w)/2, Y: body.Y + body.Height - palette.scaled(42), Width: w, Height: palette.scaled(34)}
		}
	}
	view.label(headerTitle, ui.Rect{X: colX, Y: viewport.Y + topSafe - 2, Width: headerW, Height: 26}, 21, gfx.WeightSemibold, palette.ink)
	view.label(headerSub, ui.Rect{X: colX, Y: viewport.Y + topSafe + 23, Width: headerW, Height: 17}, 12, gfx.WeightRegular, palette.muted)
	if feedback != "" {
		if inlineBanner {
			view.paintFeedbackBanner(bannerRect, feedback)
		} else {
			defer func(rect ui.Rect, msg string) {
				canvas.PushLayer(11)
				canvas.Elevate(rect, radiusMD, gfx.ShadowMD)
				view.paintFeedbackBanner(rect, msg)
				canvas.PopLayer()
			}(bannerRect, feedback)
		}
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
	} else if panel.section == settingsSync && state.sync.form != nil {
		view.paintSyncPopover(viewport)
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
	if state.sync.form != nil && state.sync.form.providerOpen {
		state.sync.form.providerOpen = false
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
	iconColor := view.palette.muted
	if active {
		view.canvas.Rounded(bounds, radiusMD, view.palette.navSelected)
		color, weight = view.palette.ink, gfx.WeightSemibold
		iconColor = view.palette.ink
	} else if enabled && view.canvas.Hovered() == id {
		view.canvas.Rounded(bounds, radiusMD, view.palette.hover)
		color = view.palette.ink
		iconColor = view.palette.inkSecondary
	}
	if !enabled {
		color = view.palette.inkDisabled
		iconColor = view.palette.inkDisabled
	}
	const iconSize = float32(14.5)
	view.canvas.DrawIcon(icon, ui.Rect{X: bounds.X + 11, Y: bounds.Y + (bounds.Height-iconSize)/2, Width: iconSize, Height: iconSize}, iconColor)
	view.label(title, bounds.Inset(gfx.Insets{Left: 33, Right: 8}), 12.5, weight, color)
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
func (view settingsView) groupGap() float32 { return view.palette.scaled(11) }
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

func (view settingsView) appearanceCardsH() float32   { return view.palette.scaled(114) }
func (view settingsView) typographyPreviewH() float32 { return view.palette.scaled(92) }
func (view settingsView) swatchesH() float32          { return view.palette.scaled(96) }
func (view settingsView) aboutColophonH() float32     { return view.palette.scaled(148) }
func (view settingsView) aboutLinksH() float32        { return view.palette.scaled(168) }
func (view settingsView) aboutUpdateStatusH() float32 { return view.palette.scaled(72) }

func (view settingsView) groupHeight(rows, subRows int) float32 {
	return view.headingH() + float32(rows)*view.rowH() + float32(subRows)*view.subRowH()
}

func (view settingsView) contentHeight() float32 {
	const bottomPad = float32(16)
	switch view.state.settings.section {
	case settingsWriting:
		return view.groupHeight(5, 0) + view.groupGap() +
			view.headingH() + view.swatchesH() + view.groupGap() +
			view.typographyPreviewH() + view.groupGap() +
			view.groupHeight(3, 0) + view.groupGap() +
			view.groupHeight(4, 0) + view.groupGap() +
			view.groupHeight(1, 0) + bottomPad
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
		return view.aboutColophonH() + view.groupGap() +
			updatesH + view.groupGap() +
			view.headingH() + view.aboutLinksH() + bottomPad
	default:
		return view.headingH() + view.appearanceCardsH() + view.groupGap() +
			view.groupHeight(2, 2) + view.groupGap() +
			view.groupHeight(2, 0) + bottomPad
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

	// 1. Visual Desk Appearance Dual Cards
	view.heading(bounds, local("外观与书案氛围", "Studio Appearance"))
	const cardGap = float32(12)
	cardW := max(120, (bounds.Width-cardGap)/2)
	cardH := view.appearanceCardsH()
	cardsY := bounds.Y + view.headingH()
	modes := [...]struct {
		id         gfx.ID
		dark       bool
		title, sub string
		label      string
		icon       gfx.Icon
	}{
		{appearanceLightID, false, local("晴日素纸", "Paper Light"), local("纯净瓷白", "Crisp porcelain"), local("使用浅色外观", "Use light appearance"), icons.Sun},
		{appearanceDarkID, true, local("深色夜景", "Studio Dark"), local("低眩暗灰", "Low-glare night"), local("使用深色外观", "Use dark appearance"), icons.Moon},
	}
	for idx, mode := range modes {
		box := ui.Rect{X: bounds.X + float32(idx)*(cardW+cardGap), Y: cardsY, Width: cardW, Height: cardH}
		active := prefs.Dark == mode.dark
		border, stroke := view.palette.border, float32(1)
		if active {
			border, stroke = view.palette.accent, 1.5
		}
		fill := view.palette.elevated
		if !active && view.canvas.Hovered() == mode.id {
			fill = view.palette.elevated.Mix(view.palette.ink, 0.025)
			border = view.palette.borderControl
		}
		view.canvas.RoundedBorder(box, radiusCard, stroke, border, fill)

		// Miniature studio mockup inside card
		mini := ui.Rect{X: box.X + 10, Y: box.Y + 10, Width: box.Width - 20, Height: cardH - view.palette.scaled(46)}
		var winBg, sideBg, lineAccent, lineInk, lineMuted, miniBorder ui.Color
		if mode.dark {
			winBg, sideBg = ui.RGB(32, 33, 37), ui.RGB(25, 26, 30)
			lineAccent = ui.RGB(108, 168, 255)
			lineInk = ui.RGBA(232, 234, 240, 0.65)
			lineMuted = ui.RGBA(168, 174, 188, 0.30)
			miniBorder = ui.RGBA(255, 255, 255, 0.11)
		} else {
			winBg, sideBg = ui.RGB(255, 255, 255), ui.RGB(243, 244, 246)
			lineAccent = ui.RGB(47, 107, 235)
			lineInk = ui.RGBA(24, 25, 28, 0.58)
			lineMuted = ui.RGBA(130, 134, 144, 0.30)
			miniBorder = ui.RGBA(17, 24, 39, 0.10)
		}
		view.canvas.RoundedBorder(mini, radiusSM, 1, miniBorder, winBg)
		sideW := min(float32(50), mini.Width*0.26)
		view.canvas.Rounded(ui.Rect{X: mini.X + 1, Y: mini.Y + 1, Width: sideW, Height: mini.Height - 2}, radiusSM-1, sideBg)
		view.canvas.Fill(ui.Rect{X: mini.X + sideW, Y: mini.Y + 1, Width: 1, Height: mini.Height - 2}, miniBorder)
		for d := range 3 {
			view.canvas.Rounded(ui.Rect{X: mini.X + 7 + float32(d)*5.5, Y: mini.Y + 7, Width: 3, Height: 3}, 1.5, lineMuted)
		}
		view.canvas.Rounded(ui.Rect{X: mini.X + 7, Y: mini.Y + 17, Width: sideW - 14, Height: 3.5}, 1.5, lineAccent.WithAlpha(0.65))
		view.canvas.Rounded(ui.Rect{X: mini.X + 7, Y: mini.Y + 24, Width: sideW - 20, Height: 3}, 1.5, lineMuted)
		view.canvas.Rounded(ui.Rect{X: mini.X + 7, Y: mini.Y + 31, Width: sideW - 16, Height: 3}, 1.5, lineMuted)
		edX := mini.X + sideW + 14
		edW := max(30, mini.Width-sideW-28)
		view.canvas.Rounded(ui.Rect{X: edX, Y: mini.Y + 12, Width: edW * 0.45, Height: 4}, 2, lineAccent)
		view.canvas.Rounded(ui.Rect{X: edX, Y: mini.Y + 22, Width: edW * 0.90, Height: 3}, 1.5, lineInk)
		view.canvas.Rounded(ui.Rect{X: edX, Y: mini.Y + 29, Width: edW * 0.76, Height: 3}, 1.5, lineMuted)
		view.canvas.Rounded(ui.Rect{X: edX, Y: mini.Y + 36, Width: edW * 0.84, Height: 3}, 1.5, lineMuted)

		// Footer strip inside card
		footY := mini.Y + mini.Height + 6
		view.canvas.DrawIcon(mode.icon, ui.Rect{X: box.X + 12, Y: footY + 3, Width: 14, Height: 14}, func() ui.Color {
			if active {
				return view.palette.accent
			}
			return view.palette.inkSecondary
		}())
		checkSpace := float32(12)
		if active {
			view.canvas.DrawIcon(icons.Check, ui.Rect{X: box.X + box.Width - 26, Y: footY + 3, Width: 14, Height: 14}, view.palette.accent)
			checkSpace = 32
		}
		textX := box.X + 31
		textW := max(40, box.X+box.Width-checkSpace-textX)
		titleW := min(textW, view.canvas.TextWidthWeight(mode.title, state.uiSize(12.5), gfx.WeightSemibold)+4)
		view.label(mode.title, ui.Rect{X: textX, Y: footY, Width: titleW, Height: 19}, 12.5, gfx.WeightSemibold, view.palette.ink)
		if subAvail := textW - titleW - 8; subAvail > 36 {
			view.label("· "+mode.sub, ui.Rect{X: textX + titleW + 4, Y: footY + 1, Width: subAvail, Height: 18}, 11, gfx.WeightRegular, view.palette.muted)
		}
		targetDark := mode.dark
		view.control(mode.id, mode.label, box, radiusCard, active, true, func() {
			view.change(func(next *session.Preferences) { next.Dark = targetDark })
		})
	}
	bounds.Y += view.headingH() + view.appearanceCardsH() + view.groupGap()

	// 2. Language & Workspace Card
	rowH, subRowH := view.rowH(), view.subRowH()
	card := view.groupSized(bounds, local("语言与工作台", "Language & Workspace"), 2*rowH+2*subRowH)
	y := card.Y
	view.options(view.rowAt(card, y, rowH, false, local("界面语言", "Language"), "", settingsLongControl), prefs.Language, []settingOption{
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

	bounds.Y += view.groupHeight(2, 2) + view.groupGap()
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
	view.paintTypographyPreview(bounds)
	bounds.Y += view.typographyPreviewH() + view.groupGap()
	card = view.group(bounds, local("Markdown 排版", "Markdown layout"), 3)
	bodyFont := prefs.BodyFont
	if bodyFont == "" {
		bodyFont = "system"
	}
	view.options(view.row(card, 0, local("正文字体", "Body font"), settingsLongControl), bodyFont, []settingOption{
		{bodyFontSystemID, "system", local("系统默认", "Sans"), local("使用系统默认无衬线正文字体", "Use system sans-serif body font")},
		{bodyFontSerifID, "serif", local("出版衬线", "Serif"), local("使用屏显宋体/思源宋体/Georgia 衬线字体进行长文写作与阅读", "Use editorial serif font (Songti / Noto Serif / Georgia)")},
		{bodyFontMonoID, "mono", local("等宽打字机", "Mono"), local("使用等宽打字机字体进行编辑与阅读", "Use monospace typewriter font for editing and reading")},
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
				caption = local("按下新键…", "Press keys…")
			}
			keycapRect := ui.Rect{X: row.X, Y: row.Y + 1, Width: 146, Height: row.Height - 2}
			view.paintKeycapButton(shortcutBindingButtons.At(int(action)), caption, local(zh, en)+": "+caption, keycapRect, capturing, func() {
				if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
					state.settings.feedback = local("请先完成文字输入", "Finish typing first")
					return
				}
				state.settings.capturing = action
				state.settings.feedback = local("正在录制「"+zh+"」快捷键：请按下组合键，按 Esc 取消", "Recording "+en+": press a shortcut, Esc to cancel")
			})
			changed := state.preferences.Shortcuts != state.preferences.Shortcuts.Reset(action)
			resetLabel := local("重置", "Reset")
			resetVariant := btnGhost
			if changed {
				resetVariant = btnSecondary
			}
			view.buttonVariant(shortcutResetButtons.At(int(action)), resetLabel, gfx.Icon{}, ui.Rect{X: row.X + 154, Y: row.Y, Width: 56, Height: row.Height}, resetVariant, changed, func() {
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
		state.settings.feedback = state.local("需搭配修饰键（Cmd/Ctrl/Alt）或使用功能键 F1–F12", "Use a modifier (Cmd/Ctrl/Alt) or F1–F12")
		return result
	}
	updated, err := state.preferences.Shortcuts.Bind(state.settings.capturing, chord)
	if err != nil {
		var conflict *keybindings.ConflictError
		switch {
		case errors.As(err, &conflict):
			zh, en, _ := conflict.With.Labels()
			state.settings.feedback = state.local("与“"+zh+"”冲突，未修改", "Conflicts with "+en+"; unchanged")
		case errors.Is(err, keybindings.ErrReservedChord):
			state.settings.feedback = state.local("该组合键为系统或文本编辑保留快捷键（如复制/粘贴/关闭窗口），不可占用", "Reserved by system or text editing; choose another")
		default:
			state.settings.feedback = state.local("无法识别该快捷键组合，请重试", "Unrecognized key combination; try again")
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
	view.canvas.RoundedBorder(card, radiusCard, 1, appearance.tableBorder, appearance.palette.background)

	themeName := local("标准", "Standard")
	switch prefs.ReadingTheme {
	case "soft":
		themeName = local("柔和", "Soft Sage")
	case "github":
		themeName = "GitHub"
	case "parchment":
		themeName = local("羊皮纸", "Parchment")
	case "academic":
		themeName = local("典雅", "Classic")
	case "nord":
		themeName = "Nord"
	}
	lineLabel := local("标准行距", "Standard")
	lineStep := float32(19)
	switch prefs.LineSpacing {
	case "compact":
		lineLabel = local("紧凑行距", "Compact")
		lineStep = 16
	case "relaxed":
		lineLabel = local("宽松行距", "Relaxed")
		lineStep = 22
	}
	widthLabel := local("标准栏宽", "Standard")
	switch prefs.EditorWidth {
	case "wide":
		widthLabel = local("宽屏栏宽", "Wide")
	case "full":
		widthLabel = local("全宽", "Full")
	}
	fontTag := ""
	switch prefs.BodyFont {
	case "serif":
		fontTag = local(" · 出版衬线", " · Serif")
	case "mono":
		fontTag = local(" · 等宽", " · Mono")
	}
	meta := themeName + " · " + strconv.Itoa(prefs.ReadingSize) + "px · " + lineLabel + " · " + widthLabel + fontTag

	// Quiet paper specimen: clean top caption without busy pill/ruler clutter
	padX := float32(20)
	mono := prefs.BodyFont == "mono"
	serif := prefs.BodyFont == "serif"
	innerW := max(120, card.Width-2*padX)
	view.canvas.Label(ellipsize(view.canvas, meta, innerW, state.uiSize(10.5)), ui.Rect{X: card.X + padX, Y: card.Y + 10, Width: innerW, Height: 14}, gfx.TextStyle{
		Size: state.uiSize(10.5), Weight: gfx.WeightMedium, Color: appearance.palette.muted,
	})

	titleRect := ui.Rect{X: card.X + padX, Y: card.Y + 29, Width: innerW, Height: view.palette.scaled(19)}
	view.canvas.Label(ellipsizeWeight(view.canvas, local("墨栈 · 排版预览", "MarkStack · Specimen"), titleRect.Width, state.uiSize(14), gfx.WeightSemibold), titleRect, gfx.TextStyle{
		Size: state.uiSize(14), Weight: gfx.WeightSemibold, Italic: serif, Color: appearance.palette.ink, Mono: mono,
	})
	bodyY := titleRect.Y + titleRect.Height + 2
	bodyRect := ui.Rect{X: card.X + padX, Y: bodyY, Width: innerW, Height: view.palette.scaled(16)}
	view.canvas.Label(ellipsize(view.canvas, local("纯文本之上见字如面，标题、脚注[^1]与引文皆遵循出版级排印韵律。", "Plain text calibrated for long-form focus — headings, footnotes[^1], and quiet rhythm."), bodyRect.Width, state.uiSize(11.5)), bodyRect, gfx.TextStyle{
		Size: state.uiSize(11.5), Weight: gfx.WeightRegular, Color: appearance.palette.inkSecondary, Mono: mono,
	})
	quoteY := min(card.Y+card.Height-19, bodyY+lineStep)
	view.canvas.Rounded(ui.Rect{X: card.X + padX, Y: quoteY + 2, Width: 2.5, Height: 11}, 1.25, appearance.link)
	view.canvas.Label(ellipsize(view.canvas, local("“写作是在安静的纸面上梳理思想。”", "“Writing belongs on a calm sheet of paper.”"), innerW-12, state.uiSize(10.5)), ui.Rect{X: card.X + padX + 9, Y: quoteY, Width: innerW - 12, Height: 15}, gfx.TextStyle{
		Size: state.uiSize(10.5), Italic: true, Color: appearance.palette.muted, Mono: mono,
	})
}

func (view settingsView) paintFeedbackBanner(bounds ui.Rect, feedback string) {
	state := view.state
	toneCol := view.palette.success
	icon := icons.Check
	isRecording := state.settings.section == settingsShortcuts &&
		state.settings.capturing != keybindings.None &&
		(strings.HasPrefix(feedback, "正在录制") || strings.HasPrefix(feedback, "Recording "))
	lower := strings.ToLower(feedback)
	isError := strings.Contains(feedback, "冲突") ||
		strings.Contains(feedback, "不可") ||
		strings.Contains(feedback, "无法") ||
		strings.Contains(feedback, "失败") ||
		strings.Contains(feedback, "无效") ||
		strings.Contains(feedback, "需搭配") ||
		strings.Contains(feedback, "先完成") ||
		strings.Contains(lower, "conflict") ||
		strings.Contains(lower, "reserved") ||
		strings.Contains(lower, "unrecognized") ||
		strings.Contains(lower, "couldn't") ||
		strings.Contains(lower, "failed") ||
		strings.Contains(lower, "use a modifier") ||
		strings.Contains(lower, "finish typing") ||
		strings.Contains(lower, "invalid") ||
		strings.Contains(lower, "error") ||
		strings.Contains(lower, "unavailable")
	switch {
	case isError:
		toneCol = view.palette.danger
		icon = icons.TriangleAlert
	case isRecording:
		toneCol = view.palette.accent
		icon = icons.Keyboard
	}
	fill := view.palette.elevated.Mix(toneCol, 0.09)
	border := view.palette.elevated.Mix(toneCol, 0.36)
	if state.dark {
		fill = view.palette.elevated.Mix(toneCol, 0.16)
		border = view.palette.elevated.Mix(toneCol, 0.44)
	}
	view.canvas.RoundedBorder(bounds, radiusMD, 1, border, fill)
	view.canvas.DrawIcon(icon, ui.Rect{X: bounds.X + 11, Y: bounds.Y + (bounds.Height-15)/2, Width: 15, Height: 15}, toneCol)
	textX := bounds.X + 33
	view.label(feedback, ui.Rect{X: textX, Y: bounds.Y, Width: max(0, bounds.X+bounds.Width-textX-10), Height: bounds.Height}, 12, gfx.WeightMedium, toneCol)
}

func (view settingsView) paintKeycapButton(id gfx.ID, caption, label string, bounds ui.Rect, capturing bool, action func()) {
	if capturing {
		fill := view.palette.elevated.Mix(view.palette.accent, 0.12)
		if view.state.dark {
			fill = view.palette.elevated.Mix(view.palette.accent, 0.22)
		}
		view.canvas.RoundedBorder(bounds, radiusMD, 1.5, view.palette.accent, fill)
		textSize := view.palette.textSize(11.5)
		view.canvas.LabelCenter(ellipsizeWeight(view.canvas, caption, bounds.Width-12, textSize, gfx.WeightSemibold), bounds, gfx.TextStyle{
			Size: textSize, Weight: gfx.WeightSemibold, Color: view.palette.accent, Mono: true,
		})
		view.control(id, label, bounds, radiusMD, false, true, action)
		return
	}
	if view.canvas.Hovered() == id {
		view.canvas.Rounded(bounds, radiusMD, view.palette.hover)
	}
	// Render individual tactile split keycaps right-aligned inside bounds (e.g. [Cmd] [Shift] [P]).
	chords := strings.Split(caption, " / ")
	tokens := strings.Split(chords[0], "+")
	if len(chords) > 1 || len(tokens) == 0 {
		tokens = []string{caption}
	}
	keySize := view.palette.textSize(11)
	keyStyle := gfx.TextStyle{Size: keySize, Weight: gfx.WeightSemibold, Color: view.palette.ink, Mono: true}
	var widths []float32
	totalW := float32(0)
	const gap = float32(4)
	for i, tok := range tokens {
		tok = strings.TrimSpace(tok)
		tokens[i] = tok
		w := max(float32(22), view.canvas.TextWidthStyle(tok, keyStyle)+13)
		widths = append(widths, w)
		totalW += w
		if i > 0 {
			totalW += gap
		}
	}
	// Fallback single cap if tokens exceed bounds width
	if totalW > bounds.Width-4 {
		view.canvas.RoundedBorder(bounds, radiusSM, 1, view.palette.borderControl, view.palette.bar)
		view.canvas.LabelCenter(ellipsizeStyle(view.canvas, caption, bounds.Width-10, keyStyle), bounds, keyStyle)
		view.control(id, label, bounds, radiusSM, false, true, action)
		return
	}
	x := bounds.X + bounds.Width - totalW - 2
	capH := min(bounds.Height-2, float32(24))
	capY := bounds.Y + (bounds.Height-capH)/2
	keyFill := view.palette.bar
	if view.state.dark {
		keyFill = view.palette.elevated
	}
	for i, tok := range tokens {
		capRect := ui.Rect{X: x, Y: capY, Width: widths[i], Height: capH}
		view.canvas.RoundedBorder(capRect, radiusSM, 1, view.palette.borderControl, keyFill)
		view.canvas.LabelCenter(tok, capRect, keyStyle)
		x += widths[i] + gap
	}
	view.control(id, label, bounds, radiusSM, false, true, action)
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
		{settingsImageHost, "图片上传（本地 / 自定义 HTTP / S3）", "Image Upload (Local / HTTP / S3)", "image s3 http oss r2 minio 图床 上传"},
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
	view.heading(bounds, local("纸面阅读主题", "Reading Specimens"))
	const gap = float32(8)
	height := (view.swatchesH() - gap) / 2
	width := (bounds.Width - 2*gap) / 3
	for index, spec := range []struct {
		opt   settingOption
		zhSub string
		enSub string
	}{
		{settingOption{readingStandardID, "standard", local("标准", "Standard"), local("标准阅读主题", "Standard reading theme")}, "纯净素白", "Crisp white"},
		{settingOption{readingSoftID, "soft", local("柔和", "Soft"), local("柔和阅读主题", "Soft reading theme")}, "护眼淡青", "Quiet sage"},
		{settingOption{readingGitHubID, "github", "GitHub", local("GitHub 阅读主题", "GitHub reading theme")}, "技术文档", "Clean docs"},
		{settingOption{readingParchmentID, "parchment", local("羊皮纸", "Parchment"), local("羊皮纸阅读主题", "Parchment reading theme")}, "暖黄旧书", "Warm book"},
		{settingOption{readingAcademicID, "academic", local("典雅", "Classic"), local("典雅阅读主题", "Classic reading theme")}, "长文刊物", "Editorial"},
		{settingOption{readingNordID, "nord", "Nord", local("Nord 阅读主题", "Nord reading theme")}, "极地冷蓝", "Arctic frost"},
	} {
		option := spec.opt
		box := ui.Rect{X: bounds.X + float32(index%3)*(width+gap), Y: bounds.Y + view.headingH() + float32(index/3)*(height+gap), Width: width, Height: height}
		appearance := readingAppearance(option.value, view.state.dark, view.palette)
		active := view.state.preferences.ReadingTheme == option.value
		border, stroke, fill := view.palette.border, float32(1), view.palette.elevated
		if active {
			border, stroke = view.palette.accent, 1.5
		} else if view.canvas.Hovered() == option.id {
			border = view.palette.borderControl
			fill = view.palette.elevated.Mix(view.palette.ink, 0.025)
		}
		view.canvas.RoundedBorder(box, radiusMD, stroke, border, fill)
		miniPage := ui.Rect{X: box.X + 8, Y: box.Y + (box.Height-30)/2, Width: 34, Height: 30}
		view.canvas.RoundedBorder(miniPage, radiusSM, 1, appearance.tableBorder, appearance.palette.background)
		view.canvas.Label("Aa", ui.Rect{X: miniPage.X + 6, Y: miniPage.Y + 3, Width: 22, Height: 14}, gfx.TextStyle{
			Size: 11, Weight: gfx.WeightSemibold, Color: appearance.palette.ink,
		})
		view.canvas.Rounded(ui.Rect{X: miniPage.X + 6, Y: miniPage.Y + 19, Width: 20, Height: 2}, 1, appearance.palette.muted.WithAlpha(0.45))
		view.canvas.Rounded(ui.Rect{X: miniPage.X + 6, Y: miniPage.Y + 23, Width: 14, Height: 2}, 1, appearance.palette.muted.WithAlpha(0.28))

		rightInset := float32(8)
		if active {
			view.canvas.DrawIcon(icons.Check, ui.Rect{X: box.X + box.Width - 21, Y: box.Y + (box.Height-13)/2, Width: 13, Height: 13}, view.palette.accent)
			rightInset = 25
		}
		textX := miniPage.X + miniPage.Width + 8
		textW := max(20, box.X+box.Width-rightInset-textX)
		topY := box.Y + (box.Height-view.palette.scaled(30))/2
		view.label(option.caption, ui.Rect{X: textX, Y: topY, Width: textW, Height: 16}, 12, gfx.WeightSemibold, view.palette.ink)
		view.label(local(spec.zhSub, spec.enSub), ui.Rect{X: textX, Y: topY + 16, Width: textW, Height: 14}, 10, gfx.WeightRegular, view.palette.muted)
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

	bounds.Y += view.groupHeight(4, 0) + view.groupGap()
	richTheme := prefs.RichCopyTheme
	if richTheme == "" {
		richTheme = "classic"
	}
	copyCard := view.group(bounds, local("富文本复制", "Rich Text Copy"), 1)
	copyW := min(float32(344), copyCard.Width*0.64)
	view.options(view.rowAt(copyCard, copyCard.Y, view.rowH(), false, local("粘贴样式", "Clipboard theme"), "", copyW), richTheme, []settingOption{
		{richCopyClassicID, "classic", local("经典", "Classic"), ""},
		{richCopyBlueID, "wechat-blue", local("科技蓝", "Blue"), ""},
		{richCopyEditorialID, "editorial", local("社论红", "Editorial"), ""},
		{richCopyDarkID, "dark-code", local("暗夜", "Dark"), ""},
	}, func(next *session.Preferences, value string) { next.RichCopyTheme = value })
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
