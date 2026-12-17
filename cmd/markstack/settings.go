package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/i18n"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
)

var (
	lineSpacingCompactID          = controlTree.ID(page, "line-spacing-compact")
	lineSpacingStandardID         = controlTree.ID(page, "line-spacing-standard")
	lineSpacingRelaxedID          = controlTree.ID(page, "line-spacing-relaxed")
	editorWidthStandardID         = controlTree.ID(page, "editor-width-standard")
	editorWidthWideID             = controlTree.ID(page, "editor-width-wide")
	editorWidthFullID             = controlTree.ID(page, "editor-width-full")
	typewriterToggleID            = controlTree.ID(page, "typewriter-toggle")
	focusModeToggleID             = controlTree.ID(page, "focus-mode-toggle")
	showFormatBarToggleID         = controlTree.ID(page, "show-format-bar")
	menuTypewriterID              = controlTree.ID(page, "menu-typewriter")
	menuFocusModeID               = controlTree.ID(page, "menu-focus-mode")
	settingsGeneralID             = controlTree.ID(page, "settings-general")
	settingsWritingID             = controlTree.ID(page, "settings-writing")
	settingsShortcutsID           = controlTree.ID(page, "settings-shortcuts")
	settingsAboutID               = controlTree.ID(page, "settings-about")
	settingsAIID                  = controlTree.ID(page, "settings-ai")
	settingsMCPID                 = controlTree.ID(page, "settings-mcp")
	settingsScrollbarID           = controlTree.ID(page, "settings-scrollbar")
	shortcutBindingButtons        = controlTree.Sub(page, controlTree.Name("shortcut-binding"))
	shortcutResetButtons          = controlTree.Sub(page, controlTree.Name("shortcut-reset"))
	resetShortcutsID              = controlTree.ID(page, "reset-shortcuts")
	cancelResetShortcutsID        = controlTree.ID(page, "cancel-reset-shortcuts")
	confirmResetShortcutsID       = controlTree.ID(page, "confirm-reset-shortcuts")
	appearanceSystemID            = controlTree.ID(page, "appearance-system")
	languageSystemID              = controlTree.ID(page, "language-system")
	languageChineseID             = controlTree.ID(page, "language-chinese")
	languageEnglishID             = controlTree.ID(page, "language-english")
	uiSizeDecreaseID              = controlTree.ID(page, "ui-size-decrease")
	uiSizeIncreaseID              = controlTree.ID(page, "ui-size-increase")
	textSmallID                   = controlTree.ID(page, "ui-text-small")
	textMediumID                  = controlTree.ID(page, "ui-text-medium")
	textLargeID                   = controlTree.ID(page, "ui-text-large")
	hideTitleExtID                = controlTree.ID(page, "hide-title-ext")
	tabNumbersID                  = controlTree.ID(page, "tab-numbers")
	alwaysShowTabsID              = controlTree.ID(page, "always-show-tabs")
	startupRestoreID              = controlTree.ID(page, "startup-restore")
	startupBlankID                = controlTree.ID(page, "startup-blank")
	externalPromptID              = controlTree.ID(page, "external-change-prompt")
	externalReloadID              = controlTree.ID(page, "external-change-reload")
	singleDocumentModeID          = controlTree.ID(page, "single-document-mode")
	saveOnBlurID                  = controlTree.ID(page, "save-on-blur")
	externalReadModeID            = controlTree.ID(page, "external-read-mode")
	outlineAutoOpenID             = controlTree.ID(page, "outline-auto-open")
	disableQuietChromeID          = controlTree.ID(page, "disable-quiet-chrome")
	hideNavigationExtID           = controlTree.ID(page, "hide-navigation-ext")
	pdfHeaderID                   = controlTree.ID(page, "pdf-header")
	pdfFooterID                   = controlTree.ID(page, "pdf-footer")
	pdfTOCID                      = controlTree.ID(page, "pdf-toc")
	pdfEmojiFallbackID            = controlTree.ID(page, "pdf-emoji-fallback")
	pdfSystemSerifID              = controlTree.ID(page, "pdf-system-serif")
	exportThemePublicationID      = controlTree.ID(page, "export-theme-publication")
	exportThemeReadingID          = controlTree.ID(page, "export-theme-reading")
	htmlExportFollowFontsID       = controlTree.ID(page, "html-export-follow-fonts")
	dailyGlobalTemplateEditID     = controlTree.ID(page, "daily-global-template-edit")
	dailyGlobalTemplateResetID    = controlTree.ID(page, "daily-global-template-reset")
	dailyWorkspaceTemplateEditID  = controlTree.ID(page, "daily-workspace-template-edit")
	dailyWorkspaceTemplateResetID = controlTree.ID(page, "daily-workspace-template-reset")
	pdfStandardID                 = controlTree.ID(page, "pdf-standard")
	pdfCompactID                  = controlTree.ID(page, "pdf-compact")
	pdfAcademicID                 = controlTree.ID(page, "pdf-academic")
	richCopyClassicID             = controlTree.ID(page, "rich-copy-classic")
	richCopyBlueID                = controlTree.ID(page, "rich-copy-blue")
	richCopyEditorialID           = controlTree.ID(page, "rich-copy-editorial")
	richCopyDarkID                = controlTree.ID(page, "rich-copy-dark")
	configDirectoryID             = controlTree.ID(page, "config-directory")
	resetPreferencesID            = controlTree.ID(page, "reset-preferences")
	cancelResetPreferencesID      = controlTree.ID(page, "reset-preferences-cancel")
	confirmResetPreferencesID     = controlTree.ID(page, "reset-preferences-confirm")
	readingGitHubID               = controlTree.ID(page, "reading-github")
	readingPineID                 = controlTree.ID(page, "reading-pine")
	readingGraphiteID             = controlTree.ID(page, "reading-graphite")
	readingSakuraID               = controlTree.ID(page, "reading-sakura")
	readingParchmentID            = controlTree.ID(page, "reading-parchment")
	readingAcademicID             = controlTree.ID(page, "reading-academic")
	readingNordID                 = controlTree.ID(page, "reading-nord")
	readingCustomThemes           = controlTree.Sub(page, controlTree.Name("reading-custom-themes"))
	bodyFontSystemID              = controlTree.ID(page, "body-font-system")
	bodyFontSerifID               = controlTree.ID(page, "body-font-serif")
	bodyFontMonoID                = controlTree.ID(page, "body-font-mono")
	wikiStyleMarkdownID           = controlTree.ID(page, "wikilink-style-markdown")
	wikiStyleNativeID             = controlTree.ID(page, "wikilink-style-native")
	settingsSearchID              = controlTree.ID(page, "settings-search")
	settingsBackID                = controlTree.ID(page, "settings-back")
	settingsSearchHits            = controlTree.Sub(page, controlTree.Name("settings-search-hits"))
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
	settingsLabs
	settingsExport
)

