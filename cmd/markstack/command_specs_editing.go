package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func commandSpecsViewWriting() []commandSpec {
	return []commandSpec{
		// View & Writing
		viewModeSpec(cmdIDViewRendered, "排版模式", "Edit Mode", "视图：排版", "View: Edit", renderedMode, keybindings.ViewRendered, icons.PenLine),
		{
			id:        cmdIDViewSplit,
			zh:        "源码与预览",
			en:        "Source and Preview",
			paletteZh: "视图：源码与预览（同步分栏）",
			paletteEn: "View: Source and Preview (Synced Split)",
			action:    keybindings.ViewSplit,
			icon:      icons.SourcePreview,
			enabled:   func(r commandRegistry) bool { return r.canUseViewMode(splitMode) },
			checked:   func(r commandRegistry) bool { return r.state.mode == splitMode },
			run:       func(r commandRegistry) { r.toggleSplitMode() },
		},
		viewModeSpec(cmdIDViewSource, "源码模式", "Source Mode", "视图：源码", "View: Source", editMode, keybindings.ViewSource, icons.CodeXml),
		viewModeSpec(cmdIDViewRead, "阅读模式", "Reading Mode", "视图：阅读", "View: Read", readMode, keybindings.ViewRead, icons.BookOpen),
		{
			id:        cmdIDViewSidebar,
			icon:      icons.PanelLeft,
			zh:        "显示侧边栏",
			en:        "Show Sidebar",
			paletteZh: "切换侧栏",
			paletteEn: "Toggle Sidebar",
			action:    keybindings.ViewSidebar,
			checked:   func(r commandRegistry) bool { return r.state.panes.Sidebar },
			run:       func(r commandRegistry) { r.state.panes.Sidebar = !r.state.panes.Sidebar },
		},
		{
			id:        cmdIDViewFormatBar,
			zh:        "显示格式工具栏",
			en:        "Show Formatting Toolbar",
			paletteZh: "切换格式工具栏",
			paletteEn: "Toggle Formatting Toolbar",
			action:    keybindings.ViewFormatBar,
			icon:      icons.PanelsTopLeft,
			checked:   func(r commandRegistry) bool { return !r.state.preferences.HideFormatBar },
			run: func(r commandRegistry) {
				r.changeFormatPreference(func(next *session.Preferences) { next.HideFormatBar = !next.HideFormatBar })
			},
		},
		{
			id:        cmdIDViewOutline,
			icon:      icons.PanelRight,
			zh:        "显示大纲与反向链接",
			en:        "Show Outline & Backlinks",
			paletteZh: "切换大纲",
			paletteEn: "Toggle Outline",
			action:    keybindings.ViewOutline,
			checked:   func(r commandRegistry) bool { return r.state.panes.Outline && !r.state.aiChat.selected },
			run:       func(r commandRegistry) { r.state.aiCtrl().toggleOutlinePane() },
		},
		{
			id:   cmdIDViewQuickCapture,
			icon: icons.PenLine,
			zh:   "灵感速记窗…",
			en:   "Quick Capture…",
			run:  func(r commandRegistry) { r.state.openQuickCaptureModal() },
		},
		{
			id:     cmdIDAIQuickPrompt,
			icon:   icons.Sparkles,
			zh:     "AI 快捷写作",
			en:     "AI Quick Writing",
			action: keybindings.AIQuickPrompt,
			run:    func(r commandRegistry) { r.state.aiCtrl().openAIQuickPrompt() },
		},
		{
			id:      cmdIDViewAIChat,
			icon:    icons.AIAssistant,
			zh:      "AI 助手面板",
			en:      "AI Assistant Panel",
			action:  keybindings.ViewAIChat,
			checked: func(r commandRegistry) bool { return r.state.panes.Outline && r.state.aiChat.selected },
			run:     func(r commandRegistry) { r.state.aiCtrl().toggleAIChatPanel() },
		},
		{
			id:        cmdIDViewVaultGraph,
			icon:      icons.Share2,
			zh:        "全库知识图谱…",
			en:        "Knowledge Graph…",
			paletteZh: "打开全库知识图谱…",
			paletteEn: "Open Knowledge Graph…",
			lab:       labGateGraph,
			run:       func(r commandRegistry) { r.state.openVaultGraphModal() },
		},
		{
			id:      cmdIDViewGhostText,
			zh:      "AI 行内幽灵续写",
			en:      "Inline AI Ghost Completion",
			lab:     labGateGhostText,
			checked: func(r commandRegistry) bool { return r.state.labEnabled(labGhostText) },
			run:     commandRegistry.disableGhostText,
		},
		{
			id:        cmdIDViewTypewriter,
			icon:      icons.Typewriter,
			zh:        "打字机模式",
			en:        "Typewriter Mode",
			paletteZh: "切换打字机模式",
			paletteEn: "Toggle Typewriter Mode",
			action:    keybindings.WritingTypewriter,
			checked:   func(r commandRegistry) bool { return r.state.preferences.TypewriterMode },
			run:       func(r commandRegistry) { r.state.toggleWritingMode(true) },
		},
		{
			id:        cmdIDViewFocus,
			icon:      icons.ParagraphFocus,
			zh:        "专注模式",
			en:        "Focus Mode",
			paletteZh: "切换专注模式",
			paletteEn: "Toggle Focus Mode",
			action:    keybindings.WritingFocus,
			checked:   func(r commandRegistry) bool { return r.state.preferences.FocusMode },
			run:       func(r commandRegistry) { r.state.toggleWritingMode(false) },
		},
		{
			id:      cmdIDViewZen,
			icon:    icons.Maximize2,
			zh:      "沉浸写作",
			en:      "Distraction-Free Mode",
			checked: func(r commandRegistry) bool { return r.state.zen.active },
			run:     func(r commandRegistry) { r.state.toggleZen() },
		},
		{
			id:        cmdIDViewPresentation,
			icon:      icons.PanelsTopLeft,
			zh:        "演示放映模式",
			en:        "Slide Presentation Mode",
			paletteZh: "切换演示放映模式",
			paletteEn: "Toggle Slide Presentation",
			enabled:   func(r commandRegistry) bool { return r.canUseViewMode(readMode) },
			checked:   func(r commandRegistry) bool { return r.state.panels.presentation.open },
			run: func(r commandRegistry) {
				if r.state.panels.presentation.open {
					if r.state.panels.presentation.close() {
						r.state.deferEditingFocus()
						r.state.invalidator.Invalidate()
					}
				} else {
					r.state.startPresentation()
				}
			},
		},
		{
			id: cmdIDViewDocumentMap, zh: "文档结构图", en: "Document Map", icon: icons.DocumentMap, lab: labGateDocumentMap,
			enabled: func(r commandRegistry) bool {
				d := r.state.session.Current()
				return d != nil && d.Kind == workspace.MarkdownKind && !d.ReadOnly()
			},
			checked: func(r commandRegistry) bool { return r.state.panels.refPane.chart != nil },
			run:     func(r commandRegistry) { r.state.panels.refPane.toggleMap(r.state) },
		}, {
			id:        cmdIDViewPinReference,
			icon:      icons.ParallelReading,
			zh:        "并排阅读",
			en:        "Side-by-side Reading",
			paletteZh: "切换并排阅读",
			paletteEn: "Toggle Side-by-side Reading",
			action:    keybindings.ViewReference,
			enabled:   func(r commandRegistry) bool { return r.state.panels.refPane.open || r.canUseViewMode(splitMode) },
			checked:   func(r commandRegistry) bool { return r.state.panels.refPane.open },
			run:       func(r commandRegistry) { r.state.toggleReferencePane() },
		},
		{
			id:   cmdIDViewNewWindow,
			icon: icons.Window,
			zh:   "在独立新窗口打开当前文档",
			en:   "Open Active Note in New Window",
			run:  func(r commandRegistry) { r.state.openActiveTabInNewWindow() },
		},
		{
			id:      cmdIDViewExtractSection,
			icon:    icons.FileInput,
			zh:      "将当前章节拆分为独立笔记",
			en:      "Extract Section to Note",
			enabled: commandRegistry.canFormat,
			run:     func(r commandRegistry) { r.state.extractCurrentSectionToNote() },
		},
		{
			id:      cmdIDViewTypographyLint,
			icon:    icons.TextSelect,
			zh:      "中英排版精修检查",
			en:      "Check CJK/Latin Typography",
			enabled: commandRegistry.canFormat,
			run:     func(r commandRegistry) { r.state.runLocalTypographyLint() },
		},
		{
			id:   cmdIDViewToggleTheme,
			icon: icons.Appearance,
			zh:   "切换明暗模式",
			en:   "Toggle Light/Dark Mode",
			run:  func(r commandRegistry) { r.state.toggleTheme() },
		},
		{
			id:      cmdIDThemeLight,
			icon:    icons.Sun,
			zh:      "浅色外观",
			en:      "Light Appearance",
			checked: func(r commandRegistry) bool { return r.state.preferences.AppearanceChoice(r.state.dark) == "light" },
			run: func(r commandRegistry) {
				r.changeFormatPreference(func(next *session.Preferences) {
					applyAppearanceMode(next, "light", r.state.dark)
				})
			},
		},
		{
			id:      cmdIDThemeDark,
			icon:    icons.Moon,
			zh:      "深色外观",
			en:      "Dark Appearance",
			checked: func(r commandRegistry) bool { return r.state.preferences.AppearanceChoice(r.state.dark) == "dark" },
			run: func(r commandRegistry) {
				r.changeFormatPreference(func(next *session.Preferences) {
					applyAppearanceMode(next, "dark", r.state.dark)
				})
			},
		},
		{
			id:      cmdIDThemeSystem,
			icon:    icons.Window,
			zh:      "跟随系统外观",
			en:      "System Appearance",
			checked: func(r commandRegistry) bool { return r.state.preferences.AppearanceChoice(r.state.dark) == "system" },
			run: func(r commandRegistry) {
				r.changeFormatPreference(func(next *session.Preferences) {
					applyAppearanceMode(next, "system", r.state.dark)
				})
			},
		},
		{
			id:     cmdIDPaletteCommands,
			zh:     "命令面板…",
			en:     "Command Palette…",
			action: keybindings.PaletteCommands,
			run:    func(r commandRegistry) { paletteController{state: r.state}.open(false, gfx.ID{}) },
		},
		{
			id:     cmdIDPaletteFiles,
			zh:     "快速打开文件…",
			en:     "Quick Open File…",
			action: keybindings.PaletteFiles,
			run:    func(r commandRegistry) { paletteController{state: r.state}.open(true, gfx.ID{}) },
		},
		{
			id:     cmdIDSearchDocument,
			icon:   icons.Search,
			zh:     "文内查找…",
			en:     "Find in Document…",
			action: keybindings.SearchDocument,
			run:    func(r commandRegistry) { openDocumentFind(r.state) },
		},
		{
			id:        cmdIDSearchWorkspace,
			icon:      icons.Search,
			zh:        "工作区全文搜索…",
			en:        "Search Workspace…",
			paletteZh: "工作区全文搜索",
			paletteEn: "Search Across Workspace",
			action:    keybindings.SearchWorkspace,
			run:       func(r commandRegistry) { r.state.panes.Sidebar = true; r.state.workspaceSearch.open = true },
			runMenu:   func(r commandRegistry) { r.state.openWorkspaceSearch() },
		},
		{
			id:      cmdIDNavBack,
			icon:    icons.ArrowLeft,
			zh:      "返回上一位置",
			en:      "Navigate Back",
			enabled: func(r commandRegistry) bool { return r.state.navHistory.canNavigateBack() },
			run:     func(r commandRegistry) { r.state.navigateBack() },
		},
		{
			id:      cmdIDNavForward,
			icon:    icons.ArrowRight,
			zh:      "前进下一位置",
			en:      "Navigate Forward",
			enabled: func(r commandRegistry) bool { return r.state.navHistory.canNavigateForward() },
			run:     func(r commandRegistry) { r.state.navigateForward() },
		},
		{
			id:     cmdIDFontIncrease,
			zh:     "增大字号",
			en:     "Increase Font Size",
			action: keybindings.FontIncrease,
			run:    func(r commandRegistry) { r.state.zoomFont(2) },
		},
		{
			id:     cmdIDFontDecrease,
			zh:     "减小字号",
			en:     "Decrease Font Size",
			action: keybindings.FontDecrease,
			run:    func(r commandRegistry) { r.state.zoomFont(-2) },
		},
		{
			id:     cmdIDFontReset,
			zh:     "重置默认字号",
			en:     "Reset Font Size",
			action: keybindings.FontReset,
			run:    func(r commandRegistry) { r.state.zoomFont(0) },
		},
		{
			id:     cmdIDInterfaceReset,
			zh:     "重置界面字号",
			en:     "Reset Interface Text Size",
			action: keybindings.InterfaceReset,
			run:    func(r commandRegistry) { r.state.zoomInterface(0) },
		},
	}
}

