package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/desktopintegration"
	"markstack/internal/i18n"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/updatecoord"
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
	searchInput        vivaapp.TextInput
}

func (panel *settingsPanel) ensureSearch() {
	if panel.search == nil {
		panel.search = text.NewEditor("")
		panel.searchInput = vivaapp.TextInput{}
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
	prevEffectiveSource := updatecoord.EffectiveUpdateSource(state.preferences.UpdateSource, !state.chineseUI())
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
		state.updates.switchChannel()
		configureUpdatePanel(&state.updates, state.settingsStore, &state.preferences, !state.chineseUI())
		if state.preferences.AutoUpdate {
			state.updates.arm(state.updates.checkInterval(), &state.preferences, &state.chrome.locale, state.runtime.delivery.Post, state.invalidator.Invalidate)
			state.updates.startCheck(true, &state.preferences, &state.chrome.locale, state.runtime.delivery.Post, state.invalidator.Invalidate)
		} else {
			state.startUpdateCheck()
		}
	} else {
		if next.UpdateSource != prevRawUpdateSource || updatecoord.EffectiveUpdateSource(state.preferences.UpdateSource, !state.chineseUI()) != prevEffectiveSource {
			if state.updates.syncSource(&state.preferences, !state.chineseUI()) {
				configureUpdatePanel(&state.updates, state.settingsStore, &state.preferences, !state.chineseUI())
			}
		}
		if autoUpdateChanged {
			if next.AutoUpdate {
				state.updates.arm(state.updates.firstDelay(), &state.preferences, &state.chrome.locale, state.runtime.delivery.Post, state.invalidator.Invalidate)
				if state.updates.offer != nil && state.updates.prepared == nil && !state.updates.busy() {
					state.updates.automatic = true
					state.updates.startDownload(&state.preferences, &state.chrome.locale, state.runtime.delivery.Post, state.invalidator.Invalidate)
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
		vivaapp.SetNativeAppearance(vivaapp.AppearanceUnknown)
		return
	}
	appearance := vivaapp.AppearanceLight
	if effectiveDarkMode(state) {
		appearance = vivaapp.AppearanceDark
	}
	vivaapp.SetNativeAppearance(appearance)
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
		state.settings.folderMenuEnabled = desktopintegration.FolderMenuEnabled()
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