type settingsPanel struct {
	templates          templateManager
	folderMenuEnabled  bool
	choosingDefaultApp bool
	localePreview      languagePreview
	fontPicker         fontPickerState
	section            settingsSection
	reset              bool
	capturing          keybindings.Action
	shortcutsResetAll  bool
	shortcuts          shortcutPanel
	feedback           string
	feedbackNotice     toastState
	scroll             float32
	scrollbar          components.ScrollAreaGeometry
	dragging           bool
	thumbGrab          float32
	search             *text.Editor
	searchInput        app.TextInput
}

func (panel *settingsPanel) ensureSearch() {
	if panel.search == nil {
		panel.search = text.NewEditor("")
		panel.searchInput = app.TextInput{}
	}
}

func (state *model) local(zh, english string) string {
	return i18n.Legacy(state.effectiveLocale(), zh, english)
}

func (state *model) uiSize(size float32) float32 {
	if sizePx := state.preferences.UIZoom; sizePx != 0 {
		return size * float32(sizePx) / session.DefaultUISize
	}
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
	state.session.NewDocumentNewline = loaded.NewlineForNewFiles()
	if len(state.session.Tabs) == 1 {
		if initial := state.session.Current(); initial.ID == 1 && initial.Path == "" {
			initial.InitializeEmptyNewline(state.session.NewDocumentNewline)
		}
	}
	state.chrome.sidebarWidth = float32(loaded.SidebarWidth)
	state.dark = loaded.Dark
	state.dark = effectiveDarkMode(state)
	state.applyNativeAppearance()
	state.syncNativeBodyFont()
	syncNativeLocale(state.preferences.Language)
	return nil
}

