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

	"markstack/internal/exporthtml"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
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

func (state *model) paletteCommands() []paletteEntry {
	commands := []paletteEntry{
		{zh: "新建文档", en: "New Document", shortcut: state.keybindingLabel(keybindings.FileNew), run: state.newDocumentFromControl},
		{zh: "打开今日日记", en: "Open Today's Daily Note", shortcut: state.keybindingLabel(keybindings.FileDailyNote), run: state.openDailyNote},
		{zh: "自定义今日日记模板…", en: "Customize Daily Note Template…", run: func() { openDailyTemplateForEdit(state, state.session.Root == "") }},
		{zh: "打开文件夹", en: "Open Folder", run: state.openFolder},
		{zh: "保存", en: "Save", shortcut: state.keybindingLabel(keybindings.FileSave), run: func() { state.saveActive(false) }},
		{zh: "导出 PDF", en: "Export PDF", run: state.exportActivePDF},
		{zh: "导出 DOCX", en: "Export DOCX", run: state.exportActiveDOCX},
		{zh: "多章成书合订导出…", en: "Compile Multi-Chapter Book…", run: state.openManuscriptBinderModal},
		{zh: "导出 HTML", en: "Export HTML", run: state.exportActiveHTML},
		{zh: "导出长图 PNG", en: "Export Long Image (PNG)", run: state.exportActivePNG},
		{zh: "导出分享卡片 PNG", en: "Export Share Card (PNG)", run: state.exportActiveShareCard},
		{zh: "复制到公众号", en: "Copy for WeChat", run: func() { copyActiveForPublish(state, exporthtml.PublishWeChat) }},
		{zh: "复制到知乎", en: "Copy for Zhihu", run: func() { copyActiveForPublish(state, exporthtml.PublishZhihu) }},
		{zh: "复制富文本（通用）", en: "Copy Rich Text (Generic)", run: func() { copyActiveForPublish(state, exporthtml.PublishGeneric) }},
		{zh: "复制为富文本 HTML", en: "Copy as Rich Text HTML", run: state.copyActiveAsRichHTML},
		{zh: "本地历史版本", en: "Local Version History", run: state.openLocalHistory},
		{zh: "打开欢迎指南", en: "Open Welcome Guide", run: state.openWelcomeGuide},
		{zh: "工作区全文搜索", en: "Search Across Workspace", run: func() { state.sidebar = true; state.workspaceSearch.open = true }},
		{zh: "图片资源管理", en: "Manage Workspace Images", run: state.openMediaManager},
		{zh: "知识库健康体检与迁移…", en: "Vault Health & Portability…", run: state.openVaultHealthModal},
		{zh: "表格：格式化", en: "Table: Format", run: func() { state.applyTableAction(markdownedit.TableFormat, false) }},
		{zh: "表格：复制当前行", en: "Table: Duplicate Row", run: func() { state.applyTableAction(markdownedit.RowDuplicate, false) }},
		{zh: "表格：上移当前行", en: "Table: Move Row Up", run: func() { state.applyTableAction(markdownedit.RowMoveUp, false) }},
		{zh: "表格：下移当前行", en: "Table: Move Row Down", run: func() { state.applyTableAction(markdownedit.RowMoveDown, false) }},
		{zh: "表格：按当前列升序排序", en: "Table: Sort Column Ascending", run: func() { state.runFormatTableAction(markdownedit.ColumnSortAsc) }},
		{zh: "表格：按当前列降序排序", en: "Table: Sort Column Descending", run: func() { state.runFormatTableAction(markdownedit.ColumnSortDesc) }},
		{zh: "表格：插入数值合计行 (SUM)", en: "Table: Append Summary Row (SUM)", run: func() { state.runFormatTableAction(markdownedit.TableAppendSumRow) }},
		{zh: "表格：插入数值均值行 (AVG)", en: "Table: Append Average Row (AVG)", run: func() { state.runFormatTableAction(markdownedit.TableAppendAvgRow) }},
		{zh: "打开设置", en: "Open Settings", shortcut: state.keybindingLabel(keybindings.AppSettings), run: state.openSettings},
		{zh: "打开图片上传设置", en: "Open Image Upload Settings", run: func() { state.openSettingsSection(settingsImageHost) }},
		{zh: "打开备份与同步设置", en: "Open Backup & Sync Settings", run: func() { state.openSettingsSection(settingsSync) }},
		{zh: "打开实验室设置", en: "Open Labs Settings", run: func() { state.openSettingsSection(settingsLabs) }},
		{zh: "关于与更新", en: "Open About & Updates", run: func() { state.openSettingsSection(settingsAbout) }},
		{zh: "帮助：反馈问题…", en: "Help: Send Feedback…", run: func() { openFeedbackIssuePage(state) }},
		{zh: "帮助：导出本地诊断报告", en: "Help: Export Diagnostic Report", run: func() { exportDiagnosticReport(state) }},
		{zh: "清理孤立图片", en: "Clean Orphan Images", run: func() { state.openMediaManager(); state.media.manager.orphans = true }},
		{zh: "切换侧栏", en: "Toggle Sidebar", shortcut: state.keybindingLabel(keybindings.ViewSidebar), run: func() { state.sidebar = !state.sidebar }},
		{zh: "切换大纲", en: "Toggle Outline", shortcut: state.keybindingLabel(keybindings.ViewOutline), run: state.toggleOutlinePane},
		{zh: "切换明暗模式", en: "Toggle Light/Dark Mode", run: state.toggleTheme},
		{zh: "切换打字机模式", en: "Toggle Typewriter Mode", shortcut: state.keybindingLabel(keybindings.WritingTypewriter), run: func() { state.toggleWritingMode(true) }},
		{zh: "切换专注模式", en: "Toggle Focus Mode", shortcut: state.keybindingLabel(keybindings.WritingFocus), run: func() { state.toggleWritingMode(false) }},
		{zh: "视图：排版", en: "View: Edit", shortcut: state.keybindingLabel(keybindings.ViewRendered), run: func() { state.switchPaletteView(renderedMode) }},
		{zh: "视图：源码", en: "View: Source", shortcut: state.keybindingLabel(keybindings.ViewSource), run: func() { state.switchPaletteView(editMode) }},
		{zh: "视图：分栏", en: "View: Split", shortcut: state.keybindingLabel(keybindings.ViewSplit), run: func() { state.switchPaletteView(splitMode) }},
		{zh: "视图：阅读", en: "View: Read", shortcut: state.keybindingLabel(keybindings.ViewRead), run: func() { state.switchPaletteView(readMode) }},
		{zh: "进入演示放映模式", en: "Start Slide Presentation", run: state.startPresentation},
		{zh: "固定到左侧对照栏", en: "Pin to Reference Split", run: state.pinCurrentToReferencePane},
		{zh: "将当前章节拆分为独立笔记", en: "Extract Section to Note", run: state.extractCurrentSectionToNote},
		{zh: "中英排版精修检查", en: "Check CJK/Latin Typography", run: state.runLocalTypographyLint},
		{zh: "在独立新窗口打开当前文档", en: "Open Active Note in New Window", run: state.openActiveTabInNewWindow},
	}
	if state.session.Root != "" {
		commands = slices.Insert(commands, 4, paletteEntry{
			zh:  "关闭工作区",
			en:  "Close Workspace",
			run: func() { closeWorkspace(state) },
		})
	}
	for _, theme := range []struct{ key, zh, en string }{
		{"standard", "标准", "Standard"}, {"soft", "柔和", "Soft"}, {"github", "GitHub", "GitHub"},
		{"parchment", "羊皮纸", "Parchment"}, {"academic", "典雅", "Classic"}, {"nord", "Nord", "Nord"},
	} {
		commands = append(commands, paletteEntry{zh: "阅读主题：" + theme.zh, en: "Reading Theme: " + theme.en, run: func() {
			next := state.preferences
			next.ReadingTheme = theme.key
			state.changeSettings(next)
		}})
	}
	for _, cTheme := range state.workspaceCustomThemes() {
		ct := cTheme
		commands = append(commands, paletteEntry{
			zh: "阅读主题（自定义）：" + ct.Name,
			en: "Custom Theme: " + ct.Name,
			run: func() {
				next := state.preferences
				next.ReadingTheme = ct.Key
				state.changeSettings(next)
			},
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
	if len(state.sync.conflicts) > 0 {
		commands = append(commands, paletteEntry{
			zh:  "解决同步冲突…",
			en:  "Resolve Sync Conflicts…",
			run: state.openSyncConflicts,
		})
	}
	if state.ai.aiEnabled() {
		commands = append(commands,
			paletteEntry{zh: "AI 快捷写作", en: "AI Quick Writing", shortcut: state.keybindingLabel(keybindings.AIQuickPrompt), run: state.openAIQuickPrompt},
			paletteEntry{zh: "AI 助手面板", en: "AI Assistant Panel", shortcut: state.keybindingLabel(keybindings.ViewAIChat), run: state.toggleAIChatPanel},
			paletteEntry{zh: "AI 审校批注", en: "AI Editorial Review", run: state.runAIEditorialReview},
		)
		for index, action := range aiDocumentActions {
			commands = append(commands, paletteEntry{zh: action.zh, en: action.en, run: func() { state.runAIDocumentAction(index) }})
		}
	}
	if state.labEnabled(labGraph) {
		commands = append(commands, paletteEntry{zh: "打开全库知识图谱…", en: "Open Knowledge Graph…", run: state.openVaultGraphModal})
		if state.ai.aiEnabled() {
			commands = append(commands, paletteEntry{zh: "AI：提取双链与标签（知识图谱）", en: "AI: Suggest Links & Tags (Knowledge Graph)", run: func() { runAIGraphLinksAction(state) }})
		}
	}
	if state.labEnabled(labCSVGrid) {
		commands = append(commands, paletteEntry{zh: "导入 CSV / TSV 为表格…", en: "Import CSV / TSV as Table…", run: state.importCSVFromPicker})
	}
	if state.mcpResourcesEnabled() {
		commands = append(commands, paletteEntry{zh: "MCP：插入外部资源到文档…", en: "MCP: Insert external resource…", run: state.openMCPInsertPicker})
	}
	return commands
}

func (state *model) switchPaletteView(mode viewMode) {
	current := state.session.Current()
	if current == nil || mode != editMode && (current.ReadOnly() || current.Kind != workspace.MarkdownKind && (current.Kind != workspace.RichHTMLKind || mode == splitMode)) {
		return
	}
	state.mode = mode
	if mode == editMode || mode == splitMode {
		state.deferEditingFocus()
	}
}

func (state *model) paletteFiles() []paletteEntry {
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
		entries = append(entries, paletteEntry{zh: tab.Title, en: tab.Title, detail: detail, run: func() {
			if index := slices.Index(state.session.Tabs, tab); index >= 0 && index != state.session.Active && state.prepareDocumentNavigation() {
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
		entries = append(entries, paletteEntry{zh: node.Name, en: node.Name, detail: pathLabel(node.Path), run: func() {
			if state.openFile(node.Path) {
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
		} else if score := max(paletteScore(characters, entry.zh), paletteScore(characters, entry.en), paletteScore(characters, entry.badge), paletteScore(characters, entry.detail)/2); score > 0 {
			matches = append(matches, match{index, score})
		}
	}
	slices.SortStableFunc(matches, func(left, right match) int { return right.score - left.score })
	for _, item := range matches {
		panel.results = append(panel.results, item.index)
	}
}

func (state *model) filterPalette() {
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

func (state *model) openPalette(files bool, focus gfx.ID) gfx.EventResult {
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
		panel.entries = state.paletteFiles()
	} else {
		panel.mode = paletteModeCommands
		panel.entries = state.paletteCommands()
	}
	state.palette = panel
	state.focusRequest = gfx.ID{}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: paletteInputID}
}

func (state *model) finishPalette(index int) gfx.EventResult {
	panel := state.palette
	state.palette = commandPalette{}
	state.focusRequest, state.focusReset = panel.returnFocus, false
	if index >= 0 && index < len(panel.results) {
		panel.entries[panel.results[index]].run()
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) onPaletteKey(event gfx.KeyEvent) gfx.EventResult {
	panel := &state.palette
	if _, composing := panel.query.Composition(); composing {
		return gfx.EventResult{}
	}
	state.filterPalette()
	switch event.Key {
	case gfx.KeyEscape:
		return state.finishPalette(-1)
	case gfx.KeyEnter:
		if len(panel.results) == 0 {
			return gfx.EventResult{Handled: true}
		}
		return state.finishPalette(panel.selected)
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

func (state *model) paintCommandPalette(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	panel := &state.palette
	if panel.query == nil {
		return
	}
	state.filterPalette()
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
		canvas.AfterPaint(func() { state.finishPalette(-1) })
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
			canvas.AfterPaint(func() { state.finishPalette(chosen) })
		}
	}
	footerY := box.Y + height - footerH
	canvas.Fill(ui.Rect{X: box.X + 1, Y: footerY, Width: width - 2, Height: 1}, palette.border)
	canvas.Label(local("↑↓ 选择   ↵ 执行   Esc 关闭", "↑↓ Navigate   ↵ Select   Esc Dismiss"), ui.Rect{X: box.X + 14, Y: footerY, Width: width - 28, Height: footerH}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
}
