package main

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aicontext"
	"markstack/internal/chromestate"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	paletteScope    = controlTree.ID(page, "command-palette")
	paletteInputID  = controlTree.ID(page, "command-palette-input")
	paletteBackdrop = controlTree.ID(page, "command-palette-backdrop")
	paletteRows     = controlTree.Sub(page, controlTree.Name("command-palette-rows"))
)

const (
	paletteVisibleRows = 8
	paletteRowHeight   = 40
	paletteModalWidth  = float32(540)
	paletteHeaderH     = float32(52)
	paletteFooterH     = float32(28)
)

type paletteCategory uint8

const (
	paletteCatCommand paletteCategory = iota
	paletteCatFile
	paletteCatOutline
	paletteCatExport
	paletteCatView
	paletteCatTheme
	paletteCatVault
	paletteCatAI
)

func paletteCategoryBadge(cat paletteCategory, local func(string, string) string) string {
	switch cat {
	case paletteCatFile:
		return local("文档", "File")
	case paletteCatOutline:
		return local("大纲", "Outline")
	case paletteCatExport:
		return local("导出", "Export")
	case paletteCatView:
		return local("视图", "View")
	case paletteCatTheme:
		return local("主题", "Theme")
	case paletteCatVault:
		return local("知识库", "Vault")
	case paletteCatAI:
		return local("AI", "AI")
	default:
		return local("命令", "Command")
	}
}

func paletteCategoryDefaultIcon(cat paletteCategory) gfx.Icon {
	switch cat {
	case paletteCatFile:
		return icons.FileText
	case paletteCatOutline:
		return icons.Heading
	case paletteCatExport:
		return icons.Export
	case paletteCatView:
		return icons.Window
	case paletteCatVault:
		return icons.Folder
	case paletteCatTheme:
		return icons.Appearance
	case paletteCatAI:
		return icons.Sparkles
	default:
		return icons.Settings2
	}
}

func classifyPaletteCommand(id commandID) paletteCategory {
	switch id {
	case cmdIDPublication, cmdIDFilePrintPreview, cmdIDFileExportPDF, cmdIDFileExportDOCX, cmdIDFileManuscriptBinder, cmdIDFileManuscriptAudit,
		cmdIDFileExportHTML, cmdIDFileExportPNG, cmdIDFileExportShareCard,
		cmdIDFileCopyWeChat, cmdIDFileCopyZhihu, cmdIDFileCopyRichGeneric,
		cmdIDFileCopyRichHTML, cmdIDFileImportCSV:
		return paletteCatExport
	case cmdIDViewToggleTheme, cmdIDThemeLight, cmdIDThemeDark, cmdIDThemeSystem,
		cmdIDThemePaper, cmdIDThemeWarm, cmdIDThemeMist, cmdIDThemePine,
		cmdIDThemeGraphite, cmdIDThemeSakura, cmdIDThemeAmber, cmdIDThemeNord:
		return paletteCatTheme
	case cmdIDViewSidebar, cmdIDViewFormatBar, cmdIDViewOutline,
		cmdIDViewTypewriter, cmdIDViewFocus, cmdIDViewZen, cmdIDViewQuickCapture,
		cmdIDViewRendered, cmdIDViewSource, cmdIDViewSplit, cmdIDViewRead,
		cmdIDViewPresentation, cmdIDViewDocumentMap, cmdIDViewPinReference,
		cmdIDViewTypographyLint, cmdIDViewNewWindow,
		cmdIDNavBack, cmdIDNavForward:
		return paletteCatView
	case cmdIDFileOpenFolder, cmdIDFileCloseWorkspace, cmdIDSearchWorkspace,
		cmdIDFileDailyNote, cmdIDFileDailyTemplate, cmdIDFileLocalHistory,
		cmdIDFileManageImages, cmdIDFileCleanOrphanImages, cmdIDFileVaultHealth,
		cmdIDViewVaultGraph, cmdIDViewExtractSection, cmdIDSyncResolveConflicts:
		return paletteCatVault
	case cmdIDAIQuickPrompt, cmdIDViewAIChat, cmdIDAIEditorialReview,
		cmdIDAIGraphLinks, cmdIDMCPInsertResource:
		return paletteCatAI
	default:
		return paletteCatCommand
	}
}