func commandSpecsSyncAI() []commandSpec {
	return []commandSpec{
		// Sync / AI / MCP
		{
			id:      cmdIDSyncResolveConflicts,
			icon:    icons.ArrowLeftRight,
			zh:      "解决同步冲突…",
			en:      "Resolve Sync Conflicts…",
			visible: func(r commandRegistry) bool { return len(r.state.sync.conflicts) > 0 },
			run:     func(r commandRegistry) { r.state.syncCoord().openConflicts() },
		},
		{
			id:      cmdIDAIEditorialReview,
			icon:    icons.NotebookPen,
			zh:      "AI 审校批注",
			en:      "AI Editorial Review",
			visible: func(r commandRegistry) bool { return r.state.ai.aiEnabled() },
			run:     func(r commandRegistry) { r.state.aiCtrl().runAIEditorialReview() },
		},
		{
			id:      cmdIDAIGraphLinks,
			icon:    icons.Share2,
			zh:      "AI：提取双链与标签（知识图谱）",
			en:      "AI: Suggest Links & Tags (Knowledge Graph)",
			lab:     labGateGraph,
			visible: func(r commandRegistry) bool { return r.state.ai.aiEnabled() },
			run:     func(r commandRegistry) { r.state.aiCtrl().runAIGraphLinksAction() },
		},
		{
			id:      cmdIDMCPInsertResource,
			icon:    icons.MCP,
			zh:      "MCP：插入外部资源到文档…",
			en:      "MCP: Insert external resource…",
			lab:     labGateMCPServer,
			visible: func(r commandRegistry) bool { return r.state.mcpCoord().resourcesEnabled() },
			run:     func(r commandRegistry) { r.state.mcpCoord().openInsertPicker() },
		},
	}
}