// applyPreferences saves an ordinary preference change. The shortcut fields
// belong to the window group, so they are always the group's current value,
// never this window's copy; shortcut changes go through shortcutController.
func (state *model) applyPreferences(next session.Preferences) error {
	return state.commitPreferences(next, false)
}

// commitPreferences saves preferences. restored is set for a sync, a backup
// and "restore all preferences": their shortcut fields are applied to the
// whole group instead of being replaced by the group's value.
func (state *model) commitPreferences(next session.Preferences, restored bool) error {
	next = next.WithShortcutStyle(next.ShortcutStyle)
	if !restored {
		next = state.shortcutCtrl().withShared(next)
	}
	if !next.Valid() {
		return session.ErrCorruptPreferences
	}
	if next.SingleDocumentMode && !state.preferences.SingleDocumentMode {
		if err := state.canEnableSingleDocumentMode(); err != nil {
			return err
		}
	}
	if state.preferences.Labs.CSVGrid && !next.Labs.CSVGrid {
		if !state.pendingCompositionFocus().IsZero() || !state.flushCardDraft() {
			return session.ErrCompositionPending
		}
	}
	if state.preferences.AppearanceMode != "" && next.AppearanceMode == state.preferences.AppearanceMode && next.Dark != state.preferences.Dark {
		if next.Dark {
			next.AppearanceMode = "dark"
		} else {
			next.AppearanceMode = "light"
		}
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
	if next.Dark != state.dark || next.AppearanceMode != state.preferences.AppearanceMode || next.ReadingSize != state.preferences.ReadingSize || next.LineSpacing != state.preferences.LineSpacing || next.EditorWidth != state.preferences.EditorWidth || next.ReadingTheme != state.preferences.ReadingTheme || next.HideFormatBar != state.preferences.HideFormatBar || next.BodyFont != state.preferences.BodyFont || next.BodyFontFamily != state.preferences.BodyFontFamily || next.CodeFontFamily != state.preferences.CodeFontFamily || next.CodeSize != state.preferences.CodeSize || next.TableAutoWidth != state.preferences.TableAutoWidth || next.CodeTabSize != state.preferences.CodeTabSize {
		captureTableLayoutAnchor(state)
	}
	autoUpdateChanged := next.AutoUpdate != state.preferences.AutoUpdate
	prevRawUpdateSource := state.preferences.UpdateSource
	prevEffectiveSource := effectiveUpdateSource(state)
	prevLabs := state.preferences.Labs
	prevGhost := state.preferences.AIGhostText
	if next.SidebarWidth != state.preferences.SidebarWidth {
		state.chrome.sidebarWidth = float32(next.SidebarWidth)
	}
	state.preferences = next
	if restored {
		state.shortcutCtrl().adopt(next)
	}
	state.session.NewDocumentNewline = next.NewlineForNewFiles()
	state.retainSingleDocumentTabs()
	state.syncLabsLifecycle(prevLabs, prevGhost)
	syncNativeLocale(next.Language)
	if channelChanged {
		state.switchUpdateChannel()
	} else {
		if next.UpdateSource != prevRawUpdateSource || effectiveUpdateSource(state) != prevEffectiveSource {
			syncUpdateServiceSource(state)
		}
		if autoUpdateChanged {
			if next.AutoUpdate {
				state.armAutomaticUpdate(state.updates.firstDelay())
				if state.updates.offer != nil && state.updates.prepared == nil && !state.updates.busy() {
					state.updates.automatic = true
					state.startUpdateDownload()
				}
			} else {
				state.updates.stopAutomaticUpdates()
			}
		}
	}
	if !next.TypewriterMode {
		state.writing = writingMotion{}
		state.sourceShift = 0
	}
	if !next.AutoSave {
		state.persistence.stopAutoSave()
	}
	state.dark = next.Dark
	state.dark = effectiveDarkMode(state)
	state.applyNativeAppearance()
	state.syncNativeBodyFont()
	state.invalidator.Invalidate()
	return nil
}

func (state *model) applyNativeAppearance() {
	if state.preferences.AppearanceMode == "system" {
		app.SetNativeAppearance(app.AppearanceUnknown)
		return
	}
	appearance := app.AppearanceLight
	if effectiveDarkMode(state) {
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
	return palette
}

func (state *model) openSettings() {
	state.openSettingsSection(settingsGeneral)
}

func (state *model) openSettingsSection(section settingsSection) {
	if loc := state.sourceLocation; loc != nil {
		// An unmodified drawer may close. Keep a local draft or marked
		// text available when the user returns to this document.
		loc.rect = ui.Rect{}
		if !loc.hasDraft() {
			state.sourceLocation = nil
		}
	}
	state.aiCtrl().closeAISwitcher(false)
	dismissOtherPopoversForFileContext(state)
	dismissFileContextMenu(state)
	state.persistence.recentOpen = false
	state.selectSettingsSection(section)
	state.settingsOpen = true
	state.invalidator.Invalidate()
}

func (state *model) selectSettingsSection(section settingsSection) {
	if section == settingsMCP && !state.labEnabled(labMCPServer) {
		section = settingsLabs
	}
	state.imageHost.closeForm()
	state.sync.closeForm()
	state.ai.closeAIMCPForm()
	fontPickerOpen := state.settings.fontPicker.open
	state.closeFontPicker()
	if fontPickerOpen {
		state.focusRequest = gfx.ID{}
	}
	state.settings = settingsPanel{section: section, choosingDefaultApp: state.settings.choosingDefaultApp}
	if section == settingsExport {
		state.settings.templates.format = "docx"
	}
	if section == settingsGeneral && canConfigureFolderMenu() {
		state.settings.folderMenuEnabled = folderMenuEnabled()
	}
	if section == settingsImageHost {
		state.initImageHostForm()
	} else if section == settingsSync {
		state.sync.initSyncForm()
	} else if section == settingsAI || section == settingsMCP {
		state.aiCtrl().initAIMCPForm()
	}
}

func (state *model) changeSettings(next session.Preferences) {
	state.finishSettingsChange(state.applyPreferences(next))
}

// finishSettingsChange shows the result of a preference save and queues the
// synchronization of a saved change.
func (state *model) finishSettingsChange(err error) {
	if err != nil {
		state.settingsError = state.settingsErrorText(err)
		state.message = state.settingsError
		return
	}
	if state.message == state.settingsError {
		state.message = ""
	}
	state.settingsError = ""
	state.syncCoord().scheduleAutoSync()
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

func paintRailRestoreButton(view settingsView, id gfx.ID, caption string, bounds ui.Rect, enabled bool, onClick func()) {
	hovered := enabled && view.canvas.Hovered() == id
	pressed := enabled && view.canvas.Pressed() == id
	fg := view.palette.muted
	iconCol := view.palette.muted
	if !enabled {
		fg = view.palette.inkDisabled
		iconCol = view.palette.inkDisabled
	} else if pressed {
		view.canvas.Rounded(bounds, radiusMD, view.palette.pressed)
		fg = view.palette.danger
		iconCol = view.palette.danger
	} else if hovered {
		view.canvas.Rounded(bounds, radiusMD, view.palette.hover)
		fg = view.palette.ink
		iconCol = view.palette.inkSecondary
	}
	const iconSize = float32(13.5)
	view.canvas.DrawIcon(icons.Undo2, ui.Rect{
		X:      bounds.X + 10,
		Y:      bounds.Y + (bounds.Height-iconSize)/2,
		Width:  iconSize,
		Height: iconSize,
	}, iconCol)
	view.label(caption, bounds.Inset(gfx.Insets{Left: 30, Right: 8}), 12, gfx.WeightRegular, fg)
	view.control(id, caption, bounds, radiusMD, false, enabled, onClick)
}

func (state *model) paintSettings(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if !state.settingsOpen {
		return
	}
	canvas.PushLayer(layerSettingsModal)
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

	sidebarWidth := min(float32(224), max(float32(198), viewport.Width*0.20))
	canvas.Fill(ui.Rect{X: viewport.X, Y: viewport.Y, Width: sidebarWidth, Height: viewport.Height}, palette.sidebar)
	canvas.Fill(ui.Rect{X: viewport.X + sidebarWidth, Y: viewport.Y, Width: 1, Height: viewport.Height}, softCardBorder(palette))

	panel := &state.settings
	panel.ensureSearch()
	local := state.local

	// Quiet sidebar header clear of macOS traffic lights + subtle return button
	view.canvas.DrawIcon(icons.MarkstackMark, ui.Rect{X: viewport.X + 16, Y: viewport.Y + topSafe + 6, Width: iconSizeMD, Height: iconSizeMD}, palette.inkSecondary)
	view.label(local("墨栈设置", "Settings"), ui.Rect{X: viewport.X + 42, Y: viewport.Y + topSafe + 2, Width: sidebarWidth - 80, Height: 26}, 14.5, gfx.WeightSemibold, palette.ink)
	backBtn := ui.Rect{X: viewport.X + sidebarWidth - 34, Y: viewport.Y + topSafe + 3, Width: 24, Height: 24}
	if canDismiss && canvas.Hovered() == settingsBackID {
		canvas.Rounded(backBtn, radiusSM, palette.hover)
	}
	canvas.DrawIcon(icons.ArrowLeft, backBtn.Inset(gfx.All(5)), palette.muted)
	backHint := local("返回编辑器", "Back to Editor")
	canvas.HitWithOptions(settingsBackID, backBtn, backHint, gfx.HitOptions{Role: gfx.RoleButton, Hint: backHint, Disabled: !canDismiss, SkipFocus: true})
	if canDismiss && canvas.Clicked(settingsBackID) {
		state.dismissSettings()
	}

	searchRect := ui.Rect{X: viewport.X + 12, Y: viewport.Y + topSafe + 32, Width: sidebarWidth - 24, Height: 28}
	view.paintSearchInput(searchRect, settingsSearchID, local("搜索设置", "Search settings"), local("搜索设置项…", "Search settings…"), panel.search.String())

	rightX := viewport.X + sidebarWidth + 1
	rightW := max(0, viewport.Width-sidebarWidth-1)
	colW := min(float32(720), max(float32(320), rightW-44))
	const gutter = float32(6)
	bodyW := min(rightW-8, colW+gutter+10)
	colX := rightX + max(4, (rightW-bodyW)/2)
	contentWidth := max(0, bodyW-gutter-10)

	closeX := min(colX+contentWidth-30, viewport.X+viewport.Width-max(float32(46), trailing+16))
	closeBounds := ui.Rect{X: max(colX+120, closeX), Y: viewport.Y + topSafe + 4, Width: 30, Height: 30}
	escW := paintKbdRight(canvas, "Esc", closeBounds.X-6, closeBounds.Y+closeBounds.Height/2, true, false, palette)
	rightControlsLeft := closeBounds.X - 6 - escW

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

	type settingsTabSpec struct {
		section        settingsSection
		group          uint8
		id             gfx.ID
		icon           gfx.Icon
		name, subtitle string
	}
	tabs := []settingsTabSpec{
		{settingsGeneral, 0, settingsGeneralID, icons.Settings2, local("外观与通用", "General"), local("全工作台日夜配色主题、界面语言与顶栏标签行为", "Whole-workbench appearance, paired themes, language, and titlebar behavior")},
		{settingsWriting, 0, settingsWritingID, icons.Pencil, local("写作与导出", "Typography & Export"), local("正文字体与实时排版预览、格式栏开关、PDF 导出与富文本复制", "Body font, live specimen, formatting toolbar, PDF export & rich copy")},
		{settingsExport, 0, settingsExportID, icons.FileDown, templateText(state, "title"), templateText(state, "intro")},
		{settingsShortcuts, 0, settingsShortcutsID, icons.Keyboard, local("快捷键", "Shortcuts"), local("为写作、格式与命令面板定制高效键位", "Customize tactile keyboard shortcuts for writing and commands")},
		{settingsImageHost, 1, settingsImageHostID, icons.CloudUpload, local("图片上传", "Image Upload"), local("管理本地 assets/ 保存，或配置自定义 HTTP / S3 对象存储自动上传", "Save images locally in assets/ or auto-upload to HTTP / S3 storage")},
		{settingsSync, 1, settingsSyncID, icons.RefreshCw, local("备份与同步", "Vault & Sync"), local("端到端 AES-256-GCM 本地加密保险库与多端云同步", "End-to-end encrypted vault backups and multi-device sync")},
		{settingsAI, 2, settingsAIID, icons.NotebookPen, local("AI 助手", "AI Assistant"), local("连接本地 CLI 与云端模型，作为你的写作搭档", "AI writing partner powered by local CLIs or model APIs")},
	}
	if state.labEnabled(labMCPServer) {
		tabs = append(tabs, settingsTabSpec{settingsMCP, 2, settingsMCPID, icons.Workflow, "MCP", local("向外部工具开放当前工作区或接入只读资料源", "Expose workspace over MCP or connect external read-only sources")})
	}
	tabs = append(tabs,
		settingsTabSpec{settingsLabs, 2, settingsLabsID, icons.FlaskConical, local("实验室", "Labs"), local("默认关闭的实验性功能开关，按需开启", "Opt-in experimental features (off by default)")},
		settingsTabSpec{settingsAbout, 2, settingsAboutID, icons.Info, local("关于与更新", "About & Updates"), local("版本印记、运行环境诊断与静默增量更新通道", "Edition colophon, diagnostics, and delta updates")},
	)
	navEnabled := canDismiss && !panel.reset && !panel.shortcutsResetAll && panel.shortcuts.resetPending == keybindings.None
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
	microH := palette.scaled(15)
	groupGap := palette.scaled(5)
	navSpace := viewport.Height - 44 - (navY - viewport.Y) - 3*microH - 2*groupGap
	navStep := min(palette.scaled(34), navSpace/float32(len(tabs)))
	navHeight := min(palette.scaled(30), navStep-2)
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
			view.label(groupLabels[item.group], ui.Rect{X: viewport.X + 18, Y: navY, Width: sidebarWidth - 32, Height: microH}, 10, gfx.WeightSemibold, palette.muted)
			navY += microH
			prevGroup = item.group
		}
		bounds := ui.Rect{X: viewport.X + 10, Y: navY, Width: sidebarWidth - 20, Height: navHeight}
		view.navigation(item.id, item.icon, item.name, bounds, !searching && panel.section == item.section, navEnabled)
		navY += navStep
	}

	// Quiet bottom-left Restore Defaults button anchored cleanly in the navigation rail
	canvas.Fill(ui.Rect{X: viewport.X + 12, Y: viewport.Y + viewport.Height - 44, Width: sidebarWidth - 24, Height: 1}, softRowDivider(palette))
	resetRect := ui.Rect{X: viewport.X + 10, Y: viewport.Y + viewport.Height - 37, Width: sidebarWidth - 20, Height: 28}
	paintRailRestoreButton(view, resetPreferencesID, local("恢复默认设置", "Restore defaults"), resetRect, navEnabled, func() {
		state.settings.reset = true
	})

	headerTitle := activeTab.name
	headerSub := activeTab.subtitle
	if searching {
		headerTitle = local("搜索偏好", "Search Studio")
		headerSub = local("快速跳转至匹配的写作偏好与工具配置", "Jump directly to matching settings and preferences")
	}
	headerW := max(80, rightControlsLeft-colX-14)
	feedbackValue := &panel.feedback
	if panel.section == settingsImageHost && state.imageHost.form != nil {
		feedbackValue = &state.imageHost.form.feedback
	} else if panel.section == settingsSync && state.sync.form != nil {
		feedbackValue = &state.sync.form.feedback
	} else if (panel.section == settingsAI || panel.section == settingsMCP) && state.ai.form != nil {
		feedbackValue = &state.ai.form.feedback
	} else if state.settingsError != "" {
		feedbackValue = &state.settingsError
	}
	feedback := *feedbackValue
	tone := settingsFeedbackTone(feedback)
	if panel.section == settingsSync && state.sync.form != nil {
		tone = state.sync.feedbackTone
	}
	notice := &panel.feedbackNotice
	if notice.label != feedback || notice.tone != tone {
		*notice = toastState{label: feedback, tone: tone}
	}
	if feedback != "" && tone == feedbackSuccess && panel.capturing == keybindings.None {
		now := canvas.Now()
		if notice.expires == 0 {
			notice.expires = now + toastDuration
		}
		if now >= notice.expires {
			*feedbackValue, feedback = "", ""
			*notice = toastState{}
			if panel.section == settingsSync {
				state.sync.setSyncFeedback("", feedbackInfo)
			}
		} else {
			canvas.RequestFrameIn(notice.expires - now)
		}
	}
	body := ui.Rect{X: colX, Y: viewport.Y + topSafe + 48, Width: bodyW, Height: max(80, viewport.Height-topSafe-54)}
	inlineBanner := false
	var bannerRect ui.Rect
	if feedback != "" {
		pillW := min(max(float32(220), canvas.TextWidthWeight(feedback, state.uiSize(12), gfx.WeightMedium)+48), max(float32(220), rightControlsLeft-colX-190))
		if rightControlsLeft-colX >= 460 {
			inlineBanner = true
			bannerRect = ui.Rect{X: rightControlsLeft - pillW - 12, Y: viewport.Y + topSafe + 2, Width: pillW, Height: palette.scaled(32)}
			headerW = min(headerW, max(80, bannerRect.X-colX-12))
		} else {
			w := min(body.Width-24, pillW)
			bannerRect = ui.Rect{X: body.X + (body.Width-w)/2, Y: body.Y + body.Height - palette.scaled(42), Width: w, Height: palette.scaled(34)}
		}
	}
	view.label(headerTitle, ui.Rect{X: colX, Y: viewport.Y + topSafe - 2, Width: headerW, Height: 26}, 20, gfx.WeightSemibold, palette.ink)
	view.label(headerSub, ui.Rect{X: colX, Y: viewport.Y + topSafe + 23, Width: headerW, Height: 17}, 12, gfx.WeightRegular, palette.muted)
	if feedback != "" {
		if inlineBanner {
			view.paintFeedbackBanner(bannerRect, feedback, tone)
		} else {
			defer func(rect ui.Rect, msg string, tone feedbackTone) {
				canvas.PushLayer(layerSettingsBanner)
				canvas.Elevate(rect, radiusMD, gfx.ShadowMD)
				view.paintFeedbackBanner(rect, msg, tone)
				canvas.PopLayer()
			}(bannerRect, feedback, tone)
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
	if panel.shortcuts.resetPending != keybindings.None {
		panel.scrollbar = components.ScrollAreaGeometry{}
		body.Width = contentWidth
		view.paintResetSuspendedShortcut(body)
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
	case settingsExport:
		view.paintTemplates(content)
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
		if state.labEnabled(labMCPServer) {
			view.paintMCPSection(content)
		} else {
			view.paintLabs(content)
		}
	case settingsLabs:
		view.paintLabs(content)
	}
	area.EndContent()
	view.paintFontPicker(viewport)
	if (panel.section == settingsAI || panel.section == settingsMCP) && state.ai.form != nil {
		view.paintAIMCPPopover(viewport)
	} else if panel.section == settingsSync && state.sync.form != nil {
		view.paintSyncPopover(viewport)
		view.paintSyncPassphraseDialog(viewport)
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
	state.cancelLanguagePreview()
	if m := &state.settings.templates; m.fields != nil && !state.settings.reset {
		if m.composing() {
			return
		}
		state.settings.templates = templateManager{format: m.format}
		state.settings.feedback = ""
		state.settings.scroll = 0
		state.focusRequest = settingsExportID
		state.invalidator.Invalidate()
		return
	}
	if state.sync.form != nil && state.sync.form.generatedPassphrase != "" {
		state.sync.form.generatedPassphrase = ""
		return
	}
	if state.settings.fontPicker.open {
		state.closeFontPicker()
		return
	}
	if state.ai.form != nil && state.ai.form.openSelect != "" {
		state.ai.form.openSelect = ""
		return
	}
	if state.sync.form != nil && state.sync.form.providerOpen {
		state.sync.form.providerOpen = false
		return
	}
	if state.ai.form != nil && state.ai.form.subview != aiSubviewNone {
		state.aiCtrl().closeAIMCPSubview()
		return
	}
	if state.settings.reset {
		state.settings.reset = false
	} else if state.settings.shortcutsResetAll {
		state.settings.shortcutsResetAll = false
	} else if state.settings.shortcuts.resetPending != keybindings.None {
		state.settings.shortcuts.resetPending = keybindings.None
	} else {
		state.imageHost.closeForm()
		state.sync.closeForm()
		state.ai.closeAIMCPForm()
		state.settings.capturing = keybindings.None
		state.settingsOpen = false
	}
}
