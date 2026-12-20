package main

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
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
	input       app.TextInput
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
				shortcut: state.keybindingLabel(keybindings.ViewFormatBar),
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
	for _, cTheme := range state.workspaceCustomThemes() {
		ct := cTheme
		commands = append(commands, paletteEntry{
			zh:       "阅读主题（自定义）：" + ct.Name,
			en:       "Custom Theme: " + ct.Name,
			category: paletteCatTheme,
			icon:     icons.Appearance,
			run:      func() { reg.setReadingTheme(ct.Key) },
		})
	}
	for _, tpl := range state.workspaceCustomTemplates() {
		tCopy := tpl
		commands = append(commands, paletteEntry{
			zh:       "从模板新建：" + tCopy.Name,
			en:       "New from Template: " + tCopy.Name,
			category: paletteCatVault,
			icon:     icons.Compass,
			run:      func() { state.newFromWorkspaceTemplate(tCopy) },
		})
	}
	for _, wp := range state.workspaceCustomPrompts() {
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
	dismissFileContextMenu(state)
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

func paintPaletteFooter(canvas *gfx.Canvas, box ui.Rect, footerY, footerH float32, local func(string, string) string, palette colors) {
	items := [...]struct {
		key, label string
	}{
		{"↑↓", local("选择", "Select")},
		{"↵", local("执行", "Run")},
		{"Esc", local("关闭", "Close")},
	}
	capH, _, _ := kbdMetrics(true, palette)
	centerY := footerY + footerH/2
	labelFont := palette.textSize(11)
	x := box.X + 14
	rightLimit := box.X + box.Width - 14
	for idx, item := range items {
		if idx > 0 {
			dotW := canvas.TextWidthWeight("·", labelFont, gfx.WeightRegular)
			if x+dotW+16 > rightLimit {
				break
			}
			canvas.LabelCenter("·", ui.Rect{X: x, Y: footerY, Width: dotW + 12, Height: footerH}, gfx.TextStyle{
				Size:  labelFont,
				Color: palette.muted.WithAlpha(0.65),
			})
			x += dotW + 12
		}
		capW := kbdWidth(canvas, item.key, true, palette)
		textW := canvas.TextWidthWeight(item.label, labelFont, gfx.WeightRegular)
		if x+capW+5+textW > rightLimit {
			break
		}
		paintKbd(canvas, item.key, ui.Rect{
			X:      x,
			Y:      centerY - capH/2,
			Width:  capW,
			Height: capH,
		}, true, false, palette)
		x += capW + 5
		canvas.Label(item.label, ui.Rect{
			X:      x,
			Y:      footerY,
			Width:  textW + 2,
			Height: footerH,
		}, gfx.TextStyle{
			Size:   labelFont,
			Weight: gfx.WeightRegular,
			Color:  palette.muted,
		})
		x += textW + 2
	}
}

func (p paletteController) paint(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	state := p.state
	panel := &state.palette
	if panel.query == nil {
		return
	}
	p.filter()
	local := state.local
	title := local("命令面板", "Command Palette")
	placeholder := local("搜索命令、文档、大纲或主题…", "Search commands, files, headings, or themes…")
	switch panel.mode {
	case paletteModeFiles:
		title = local("快速打开文件", "Quick Open File")
	case paletteModeHeadings:
		title = local("跳转文档标题", "Jump to Heading")
		placeholder = local("过滤当前文档大纲标题…", "Filter headings in current document…")
	}

	rows := min(paletteVisibleRows, max(1, len(panel.entries)))
	maxAvailRows := max(1, int((viewport.Height-24-paletteHeaderH-paletteFooterH-12)/paletteRowHeight))
	rows = min(rows, maxAvailRows)

	width := min(paletteModalWidth, max(240, viewport.Width-32))
	height := paletteHeaderH + paletteFooterH + float32(rows*paletteRowHeight) + 12
	maxY := max(12, viewport.Height-height-12)
	box := ui.Rect{
		X:      viewport.X + (viewport.Width-width)/2,
		Y:      min(maxY, max(36, (viewport.Height-height)*0.34)),
		Width:  width,
		Height: height,
	}

	canvas.PushLayer(layerCommandPalette)
	defer canvas.PopLayer()
	canvas.PushFocusScope(paletteScope)
	defer canvas.PopFocusScope()
	canvas.TrapFocus(paletteScope)
	canvas.Fill(viewport, palette.backdrop)
	canvas.HitWithOptions(paletteBackdrop, viewport, local("关闭面板", "Close palette"), gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})
	_, composing := panel.query.Composition()
	if !composing && canvas.Clicked(paletteBackdrop) {
		canvas.AfterPaint(func() { p.finish(-1) })
	}
	canvas.Elevate(box, radiusLG, gfx.ShadowLG)
	canvas.RoundedBorder(box, radiusLG, 1, palette.borderControl, palette.elevated)
	canvas.Block(box)

	// Spotlight / Linear unified search header
	canvas.DrawIcon(icons.Search, ui.Rect{X: box.X + 14, Y: box.Y + (paletteHeaderH-16)/2, Width: 16, Height: 16}, palette.muted)
	escW := paintKbdRight(canvas, "Esc", box.X+width-14, box.Y+paletteHeaderH/2, false, false, palette)

	field := ui.Rect{X: box.X + 38, Y: box.Y + 8, Width: max(60, width-38-escW-22), Height: paletteHeaderH - 16}
	inputTheme := theme
	inputTheme.Input = ui.Color{}
	inputTheme.Border = ui.Color{}
	inputTheme.Ring = ui.Color{}
	inputTheme.Metrics.FontSizeM = palette.textSize(14)
	focused := canvas.Focused() == paletteInputID
	components.PaintInput(canvas, inputTheme, field, components.InputSnapshot{
		ID: paletteInputID, Label: title, Placeholder: placeholder, Value: panel.query.String(),
		Focused: focused, PlatformEditing: focused && panel.query.String() != "", ShowCaret: focused, NavigationKeys: true,
	})
	canvas.SetInitialFocus(paletteInputID)
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + paletteHeaderH, Width: width - 2, Height: 1}, palette.border)

	panel.list = ui.Rect{X: box.X + 8, Y: box.Y + paletteHeaderH + 6, Width: width - 16, Height: float32(rows * paletteRowHeight)}
	if len(panel.results) == 0 {
		canvas.LabelCenter(local("无匹配结果", "No matches"), ui.Rect{X: box.X + 12, Y: panel.list.Y, Width: width - 24, Height: paletteRowHeight}, gfx.TextStyle{Size: palette.textSize(13), Color: palette.muted})
	}
	for index := panel.first; index < min(len(panel.results), panel.first+rows); index++ {
		entry := panel.entries[panel.results[index]]
		id := paletteRows.At(index)
		rowSlot := ui.Rect{X: panel.list.X, Y: panel.list.Y + float32(index-panel.first)*paletteRowHeight, Width: panel.list.Width, Height: paletteRowHeight}
		row := ui.Rect{X: rowSlot.X, Y: rowSlot.Y + 1, Width: rowSlot.Width, Height: paletteRowHeight - 2}
		selected := index == panel.selected
		hovered := canvas.Hovered() == id
		if selected {
			canvas.Rounded(row, radiusMD, palette.selected)
		} else if hovered {
			canvas.Rounded(row, radiusMD, palette.hover)
		}

		// 6px inner horizontal padding inside the 8px-radius row
		inner := row.Inset(gfx.Insets{Left: 6, Right: 6})
		curX := inner.X
		rightX := inner.Right()
		centerY := row.Y + row.Height/2

		// 1. Leading 15.5px category vector icon
		const iconSize = float32(15.5)
		ic := entry.icon
		if len(ic.Commands) == 0 {
			ic = paletteCategoryDefaultIcon(entry.category)
		}
		iconColor := palette.muted
		if selected {
			iconColor = palette.accent
		} else if hovered {
			iconColor = palette.inkSecondary
		}
		canvas.DrawIcon(ic, ui.Rect{
			X:      curX,
			Y:      centerY - iconSize/2,
			Width:  iconSize,
			Height: iconSize,
		}, iconColor)
		curX += iconSize + 8

		// 2. Quiet soft-tinted category badge
		catText := paletteCategoryBadge(entry.category, local)
		if entry.frequent && panel.lastQuery == "" {
			catText = local("常用", "Frequent")
		}
		catFont := palette.textSize(10.5)
		catW := canvas.TextWidthWeight(catText, catFont, gfx.WeightMedium) + 12
		catRect := ui.Rect{
			X:      curX,
			Y:      centerY - 9,
			Width:  catW,
			Height: 18,
		}
		catFill, catFg := palette.well.WithAlpha(0.68), palette.inkSecondary
		if selected {
			catFill, catFg = palette.elevated.Mix(palette.accent, 0.15), palette.accent
		}
		canvas.Rounded(catRect, 4.5, catFill)
		canvas.LabelCenter(catText, catRect, gfx.TextStyle{
			Size:   catFont,
			Weight: gfx.WeightMedium,
			Color:  catFg,
		})
		curX += catW + 8

		// 3. Trailing tactile shortcut badge or subtle Current badge on active open document
		if entry.current {
			curLabel := local("当前", "Current")
			curFont := palette.textSize(10.5)
			curW := canvas.TextWidthWeight(curLabel, curFont, gfx.WeightMedium) + 12
			curRect := ui.Rect{
				X:      rightX - curW,
				Y:      centerY - 9,
				Width:  curW,
				Height: 18,
			}
			canvas.Rounded(curRect, 4.5, palette.selected)
			canvas.LabelCenter(curLabel, curRect, gfx.TextStyle{
				Size:   curFont,
				Weight: gfx.WeightMedium,
				Color:  palette.accent,
			})
			rightX -= curW + 8
		} else if entry.shortcut != "" {
			kbdW := paintKbdRight(canvas, entry.shortcut, rightX, centerY, true, selected, palette)
			if kbdW > 0 {
				rightX -= kbdW + 8
			}
		}

		// 4. Crisp Regular/Medium primary title + muted detail/path when present
		if entry.indent > 0 {
			indentPx := float32(min(entry.indent, 4)) * 10
			if curX+indentPx < rightX-48 {
				curX += indentPx
			}
		}
		label := local(entry.zh, entry.en)
		if entry.category == paletteCatFile {
			label = state.navigationDocumentTitle(label)
		}
		availW := max(24, rightX-curX)
		titleFont := palette.textSize(13)
		titleWeight := float32(gfx.WeightRegular)
		if selected {
			titleWeight = gfx.WeightMedium
		}
		titleSpace := availW
		if entry.category == paletteCatFile && entry.detail != "" {
			titleSpace = max(24, availW-min(170, availW*.46))
		}
		titleStr := ellipsizeWeight(canvas, label, titleSpace, titleFont, titleWeight)
		titleW := min(availW, canvas.TextWidthWeight(titleStr, titleFont, titleWeight)+2)
		paintPaletteMatch(canvas, panel.lastQuery, palette.accent, titleStr, ui.Rect{
			X:      curX,
			Y:      row.Y,
			Width:  titleW,
			Height: row.Height,
		}, gfx.TextStyle{
			Size:   titleFont,
			Weight: titleWeight,
			Color:  palette.ink,
		})

		detail := entry.detail
		if query := []rune(panel.lastQuery); len(query) > 0 && paletteScore(query, label) == 0 && paletteScore(query, detail) == 0 {
			if paletteScore(query, entry.en) > 0 {
				detail = entry.en
			} else if paletteScore(query, entry.zh) > 0 {
				detail = entry.zh
			}
		}
		if detail == "" && entry.badge != "" && panel.mode != paletteModeHeadings {
			detail = entry.badge
		} else if detail == "" && panel.mode == paletteModeHeadings && entry.indent >= 3 {
			detail = entry.badge
		}
		if detail != "" {
			detailX := curX + titleW + 8
			detailW := rightX - detailX
			if detailW >= 42 {
				detailFont := palette.textSize(11.5)
				if entry.category == paletteCatFile && strings.HasSuffix(detail, entry.en) && len(detail) > len(entry.en) {
					detail = strings.TrimSuffix(detail, entry.en)
				}
				paintPaletteMatch(canvas, panel.lastQuery, palette.accent, ellipsize(canvas, detail, detailW, detailFont), ui.Rect{
					X:      detailX,
					Y:      row.Y,
					Width:  detailW,
					Height: row.Height,
				}, gfx.TextStyle{
					Size:   detailFont,
					Weight: gfx.WeightRegular,
					Color:  palette.muted,
				})
			}
		}

		canvas.HitWithOptions(id, rowSlot, label, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Selected: selected, Hint: entry.detail})
		if !composing && canvas.Clicked(id) {
			chosen := index
			canvas.AfterPaint(func() { p.finish(chosen) })
		}
	}

	footerY := box.Y + height - paletteFooterH
	canvas.Fill(ui.Rect{X: box.X + 1, Y: footerY, Width: width - 2, Height: 1}, palette.border)
	paintPaletteFooter(canvas, box, footerY, paletteFooterH, local, palette)
}

func (state *model) paletteCtrl() paletteController {
	return paletteController{state: state}
}

// shortcutStylePaletteEntries switch the shortcut style from the palette.
func shortcutStylePaletteEntries(state *model) []paletteEntry {
	current := state.preferences.Shortcuts.Style()
	entry := func(style keybindings.Style, zh, en string) paletteEntry {
		return paletteEntry{
			zh:       zh,
			en:       en,
			category: paletteCatCommand,
			icon:     icons.Keyboard,
			current:  current == style,
			run:      func() { state.shortcutCtrl().switchFromPalette(style) },
		}
	}
	return []paletteEntry{
		entry(keybindings.StyleDefault, "快捷键风格：MarkStack 默认", "Shortcut Style: MarkStack Default"),
		entry(keybindings.StyleTypora, "快捷键风格：Typora", "Shortcut Style: Typora"),
		entry(keybindings.StyleVSCode, "快捷键风格：VS Code", "Shortcut Style: VS Code"),
	}
}