var basePaletteCommandIDs = [...]commandID{
	cmdIDFileNew,
	cmdIDFileNewWindow,
	cmdIDFileDailyNote,
	cmdIDFileDailyTemplate,
	cmdIDFileOpenFolder,
	cmdIDFileSave,
	cmdIDFileExportPDF,
	cmdIDFilePrintPreview,
	cmdIDFileExportDOCX,
	cmdIDFileManuscriptBinder,
	cmdIDFileExportHTML,
	cmdIDFileExportPNG,
	cmdIDFileExportShareCard,
	cmdIDFileCopyWeChat,
	cmdIDFileCopyZhihu,
	cmdIDFileCopyRichGeneric,
	cmdIDFileCopyRichHTML,
	cmdIDFileLocalHistory,
	cmdIDFileEncoding,
	cmdIDFileRetryBackup,
	cmdIDFileOpenWelcome,
	cmdIDSearchWorkspace,
	cmdIDFileManageImages,
	cmdIDFileVaultHealth,
	cmdIDTableFormat,
	cmdIDTableRowDuplicate,
	cmdIDTableRowMoveUp,
	cmdIDTableRowMoveDown,
	cmdIDTableSortAsc,
	cmdIDTableSortDesc,
	cmdIDTableAppendSum,
	cmdIDTableAppendAvg,
	cmdIDAppSettings,
	cmdIDAppSettingsImageHost,
	cmdIDAppSettingsSync,
	cmdIDAppLabs,
	cmdIDAppCheckUpdates,
	cmdIDHelpFeedback,
	cmdIDHelpDiagnostics,
	cmdIDFileCleanOrphanImages,
	cmdIDViewSidebar,
	cmdIDViewOutline,
	cmdIDViewToggleTheme,
	cmdIDViewTypewriter,
	cmdIDViewFocus,
	cmdIDViewRendered,
	cmdIDViewSource,
	cmdIDViewSplit,
	cmdIDViewRead,
	cmdIDViewPresentation,
	cmdIDViewPinReference,
	cmdIDViewExtractSection,
	cmdIDViewTypographyLint,
	cmdIDViewNewWindow,
	cmdIDViewZen,
	cmdIDViewQuickCapture,
	cmdIDNavBack,
	cmdIDNavForward,
	cmdIDFormatPasteAsMarkdown,
	cmdIDFormatCopyPlain,
	cmdIDFormatPastePlain,
	cmdIDFormatForegroundColor,
	cmdIDFormatBackgroundColor,
	cmdIDFormatClearColors,
	cmdIDThemeLight,
	cmdIDThemeDark,
	cmdIDThemeSystem,
}

type paletteEntry struct {
	command                  commandID
	aliases                  string
	frequent                 bool
	zh, en, detail, shortcut string
	badge                    string
	indent                   int
	category                 paletteCategory
	icon                     gfx.Icon
	current                  bool
	run                      func()
	beside                   func()
}

type commandPalette struct {
	query           *text.Editor
	input           vivaapp.TextInput
	files           bool
	mode            paletteMode
	returnFocus     gfx.ID
	entries         []paletteEntry
	results         []int
	lastQuery       string
	referenceSource string
	selected        int
	first           int
	scroll          float32
	list            ui.Rect
}

func decoratedPaletteEntry(reg commandRegistry, id commandID) paletteEntry {
	entry := reg.paletteEntry(id)
	entry.command = id
	entry.category = classifyPaletteCommand(id)
	if id == cmdIDViewDocumentMap {
		entry.aliases = "思维导图 结构 导航 章节 大纲 mind map outline headings"
	}
	if id == cmdIDViewPinReference {
		entry.aliases = "对照 对照栏 分屏 分栏 多开 同一文件 双栏 双窗口 side by side split reference compare open beside"
	}
	return entry
}

