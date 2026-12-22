package main

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aicontext"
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
		return icons.FileDown
	case paletteCatView, paletteCatVault:
		return icons.Compass
	case paletteCatTheme:
		return icons.Appearance
	case paletteCatAI:
		return icons.Sparkles
	default:
		return icons.Settings2
	}
}

func classifyPaletteCommand(id commandID) (paletteCategory, gfx.Icon) {
	switch id {
	case cmdIDPublication, cmdIDFilePrintPreview, cmdIDFileExportPDF, cmdIDFileExportDOCX, cmdIDFileManuscriptBinder, cmdIDFileManuscriptAudit,
		cmdIDFileExportHTML, cmdIDFileExportPNG, cmdIDFileExportShareCard,
		cmdIDFileCopyWeChat, cmdIDFileCopyZhihu, cmdIDFileCopyRichGeneric,
		cmdIDFileCopyRichHTML, cmdIDFileImportCSV:
		return paletteCatExport, icons.FileDown
	case cmdIDViewToggleTheme, cmdIDThemeLight, cmdIDThemeDark, cmdIDThemeSystem,
		cmdIDThemePaper, cmdIDThemeWarm, cmdIDThemeMist, cmdIDThemePine,
		cmdIDThemeGraphite, cmdIDThemeSakura, cmdIDThemeAmber, cmdIDThemeNord:
		return paletteCatTheme, icons.Appearance
	case cmdIDViewSidebar, cmdIDViewFormatBar, cmdIDViewOutline,
		cmdIDViewTypewriter, cmdIDViewFocus, cmdIDViewZen, cmdIDViewQuickCapture,
		cmdIDViewRendered, cmdIDViewSource, cmdIDViewSplit, cmdIDViewRead,
		cmdIDViewPresentation, cmdIDViewPinReference,
		cmdIDViewTypographyLint, cmdIDViewNewWindow,
		cmdIDNavBack, cmdIDNavForward:
		return paletteCatView, icons.Compass
	case cmdIDFileOpenFolder, cmdIDFileCloseWorkspace, cmdIDSearchWorkspace,
		cmdIDFileDailyNote, cmdIDFileDailyTemplate, cmdIDFileLocalHistory,
		cmdIDFileManageImages, cmdIDFileCleanOrphanImages, cmdIDFileVaultHealth,
		cmdIDViewVaultGraph, cmdIDViewExtractSection, cmdIDSyncResolveConflicts:
		return paletteCatVault, icons.Compass
	case cmdIDAIQuickPrompt, cmdIDViewAIChat, cmdIDAIEditorialReview,
		cmdIDAIGraphLinks, cmdIDMCPInsertResource:
		return paletteCatAI, icons.Sparkles
	case cmdIDFileNew, cmdIDFileSave, cmdIDFileOpenWelcome:
		return paletteCatCommand, icons.FileText
	default:
		return paletteCatCommand, icons.Settings2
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
	frequent                 bool
	zh, en, detail, shortcut string
	badge                    string
	indent                   int
	category                 paletteCategory
	icon                     gfx.Icon
	current                  bool
	run                      func()
}

type commandPalette struct {
	query       *text.Editor
	input       vivaapp.TextInput
	files       bool
	mode        paletteMode
	returnFocus gfx.ID
	entries     []paletteEntry
	results     []int
	lastQuery   string
	selected    int
	first       int
	scroll      float32
	list        ui.Rect
}

func decoratedPaletteEntry(reg commandRegistry, id commandID) paletteEntry {
	entry := reg.paletteEntry(id)
	entry.command = id
	entry.category, entry.icon = classifyPaletteCommand(id)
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
				icon:     icons.Compass,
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
			icon:     icons.Compass,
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
	entries := make([]paletteEntry, 0, len(state.session.Tabs)+len(state.session.Nodes))
	seen := make(map[string]bool)
	pathLabel := func(path string) string {
		path = filepath.Clean(path)
		if state.session.Root != "" {
			if relative, err := filepath.Rel(state.session.Root, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return filepath.ToSlash(relative)
			}
		}
		return filepath.ToSlash(path)
	}
	for tabIdx, tab := range state.session.Tabs {
		detail := state.local("打开的文档", "Open document")
		if tab.Path != "" {
			seen[filepath.Clean(tab.Path)] = true
			if saved := tab.SavedLocation(); saved != "" {
				seen[filepath.Clean(saved)] = true
			}
			detail = pathLabel(tab.Path)
		}
		tabCopy := tab
		entries = append(entries, paletteEntry{
			zh:       tab.Title,
			en:       tab.Title,
			detail:   detail,
			category: paletteCatFile,
			icon:     icons.FileText,
			current:  tabIdx == state.session.Active,
			run: func() {
				if index := slices.Index(state.session.Tabs, tabCopy); index >= 0 && index != state.session.Active && state.prepareDocumentNavigation() {
					state.session.Active = index
					state.resetDocumentView()
					state.deferEditingFocus()
				}
			},
		})
	}
	for _, node := range state.session.Nodes {
		nodePath := filepath.Clean(node.Path)
		if node.Dir || seen[nodePath] {
			continue
		}
		if workspace.KindOf(nodePath) == workspace.UnsupportedKind {
			continue
		}
		seen[nodePath] = true
		entries = append(entries, paletteEntry{
			zh:       node.Name,
			en:       node.Name,
			detail:   pathLabel(node.Path),
			category: paletteCatFile,
			icon:     icons.FileText,
			run: func() {
				if state.openFile(nodePath) {
					state.deferEditingFocus()
				}
			},
		})
	}
	for _, recent := range state.persistence.recents.Files {
		// Opening a palette must not stat network volumes or wake removable drives.
		path := filepath.Clean(recent)
		if !filepath.IsAbs(path) || seen[path] || workspace.KindOf(path) == workspace.UnsupportedKind {
			continue
		}
		seen[path] = true
		title := filepath.Base(path)
		entries = append(entries, paletteEntry{
			zh: title, en: title, detail: pathLabel(path), badge: state.local("最近", "Recent"), category: paletteCatFile, icon: icons.History,
			run: func() {
				if state.openFile(path) {
					state.deferEditingFocus()
				}
			},
		})
	}
	return entries
}

func paletteScore(query []rune, value string) int {
	matched, score, previous, index := 0, 0, -2, 0
	boundary := true
	for _, char := range value {
		if unicode.ToLower(char) == query[matched] {
			score += 10
			if boundary {
				score += 8
			}
			if index == previous+1 {
				score += 6
			}
			previous = index
			matched++
			if matched == len(query) {
				return max(1, score-min(index, 24))
			}
		}
		boundary = !unicode.IsLetter(char) && !unicode.IsDigit(char)
		index++
	}
	return 0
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
				enScore = paletteScore(characters, entry.en)
			}
			if score := max(paletteScore(characters, entry.zh), enScore, paletteScore(characters, entry.badge), paletteScore(characters, entry.detail)/2); score > 0 {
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
	mode, stripped := parsePaletteQuery(panel.query.String())
	if mode == paletteModeDefault {
		if panel.files {
			mode = paletteModeFiles
		}
	}
	if panel.mode != mode {
		panel.mode = mode
		panel.entries = state.paletteEntriesForMode(mode)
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
		panel.entries = state.paletteEntriesForMode(paletteModeDefault)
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
