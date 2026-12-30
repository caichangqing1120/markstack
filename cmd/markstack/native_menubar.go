package main

import (
	"fmt"
	"runtime"

	"github.com/vivaui/viva/keymap"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/themepack"
)

type nativeMenuKey struct {
	lang           string
	dark           bool
	appearanceMode string
	readingTheme   string
	richCopyTheme  string
	mode           viewMode
	sidebar        bool
	outline        bool
	aiChat         bool
	hideFormat     bool
	hidePDFTOC     bool
	typewriter     bool
	focus          bool
	zen            bool
	canSave        bool
	canRetryBackup bool
	canPastePlain  bool
	canCopyPlain   bool
	canExport      bool
	workspaceRoot  string
	canFormat      bool
	canColor       bool
	canEditTable   bool
	canRendered    bool
	canSplit       bool
	canRead        bool
	canNavBack     bool
	canNavForward  bool
	labs           session.LabsFlags
	legacyGhost    bool
	shortcuts      keybindings.Overrides
	shortcutStyle  string
}

var nativeTableMenuCommandIDs = [...]commandID{
	cmdIDTableRowAbove,
	cmdIDTableRowBelow,
	cmdIDTableColumnLeft,
	cmdIDTableColumnRight,
	cmdIDTableRowDelete,
	cmdIDTableColumnDelete,
	cmdIDTableAlignLeft,
	cmdIDTableAlignCenter,
	cmdIDTableAlignRight,
	cmdIDTableFormat,
	cmdIDTableSortAsc,
	cmdIDTableSortDesc,
	cmdIDTableAppendSum,
	cmdIDTableAppendAvg,
	cmdIDTableDelete,
}

func (m menuBarController) currentNativeMenuKey() nativeMenuKey {
	state := m.state
	reg := m.registry()
	canFormat := reg.canFormat()
	canEditTable := false
	if canFormat {
		_, _, canEditTable = reg.formatTableCell(state.formatContext())
	}
	return nativeMenuKey{
		lang:           string(state.effectiveLocale()),
		dark:           effectiveDarkMode(state),
		appearanceMode: state.preferences.AppearanceMode,
		readingTheme:   themepack.CanonicalKey(state.preferences.ReadingTheme),
		richCopyTheme:  state.preferences.RichCopyTheme,
		mode:           state.mode,
		sidebar:        state.panes.Sidebar,
		outline:        state.panes.Outline,
		aiChat:         state.panes.Outline && state.aiChat.selected,
		hideFormat:     state.preferences.HideFormatBar,
		hidePDFTOC:     state.preferences.HidePDFTOC,
		typewriter:     state.preferences.TypewriterMode,
		focus:          state.preferences.FocusMode,
		zen:            state.zen.active,
		canSave:        reg.canSave(),
		canRetryBackup: reg.enabled(cmdIDFileRetryBackup),
		canPastePlain:  reg.canPastePlain(),
		canCopyPlain:   canCopyPlain(reg.state),
		canExport:      reg.canExport(),
		workspaceRoot:  state.session.Root,
		canFormat:      canFormat,
		canColor:       reg.canColorSelection(),
		canEditTable:   canEditTable,
		canRendered:    reg.canUseViewMode(renderedMode),
		canSplit:       reg.canUseViewMode(splitMode),
		canRead:        reg.canUseViewMode(readMode),
		canNavBack:     state.navHistory.canNavigateBack(),
		canNavForward:  state.navHistory.canNavigateForward(),
		labs:           state.preferences.Labs,
		legacyGhost:    state.preferences.AIGhostText,
		shortcuts:      state.preferences.Shortcuts,
		shortcutStyle:  state.preferences.ShortcutStyle,
	}
}

func (m menuBarController) installNativeMenuBar(application *vivaapp.Application) {
	if runtime.GOOS != "darwin" || application == nil {
		return
	}
	state := m.state
	state.chrome.nativeApp = application
	if err := application.SetMenuBar(m.buildNativeMenus()); err == nil {
		state.chrome.nativeMenuActive = true
		for _, entry := range state.runtime.detachedWindows {
			if entry.state != nil {
				entry.state.chrome.nativeApp = application
				entry.state.chrome.nativeMenuActive = true
			}
		}
		recordNativeMenuSync(state, m.currentNativeMenuKey(), true)
	}
}