func (p paletteController) commands() []paletteEntry {
	state := p.state
	reg := p.registry()
	commands := make([]paletteEntry, 0, len(basePaletteCommandIDs)+len(builtinThemeFamilies)+10)
	for _, id := range basePaletteCommandIDs {
		commands = append(commands, decoratedPaletteEntry(reg, id))
		if id == cmdIDViewSidebar {
			commands = append(commands, paletteEntry{
				zh:       "切换格式工具栏",
				en:       "Toggle Formatting Toolbar",
				shortcut: state.preferences.Shortcuts.Label(keybindings.ViewFormatBar),
				category: paletteCatView,
				icon:     icons.PanelsTopLeft,
				run:      func() { reg.execute(cmdIDViewFormatBar) },
			})
		}
	}
	commands = append(commands, shortcutStylePaletteEntries(state)...)
	if reg.enabled(cmdIDFileCloseWorkspace) {
		commands = slices.Insert(commands, 4, decoratedPaletteEntry(reg, cmdIDFileCloseWorkspace))
	}
	for _, spec := range builtinThemeFamilies {
		themeKey := spec.Key
		commands = append(commands, paletteEntry{
			zh:       "阅读主题：" + spec.Zh,
			en:       "Reading Theme: " + spec.En,
			detail:   state.local(spec.SubZh, spec.SubEn),
			category: paletteCatTheme,
			icon:     icons.Appearance,
			run:      func() { reg.setReadingTheme(themeKey) },
		})
	}
	for _, cTheme := range state.chrome.workspaceThemes(state.session.Root, state.settingsStore) {
		ct := cTheme
		commands = append(commands, paletteEntry{
			zh:       "阅读主题（自定义）：" + ct.Name,
			en:       "Custom Theme: " + ct.Name,
			category: paletteCatTheme,
			icon:     icons.Appearance,
			run:      func() { reg.setReadingTheme(ct.Key) },
		})
	}
	for _, tpl := range session.CustomTemplates(state.session.Root) {
		tCopy := tpl
		commands = append(commands, paletteEntry{
			zh:       "从模板新建：" + tCopy.Name,
			en:       "New from Template: " + tCopy.Name,
			category: paletteCatVault,
			icon:     icons.Template,
			run:      func() { state.newFromWorkspaceTemplate(tCopy) },
		})
	}
	for _, wp := range aicontext.LoadWorkspacePrompts(state.session.Root) {
		pCopy := wp
		commands = append(commands, paletteEntry{
			zh:       "AI 技能：" + pCopy.Name,
			en:       "AI Skill: " + pCopy.Name,
			badge:    "Prompt",
			category: paletteCatAI,
			icon:     icons.Sparkles,
			run:      func() { state.runWorkspacePrompt(pCopy) },
		})
	}
	if reg.visible(cmdIDSyncResolveConflicts) {
		commands = append(commands, decoratedPaletteEntry(reg, cmdIDSyncResolveConflicts))
	}
	if state.ai.aiEnabled() {
		commands = append(commands,
			decoratedPaletteEntry(reg, cmdIDAIQuickPrompt),
			decoratedPaletteEntry(reg, cmdIDViewAIChat),
			decoratedPaletteEntry(reg, cmdIDAIEditorialReview),
		)
		for index, action := range aiDocumentActions {
			idx := index
			commands = append(commands, paletteEntry{
				zh:       action.zh,
				en:       action.en,
				category: paletteCatAI,
				icon:     icons.Sparkles,
				run:      func() { state.aiCtrl().runAIDocumentAction(idx) },
			})
		}
	}
	if reg.visible(cmdIDViewDocumentMap) {
		commands = append(commands, decoratedPaletteEntry(reg, cmdIDViewDocumentMap))
	}
	if reg.visible(cmdIDViewVaultGraph) {
		commands = append(commands, decoratedPaletteEntry(reg, cmdIDViewVaultGraph))
		if reg.visible(cmdIDAIGraphLinks) {
			commands = append(commands, decoratedPaletteEntry(reg, cmdIDAIGraphLinks))
		}
	}
	if reg.visible(cmdIDFileImportCSV) {
		commands = append(commands, decoratedPaletteEntry(reg, cmdIDFileImportCSV))
	}
	if reg.visible(cmdIDMCPInsertResource) {
		commands = append(commands, decoratedPaletteEntry(reg, cmdIDMCPInsertResource))
	}
	if reg.visible(cmdIDFileManuscriptAudit) {
		commands = append(commands, decoratedPaletteEntry(reg, cmdIDFileManuscriptAudit))
	}
	return commands
}

func (p paletteController) switchView(mode viewMode) {
	p.registry().setViewMode(mode)
}

