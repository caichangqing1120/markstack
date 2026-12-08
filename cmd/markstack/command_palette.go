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
)

var basePaletteCommandIDs = [...]commandID{
	cmdIDFileNew,
	cmdIDFileDailyNote,
	cmdIDFileDailyTemplate,
	cmdIDFileOpenFolder,
	cmdIDFileSave,
	cmdIDFileExportPDF,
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
}

type paletteEntry struct {
	zh, en, detail, shortcut string
	badge                    string
	indent                   int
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

func (p paletteController) commands() []paletteEntry {
	state := p.state
	reg := p.registry()
	commands := make([]paletteEntry, 0, len(basePaletteCommandIDs)+len(readingThemeSpecs)+8)
	for _, id := range basePaletteCommandIDs {
		commands = append(commands, reg.paletteEntry(id))
	}
	if reg.enabled(cmdIDFileCloseWorkspace) {
		commands = slices.Insert(commands, 4, reg.paletteEntry(cmdIDFileCloseWorkspace))
	}
	for _, theme := range readingThemeSpecs {
		commands = append(commands, reg.paletteEntry(theme.id))
	}
	for _, cTheme := range state.workspaceCustomThemes() {
		ct := cTheme
		commands = append(commands, paletteEntry{
			zh:  "阅读主题（自定义）：" + ct.Name,
			en:  "Custom Theme: " + ct.Name,
			run: func() { reg.setReadingTheme(ct.Key) },
		})
	}
	for _, tpl := range state.workspaceCustomTemplates() {
		tCopy := tpl
		commands = append(commands, paletteEntry{
			zh:  "从模板新建：" + tCopy.Name,
			en:  "New from Template: " + tCopy.Name,
			run: func() { state.newFromWorkspaceTemplate(tCopy) },
		})
	}
	for _, wp := range state.workspaceCustomPrompts() {
		pCopy := wp
		commands = append(commands, paletteEntry{
			zh:    "AI 技能：" + pCopy.Name,
			en:    "AI Skill: " + pCopy.Name,
			badge: "Prompt",
			run:   func() { state.runWorkspacePrompt(pCopy) },
		})
	}
	if reg.visible(cmdIDSyncResolveConflicts) {
		commands = append(commands, reg.paletteEntry(cmdIDSyncResolveConflicts))
	}
	if state.ai.aiEnabled() {
		commands = append(commands,
			reg.paletteEntry(cmdIDAIQuickPrompt),
			reg.paletteEntry(cmdIDViewAIChat),
			reg.paletteEntry(cmdIDAIEditorialReview),
		)
		for index, action := range aiDocumentActions {
			idx := index
			commands = append(commands, paletteEntry{zh: action.zh, en: action.en, run: func() { state.runAIDocumentAction(idx) }})
		}
	}
	if reg.visible(cmdIDViewVaultGraph) {
		commands = append(commands, reg.paletteEntry(cmdIDViewVaultGraph))
		if reg.visible(cmdIDAIGraphLinks) {
			commands = append(commands, reg.paletteEntry(cmdIDAIGraphLinks))
		}
	}
	if reg.visible(cmdIDFileImportCSV) {
		commands = append(commands, reg.paletteEntry(cmdIDFileImportCSV))
	}
	if reg.visible(cmdIDMCPInsertResource) {
		commands = append(commands, reg.paletteEntry(cmdIDMCPInsertResource))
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
		if state.session.Root != "" {
			if relative, err := filepath.Rel(state.session.Root, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return filepath.ToSlash(relative)
			}
		}
		return filepath.ToSlash(path)
	}
	for _, tab := range state.session.Tabs {
		detail := state.local("打开的标签", "Open tab")
		if tab.Path != "" {
			seen[tab.Path] = true
			detail = pathLabel(tab.Path)
		}
		tabCopy := tab
		entries = append(entries, paletteEntry{zh: tab.Title, en: tab.Title, detail: detail, run: func() {
			if index := slices.Index(state.session.Tabs, tabCopy); index >= 0 && index != state.session.Active && state.prepareDocumentNavigation() {
				state.session.Active = index
				state.resetDocumentView()
				state.deferEditingFocus()
			}
		}})
	}
	for _, node := range state.session.Nodes {
		if node.Dir || seen[node.Path] {
			continue
		}
		if kind := workspace.KindOf(node.Path); kind != workspace.MarkdownKind && kind != workspace.CodeKind && kind != workspace.RichHTMLKind {
			continue
		}
		nodePath := node.Path
		entries = append(entries, paletteEntry{zh: node.Name, en: node.Name, detail: pathLabel(node.Path), run: func() {
			if state.openFile(nodePath) {
				state.deferEditingFocus()
			}
		}})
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
		} else {
			mode = paletteModeCommands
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
	state.chrome.fileMenuOpen, state.chrome.headingMenuOpen = false, false
	dismissFileContextMenu(state)
	state.slash = slashMenu{}
	panel := commandPalette{query: text.NewEditor(""), files: files, returnFocus: focus}
	if files {
		panel.mode = paletteModeFiles
		panel.entries = p.files()
	} else {
		panel.mode = paletteModeCommands
		panel.entries = p.commands()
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

func (p paletteController) paint(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	state := p.state
	panel := &state.palette
	if panel.query == nil {
		return
	}
	p.filter()
	local := state.local
	title, placeholder := local("命令面板", "Command Palette"), local("搜索命令…（输入 # 跳标题）", "Search commands… (# for headings)")
	switch panel.mode {
	case paletteModeFiles:
		title, placeholder = local("快速打开文件", "Quick Open File"), local("搜索文件…（> 命令 / # 标题）", "Search files… (> commands / # headings)")
	case paletteModeHeadings:
		title, placeholder = local("跳转文档标题", "Jump to Heading"), local("过滤当前文档标题…", "Filter headings in current note…")
	}
	rows := min(paletteVisibleRows, max(1, len(panel.entries)))
	const headerH, footerH = float32(56), float32(30)
	width, height := min(float32(560), viewport.Width-32), headerH+footerH+float32(rows*paletteRowHeight)+12
	box := ui.Rect{X: (viewport.Width - width) / 2, Y: max(48, (viewport.Height-height)*0.36), Width: width, Height: height}
	canvas.PushLayer(21)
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

	// Spotlight unified search header
	canvas.DrawIcon(icons.Search, ui.Rect{X: box.X + 16, Y: box.Y + (headerH-16)/2, Width: 16, Height: 16}, palette.muted)
	modeTag := local("命令", "Commands")
	switch panel.mode {
	case paletteModeFiles:
		modeTag = local("文件", "Files")
	case paletteModeHeadings:
		modeTag = local("标题", "Headings")
	}
	tagW := canvas.TextWidthWeight(modeTag, palette.textSize(11), gfx.WeightMedium) + 14
	tagRect := ui.Rect{X: box.X + width - tagW - 14, Y: box.Y + (headerH-22)/2, Width: tagW, Height: 22}
	canvas.Rounded(tagRect, radiusSM, palette.well)
	canvas.LabelCenter(modeTag, tagRect, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightMedium, Color: palette.inkSecondary})

	field := ui.Rect{X: box.X + 40, Y: box.Y + 10, Width: max(60, tagRect.X-box.X-48), Height: 36}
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
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + headerH, Width: width - 2, Height: 1}, palette.border)

	panel.list = ui.Rect{X: box.X + 8, Y: box.Y + headerH + 6, Width: width - 16, Height: float32(rows * paletteRowHeight)}
	if len(panel.results) == 0 {
		canvas.LabelCenter(local("无匹配结果", "No matches"), ui.Rect{X: box.X + 12, Y: panel.list.Y, Width: width - 24, Height: paletteRowHeight}, gfx.TextStyle{Size: palette.textSize(13), Color: palette.muted})
	}
	for index := panel.first; index < min(len(panel.results), panel.first+rows); index++ {
		entry := panel.entries[panel.results[index]]
		id := paletteRows.At(index)
		row := ui.Rect{X: panel.list.X, Y: panel.list.Y + float32(index-panel.first)*paletteRowHeight, Width: panel.list.Width, Height: paletteRowHeight - 2}
		selected := index == panel.selected
		if selected {
			canvas.Rounded(row, radiusSM, palette.selected)
		} else if canvas.Hovered() == id {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		label := local(entry.zh, entry.en)
		caption := row.Inset(gfx.Insets{Left: 12, Right: 12})
		if entry.shortcut != "" {
			shortcutStyle := gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: palette.inkSecondary, Mono: panel.mode == paletteModeHeadings}
			badgeWidth := canvas.TextWidthStyle(entry.shortcut, shortcutStyle) + 14
			badge := ui.Rect{X: row.X + row.Width - badgeWidth - 10, Y: row.Y + (row.Height-20)/2, Width: badgeWidth, Height: 20}
			canvas.Rounded(badge, 5, palette.well)
			canvas.LabelCenter(entry.shortcut, badge, shortcutStyle)
			caption.Width -= badgeWidth + 10
		}
		if entry.badge != "" {
			indentPx := float32(min(max(0, entry.indent), 4)) * 14
			caption.X += indentPx
			caption.Width = max(40, caption.Width-indentPx)
			pillW := float32(26)
			pill := ui.Rect{X: caption.X, Y: row.Y + (row.Height-19)/2, Width: pillW, Height: 19}
			pillFill, pillInk := palette.well, palette.inkSecondary
			if selected {
				pillFill, pillInk = palette.elevated.Mix(palette.accent, 0.16), palette.accent
			}
			canvas.Rounded(pill, 5, pillFill)
			canvas.LabelCenter(entry.badge, pill, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightSemibold, Color: pillInk, Mono: true})
			caption.X += pillW + 8
			caption.Width = max(40, caption.Width-(pillW+8))
		}
		if panel.mode == paletteModeFiles && entry.detail != "" {
			caption.Height = 20
			canvas.Label(ellipsize(canvas, entry.detail, caption.Width, 10.5), ui.Rect{X: caption.X, Y: row.Y + 21, Width: caption.Width, Height: 14}, gfx.TextStyle{Size: 10.5, Color: palette.muted})
		}
		font := palette.textSize(13)
		ink := palette.ink
		if selected {
			ink = palette.accent
		}
		canvas.Label(ellipsize(canvas, label, caption.Width, font), caption, gfx.TextStyle{Size: font, Weight: gfx.WeightMedium, Color: ink})
		canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Selected: selected, Hint: entry.detail})
		if !composing && canvas.Clicked(id) {
			chosen := index
			canvas.AfterPaint(func() { p.finish(chosen) })
		}
	}
	footerY := box.Y + height - footerH
	canvas.Fill(ui.Rect{X: box.X + 1, Y: footerY, Width: width - 2, Height: 1}, palette.border)
	canvas.Label(local("↑↓ 选择   ↵ 执行   Esc 关闭", "↑↓ Navigate   ↵ Select   Esc Dismiss"), ui.Rect{X: box.X + 14, Y: footerY, Width: width - 28, Height: footerH}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
}

// Thin *model shims retained for external callers in unowned files/tests.
func (state *model) paletteCommands() []paletteEntry {
	return paletteController{state: state}.commands()
}
func (state *model) switchPaletteView(mode viewMode) {
	paletteController{state: state}.switchView(mode)
}
func (state *model) paletteFiles() []paletteEntry {
	return paletteController{state: state}.files()
}
func (state *model) filterPalette() {
	paletteController{state: state}.filter()
}
func (state *model) openPalette(files bool, focus gfx.ID) gfx.EventResult {
	return paletteController{state: state}.open(files, focus)
}
func (state *model) finishPalette(index int) gfx.EventResult {
	return paletteController{state: state}.finish(index)
}
func (state *model) onPaletteKey(event gfx.KeyEvent) gfx.EventResult {
	return paletteController{state: state}.onKey(event)
}
