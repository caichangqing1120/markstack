package main

import (
	"fmt"
	"runtime"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/exporthtml"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type nativeMenuKey struct {
	lang         string
	dark         bool
	readingTheme string
	mode         viewMode
	sidebar      bool
	outline      bool
	aiChat       bool
	hideFormat   bool
	hidePDFTOC   bool
	typewriter   bool
	focus        bool
	zen          bool
	canSave      bool
	canExport    bool
	hasWorkspace bool
	canFormat    bool
	canEditTable bool
	canRendered  bool
	canSplit     bool
	canRead      bool
	labs         session.LabsFlags
	legacyGhost  bool
	shortcuts    keybindings.Overrides
}

func (state *model) currentNativeMenuKey() nativeMenuKey {
	current := state.session.Current()
	canSave := current != nil && !current.ReadOnly()
	canExport := current != nil && !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind)
	canFormat := state.canFormatMarkdown()
	canEditTable := false
	if canFormat {
		_, _, canEditTable = state.formatTableCell(state.formatContext())
	}
	return nativeMenuKey{
		lang:         state.local("zh", "en"),
		dark:         state.dark,
		readingTheme: state.preferences.ReadingTheme,
		mode:         state.mode,
		sidebar:      state.sidebar,
		outline:      state.outline,
		aiChat:       state.outline && state.aiChat.selected,
		hideFormat:   state.preferences.HideFormatBar,
		hidePDFTOC:   state.preferences.HidePDFTOC,
		typewriter:   state.preferences.TypewriterMode,
		focus:        state.preferences.FocusMode,
		zen:          state.zen.active,
		canSave:      canSave,
		canExport:    canExport,
		hasWorkspace: state.session.Root != "",
		canFormat:    canFormat,
		canEditTable: canEditTable,
		canRendered:  state.canUseViewMode(renderedMode),
		canSplit:     state.canUseViewMode(splitMode),
		canRead:      state.canUseViewMode(readMode),
		labs:         state.preferences.Labs,
		legacyGhost:  state.preferences.AIGhostText,
		shortcuts:    state.preferences.Shortcuts,
	}
}

func (state *model) installNativeMenuBar(application *app.Application) {
	if runtime.GOOS != "darwin" || application == nil {
		return
	}
	state.chrome.nativeApp = application
	if err := application.SetMenuBar(state.buildNativeMenus()); err == nil {
		state.chrome.nativeMenuActive = true
		state.chrome.lastNativeMenu = state.currentNativeMenuKey()
	}
}

func (state *model) syncNativeMenuBar() {
	if !state.chrome.nativeMenuActive || state.chrome.nativeApp == nil {
		return
	}
	key := state.currentNativeMenuKey()
	if key == state.chrome.lastNativeMenu {
		return
	}
	state.chrome.lastNativeMenu = key
	_ = state.chrome.nativeApp.SetMenuBar(state.buildNativeMenus())
}