func (p paletteController) files() []paletteEntry {
	state := p.state
	files := state.session.PaletteFiles(state.persistence.recents.Files, state.local("打开的文档", "Open document"))
	entries := make([]paletteEntry, 0, len(files))
	for _, file := range files {
		entry := paletteEntry{zh: file.Title, en: file.Title, detail: file.Detail, category: paletteCatFile, icon: icons.FileText, current: file.Current}
		if file.Document != nil && file.Document.Kind == workspace.MarkdownKind {
			entry.beside = func() { state.referenceDocument(file.Document, -1) }
		} else if file.Document == nil && workspace.IsMarkdown(file.Path) {
			entry.beside = func() {
				if file.Recent {
					if note, e := state.session.ReadReference(file.Path, ""); e == nil {
						state.showReference(note, chromestate.ReferenceAnchor{})
					} else {
						state.message = e.Error()
					}
				} else {
					state.openPathInReferencePane(file.Path)
				}
			}
		}
		if file.Recent {
			entry.icon = icons.History
			entry.badge = state.local("最近", "Recent")
		}
		entry.run = func() {
			if file.Document != nil {
				if i := slices.Index(state.session.Tabs, file.Document); i >= 0 && i != state.session.Active && state.prepareDocumentNavigation() {
					state.session.Active = i
					state.resetDocumentView()
					state.deferEditingFocus()
				}
			} else if state.openFile(file.Path) {
				state.deferEditingFocus()
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func (panel *commandPalette) filter() {
	if _, composing := panel.query.Composition(); composing {
		return
	}
	panel.filterQuery(panel.query.String())
}

func (panel *commandPalette) filterQuery(rawQuery string) {
	query := strings.Join(strings.Fields(strings.ToLower(rawQuery)), "")
	if panel.results != nil && panel.lastQuery == query {
		return
	}
	panel.lastQuery, panel.selected, panel.first = query, 0, 0
	panel.scroll = 0
	panel.results = make([]int, 0, len(panel.entries))
	type match struct{ index, score int }
	matches := make([]match, 0, len(panel.entries))
	characters := []rune(query)
	for index, entry := range panel.entries {
		if query == "" {
			panel.results = append(panel.results, index)
		} else {
			enScore := 0
			if entry.en != entry.zh {
				enScore = chromestate.PaletteScore(characters, entry.en)
			}
			if score := max(chromestate.PaletteScore(characters, entry.zh), enScore, chromestate.PaletteScore(characters, entry.badge), chromestate.PaletteScore(characters, entry.detail)/2, chromestate.PaletteScore(characters, entry.aliases)); score > 0 {
				matches = append(matches, match{index, score})
			}
		}
	}
	slices.SortStableFunc(matches, func(left, right match) int { return right.score - left.score })
	for _, item := range matches {
		panel.results = append(panel.results, item.index)
	}
}

func (p paletteController) filter() {
	state := p.state
	panel := &state.palette
	if panel.query == nil {
		return
	}
	if _, composing := panel.query.Composition(); composing {
		return
	}
	if panel.mode == paletteModeReference {
		p.filterReference()
		return
	}
	mode, stripped := parsePaletteQuery(panel.query.String())
	if mode == paletteModeDefault {
		if panel.files {
			mode = paletteModeFiles
		}
	}
	if panel.mode != mode {
		panel.mode = mode
		panel.entries = p.entriesForMode(mode)
		panel.results = nil
		panel.lastQuery = ""
	}
	panel.filterQuery(stripped)
}

func (p paletteController) open(files bool, focus gfx.ID) gfx.EventResult {
	state := p.state
	if composing := state.pendingFormatCompositionFocus(); !composing.IsZero() {
		return gfx.EventResult{Handled: true, Focus: composing}
	}
	if state.palette.query != nil {
		focus = state.palette.returnFocus
	}
	state.chrome.headingMenuOpen = false
	dismissOtherPopoversForFileContext(state)
	state.tree.dismissMenu()
	panel := commandPalette{query: text.NewEditor(""), files: files, returnFocus: focus}
	if files {
		panel.mode = paletteModeFiles
		panel.entries = p.files()
	} else {
		panel.mode = paletteModeDefault
		panel.entries = state.paletteCtrl().entriesForMode(paletteModeDefault)
	}
	state.palette = panel
	state.focusRequest = gfx.ID{}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: paletteInputID}
}

func (p paletteController) finish(index int) gfx.EventResult {
	state := p.state
	panel := state.palette
	state.palette = commandPalette{}
	state.focusRequest, state.focusReset = panel.returnFocus, false
	if index >= 0 && index < len(panel.results) {
		panel.entries[panel.results[index]].run()
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (p paletteController) onKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	panel := &p.state.palette
	if _, composing := panel.query.Composition(); composing {
		return gfx.EventResult{}
	}
	p.filter()
	switch event.Key {
	case gfx.KeyEscape:
		return p.finish(-1)
	case gfx.KeyEnter:
		if len(panel.results) == 0 {
			return gfx.EventResult{Handled: true}
		}
		if event.Modifiers == gfx.ModifierAlt {
			return p.finishBeside(panel.selected)
		}
		return p.finish(panel.selected)
	case gfx.KeyDown, gfx.KeyUp:
		if count := len(panel.results); count != 0 {
			delta := 1
			if event.Key == gfx.KeyUp {
				delta = -1
			}
			panel.selected = (panel.selected + delta + count) % count
			panel.first = min(panel.selected, max(panel.first, panel.selected-paletteVisibleRows+1))
			panel.scroll = float32(panel.first * paletteRowHeight)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (panel *commandPalette) scrollResults(event gfx.ScrollEvent) gfx.EventResult {
	if !contains(panel.list, ui.Point{X: event.X, Y: event.Y}) || len(panel.results) <= paletteVisibleRows {
		return gfx.EventResult{Handled: true}
	}
	limit := float32((len(panel.results) - paletteVisibleRows) * paletteRowHeight)
	panel.scroll = max(0, min(limit, panel.scroll+event.StepY(paletteRowHeight)))
	first := int(panel.scroll / paletteRowHeight)
	changed := first != panel.first
	panel.first = first
	panel.selected = max(first, min(panel.selected, first+paletteVisibleRows-1))
	return gfx.EventResult{Handled: true, Repaint: changed}
}