func (m menuBarController) syncNativeMenuBar() {
	state := m.state
	target := activeWindowModel(state)
	if target == nil {
		return
	}
	syncDesktopActions(target)
	nativeApp := target.chrome.nativeApp
	if nativeApp == nil {
		nativeApp = state.chrome.nativeApp
	}
	if (!target.chrome.nativeMenuActive && !state.chrome.nativeMenuActive) || nativeApp == nil {
		return
	}
	targetCtrl := menuBarController{state: target}
	key := targetCtrl.currentNativeMenuKey()
	if !recordNativeMenuSync(target, key, false) {
		return
	}
	_ = nativeApp.SetMenuBar(targetCtrl.buildNativeMenus())
}

func (m menuBarController) buildNativeMenus() []vivaapp.Menu {
	state := m.state
	reg := m.registry()
	local := state.local
	key := m.currentNativeMenuKey()
	sep := vivaapp.MenuBarItem{Separator: true}

	// 1. 文件 (File)
	templateItems := []vivaapp.MenuBarItem{
		reg.nativeItem(cmdIDFileTemplateNote),
		reg.nativeItem(cmdIDFileTemplateProposal),
		reg.nativeItem(cmdIDFileOpenWelcome),
	}
	if customTemplates := session.CustomTemplates(state.session.Root); len(customTemplates) > 0 {
		templateItems = append(templateItems, sep)
		for _, tpl := range customTemplates {
			tCopy := tpl
			templateItems = append(templateItems, vivaapp.MenuBarItem{
				Title:    fmt.Sprintf(local("工作区模板：%s", "Workspace Template: %s"), tCopy.Name),
				OnSelect: reg.runNativeAction(func(ar commandRegistry) { ar.state.newFromWorkspaceTemplate(tCopy) }),
			})
		}
	}
	templateItems = append(templateItems, sep, reg.nativeItem(cmdIDFileDailyTemplate))

	richStyleSub := make([]vivaapp.MenuBarItem, 0, len(richCopyStyleSpecs))
	for _, s := range richCopyStyleSpecs {
		richStyleSub = append(richStyleSub, reg.nativeItem(s.id))
	}
	exportSub := []vivaapp.MenuBarItem{
		reg.nativeItemDisabled(cmdIDPublication, !key.canExport),
		reg.nativeItemDisabled(cmdIDFilePrintPreview, !key.canExport),
		reg.nativeItemDisabled(cmdIDFileExportPDF, !key.canExport),
		reg.nativeItemDisabled(cmdIDFileExportDOCX, !key.canExport),
		reg.nativeItem(cmdIDFileManuscriptBinder),
	}
	if reg.visible(cmdIDFileImportCSV) {
		exportSub = append(exportSub, reg.nativeItem(cmdIDFileImportCSV))
	}
	exportSub = append(exportSub,
		reg.nativeItemDisabled(cmdIDFileExportHTML, !key.canExport),
		reg.nativeItemDisabled(cmdIDFileExportPNG, !key.canExport),
		reg.nativeItemDisabled(cmdIDFileExportShareCard, !key.canExport),
		reg.nativeItemDisabled(cmdIDFileCopyWeChat, !key.canExport),
		reg.nativeItemDisabled(cmdIDFileCopyZhihu, !key.canExport),
		reg.nativeItemDisabled(cmdIDFileCopyRichGeneric, !key.canExport),
		reg.nativeItemDisabled(cmdIDFileCopyRichHTML, !key.canExport),
		vivaapp.MenuBarItem{Title: local("富文本复制风格", "Rich Copy Style"), Submenu: richStyleSub},
		sep,
		reg.nativeItem(cmdIDFileTogglePDFTOC),
	)

	fileMenu := vivaapp.Menu{
		Title: local(topMenuSpecs[0].zh, topMenuSpecs[0].en),
		Items: []vivaapp.MenuBarItem{
			reg.nativeItem(cmdIDFileNew),
			reg.nativeItem(cmdIDFileNewWindow),
			reg.nativeItem(cmdIDFileDailyNote),
			{Title: local("从模板新建", "New from Template"), Submenu: templateItems},
			sep,
			reg.nativeItem(cmdIDFileOpenFolder),
			reg.nativeItemDisabled(cmdIDFileCloseWorkspace, key.workspaceRoot == ""),
			reg.nativeItem(cmdIDFileOpen),
			reg.nativeItem(cmdIDFileOpenRecent),
			reg.nativeItem(cmdIDFileLocalHistory),
			reg.nativeItem(cmdIDFileEncoding),
			reg.nativeItem(cmdIDFileRetryBackup),
			sep,
			reg.nativeItemDisabled(cmdIDFileSave, !key.canSave),
			reg.nativeItemDisabled(cmdIDFileSaveAs, !key.canSave),
			sep,
			// Keep parent Export submenu enabled so non-document tools (Binder, CSV import) stay reachable.
			{Title: local("导出", "Export"), Submenu: exportSub},
			reg.nativeItem(cmdIDFileManageImages),
			reg.nativeItem(cmdIDFileVaultHealth),
			sep,
			reg.nativeItem(cmdIDAppSettings),
			reg.nativeItem(cmdIDAppLabs),
			reg.nativeItem(cmdIDAppCheckUpdates),
		},
	}
	if reg.visible(cmdIDFileRegisterAssociations) {
		fileMenu.Items = append(fileMenu.Items, sep, reg.nativeItem(cmdIDFileRegisterAssociations))
	}

	// 2. 段落 (Paragraph)
	fmtItem := func(id commandID) vivaapp.MenuBarItem {
		return reg.nativeItemDisabled(id, !key.canFormat)
	}
	headings := make([]vivaapp.MenuBarItem, 0, len(headingCommandIDs)+4)
	for _, id := range headingCommandIDs {
		headings = append(headings, fmtItem(id))
	}
	headings = append(headings, sep, fmtItem(cmdIDFormatPromote), fmtItem(cmdIDFormatDemote), fmtItem(cmdIDFormatHeadingCenter))

	highlightChord := reg.menuChord(keybindings.FormatHighlight)
	tableSub := make([]vivaapp.MenuBarItem, 0, len(nativeTableMenuCommandIDs)+2)
	tableSub = append(tableSub, fmtItem(cmdIDFormatTable), sep)
	for _, id := range nativeTableMenuCommandIDs {
		item := reg.nativeItemDisabled(id, !key.canEditTable)
		if !key.canEditTable && item.Shortcut != (keymap.Chord{}) && item.Shortcut == highlightChord {
			item.Shortcut = keymap.Chord{}
		}
		tableSub = append(tableSub, item)
	}

	calloutSub := make([]vivaapp.MenuBarItem, 0, len(calloutCommandIDs))
	for _, id := range calloutCommandIDs {
		calloutSub = append(calloutSub, fmtItem(id))
	}

	paragraphMenu := vivaapp.Menu{
		Title: local(topMenuSpecs[1].zh, topMenuSpecs[1].en),
		Items: []vivaapp.MenuBarItem{
			{Title: local("标题级别", "Headings"), Submenu: headings},
			{Title: local("表格", "Table"), Submenu: tableSub},
			{Title: local("警告框", "Callout"), Submenu: calloutSub},
			sep,
			fmtItem(cmdIDFormatQuote),
			fmtItem(cmdIDFormatBullet),
			fmtItem(cmdIDFormatOrdered),
			fmtItem(cmdIDFormatTask),
			fmtItem(cmdIDFormatToggleTask),
			fmtItem(cmdIDFormatIndent),
			fmtItem(cmdIDFormatOutdent),
			sep,
			fmtItem(cmdIDFormatCodeBlock),
			fmtItem(cmdIDFormatMathBlock),
			fmtItem(cmdIDFormatFlowchart),
			fmtItem(cmdIDFormatSequence),
			sep,
			fmtItem(cmdIDFormatRule),
			fmtItem(cmdIDFormatTOC),
			fmtItem(cmdIDFormatFrontMatter),
			fmtItem(cmdIDFormatFootnote),
			sep,
			reg.nativeItemDisabled(cmdIDFormatSlashOpen, !key.canFormat || key.mode != renderedMode),
		},
	}

	// 3. 格式 (Format)
	formatMenu := vivaapp.Menu{
		Title: local(topMenuSpecs[2].zh, topMenuSpecs[2].en),
		Items: []vivaapp.MenuBarItem{
			fmtItem(cmdIDFormatBold),
			fmtItem(cmdIDFormatItalic),
			fmtItem(cmdIDFormatUnderline),
			fmtItem(cmdIDFormatStrike),
			sep,
			fmtItem(cmdIDFormatInlineCode),
			fmtItem(cmdIDFormatInlineMath),
			fmtItem(cmdIDFormatHighlight),
			reg.nativeItemDisabled(cmdIDFormatForegroundColor, !key.canColor),
			reg.nativeItemDisabled(cmdIDFormatBackgroundColor, !key.canColor),
			reg.nativeItemDisabled(cmdIDFormatClearColors, !key.canColor),
			fmtItem(cmdIDFormatSuperscript),
			fmtItem(cmdIDFormatSubscript),
			sep,
			fmtItem(cmdIDFormatLink),
			fmtItem(cmdIDFormatImage),
			fmtItem(cmdIDFormatPasteAsMarkdown),
			reg.nativeItemDisabled(cmdIDFormatCopyPlain, !key.canCopyPlain),
			reg.nativeItemDisabled(cmdIDFormatPastePlain, !key.canPastePlain),
			sep,
			fmtItem(cmdIDFormatClear),
		},
	}

	// 4. 显示 (View)
	viewItems := []vivaapp.MenuBarItem{
		reg.nativeItemDisabled(cmdIDViewRendered, !key.canRendered),
		reg.nativeItemDisabled(cmdIDViewSplit, !key.canSplit),
		reg.nativeItem(cmdIDViewSource),
		reg.nativeItemDisabled(cmdIDViewRead, !key.canRead),
		sep,
		reg.nativeItem(cmdIDViewSidebar),
		reg.nativeItem(cmdIDViewFormatBar),
		reg.nativeItem(cmdIDViewOutline),
		reg.nativeItem(cmdIDViewQuickCapture),
		reg.nativeItem(cmdIDAIQuickPrompt),
		reg.nativeItem(cmdIDViewAIChat),
	}
	if reg.visible(cmdIDViewDocumentMap) {
		viewItems = append(viewItems, reg.nativeItem(cmdIDViewDocumentMap))
	}
	if reg.visible(cmdIDViewVaultGraph) {
		viewItems = append(viewItems, reg.nativeItem(cmdIDViewVaultGraph))
	}
	if reg.visible(cmdIDViewGhostText) {
		viewItems = append(viewItems, reg.nativeItem(cmdIDViewGhostText))
	}
	viewItems = append(viewItems,
		sep,
		reg.nativeItem(cmdIDViewTypewriter),
		reg.nativeItem(cmdIDViewFocus),
		reg.nativeItem(cmdIDViewZen),
		reg.nativeItemDisabled(cmdIDViewPresentation, !key.canRead),
		reg.nativeItem(cmdIDViewPinReference),
		reg.nativeItem(cmdIDViewNewWindow),
		fmtItem(cmdIDViewExtractSection),
		fmtItem(cmdIDViewTypographyLint),
		sep,
		reg.nativeItem(cmdIDPaletteCommands),
		reg.nativeItem(cmdIDPaletteFiles),
		reg.nativeItem(cmdIDSearchDocument),
		reg.nativeItem(cmdIDSearchWorkspace),
		sep,
		reg.nativeItem(cmdIDNavBack),
		reg.nativeItem(cmdIDNavForward),
		sep,
		reg.nativeItem(cmdIDFontIncrease),
		reg.nativeItem(cmdIDFontDecrease),
		reg.nativeItem(cmdIDFontReset),
	)
	viewMenu := vivaapp.Menu{
		Title: local(topMenuSpecs[3].zh, topMenuSpecs[3].en),
		Items: viewItems,
	}

	// 5. 主题 (Themes)
	themeItems := []vivaapp.MenuBarItem{
		reg.nativeItem(cmdIDThemeLight),
		reg.nativeItem(cmdIDThemeDark),
		reg.nativeItem(cmdIDThemeSystem),
		sep,
	}
	for _, t := range readingThemeSpecs {
		themeItems = append(themeItems, reg.nativeItem(t.id))
	}
	for _, ct := range state.chrome.workspaceThemes(state.session.Root, state.settingsStore) {
		ctCopy := ct
		themeItems = append(themeItems, vivaapp.MenuBarItem{
			Title:    ctCopy.Name,
			Checked:  key.readingTheme == ctCopy.Key,
			OnSelect: reg.runNativeAction(func(ar commandRegistry) { ar.setReadingTheme(ctCopy.Key) }),
		})
	}
	themeMenu := vivaapp.Menu{Title: local(topMenuSpecs[4].zh, topMenuSpecs[4].en), Items: themeItems}

	// 6. 帮助 (Help)
	helpMenu := vivaapp.Menu{
		Title: local(topMenuSpecs[5].zh, topMenuSpecs[5].en),
		Items: []vivaapp.MenuBarItem{
			reg.nativeItem(cmdIDFileOpenWelcome),
			sep,
			reg.nativeItem(cmdIDHelpFeedback),
			reg.nativeItem(cmdIDHelpDiagnostics),
		},
	}

	return []vivaapp.Menu{fileMenu, paragraphMenu, formatMenu, viewMenu, themeMenu, helpMenu}
}