func (state *model) buildNativeMenus() []app.Menu {
	local := state.local
	key := state.currentNativeMenuKey()
	run := func(action func()) func() gfx.EventResult {
		return func() gfx.EventResult {
			defer state.runtime.enterUI()()
			action()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	chord := func(action keybindings.Action) keymap.Chord {
		if action == keybindings.None {
			return keymap.Chord{}
		}
		chords := state.preferences.Shortcuts.Chords(action)
		if len(chords) == 0 {
			return keymap.Chord{}
		}
		c := chords[0]
		if c.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) == 0 {
			return keymap.Chord{}
		}
		return c
	}
	item := func(zh, en string, action func()) app.MenuBarItem {
		return app.MenuBarItem{Title: local(zh, en), OnSelect: run(action)}
	}
	itemKey := func(zh, en string, kb keybindings.Action, action func()) app.MenuBarItem {
		return app.MenuBarItem{Title: local(zh, en), Shortcut: chord(kb), OnSelect: run(action)}
	}
	fmtItem := func(zh, en string, cmd formatCommand) app.MenuBarItem {
		return app.MenuBarItem{
			Title:    local(zh, en),
			Shortcut: chord(formatCommandAction(cmd)),
			Disabled: !key.canFormat,
			OnSelect: run(func() { state.runFormat(cmd) }),
		}
	}
	sep := app.MenuBarItem{Separator: true}

	// 1. 文件 (File)
	templateItems := []app.MenuBarItem{
		item("笔记模板", "Note Template", func() { state.newFromTemplate(session.TemplateNote) }),
		item("方案模板", "Proposal Template", func() { state.newFromTemplate(session.TemplateProposal) }),
		item("打开欢迎指南", "Open Welcome Guide", state.openWelcomeGuide),
	}
	if customTemplates := state.workspaceCustomTemplates(); len(customTemplates) > 0 {
		templateItems = append(templateItems, sep)
		for _, tpl := range customTemplates {
			tCopy := tpl
			templateItems = append(templateItems, item("工作区模板："+tCopy.Name, "Workspace Template: "+tCopy.Name, func() {
				state.newFromWorkspaceTemplate(tCopy)
			}))
		}
	}
	templateItems = append(templateItems, sep, item("自定义今日日记模板…", "Customize Daily Note Template…", func() {
		openDailyTemplateForEdit(state, state.session.Root == "")
	}))
	fileMenu := app.Menu{
		Title: local("文件", "File"),
		Items: []app.MenuBarItem{
			itemKey("新建文档", "New Document", keybindings.FileNew, state.newDocumentFromControl),
			itemKey("打开今日日记", "Open Today's Daily Note", keybindings.FileDailyNote, state.openDailyNote),
			{
				Title:   local("从模板新建", "New from Template"),
				Submenu: templateItems,
			},
			sep,
			item("打开文件夹…", "Open Folder…", state.openFolder),
			{Title: local("关闭工作区", "Close Workspace"), Disabled: !key.hasWorkspace, OnSelect: run(func() { closeWorkspace(state) })},
			itemKey("打开文件…", "Open File…", keybindings.FileOpen, state.openFiles),
			item("最近打开…", "Open Recent…", state.openRecentPanel),
			item("本地历史版本…", "Local Version History…", state.openLocalHistory),
			sep,
			{Title: local("保存", "Save"), Shortcut: chord(keybindings.FileSave), Disabled: !key.canSave, OnSelect: run(func() { state.saveFromFileMenu(false) })},
			{Title: local("另存为…", "Save As…"), Shortcut: chord(keybindings.FileSaveAs), Disabled: !key.canSave, OnSelect: run(func() { state.saveFromFileMenu(true) })},
			sep,
			{
				Title:    local("导出", "Export"),
				Disabled: !key.canExport,
				Submenu: []app.MenuBarItem{
					{Title: local("导出 PDF…", "Export PDF…"), Disabled: !key.canExport, OnSelect: run(func() { state.runFileMenuEditingAction(state.exportActivePDF) })},
					{Title: local("导出 DOCX…", "Export DOCX…"), Disabled: !key.canExport, OnSelect: run(func() { state.runFileMenuEditingAction(state.exportActiveDOCX) })},
					{Title: local("多章成书合订导出…", "Manuscript Binder…"), OnSelect: run(state.openManuscriptBinderModal)},
					{Title: local("导出 HTML…", "Export HTML…"), Disabled: !key.canExport, OnSelect: run(func() { state.runFileMenuEditingAction(state.exportActiveHTML) })},
					{Title: local("导出长图 (PNG)…", "Export Long Image (PNG)…"), Disabled: !key.canExport, OnSelect: run(func() { state.runFileMenuEditingAction(state.exportActivePNG) })},
					{Title: local("导出分享卡片 (PNG)…", "Export Share Card (PNG)…"), Disabled: !key.canExport, OnSelect: run(func() { state.runFileMenuEditingAction(state.exportActiveShareCard) })},
					{Title: local("复制到公众号", "Copy for WeChat"), Disabled: !key.canExport, OnSelect: run(func() {
						state.runFileMenuEditingAction(func() { copyActiveForPublish(state, exporthtml.PublishWeChat) })
					})},
					{Title: local("复制到知乎", "Copy for Zhihu"), Disabled: !key.canExport, OnSelect: run(func() {
						state.runFileMenuEditingAction(func() { copyActiveForPublish(state, exporthtml.PublishZhihu) })
					})},
					{Title: local("复制富文本（通用）", "Copy Rich Text (Generic)"), Disabled: !key.canExport, OnSelect: run(func() {
						state.runFileMenuEditingAction(func() { copyActiveForPublish(state, exporthtml.PublishGeneric) })
					})},
					{Title: local("复制为富文本 HTML", "Copy as Rich Text HTML"), Disabled: !key.canExport, OnSelect: run(func() { state.runFileMenuEditingAction(state.copyActiveAsRichHTML) })},
					{
						Title: local("富文本复制风格", "Rich Copy Style"),
						Submenu: []app.MenuBarItem{
							{Title: local("经典简约", "Classic"), Checked: state.preferences.RichCopyTheme == "" || state.preferences.RichCopyTheme == "classic", OnSelect: run(func() {
								state.changeFormatPreference(func(next *session.Preferences) { next.RichCopyTheme = "classic" })
							})},
							{Title: local("科技蓝", "WeChat Blue"), Checked: state.preferences.RichCopyTheme == "wechat-blue", OnSelect: run(func() {
								state.changeFormatPreference(func(next *session.Preferences) { next.RichCopyTheme = "wechat-blue" })
							})},
							{Title: local("雅致社论红", "Editorial"), Checked: state.preferences.RichCopyTheme == "editorial", OnSelect: run(func() {
								state.changeFormatPreference(func(next *session.Preferences) { next.RichCopyTheme = "editorial" })
							})},
							{Title: local("暗夜 Mac 代码框", "Dark Code Box"), Checked: state.preferences.RichCopyTheme == "dark-code", OnSelect: run(func() {
								state.changeFormatPreference(func(next *session.Preferences) { next.RichCopyTheme = "dark-code" })
							})},
						},
					},
					sep,
					{Title: local("PDF 自动包含目录", "PDF Auto Table of Contents"), Checked: !key.hidePDFTOC, OnSelect: run(func() {
						state.changeFormatPreference(func(next *session.Preferences) { next.HidePDFTOC = !next.HidePDFTOC })
					})},
				},
			},
			item("图片资源管理…", "Manage Images…", state.openMediaManager),
			item("知识库健康体检…", "Vault Health Check…", state.openVaultHealthModal),
			sep,
			itemKey("偏好设置…", "Settings…", keybindings.AppSettings, state.openSettings),
			item("实验室…", "Labs…", func() { state.openSettingsSection(settingsLabs) }),
			item("检查更新…", "Check for Updates…", func() { state.openSettingsSection(settingsAbout) }),
		},
	}
	if state.labEnabled(labCSVGrid) {
		for i := range fileMenu.Items {
			if len(fileMenu.Items[i].Submenu) > 0 && (fileMenu.Items[i].Title == "导出" || fileMenu.Items[i].Title == "Export") {
				sub := fileMenu.Items[i].Submenu
				insert := app.MenuBarItem{Title: local("导入 CSV / TSV 为表格…", "Import CSV / TSV as Table…"), OnSelect: run(state.importCSVFromPicker)}
				fileMenu.Items[i].Submenu = append(append([]app.MenuBarItem{}, sub[:3]...), append([]app.MenuBarItem{insert}, sub[3:]...)...)
				break
			}
		}
	}
	if canRegisterOSFileAssociations() {
		fileMenu.Items = append(fileMenu.Items, sep, item("关联 .md / .csv 打开方式", "Register .md / .csv File Associations", func() {
			if err := registerOSFileAssociations(); err != nil {
				state.showToast("文件关联失败："+err.Error(), "Association failed: "+err.Error())
			} else {
				state.showToast("已注册当前用户 .md / .csv 打开方式", "Registered .md / .csv file associations")
			}
		}))
	}

	// 2. 段落 (Paragraph) - cleanly organized with submenus!
	headings := make([]app.MenuBarItem, 0, 11)
	for i, zh := range []string{"正文", "一级标题 H1", "二级标题 H2", "三级标题 H3", "四级标题 H4", "五级标题 H5", "六级标题 H6"} {
		en := "Paragraph"
		if i > 0 {
			en = fmt.Sprintf("Heading %d", i)
		}
		headings = append(headings, fmtItem(zh, en, cmdParagraph+formatCommand(i)))
	}
	headings = append(headings, sep, fmtItem("提升标题级别", "Promote Heading", cmdPromote), fmtItem("降低标题级别", "Demote Heading", cmdDemote), fmtItem("标题居中", "Center Heading", cmdHeadingCenter))

	highlightChord := chord(keybindings.FormatHighlight)
	tableSub := []app.MenuBarItem{
		fmtItem("插入表格 (3×3)", "Insert Table (3×3)", cmdTable),
		sep,
	}
	for _, opt := range []struct {
		zh, en string
		action markdownedit.TableAction
	}{
		{"上方插入行", "Insert Row Above", markdownedit.RowAbove},
		{"下方插入行", "Insert Row Below", markdownedit.RowBelow},
		{"左侧插入列", "Insert Column Left", markdownedit.ColumnLeft},
		{"右侧插入列", "Insert Column Right", markdownedit.ColumnRight},
		{"删除当前行", "Delete Row", markdownedit.RowDelete},
		{"删除当前列", "Delete Column", markdownedit.ColumnDelete},
		{"列左对齐", "Align Left", markdownedit.AlignLeft},
		{"列居中对齐", "Align Center", markdownedit.AlignCenter},
		{"列右对齐", "Align Right", markdownedit.AlignRight},
		{"格式化表格", "Format Table", markdownedit.TableFormat},
		{"按当前列升序排序", "Sort Column Ascending", markdownedit.ColumnSortAsc},
		{"按当前列降序排序", "Sort Column Descending", markdownedit.ColumnSortDesc},
		{"插入数值合计行 (SUM)", "Append SUM Row", markdownedit.TableAppendSumRow},
		{"插入数值均值行 (AVG)", "Append AVG Row", markdownedit.TableAppendAvgRow},
		{"删除整张表格", "Delete Table", markdownedit.TableDelete},
	} {
		act := opt.action
		var sc keymap.Chord
		if act <= markdownedit.TableDelete {
			candidate := chord(keybindings.TableRowAbove + keybindings.Action(act))
			if key.canEditTable || candidate != highlightChord {
				sc = candidate
			}
		}
		tableSub = append(tableSub, app.MenuBarItem{
			Title:    local(opt.zh, opt.en),
			Shortcut: sc,
			Disabled: !key.canEditTable,
			OnSelect: run(func() { state.runFormatTableAction(act) }),
		})
	}

	calloutSub := make([]app.MenuBarItem, 0, 5)
	for idx, zh := range []string{"提示 [!NOTE]", "技巧 [!TIP]", "重要 [!IMPORTANT]", "警告 [!WARNING]", "注意 [!CAUTION]"} {
		calloutSub = append(calloutSub, fmtItem(zh, "Callout [!"+formatCallouts[idx]+"]", cmdNote+formatCommand(idx)))
	}

	paragraphMenu := app.Menu{
		Title: local("段落", "Paragraph"),
		Items: []app.MenuBarItem{
			{Title: local("标题级别", "Headings"), Submenu: headings},
			{Title: local("表格", "Table"), Submenu: tableSub},
			{Title: local("警告框", "Callout"), Submenu: calloutSub},
			sep,
			fmtItem("引用", "Block Quote", cmdQuote),
			fmtItem("无序列表", "Bullet List", cmdBullet),
			fmtItem("有序列表", "Ordered List", cmdOrdered),
			fmtItem("任务列表", "Task List", cmdTask),
			fmtItem("切换任务完成状态", "Toggle Task", cmdToggleTask),
			fmtItem("增加缩进", "Indent List", cmdIndent),
			fmtItem("减少缩进", "Outdent List", cmdOutdent),
			sep,
			fmtItem("代码块", "Code Block", cmdCodeBlock),
			fmtItem("公式块", "Math Block", cmdMathBlock),
			fmtItem("Mermaid 流程图", "Mermaid Flowchart", cmdFlowchart),
			fmtItem("Mermaid 时序图", "Mermaid Sequence Diagram", cmdSequence),
			sep,
			fmtItem("水平分割线", "Horizontal Rule", cmdRule),
			fmtItem("内容目录 [TOC]", "Table of Contents [TOC]", cmdTOC),
			fmtItem("YAML Front Matter", "YAML Front Matter", cmdFrontMatter),
			fmtItem("插入脚注 [^1]", "Insert Footnote [^1]", cmdFootnote),
			sep,
			{Title: local("快速插入菜单…", "Quick Insert Menu…"), Shortcut: chord(keybindings.SlashOpen), Disabled: !key.canFormat || key.mode != renderedMode, OnSelect: run(func() { state.startSlashMenu(true) })},
		},
	}

	// 3. 格式 (Format)
	formatMenu := app.Menu{
		Title: local("格式", "Format"),
		Items: []app.MenuBarItem{
			fmtItem("加粗", "Bold", cmdBold),
			fmtItem("斜体", "Italic", cmdItalic),
			fmtItem("下划线", "Underline", cmdUnderline),
			fmtItem("删除线", "Strikethrough", cmdStrike),
			sep,
			fmtItem("行内代码", "Inline Code", cmdInlineCode),
			fmtItem("行内公式 ($…$)", "Inline Math ($…$)", cmdInlineMath),
			fmtItem("高亮 (==…==)", "Highlight (==…==)", cmdHighlight),
			fmtItem("上标", "Superscript", cmdSuperscript),
			fmtItem("下标", "Subscript", cmdSubscript),
			sep,
			fmtItem("超链接", "Link", cmdLink),
			fmtItem("插入本地图片…", "Insert Image…", cmdImage),
			{Title: local("粘贴为 Markdown", "Paste as Markdown"), Disabled: !key.canFormat, OnSelect: run(func() { state.pasteClipboardAsMarkdown() })},
			sep,
			fmtItem("清除格式", "Clear Formatting", cmdClear),
		},
	}

	// 4. 显示 (View)
	viewMenu := app.Menu{
		Title: local("显示", "View"),
		Items: []app.MenuBarItem{
			{Title: local("排版模式", "Edit Mode"), Shortcut: chord(keybindings.ViewRendered), Checked: key.mode == renderedMode, Disabled: !key.canRendered, OnSelect: run(func() { state.setViewMode(renderedMode) })},
			{Title: local("分栏模式", "Split Mode"), Shortcut: chord(keybindings.ViewSplit), Checked: key.mode == splitMode, Disabled: !key.canSplit, OnSelect: run(func() { state.setViewMode(splitMode) })},
			{Title: local("源码模式", "Source Mode"), Shortcut: chord(keybindings.ViewSource), Checked: key.mode == editMode, OnSelect: run(func() { state.setViewMode(editMode) })},
			{Title: local("阅读模式", "Reading Mode"), Shortcut: chord(keybindings.ViewRead), Checked: key.mode == readMode, Disabled: !key.canRead, OnSelect: run(func() { state.setViewMode(readMode) })},
			sep,
			{Title: local("显示侧边栏", "Show Sidebar"), Shortcut: chord(keybindings.ViewSidebar), Checked: key.sidebar, OnSelect: run(func() { state.sidebar = !state.sidebar })},
			{Title: local("显示格式工具栏", "Show Formatting Toolbar"), Checked: !key.hideFormat, OnSelect: run(func() {
				state.changeFormatPreference(func(next *session.Preferences) { next.HideFormatBar = !next.HideFormatBar })
			})},
			{Title: local("显示大纲与反向链接", "Show Outline & Backlinks"), Shortcut: chord(keybindings.ViewOutline), Checked: key.outline && !key.aiChat, OnSelect: run(state.toggleOutlinePane)},
			item("灵感速记窗…", "Quick Capture…", state.openQuickCaptureModal),
			itemKey("AI 快捷写作", "AI Quick Writing", keybindings.AIQuickPrompt, state.openAIQuickPrompt),
			{Title: local("AI 助手面板", "AI Assistant Panel"), Shortcut: chord(keybindings.ViewAIChat), Checked: key.aiChat, OnSelect: run(state.toggleAIChatPanel)},
			sep,
			{Title: local("打字机模式", "Typewriter Mode"), Shortcut: chord(keybindings.WritingTypewriter), Checked: key.typewriter, OnSelect: run(func() { state.toggleWritingMode(true) })},
			{Title: local("专注模式", "Focus Mode"), Shortcut: chord(keybindings.WritingFocus), Checked: key.focus, OnSelect: run(func() { state.toggleWritingMode(false) })},
			{Title: local("沉浸写作", "Distraction-Free Mode"), Checked: key.zen, OnSelect: run(state.toggleZen)},
			{Title: local("演示放映模式", "Slide Presentation Mode"), Disabled: !key.canRead, OnSelect: run(state.startPresentation)},
			{Title: local("固定当前文档到对照栏", "Pin Document to Reference Split"), OnSelect: run(state.pinCurrentToReferencePane)},
			{Title: local("在独立新窗口打开当前文档", "Open Active Note in New Window"), OnSelect: run(state.openActiveTabInNewWindow)},
			{Title: local("将当前章节拆分为独立笔记", "Extract Section to Note"), Disabled: !key.canFormat, OnSelect: run(state.extractCurrentSectionToNote)},
			{Title: local("中英排版精修检查", "Check CJK/Latin Typography"), Disabled: !key.canFormat, OnSelect: run(state.runLocalTypographyLint)},
			sep,
			itemKey("命令面板…", "Command Palette…", keybindings.PaletteCommands, func() { state.openPalette(false, gfx.ID{}) }),
			itemKey("快速打开文件…", "Quick Open File…", keybindings.PaletteFiles, func() { state.openPalette(true, gfx.ID{}) }),
			itemKey("文内查找…", "Find in Document…", keybindings.SearchDocument, state.openDocumentFind),
			itemKey("工作区全文搜索…", "Search Workspace…", keybindings.SearchWorkspace, state.openWorkspaceSearch),
			sep,
			{Title: local("返回上一位置", "Navigate Back"), Disabled: !state.navHistory.canNavigateBack(), OnSelect: run(func() { state.navigateBack() })},
			{Title: local("前进下一位置", "Navigate Forward"), Disabled: !state.navHistory.canNavigateForward(), OnSelect: run(func() { state.navigateForward() })},
			sep,
			itemKey("增大字号", "Increase Font Size", keybindings.FontIncrease, func() { state.zoomFont(2) }),
			itemKey("减小字号", "Decrease Font Size", keybindings.FontDecrease, func() { state.zoomFont(-2) }),
			itemKey("重置默认字号", "Reset Font Size", keybindings.FontReset, func() { state.zoomFont(0) }),
		},
	}

	// 5. 主题 (Themes)
	if state.labEnabled(labGraph) || state.labEnabled(labGhostText) {
		var extra []app.MenuBarItem
		if state.labEnabled(labGraph) {
			extra = append(extra, item("全库知识图谱…", "Knowledge Graph…", state.openVaultGraphModal))
		}
		if state.labEnabled(labGhostText) {
			extra = append(extra, app.MenuBarItem{
				Title: local("AI 行内幽灵续写", "Inline AI Ghost Completion"), Checked: state.labEnabled(labGhostText),
				OnSelect: run(func() {
					state.changeFormatPreference(func(next *session.Preferences) {
						next.Labs.GhostText = false
						next.AIGhostText = false
					})
					state.clearAIGhost()
				}),
			})
		}
		viewMenu.Items = append(viewMenu.Items[:11], append(extra, viewMenu.Items[11:]...)...)
	}
	themeItems := []app.MenuBarItem{
		{Title: local("浅色外观", "Light Appearance"), Checked: !key.dark, OnSelect: run(func() { state.changeFormatPreference(func(next *session.Preferences) { next.Dark = false }) })},
		{Title: local("深色外观", "Dark Appearance"), Checked: key.dark, OnSelect: run(func() { state.changeFormatPreference(func(next *session.Preferences) { next.Dark = true }) })},
		sep,
	}
	for _, t := range []struct{ key, zh, en string }{
		{"standard", "标准", "Standard"}, {"soft", "柔和", "Soft"}, {"github", "GitHub", "GitHub"},
		{"parchment", "羊皮纸", "Parchment"}, {"academic", "典雅", "Classic"}, {"nord", "Nord", "Nord"},
	} {
		themeKey := t.key
		themeItems = append(themeItems, app.MenuBarItem{
			Title:    local(t.zh, t.en),
			Checked:  key.readingTheme == themeKey,
			OnSelect: run(func() { state.changeFormatPreference(func(next *session.Preferences) { next.ReadingTheme = themeKey }) }),
		})
	}
	for _, ct := range state.workspaceCustomThemes() {
		ctCopy := ct
		themeItems = append(themeItems, app.MenuBarItem{
			Title:   ctCopy.Name,
			Checked: key.readingTheme == ctCopy.Key,
			OnSelect: run(func() {
				state.changeFormatPreference(func(next *session.Preferences) { next.ReadingTheme = ctCopy.Key })
			}),
		})
	}
	themeMenu := app.Menu{Title: local("主题", "Themes"), Items: themeItems}

	helpMenu := app.Menu{
		Title: local("帮助", "Help"),
		Items: []app.MenuBarItem{
			item("打开欢迎指南", "Open Welcome Guide", state.openWelcomeGuide),
			sep,
			item("反馈问题…", "Send Feedback…", func() { openFeedbackIssuePage(state) }),
			item("导出本地诊断报告…", "Export Diagnostic Report…", func() { exportDiagnosticReport(state) }),
		},
	}

	return []app.Menu{fileMenu, paragraphMenu, formatMenu, viewMenu, themeMenu, helpMenu}
}
