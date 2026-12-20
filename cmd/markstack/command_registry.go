package main

import (
	"fmt"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/exporthtml"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type commandID string

type labGate uint8

const (
	labGateNone labGate = iota
	labGateGraph
	labGateGhostText
	labGateMCPServer
	labGateCSVGrid
	labGateFocusTimer
	labGateManuscriptAudit
)

const (
	cmdIDFileNew                  commandID = "file.new"
	cmdIDFileNewWindow            commandID = "file.new_window"
	cmdIDFileDailyNote            commandID = "file.daily_note"
	cmdIDFileTemplateNote         commandID = "file.template_note"
	cmdIDFileTemplateProposal     commandID = "file.template_proposal"
	cmdIDFileDailyTemplate        commandID = "file.daily_template"
	cmdIDFileOpenWelcome          commandID = "file.open_welcome"
	cmdIDFileOpenFolder           commandID = "file.open_folder"
	cmdIDFileCloseWorkspace       commandID = "file.close_workspace"
	cmdIDFileOpen                 commandID = "file.open"
	cmdIDFileOpenRecent           commandID = "file.open_recent"
	cmdIDFileLocalHistory         commandID = "file.local_history"
	cmdIDFileEncoding             commandID = "file.encoding"
	cmdIDFileRetryBackup          commandID = "file.retry_backup"
	cmdIDFileSave                 commandID = "file.save"
	cmdIDFileSaveAs               commandID = "file.save_as"
	cmdIDFileExportPDF            commandID = "file.export_pdf"
	cmdIDFilePrintPreview         commandID = "file.print_preview"
	cmdIDPublication              commandID = "file.publication_preview"
	cmdIDFileExportDOCX           commandID = "file.export_docx"
	cmdIDFileManuscriptBinder     commandID = "file.manuscript_binder"
	cmdIDFileManuscriptAudit      commandID = "file.manuscript_audit"
	cmdIDFileImportCSV            commandID = "file.import_csv"
	cmdIDFileExportHTML           commandID = "file.export_html"
	cmdIDFileExportPNG            commandID = "file.export_png"
	cmdIDFileExportShareCard      commandID = "file.export_share_card"
	cmdIDFileCopyWeChat           commandID = "file.copy_wechat"
	cmdIDFileCopyZhihu            commandID = "file.copy_zhihu"
	cmdIDFileCopyRichGeneric      commandID = "file.copy_rich_generic"
	cmdIDFileCopyRichHTML         commandID = "file.copy_rich_html"
	cmdIDFileTogglePDFTOC         commandID = "file.toggle_pdf_toc"
	cmdIDFileExportSettings       commandID = "file.export_settings"
	cmdIDFileManageImages         commandID = "file.manage_images"
	cmdIDFileCleanOrphanImages    commandID = "file.clean_orphan_images"
	cmdIDFileVaultHealth          commandID = "file.vault_health"
	cmdIDFileRegisterAssociations commandID = "file.register_associations"

	cmdIDAppSettings          commandID = "app.settings"
	cmdIDAppSettingsImageHost commandID = "app.settings_image_host"
	cmdIDAppSettingsSync      commandID = "app.settings_sync"
	cmdIDAppLabs              commandID = "app.labs"
	cmdIDAppCheckUpdates      commandID = "app.check_updates"

	cmdIDHelpFeedback    commandID = "help.feedback"
	cmdIDHelpDiagnostics commandID = "help.diagnostics"

	cmdIDRichStyleClassic    commandID = "rich_style.classic"
	cmdIDRichStyleWeChatBlue commandID = "rich_style.wechat_blue"
	cmdIDRichStyleEditorial  commandID = "rich_style.editorial"
	cmdIDRichStyleDarkCode   commandID = "rich_style.dark_code"

	cmdIDViewRendered       commandID = "view.rendered"
	cmdIDViewSplit          commandID = "view.split"
	cmdIDViewSource         commandID = "view.source"
	cmdIDViewRead           commandID = "view.read"
	cmdIDViewSidebar        commandID = "view.sidebar"
	cmdIDViewFormatBar      commandID = "view.format_bar"
	cmdIDViewOutline        commandID = "view.outline"
	cmdIDViewQuickCapture   commandID = "view.quick_capture"
	cmdIDAIQuickPrompt      commandID = "ai.quick_prompt"
	cmdIDViewAIChat         commandID = "view.ai_chat"
	cmdIDViewVaultGraph     commandID = "view.vault_graph"
	cmdIDViewGhostText      commandID = "view.ghost_text"
	cmdIDViewTypewriter     commandID = "view.typewriter"
	cmdIDViewFocus          commandID = "view.focus"
	cmdIDViewZen            commandID = "view.zen"
	cmdIDViewPresentation   commandID = "view.presentation"
	cmdIDViewPinReference   commandID = "view.pin_reference"
	cmdIDViewNewWindow      commandID = "view.new_window"
	cmdIDViewExtractSection commandID = "view.extract_section"
	cmdIDViewTypographyLint commandID = "view.typography_lint"
	cmdIDViewToggleTheme    commandID = "view.toggle_theme"

	cmdIDThemeLight    commandID = "theme.light"
	cmdIDThemeDark     commandID = "theme.dark"
	cmdIDThemeSystem   commandID = "theme.system"
	cmdIDThemePaper    commandID = "theme.paper"
	cmdIDThemeWarm     commandID = "theme.warm"
	cmdIDThemeMist     commandID = "theme.mist"
	cmdIDThemePine     commandID = "theme.pine"
	cmdIDThemeGraphite commandID = "theme.graphite"
	cmdIDThemeSakura   commandID = "theme.sakura"
	cmdIDThemeAmber    commandID = "theme.amber"
	cmdIDThemeNord     commandID = "theme.nord"

	cmdIDPaletteCommands commandID = "palette.commands"
	cmdIDPaletteFiles    commandID = "palette.files"
	cmdIDSearchDocument  commandID = "search.document"
	cmdIDSearchWorkspace commandID = "search.workspace"
	cmdIDNavBack         commandID = "nav.back"
	cmdIDNavForward      commandID = "nav.forward"
	cmdIDFontIncrease    commandID = "font.increase"
	cmdIDFontDecrease    commandID = "font.decrease"
	cmdIDFontReset       commandID = "font.reset"
	cmdIDInterfaceReset  commandID = "interface.reset"

	cmdIDSyncResolveConflicts commandID = "sync.resolve_conflicts"
	cmdIDAIEditorialReview    commandID = "ai.editorial_review"
	cmdIDAIGraphLinks         commandID = "ai.graph_links"
	cmdIDMCPInsertResource    commandID = "mcp.insert_resource"

	cmdIDFormatParagraph        commandID = "format.paragraph"
	cmdIDFormatHeading1         commandID = "format.heading_1"
	cmdIDFormatHeading2         commandID = "format.heading_2"
	cmdIDFormatHeading3         commandID = "format.heading_3"
	cmdIDFormatHeading4         commandID = "format.heading_4"
	cmdIDFormatHeading5         commandID = "format.heading_5"
	cmdIDFormatHeading6         commandID = "format.heading_6"
	cmdIDFormatPromote          commandID = "format.heading_promote"
	cmdIDFormatDemote           commandID = "format.heading_demote"
	cmdIDFormatHeadingCenter    commandID = "format.heading_center"
	cmdIDFormatTable            commandID = "format.table"
	cmdIDFormatLegacyTable      commandID = "format.table_legacy"
	cmdIDFormatCalloutNote      commandID = "format.callout_note"
	cmdIDFormatCalloutTip       commandID = "format.callout_tip"
	cmdIDFormatCalloutImportant commandID = "format.callout_important"
	cmdIDFormatCalloutWarning   commandID = "format.callout_warning"
	cmdIDFormatCalloutCaution   commandID = "format.callout_caution"
	cmdIDFormatQuote            commandID = "format.quote"
	cmdIDFormatBullet           commandID = "format.bullet"
	cmdIDFormatOrdered          commandID = "format.ordered"
	cmdIDFormatTask             commandID = "format.task"
	cmdIDFormatToggleTask       commandID = "format.task_toggle"
	cmdIDFormatIndent           commandID = "format.list_indent"
	cmdIDFormatOutdent          commandID = "format.list_outdent"
	cmdIDFormatAbove            commandID = "format.paragraph_above"
	cmdIDFormatBelow            commandID = "format.paragraph_below"
	cmdIDFormatCodeBlock        commandID = "format.code_block"
	cmdIDFormatMathBlock        commandID = "format.math_block"
	cmdIDFormatFlowchart        commandID = "format.mermaid_flowchart"
	cmdIDFormatSequence         commandID = "format.mermaid_sequence"
	cmdIDFormatStateDiagram     commandID = "format.mermaid_state"
	cmdIDFormatClassDiagram     commandID = "format.mermaid_class"
	cmdIDFormatERDiagram        commandID = "format.mermaid_er"
	cmdIDFormatPieChart         commandID = "format.mermaid_pie"
	cmdIDFormatRule             commandID = "format.rule"
	cmdIDFormatTOC              commandID = "format.toc"
	cmdIDFormatFrontMatter      commandID = "format.front_matter"
	cmdIDFormatFootnote         commandID = "format.footnote"
	cmdIDFormatSlashOpen        commandID = "format.slash_open"
	cmdIDFormatBold             commandID = "format.bold"
	cmdIDFormatItalic           commandID = "format.italic"
	cmdIDFormatUnderline        commandID = "format.underline"
	cmdIDFormatStrike           commandID = "format.strike"
	cmdIDFormatInlineCode       commandID = "format.inline_code"
	cmdIDFormatInlineMath       commandID = "format.inline_math"
	cmdIDFormatHighlight        commandID = "format.highlight"
	cmdIDFormatForegroundColor  commandID = "format.foreground_color"
	cmdIDFormatBackgroundColor  commandID = "format.background_color"
	cmdIDFormatClearColors      commandID = "format.clear_colors"
	cmdIDFormatSuperscript      commandID = "format.superscript"
	cmdIDFormatSubscript        commandID = "format.subscript"
	cmdIDFormatLink             commandID = "format.link"
	cmdIDFormatImage            commandID = "format.image"
	cmdIDFormatPasteAsMarkdown  commandID = "format.paste_as_markdown"
	cmdIDFormatPastePlain       commandID = "format.paste_plain"
	cmdIDFormatCopyPlain        commandID = "format.copy_plain"
	cmdIDFormatClear            commandID = "format.clear"

	cmdIDTableRowAbove     commandID = "table.row_above"
	cmdIDTableRowBelow     commandID = "table.row_below"
	cmdIDTableRowDelete    commandID = "table.row_delete"
	cmdIDTableColumnLeft   commandID = "table.column_left"
	cmdIDTableColumnRight  commandID = "table.column_right"
	cmdIDTableColumnDelete commandID = "table.column_delete"
	cmdIDTableAlignLeft    commandID = "table.align_left"
	cmdIDTableAlignCenter  commandID = "table.align_center"
	cmdIDTableAlignRight   commandID = "table.align_right"
	cmdIDTableDelete       commandID = "table.delete"
	cmdIDTableFormat       commandID = "table.format"
	cmdIDTableRowDuplicate commandID = "table.row_duplicate"
	cmdIDTableRowMoveUp    commandID = "table.row_move_up"
	cmdIDTableRowMoveDown  commandID = "table.row_move_down"
	cmdIDTableSortAsc      commandID = "table.sort_asc"
	cmdIDTableSortDesc     commandID = "table.sort_desc"
	cmdIDTableAppendSum    commandID = "table.append_sum"
	cmdIDTableAppendAvg    commandID = "table.append_avg"
)

type topMenuSpec struct {
	id     gfx.ID
	zh, en string
	icon   gfx.Icon
}

var topMenuSpecs = [6]topMenuSpec{
	{fileMenuID, "文件", "File", icons.Menu},
	{paragraphMenuID, "段落", "Paragraph", icons.Pilcrow},
	{formatMenuID, "格式", "Format", icons.TextSelect},
	{viewMenuID, "显示", "View", icons.Columns2},
	{themeMenuID, "主题", "Themes", icons.Sun},
	{helpMenuID, "帮助", "Help", icons.CircleHelp},
}

type readingThemeSpec struct {
	id     commandID
	key    string
	zh, en string
}

var readingThemeSpecs = [8]readingThemeSpec{
	{cmdIDThemePaper, "paper", "素纸", "Paper"},
	{cmdIDThemeWarm, "warm", "宣暖", "Warm"},
	{cmdIDThemeMist, "mist", "云雾", "Mist"},
	{cmdIDThemePine, "pine", "松烟", "Pine"},
	{cmdIDThemeGraphite, "graphite", "石墨", "Graphite"},
	{cmdIDThemeSakura, "sakura", "樱染", "Sakura"},
	{cmdIDThemeAmber, "amber", "琥珀", "Amber"},
	{cmdIDThemeNord, "nord", "北境", "Nord"},
}

type richCopyStyleSpec struct {
	id        commandID
	controlID gfx.ID
	key       string
	zh, en    string
}

var richCopyStyleSpecs = [4]richCopyStyleSpec{
	{cmdIDRichStyleClassic, menuRichStyleClassicID, "classic", "经典简约", "Classic"},
	{cmdIDRichStyleWeChatBlue, menuRichStyleBlueID, "wechat-blue", "科技蓝", "WeChat Blue"},
	{cmdIDRichStyleEditorial, menuRichStyleEditorialID, "editorial", "雅致社论红", "Editorial"},
	{cmdIDRichStyleDarkCode, menuRichStyleDarkID, "dark-code", "暗夜 Mac 代码框", "Dark Code Box"},
}

var headingCommandIDs = [7]commandID{
	cmdIDFormatParagraph,
	cmdIDFormatHeading1,
	cmdIDFormatHeading2,
	cmdIDFormatHeading3,
	cmdIDFormatHeading4,
	cmdIDFormatHeading5,
	cmdIDFormatHeading6,
}

var calloutCommandIDs = [5]commandID{
	cmdIDFormatCalloutNote,
	cmdIDFormatCalloutTip,
	cmdIDFormatCalloutImportant,
	cmdIDFormatCalloutWarning,
	cmdIDFormatCalloutCaution,
}

type commandSpec struct {
	id        commandID
	zh, en    string
	paletteZh string
	paletteEn string
	action    keybindings.Action
	icon      gfx.Icon
	lab       labGate
	keepOpen  bool
	visible   func(commandRegistry) bool
	enabled   func(commandRegistry) bool
	checked   func(commandRegistry) bool
	run       func(commandRegistry)
	runMenu   func(commandRegistry)
}

func (s commandSpec) paletteLabels() (zh, en string) {
	zh, en = s.zh, s.en
	if s.paletteZh != "" {
		zh = s.paletteZh
	}
	if s.paletteEn != "" {
		en = s.paletteEn
	}
	return zh, en
}

// commandRegistry provides declarative lookup and execution for commands shared
// across macOS native menus, Windows/Linux in-window menus, the File/Export
// dropdowns, and the Command Palette.
type commandRegistry struct {
	state *model
}

// menuBarController owns native menu synchronization, top-bar menu trigger
// painting, File/Export dropdowns, and in-window Markdown menu popovers.
type menuBarController struct {
	state *model
}

// paletteController owns Command Palette entry building, filtering, key
// routing, and rendering.
type paletteController struct {
	state *model
}

func (m menuBarController) registry() commandRegistry {
	return commandRegistry{state: m.state}
}

func (p paletteController) registry() commandRegistry {
	return commandRegistry{state: p.state}
}

func formatSpec(id commandID, zh, en string, cmd formatCommand) commandSpec {
	return commandSpec{
		id:      id,
		zh:      zh,
		en:      en,
		action:  formatCommandAction(cmd),
		enabled: commandRegistry.canFormat,
		run:     func(r commandRegistry) { r.state.runFormat(cmd) },
	}
}

func tableActionSpec(id commandID, zh, en, paletteZh, paletteEn string, act markdownedit.TableAction) commandSpec {
	var kb keybindings.Action
	if act <= markdownedit.TableDelete {
		kb = keybindings.TableRowAbove + keybindings.Action(act)
	}
	return commandSpec{
		id:        id,
		zh:        zh,
		en:        en,
		paletteZh: paletteZh,
		paletteEn: paletteEn,
		action:    kb,
		enabled:   commandRegistry.canEditTable,
		run:       func(r commandRegistry) { r.runFormatTableAction(act) },
	}
}

func viewModeSpec(id commandID, zh, en, paletteZh, paletteEn string, mode viewMode, kb keybindings.Action, icon gfx.Icon) commandSpec {
	return commandSpec{
		id:        id,
		zh:        zh,
		en:        en,
		paletteZh: paletteZh,
		paletteEn: paletteEn,
		action:    kb,
		icon:      icon,
		enabled:   func(r commandRegistry) bool { return r.canUseViewMode(mode) },
		checked:   func(r commandRegistry) bool { return r.state.mode == mode },
		run: func(r commandRegistry) {
			if mode == readMode {
				r.toggleReadMode()
			} else {
				r.setViewMode(mode)
			}
		},
	}
}

func buildCommandSpecCatalog() []commandSpec {
	specs := []commandSpec{
		// File & Workspace
		{
			id:     cmdIDFileNew,
			zh:     "新建文档",
			en:     "New Document",
			action: keybindings.FileNew,
			icon:   icons.FilePlus2,
			run:    func(r commandRegistry) { r.state.newDocumentFromControl() },
		},
		{
			id:     cmdIDFileDailyNote,
			zh:     "打开今日日记",
			en:     "Open Today's Daily Note",
			action: keybindings.FileDailyNote,
			icon:   icons.CalendarDays,
			run:    func(r commandRegistry) { r.state.openDailyNote() },
		},
		{
			id:   cmdIDFileTemplateNote,
			zh:   "笔记模板",
			en:   "Note Template",
			icon: icons.NotebookPen,
			run:  func(r commandRegistry) { r.state.newFromTemplate(session.TemplateNote) },
		},
		{
			id:   cmdIDFileTemplateProposal,
			zh:   "方案模板",
			en:   "Proposal Template",
			icon: icons.PanelsTopLeft,
			run:  func(r commandRegistry) { r.state.newFromTemplate(session.TemplateProposal) },
		},
		{
			id:   cmdIDFileDailyTemplate,
			zh:   "自定义今日日记模板…",
			en:   "Customize Daily Note Template…",
			icon: icons.PenLine,
			run:  func(r commandRegistry) { openDailyTemplateForEdit(r.state, r.state.session.Root == "") },
		},
		{
			id:   cmdIDFileOpenWelcome,
			zh:   "打开欢迎指南",
			en:   "Open Welcome Guide",
			icon: icons.Compass,
			run:  func(r commandRegistry) { r.state.openWelcomeGuide() },
		},
		{
			id:        cmdIDFileOpenFolder,
			zh:        "打开文件夹…",
			en:        "Open Folder…",
			paletteZh: "打开文件夹",
			paletteEn: "Open Folder",
			icon:      icons.FolderOpen,
			run:       func(r commandRegistry) { r.state.openFolder() },
		},
		{
			id:      cmdIDFileCloseWorkspace,
			zh:      "关闭工作区",
			en:      "Close Workspace",
			icon:    icons.FolderX,
			enabled: func(r commandRegistry) bool { return r.state.session.Root != "" },
			run:     func(r commandRegistry) { closeWorkspace(r.state) },
		},
		{
			id:     cmdIDFileOpen,
			zh:     "打开文件…",
			en:     "Open File…",
			action: keybindings.FileOpen,
			icon:   icons.FileInput,
			run:    func(r commandRegistry) { r.state.openFiles() },
		},
		{
			id:   cmdIDFileOpenRecent,
			zh:   "最近打开…",
			en:   "Open Recent…",
			icon: icons.Clock,
			run:  func(r commandRegistry) { r.state.openRecentPanel() },
		},
		{
			id:   cmdIDFileNewWindow,
			zh:   "新窗口",
			en:   "New Window",
			icon: icons.FileText,
			run: func(r commandRegistry) {
				if err := r.state.openNewEmptyWindow(); err != nil {
					r.state.message = err.Error()
				}
			},
		},
		{
			id:        cmdIDFileLocalHistory,
			zh:        "本地历史版本…",
			en:        "Local Version History…",
			paletteZh: "本地历史版本",
			paletteEn: "Local Version History",
			icon:      icons.History,
			run:       func(r commandRegistry) { r.state.openLocalHistory() },
		},
		{
			id:      cmdIDFileSave,
			zh:      "保存",
			en:      "Save",
			action:  keybindings.FileSave,
			icon:    icons.Save,
			enabled: commandRegistry.canSave,
			run:     func(r commandRegistry) { r.state.saveActive(false) },
			runMenu: func(r commandRegistry) { r.state.saveFromFileMenu(false) },
		},
		{
			id:   cmdIDFileEncoding,
			zh:   "文档编码与换行…",
			en:   "Document Encoding and Line Endings…",
			icon: icons.Pilcrow,
			run:  func(r commandRegistry) { r.state.openDocumentEncoding() },
		},
		{
			id:   cmdIDFileRetryBackup,
			zh:   "重试草稿备份",
			en:   "Retry Draft Backup",
			icon: icons.RefreshCw,
			enabled: func(r commandRegistry) bool {
				return r.state.persistence.recovery.Active() && !r.state.persistence.recovery.Pending()
			},
			run: func(r commandRegistry) { r.state.retryBackupFromUI() },
		},
		{
			id:      cmdIDFileSaveAs,
			zh:      "另存为…",
			en:      "Save As…",
			action:  keybindings.FileSaveAs,
			icon:    icons.SaveAll,
			enabled: commandRegistry.canSave,
			run:     func(r commandRegistry) { r.state.saveActive(true) },
			runMenu: func(r commandRegistry) { r.state.saveFromFileMenu(true) },
		},

		// Export & Publish
		{
			id: cmdIDPublication,
			zh: "出版预览与检查…", en: "Publication Preview and Checks…",
			icon: icons.LayoutTemplate, enabled: commandRegistry.canExport,
			run:     func(r commandRegistry) { openPublication(r.state) },
			runMenu: func(r commandRegistry) { r.state.runFileMenuEditingAction(func() { openPublication(r.state) }) },
		},
		{
			id: cmdIDFilePrintPreview,
			zh: "打印预览…", en: "Print Preview…",
			icon:    icons.Printer,
			enabled: commandRegistry.canExport,
			run:     func(r commandRegistry) { startPrintPreview(r.state) },
			runMenu: func(r commandRegistry) { r.state.runFileMenuEditingAction(func() { startPrintPreview(r.state) }) },
		},
		{
			id:        cmdIDFileExportPDF,
			zh:        "导出 PDF…",
			en:        "Export PDF…",
			paletteZh: "导出 PDF",
			paletteEn: "Export PDF",
			icon:      icons.FileDown,
			enabled:   commandRegistry.canExport,
			run:       func(r commandRegistry) { r.state.exportActivePDF() },
			runMenu:   func(r commandRegistry) { r.state.runFileMenuEditingAction(r.state.exportActivePDF) },
		},
		{
			id:        cmdIDFileExportDOCX,
			zh:        "导出 DOCX…",
			en:        "Export DOCX…",
			paletteZh: "导出 DOCX",
			paletteEn: "Export DOCX",
			icon:      icons.FileType2,
			enabled:   commandRegistry.canExport,
			run:       func(r commandRegistry) { r.state.exportActiveDOCX() },
			runMenu:   func(r commandRegistry) { r.state.runFileMenuEditingAction(r.state.exportActiveDOCX) },
		},
		{
			id:        cmdIDFileManuscriptBinder,
			zh:        "多章成书合订导出…",
			en:        "Manuscript Binder…",
			paletteEn: "Compile Multi-Chapter Book…",
			icon:      icons.BookOpen,
			run:       func(r commandRegistry) { r.state.openManuscriptBinderModal() },
		},
		{
			id:   cmdIDFileManuscriptAudit,
			zh:   "书稿跨章一致性审计…",
			en:   "Manuscript Consistency Audit…",
			icon: icons.CircleCheck,
			lab:  labGateManuscriptAudit,
			run:  func(r commandRegistry) { r.state.panels.manuscriptBinder.openWithAudit(r.state) },
		},
		{
			id:   cmdIDFileImportCSV,
			zh:   "导入 CSV / TSV 为表格…",
			en:   "Import CSV / TSV as Table…",
			icon: icons.Table,
			lab:  labGateCSVGrid,
			run:  func(r commandRegistry) { r.state.importCSVFromPicker() },
		},
		{
			id:        cmdIDFileExportHTML,
			zh:        "导出 HTML…",
			en:        "Export HTML…",
			paletteZh: "导出 HTML",
			paletteEn: "Export HTML",
			icon:      icons.FileCode2,
			enabled:   commandRegistry.canExport,
			run:       func(r commandRegistry) { r.state.exportActiveHTML() },
			runMenu:   func(r commandRegistry) { r.state.runFileMenuEditingAction(r.state.exportActiveHTML) },
		},
		{
			id:        cmdIDFileExportPNG,
			zh:        "导出长图 (PNG)…",
			en:        "Export Long Image (PNG)…",
			paletteZh: "导出长图 PNG",
			paletteEn: "Export Long Image (PNG)",
			icon:      icons.ImageDown,
			enabled:   commandRegistry.canExport,
			run:       func(r commandRegistry) { r.state.exportActivePNG() },
			runMenu:   func(r commandRegistry) { r.state.runFileMenuEditingAction(r.state.exportActivePNG) },
		},
		{
			id:        cmdIDFileExportShareCard,
			zh:        "导出分享卡片 (PNG)…",
			en:        "Export Share Card (PNG)…",
			paletteZh: "导出分享卡片 PNG",
			paletteEn: "Export Share Card (PNG)",
			icon:      icons.ShareCard,
			enabled:   commandRegistry.canExport,
			run:       func(r commandRegistry) { r.state.exportActiveShareCard() },
			runMenu:   func(r commandRegistry) { r.state.runFileMenuEditingAction(r.state.exportActiveShareCard) },
		},
		{
			id:      cmdIDFileCopyWeChat,
			zh:      "复制到公众号",
			en:      "Copy for WeChat",
			icon:    icons.MessageCircle,
			enabled: commandRegistry.canExport,
			run:     func(r commandRegistry) { copyActiveForPublish(r.state, exporthtml.PublishWeChat) },
			runMenu: func(r commandRegistry) {
				r.state.runFileMenuEditingAction(func() { copyActiveForPublish(r.state, exporthtml.PublishWeChat) })
			},
		},
		{
			id:      cmdIDFileCopyZhihu,
			zh:      "复制到知乎",
			en:      "Copy for Zhihu",
			icon:    icons.BookMarked,
			enabled: commandRegistry.canExport,
			run:     func(r commandRegistry) { copyActiveForPublish(r.state, exporthtml.PublishZhihu) },
			runMenu: func(r commandRegistry) {
				r.state.runFileMenuEditingAction(func() { copyActiveForPublish(r.state, exporthtml.PublishZhihu) })
			},
		},
		{
			id:      cmdIDFileCopyRichGeneric,
			zh:      "复制富文本（通用）",
			en:      "Copy Rich Text (Generic)",
			icon:    icons.Copy,
			enabled: commandRegistry.canExport,
			run:     func(r commandRegistry) { copyActiveForPublish(r.state, exporthtml.PublishGeneric) },
			runMenu: func(r commandRegistry) {
				r.state.runFileMenuEditingAction(func() { copyActiveForPublish(r.state, exporthtml.PublishGeneric) })
			},
		},
		{
			id:      cmdIDFileCopyRichHTML,
			zh:      "复制为富文本 HTML",
			en:      "Copy as Rich Text HTML",
			icon:    icons.CodeXml,
			enabled: commandRegistry.canExport,
			run:     func(r commandRegistry) { r.state.copyActiveAsRichHTML() },
			runMenu: func(r commandRegistry) { r.state.runFileMenuEditingAction(r.state.copyActiveAsRichHTML) },
		},
		{
			id:       cmdIDFileTogglePDFTOC,
			zh:       "PDF 自动包含目录",
			en:       "PDF Auto Table of Contents",
			keepOpen: true,
			checked:  func(r commandRegistry) bool { return !r.state.preferences.HidePDFTOC },
			run:      commandRegistry.togglePDFTOC,
		},
		{
			id:   cmdIDFileExportSettings,
			zh:   "导出设置…",
			en:   "Export Settings…",
			icon: icons.Settings2,
			run:  func(r commandRegistry) { openSettingsClean(r.state, settingsWriting) },
		},
		{
			id:        cmdIDFileManageImages,
			zh:        "图片资源管理…",
			en:        "Manage Images…",
			paletteZh: "图片资源管理",
			paletteEn: "Manage Workspace Images",
			icon:      icons.Image,
			run:       func(r commandRegistry) { r.state.openMediaManager() },
		},
		{
			id:  cmdIDFileCleanOrphanImages,
			zh:  "清理孤立图片",
			en:  "Clean Orphan Images",
			run: func(r commandRegistry) { r.state.openMediaManager(); r.state.media.manager.orphans = true },
		},
		{
			id:        cmdIDFileVaultHealth,
			zh:        "知识库健康体检…",
			en:        "Vault Health Check…",
			paletteZh: "知识库健康体检与迁移…",
			paletteEn: "Vault Health & Portability…",
			icon:      icons.CircleCheck,
			run:       func(r commandRegistry) { r.state.openVaultHealthModal() },
		},
		{
			id:      cmdIDFileRegisterAssociations,
			zh:      "关联 .md / .csv 打开方式",
			en:      "Register .md / .csv File Associations",
			icon:    icons.Link2,
			visible: func(commandRegistry) bool { return canRegisterOSFileAssociations() },
			run:     commandRegistry.registerFileAssociations,
		},

		// Settings & Help
		{
			id:        cmdIDAppSettings,
			zh:        "偏好设置…",
			en:        "Settings…",
			paletteZh: "打开设置",
			paletteEn: "Open Settings",
			action:    keybindings.AppSettings,
			icon:      icons.Settings2,
			run:       func(r commandRegistry) { openSettingsClean(r.state, settingsGeneral) },
		},
		{
			id:  cmdIDAppSettingsImageHost,
			zh:  "打开图片上传设置",
			en:  "Open Image Upload Settings",
			run: func(r commandRegistry) { openSettingsClean(r.state, settingsImageHost) },
		},
		{
			id:  cmdIDAppSettingsSync,
			zh:  "打开备份与同步设置",
			en:  "Open Backup & Sync Settings",
			run: func(r commandRegistry) { openSettingsClean(r.state, settingsSync) },
		},
		{
			id:        cmdIDAppLabs,
			zh:        "实验室…",
			en:        "Labs…",
			paletteZh: "打开实验室设置",
			paletteEn: "Open Labs Settings",
			icon:      icons.FlaskConical,
			run:       func(r commandRegistry) { openSettingsClean(r.state, settingsLabs) },
		},
		{
			id:        cmdIDAppCheckUpdates,
			zh:        "检查更新…",
			en:        "Check for Updates…",
			paletteZh: "关于与更新",
			paletteEn: "Open About & Updates",
			icon:      icons.RefreshCw,
			run:       func(r commandRegistry) { openSettingsClean(r.state, settingsAbout) },
		},
		{
			id:        cmdIDHelpFeedback,
			zh:        "反馈问题…",
			en:        "Send Feedback…",
			paletteZh: "帮助：反馈问题…",
			paletteEn: "Help: Send Feedback…",
			icon:      icons.ExternalLink,
			run:       func(r commandRegistry) { openFeedbackIssuePage(r.state.showToast) },
		},
		{
			id:        cmdIDHelpDiagnostics,
			zh:        "导出本地诊断报告…",
			en:        "Export Diagnostic Report…",
			paletteZh: "帮助：导出本地诊断报告",
			paletteEn: "Help: Export Diagnostic Report",
			icon:      icons.Activity,
			run:       func(r commandRegistry) { r.state.aux.exportDiagnosticReport(r.state.showToast) },
		},

		// View & Writing
		viewModeSpec(cmdIDViewRendered, "排版模式", "Edit Mode", "视图：排版", "View: Edit", renderedMode, keybindings.ViewRendered, icons.PenLine),
		{
			id:        cmdIDViewSplit,
			zh:        "分栏对照模式",
			en:        "Split Mode",
			paletteZh: "视图：分栏",
			paletteEn: "View: Split",
			action:    keybindings.ViewSplit,
			icon:      icons.Columns2,
			enabled:   func(r commandRegistry) bool { return r.canUseViewMode(splitMode) },
			checked:   func(r commandRegistry) bool { return r.state.mode == splitMode },
			run:       func(r commandRegistry) { r.toggleSplitMode() },
		},
		viewModeSpec(cmdIDViewSource, "源码模式", "Source Mode", "视图：源码", "View: Source", editMode, keybindings.ViewSource, icons.CodeXml),
		viewModeSpec(cmdIDViewRead, "阅读模式", "Reading Mode", "视图：阅读", "View: Read", readMode, keybindings.ViewRead, icons.BookOpen),
		{
			id:        cmdIDViewSidebar,
			zh:        "显示侧边栏",
			en:        "Show Sidebar",
			paletteZh: "切换侧栏",
			paletteEn: "Toggle Sidebar",
			action:    keybindings.ViewSidebar,
			checked:   func(r commandRegistry) bool { return r.state.sidebar },
			run:       func(r commandRegistry) { r.state.sidebar = !r.state.sidebar },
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
			zh:        "显示大纲与反向链接",
			en:        "Show Outline & Backlinks",
			paletteZh: "切换大纲",
			paletteEn: "Toggle Outline",
			action:    keybindings.ViewOutline,
			checked:   func(r commandRegistry) bool { return r.state.outline && !r.state.aiChat.selected },
			run:       func(r commandRegistry) { r.state.aiCtrl().toggleOutlinePane() },
		},
		{
			id:  cmdIDViewQuickCapture,
			zh:  "灵感速记窗…",
			en:  "Quick Capture…",
			run: func(r commandRegistry) { r.state.openQuickCaptureModal() },
		},
		{
			id:     cmdIDAIQuickPrompt,
			zh:     "AI 快捷写作",
			en:     "AI Quick Writing",
			action: keybindings.AIQuickPrompt,
			run:    func(r commandRegistry) { r.state.aiCtrl().openAIQuickPrompt() },
		},
		{
			id:      cmdIDViewAIChat,
			zh:      "AI 助手面板",
			en:      "AI Assistant Panel",
			action:  keybindings.ViewAIChat,
			checked: func(r commandRegistry) bool { return r.state.outline && r.state.aiChat.selected },
			run:     func(r commandRegistry) { r.state.aiCtrl().toggleAIChatPanel() },
		},
		{
			id:        cmdIDViewVaultGraph,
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
			zh:      "沉浸写作",
			en:      "Distraction-Free Mode",
			checked: func(r commandRegistry) bool { return r.state.zen.active },
			run:     func(r commandRegistry) { r.state.toggleZen() },
		},
		{
			id:        cmdIDViewPresentation,
			zh:        "演示放映模式",
			en:        "Slide Presentation Mode",
			paletteZh: "切换演示放映模式",
			paletteEn: "Toggle Slide Presentation",
			enabled:   func(r commandRegistry) bool { return r.canUseViewMode(readMode) },
			checked:   func(r commandRegistry) bool { return r.state.panels.presentation.open },
			run: func(r commandRegistry) {
				if r.state.panels.presentation.open {
					r.state.closePresentation()
				} else {
					r.state.startPresentation()
				}
			},
		},
		{
			id:        cmdIDViewPinReference,
			zh:        "固定当前文档到对照栏",
			en:        "Pin Document to Reference Split",
			paletteZh: "固定/取消固定到左侧对照栏",
			paletteEn: "Toggle Pin to Reference Split",
			checked:   func(r commandRegistry) bool { return r.state.panels.refPane.open },
			run:       func(r commandRegistry) { r.state.pinCurrentToReferencePane() },
		},
		{
			id:  cmdIDViewNewWindow,
			zh:  "在独立新窗口打开当前文档",
			en:  "Open Active Note in New Window",
			run: func(r commandRegistry) { r.state.openActiveTabInNewWindow() },
		},
		{
			id:      cmdIDViewExtractSection,
			zh:      "将当前章节拆分为独立笔记",
			en:      "Extract Section to Note",
			enabled: commandRegistry.canFormat,
			run:     func(r commandRegistry) { r.state.extractCurrentSectionToNote() },
		},
		{
			id:      cmdIDViewTypographyLint,
			zh:      "中英排版精修检查",
			en:      "Check CJK/Latin Typography",
			enabled: commandRegistry.canFormat,
			run:     func(r commandRegistry) { r.state.runLocalTypographyLint() },
		},
		{
			id:  cmdIDViewToggleTheme,
			zh:  "切换明暗模式",
			en:  "Toggle Light/Dark Mode",
			run: func(r commandRegistry) { r.state.toggleTheme() },
		},
		{
			id:      cmdIDThemeLight,
			zh:      "浅色外观",
			en:      "Light Appearance",
			checked: func(r commandRegistry) bool { return currentAppearanceMode(r.state) == "light" },
			run: func(r commandRegistry) {
				r.changeFormatPreference(func(next *session.Preferences) {
					applyAppearanceMode(r.state, next, "light")
				})
			},
		},
		{
			id:      cmdIDThemeDark,
			zh:      "深色外观",
			en:      "Dark Appearance",
			checked: func(r commandRegistry) bool { return currentAppearanceMode(r.state) == "dark" },
			run: func(r commandRegistry) {
				r.changeFormatPreference(func(next *session.Preferences) {
					applyAppearanceMode(r.state, next, "dark")
				})
			},
		},
		{
			id:      cmdIDThemeSystem,
			zh:      "跟随系统外观",
			en:      "System Appearance",
			checked: func(r commandRegistry) bool { return currentAppearanceMode(r.state) == "system" },
			run: func(r commandRegistry) {
				r.changeFormatPreference(func(next *session.Preferences) {
					applyAppearanceMode(r.state, next, "system")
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
			zh:     "文内查找…",
			en:     "Find in Document…",
			action: keybindings.SearchDocument,
			run:    func(r commandRegistry) { openDocumentFind(r.state) },
		},
		{
			id:        cmdIDSearchWorkspace,
			zh:        "工作区全文搜索…",
			en:        "Search Workspace…",
			paletteZh: "工作区全文搜索",
			paletteEn: "Search Across Workspace",
			action:    keybindings.SearchWorkspace,
			run:       func(r commandRegistry) { r.state.sidebar = true; r.state.workspaceSearch.open = true },
			runMenu:   func(r commandRegistry) { r.state.openWorkspaceSearch() },
		},
		{
			id:      cmdIDNavBack,
			zh:      "返回上一位置",
			en:      "Navigate Back",
			enabled: func(r commandRegistry) bool { return r.state.navHistory.canNavigateBack() },
			run:     func(r commandRegistry) { r.state.navigateBack() },
		},
		{
			id:      cmdIDNavForward,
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

		// Sync / AI / MCP
		{
			id:      cmdIDSyncResolveConflicts,
			zh:      "解决同步冲突…",
			en:      "Resolve Sync Conflicts…",
			visible: func(r commandRegistry) bool { return len(r.state.sync.conflicts) > 0 },
			run:     func(r commandRegistry) { r.state.syncCoord().openConflicts() },
		},
		{
			id:      cmdIDAIEditorialReview,
			zh:      "AI 审校批注",
			en:      "AI Editorial Review",
			visible: func(r commandRegistry) bool { return r.state.ai.aiEnabled() },
			run:     func(r commandRegistry) { r.state.aiCtrl().runAIEditorialReview() },
		},
		{
			id:      cmdIDAIGraphLinks,
			zh:      "AI：提取双链与标签（知识图谱）",
			en:      "AI: Suggest Links & Tags (Knowledge Graph)",
			lab:     labGateGraph,
			visible: func(r commandRegistry) bool { return r.state.ai.aiEnabled() },
			run:     func(r commandRegistry) { r.state.aiCtrl().runAIGraphLinksAction() },
		},
		{
			id:      cmdIDMCPInsertResource,
			zh:      "MCP：插入外部资源到文档…",
			en:      "MCP: Insert external resource…",
			lab:     labGateMCPServer,
			visible: func(r commandRegistry) bool { return r.state.mcpCoord().resourcesEnabled() },
			run:     func(r commandRegistry) { r.state.mcpCoord().openInsertPicker() },
		},

		// Paragraph & Block Formatting
		formatSpec(cmdIDFormatPromote, "提升标题级别", "Promote Heading", cmdPromote),
		formatSpec(cmdIDFormatDemote, "降低标题级别", "Demote Heading", cmdDemote),
		formatSpec(cmdIDFormatHeadingCenter, "标题居中", "Center Heading", cmdHeadingCenter),
		formatSpec(cmdIDFormatTable, "插入表格 (3×3)", "Insert Table (3×3)", cmdTable),
		formatSpec(cmdIDFormatLegacyTable, "插入表格", "Insert Table", cmdLegacyTable),
		formatSpec(cmdIDFormatQuote, "引用", "Block Quote", cmdQuote),
		formatSpec(cmdIDFormatBullet, "无序列表", "Bullet List", cmdBullet),
		formatSpec(cmdIDFormatOrdered, "有序列表", "Ordered List", cmdOrdered),
		formatSpec(cmdIDFormatTask, "任务列表", "Task List", cmdTask),
		formatSpec(cmdIDFormatToggleTask, "切换任务完成状态", "Toggle Task", cmdToggleTask),
		formatSpec(cmdIDFormatIndent, "增加缩进", "Indent List", cmdIndent),
		formatSpec(cmdIDFormatOutdent, "减少缩进", "Outdent List", cmdOutdent),
		formatSpec(cmdIDFormatAbove, "在上方插入段落", "Insert Paragraph Above", cmdAbove),
		formatSpec(cmdIDFormatBelow, "在下方插入段落", "Insert Paragraph Below", cmdBelow),
		formatSpec(cmdIDFormatCodeBlock, "代码块", "Code Block", cmdCodeBlock),
		formatSpec(cmdIDFormatMathBlock, "公式块", "Math Block", cmdMathBlock),
		formatSpec(cmdIDFormatFlowchart, "Mermaid 流程图", "Mermaid Flowchart", cmdFlowchart),
		formatSpec(cmdIDFormatSequence, "Mermaid 时序图", "Mermaid Sequence Diagram", cmdSequence),
		formatSpec(cmdIDFormatStateDiagram, "状态图 State", "State Diagram", cmdStateDiagram),
		formatSpec(cmdIDFormatClassDiagram, "类图 Class", "Class Diagram", cmdClassDiagram),
		formatSpec(cmdIDFormatERDiagram, "实体关系 ER 图", "ER Diagram", cmdERDiagram),
		formatSpec(cmdIDFormatPieChart, "饼图 Pie", "Pie Chart", cmdPieChart),
		formatSpec(cmdIDFormatRule, "水平分割线", "Horizontal Rule", cmdRule),
		formatSpec(cmdIDFormatTOC, "内容目录 [TOC]", "Table of Contents [TOC]", cmdTOC),
		formatSpec(cmdIDFormatFrontMatter, "YAML Front Matter", "YAML Front Matter", cmdFrontMatter),
		formatSpec(cmdIDFormatFootnote, "插入脚注 [^1]", "Insert Footnote [^1]", cmdFootnote),
		{
			id:      cmdIDFormatSlashOpen,
			zh:      "快速插入菜单…",
			en:      "Quick Insert Menu…",
			action:  keybindings.SlashOpen,
			enabled: func(r commandRegistry) bool { return r.canFormat() && r.state.mode == renderedMode },
			run:     func(r commandRegistry) { r.state.startSlashMenu(true) },
		},

		// Inline Formatting
		formatSpec(cmdIDFormatBold, "加粗", "Bold", cmdBold),
		formatSpec(cmdIDFormatItalic, "斜体", "Italic", cmdItalic),
		formatSpec(cmdIDFormatUnderline, "下划线", "Underline", cmdUnderline),
		formatSpec(cmdIDFormatStrike, "删除线", "Strikethrough", cmdStrike),
		formatSpec(cmdIDFormatInlineCode, "行内代码", "Inline Code", cmdInlineCode),
		formatSpec(cmdIDFormatInlineMath, "行内公式 ($…$)", "Inline Math ($…$)", cmdInlineMath),
		formatSpec(cmdIDFormatHighlight, "高亮 (==…==)", "Highlight (==…==)", cmdHighlight),
		{id: cmdIDFormatForegroundColor, zh: "文字颜色", en: "Text color", icon: icons.Type, enabled: commandRegistry.canColorSelection, run: func(r commandRegistry) { openForegroundColor(r.state) }},
		{id: cmdIDFormatBackgroundColor, zh: "背景颜色", en: "Background color", icon: icons.Highlighter, enabled: commandRegistry.canColorSelection, run: func(r commandRegistry) { openBackgroundColor(r.state) }},
		{id: cmdIDFormatClearColors, zh: "清除颜色", en: "Clear colors", icon: icons.Eraser, enabled: commandRegistry.canColorSelection, run: func(r commandRegistry) { clearSelectionColors(r.state) }},
		formatSpec(cmdIDFormatSuperscript, "上标", "Superscript", cmdSuperscript),
		formatSpec(cmdIDFormatSubscript, "下标", "Subscript", cmdSubscript),
		formatSpec(cmdIDFormatLink, "超链接", "Link", cmdLink),
		formatSpec(cmdIDFormatImage, "插入本地图片…", "Insert Image…", cmdImage),
		{
			id:      cmdIDFormatPasteAsMarkdown,
			zh:      "粘贴为 Markdown",
			en:      "Paste as Markdown",
			enabled: commandRegistry.canFormat,
			run:     func(r commandRegistry) { _ = r.state.pasteClipboardAsMarkdown() },
		},
		{
			id:      cmdIDFormatCopyPlain,
			zh:      "复制为纯文本",
			en:      "Copy as Plain Text",
			action:  keybindings.CopyPlain,
			icon:    icons.Copy,
			enabled: func(r commandRegistry) bool { return canCopyPlain(r.state) },
			run:     func(r commandRegistry) { copyPlain(r.state, documentPlainText(r.state)) },
		},
		{
			id:      cmdIDFormatPastePlain,
			zh:      "粘贴纯文本",
			en:      "Paste as Plain Text",
			action:  keybindings.PastePlain,
			icon:    icons.FileInput,
			enabled: commandRegistry.canPastePlain,
			run:     func(r commandRegistry) { _ = pasteClipboardPlain(r.state) },
		},
		formatSpec(cmdIDFormatClear, "清除格式", "Clear Formatting", cmdClear),

		// Table Actions
		tableActionSpec(cmdIDTableRowAbove, "上方插入行", "Insert Row Above", "", "", markdownedit.RowAbove),
		tableActionSpec(cmdIDTableRowBelow, "下方插入行", "Insert Row Below", "", "", markdownedit.RowBelow),
		tableActionSpec(cmdIDTableRowDelete, "删除当前行", "Delete Row", "", "", markdownedit.RowDelete),
		tableActionSpec(cmdIDTableColumnLeft, "左侧插入列", "Insert Column Left", "", "", markdownedit.ColumnLeft),
		tableActionSpec(cmdIDTableColumnRight, "右侧插入列", "Insert Column Right", "", "", markdownedit.ColumnRight),
		tableActionSpec(cmdIDTableColumnDelete, "删除当前列", "Delete Column", "", "", markdownedit.ColumnDelete),
		tableActionSpec(cmdIDTableAlignLeft, "列左对齐", "Align Left", "", "", markdownedit.AlignLeft),
		tableActionSpec(cmdIDTableAlignCenter, "列居中对齐", "Align Center", "", "", markdownedit.AlignCenter),
		tableActionSpec(cmdIDTableAlignRight, "列右对齐", "Align Right", "", "", markdownedit.AlignRight),
		tableActionSpec(cmdIDTableDelete, "删除整张表格", "Delete Table", "", "", markdownedit.TableDelete),
		{
			id:        cmdIDTableFormat,
			zh:        "格式化表格",
			en:        "Format Table",
			paletteZh: "表格：格式化",
			paletteEn: "Table: Format",
			enabled:   commandRegistry.canEditTable,
			run:       func(r commandRegistry) { applyTableAction(r.state, markdownedit.TableFormat, false) },
			runMenu:   func(r commandRegistry) { r.runFormatTableAction(markdownedit.TableFormat) },
		},
		{
			id:        cmdIDTableRowDuplicate,
			zh:        "复制当前行",
			en:        "Duplicate Row",
			paletteZh: "表格：复制当前行",
			paletteEn: "Table: Duplicate Row",
			enabled:   commandRegistry.canEditTable,
			run:       func(r commandRegistry) { applyTableAction(r.state, markdownedit.RowDuplicate, false) },
		},
		{
			id:        cmdIDTableRowMoveUp,
			zh:        "上移当前行",
			en:        "Move Row Up",
			paletteZh: "表格：上移当前行",
			paletteEn: "Table: Move Row Up",
			enabled:   commandRegistry.canEditTable,
			run:       func(r commandRegistry) { applyTableAction(r.state, markdownedit.RowMoveUp, false) },
		},
		{
			id:        cmdIDTableRowMoveDown,
			zh:        "下移当前行",
			en:        "Move Row Down",
			paletteZh: "表格：下移当前行",
			paletteEn: "Table: Move Row Down",
			enabled:   commandRegistry.canEditTable,
			run:       func(r commandRegistry) { applyTableAction(r.state, markdownedit.RowMoveDown, false) },
		},
		tableActionSpec(cmdIDTableSortAsc, "按当前列升序排序", "Sort Column Ascending", "表格：按当前列升序排序", "Table: Sort Column Ascending", markdownedit.ColumnSortAsc),
		tableActionSpec(cmdIDTableSortDesc, "按当前列降序排序", "Sort Column Descending", "表格：按当前列降序排序", "Table: Sort Column Descending", markdownedit.ColumnSortDesc),
		tableActionSpec(cmdIDTableAppendSum, "插入数值合计行 (SUM)", "Append SUM Row", "表格：插入数值合计行 (SUM)", "Table: Append Summary Row (SUM)", markdownedit.TableAppendSumRow),
		tableActionSpec(cmdIDTableAppendAvg, "插入数值均值行 (AVG)", "Append AVG Row", "表格：插入数值均值行 (AVG)", "Table: Append Average Row (AVG)", markdownedit.TableAppendAvgRow),
	}

	// Heading levels (Paragraph + H1..H6)
	headingZH := [7]string{"正文", "一级标题 H1", "二级标题 H2", "三级标题 H3", "四级标题 H4", "五级标题 H5", "六级标题 H6"}
	for i, id := range headingCommandIDs {
		en := "Paragraph"
		if i > 0 {
			en = fmt.Sprintf("Heading %d", i)
		}
		specs = append(specs, formatSpec(id, headingZH[i], en, cmdParagraph+formatCommand(i)))
	}

	// Callouts
	calloutZH := [5]string{"提示", "技巧", "重要", "警告", "注意"}
	for i, id := range calloutCommandIDs {
		name := formatCallouts[i]
		specs = append(specs, formatSpec(id, calloutZH[i]+" [!"+name+"]", "Callout [!"+name+"]", cmdNote+formatCommand(i)))
	}

	// Built-in workbench themes
	for _, t := range readingThemeSpecs {
		themeKey := t.key
		specs = append(specs, commandSpec{
			id:        t.id,
			zh:        t.zh,
			en:        t.en,
			paletteZh: "阅读主题：" + t.zh,
			paletteEn: "Reading Theme: " + t.en,
			icon:      icons.Appearance,
			checked:   func(r commandRegistry) bool { return canonicalThemeKey(r.state.preferences.ReadingTheme) == themeKey },
			run:       func(r commandRegistry) { r.setReadingTheme(themeKey) },
		})
	}

	// Rich copy publish styles
	for _, s := range richCopyStyleSpecs {
		styleKey := s.key
		specs = append(specs, commandSpec{
			id:       s.id,
			zh:       s.zh,
			en:       s.en,
			keepOpen: true,
			checked: func(r commandRegistry) bool {
				cur := r.state.preferences.RichCopyTheme
				return cur == styleKey || (styleKey == "classic" && cur == "")
			},
			run: func(r commandRegistry) { r.setRichCopyTheme(styleKey) },
		})
	}

	return specs
}

var (
	registeredCommandSpecs []commandSpec
	commandSpecIndex       map[commandID]int
)

func init() {
	registeredCommandSpecs = buildCommandSpecCatalog()
	commandSpecIndex = make(map[commandID]int, len(registeredCommandSpecs))
	for i, spec := range registeredCommandSpecs {
		if _, dup := commandSpecIndex[spec.id]; dup {
			panic("duplicate commandRegistry ID: " + string(spec.id))
		}
		commandSpecIndex[spec.id] = i
	}
}

func (r commandRegistry) allSpecs() []commandSpec {
	return registeredCommandSpecs
}

func (r commandRegistry) spec(id commandID) (commandSpec, bool) {
	idx, ok := commandSpecIndex[id]
	if !ok {
		return commandSpec{}, false
	}
	return registeredCommandSpecs[idx], true
}

func (r commandRegistry) mustSpec(id commandID) commandSpec {
	spec, ok := r.spec(id)
	if !ok {
		panic("unknown commandRegistry ID: " + string(id))
	}
	return spec
}

func (r commandRegistry) labEnabled(gate labGate) bool {
	switch gate {
	case labGateNone:
		return true
	case labGateGraph:
		return r.state.labEnabled(labGraph)
	case labGateGhostText:
		return r.state.labEnabled(labGhostText)
	case labGateMCPServer:
		return r.state.labEnabled(labMCPServer)
	case labGateCSVGrid:
		return r.state.labEnabled(labCSVGrid)
	case labGateFocusTimer:
		return r.state.labEnabled(labFocusTimer)
	case labGateManuscriptAudit:
		return r.state.labEnabled(labManuscriptAudit)
	default:
		return false
	}
}

func (r commandRegistry) visible(id commandID) bool {
	spec := r.mustSpec(id)
	if !r.labEnabled(spec.lab) {
		return false
	}
	if spec.visible != nil {
		return spec.visible(r)
	}
	return true
}

func (r commandRegistry) enabled(id commandID) bool {
	spec := r.mustSpec(id)
	if spec.enabled != nil {
		return spec.enabled(r)
	}
	return true
}

func (r commandRegistry) checked(id commandID) bool {
	spec := r.mustSpec(id)
	if spec.checked != nil {
		return spec.checked(r)
	}
	return false
}

func (r commandRegistry) execute(id commandID) {
	spec := r.mustSpec(id)
	if spec.run != nil {
		r.state.chrome.noteCommand(id)
		spec.run(r)
	}
}

func (r commandRegistry) executeFromMenu(id commandID) {
	spec := r.mustSpec(id)
	r.state.chrome.noteCommand(id)
	if spec.runMenu != nil {
		spec.runMenu(r)
		return
	}
	if spec.run != nil {
		spec.run(r)
	}
}

func (r commandRegistry) shortcutLabel(action keybindings.Action) string {
	if action == keybindings.ViewSource {
		// Menus and the palette only enter source mode, so they show the
		// first key that does the same, not the Typora round-trip key. A
		// label is not replayed, so a function key is shown too.
		toggle, hasToggle := r.state.preferences.Shortcuts.Style().SourceToggleChord()
		for _, chord := range r.state.preferences.Shortcuts.Chords(action) {
			if !hasToggle || chord != toggle {
				return keycapLabel(chord)
			}
		}
		return ""
	}
	return r.state.keybindingLabel(action)
}

func (r commandRegistry) menuChord(action keybindings.Action) keymap.Chord {
	if action == keybindings.None {
		return keymap.Chord{}
	}
	shortcuts := r.state.preferences.Shortcuts
	chords := shortcuts.Chords(action)
	if len(chords) == 0 {
		return keymap.Chord{}
	}
	c := chords[0]
	if action == keybindings.ViewSource {
		return sourceMenuChord(shortcuts, chords)
	}
	if c.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) == 0 {
		return keymap.Chord{}
	}
	return c
}

// sourceMenuChord is the chord the Source Mode menu item carries. A native
// menu replays its chord through the shortcut handler before running the
// item, so the item must never carry the Typora chord that toggles back out
// of source mode. It takes the first effective chord that is not that toggle
// and that resolves to Source Mode alone; with none, the item has no chord
// and choosing it only enters source mode.
func sourceMenuChord(shortcuts keybindings.Overrides, chords []keymap.Chord) keymap.Chord {
	toggle, hasToggle := shortcuts.Style().SourceToggleChord()
	for _, chord := range chords {
		if hasToggle && chord == toggle {
			continue
		}
		if chord.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl|gfx.ModifierAlt) == 0 {
			continue
		}
		safe := true
		for context := keybindings.ContextGlobal; context <= keybindings.ContextSource; context++ {
			if shortcuts.ResolveChord(chord, context) != keybindings.ViewSource {
				safe = false
				break
			}
		}
		if safe {
			return chord
		}
	}
	return keymap.Chord{}
}

// toggleSourceFromShortcut is the Typora style's source-mode round trip: the
// style's own chord enters source mode from an editable Markdown document
// and, pressed again, returns to the mode it came from. Other chords, other
// styles, menus and the palette only enter source mode.
func (r commandRegistry) toggleSourceFromShortcut(event gfx.KeyEvent) (bool, gfx.EventResult) {
	state := r.state
	toggle, ok := state.preferences.Shortcuts.Style().SourceToggleChord()
	pressed, valid := keymap.FromEvent(event)
	if !ok || !valid || keybindings.Normalize(pressed) != toggle {
		return false, gfx.EventResult{}
	}
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return false, gfx.EventResult{}
	}
	memory := &state.chrome.sourceReturn
	memory.keepOnly(state.session.Tabs)
	if state.mode != editMode {
		from := state.mode
		r.setViewMode(editMode)
		if state.mode == editMode {
			memory.remember(current, from)
			return true, gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
		}
		return true, gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	target := renderedMode
	if mode, found := memory.lookup(current); found && r.canUseViewMode(mode) {
		target = mode
	}
	if !r.canUseViewMode(target) {
		return true, gfx.EventResult{Handled: true, Repaint: true, Focus: sourceID}
	}
	r.setViewMode(target)
	if state.mode == target {
		memory.forget(current)
	}
	return true, gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
}

func openSettingsClean(state *model, section settingsSection) {
	if state.panels.presentation.open {
		state.closePresentation()
	}
	if state.panels.vaultHealth.open {
		state.closeVaultHealthModal()
	}
	if state.panels.changeset.open {
		state.rejectAllChangeset()
	}
	if state.panels.vaultGraph.open {
		state.closeVaultGraphModal()
	}
	if state.panels.manuscriptBinder.open {
		state.closeManuscriptBinderModal()
	}
	state.openSettingsSection(section)
}

func (r commandRegistry) runNativeAction(action func(commandRegistry)) func() gfx.EventResult {
	base := r.state
	return func() gfx.EventResult {
		target := activeWindowModel(base)
		if target == nil {
			target = base
		}
		defer target.runtime.enterUI()()
		action(commandRegistry{state: target})
		target.invalidator.Invalidate()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
}

func (r commandRegistry) nativeItem(id commandID) app.MenuBarItem {
	spec := r.mustSpec(id)
	return r.nativeItemDisabled(id, spec.enabled != nil && !spec.enabled(r))
}

func (r commandRegistry) nativeItemDisabled(id commandID, disabled bool) app.MenuBarItem {
	spec := r.mustSpec(id)
	return app.MenuBarItem{
		Title:    r.state.local(spec.zh, spec.en),
		Shortcut: r.menuChord(spec.action),
		Disabled: disabled,
		Checked:  spec.checked != nil && spec.checked(r),
		OnSelect: r.runNativeAction(func(ar commandRegistry) { ar.executeFromMenu(id) }),
	}
}

func (r commandRegistry) fileEntry(controlID gfx.ID, id commandID) fileMenuEntry {
	spec := r.mustSpec(id)
	opt := components.DropdownMenuItem{
		ID:       controlID,
		Label:    r.state.local(spec.zh, spec.en),
		Icon:     spec.icon,
		Shortcut: r.shortcutLabel(spec.action),
		Disabled: spec.enabled != nil && !spec.enabled(r),
	}
	if spec.checked != nil {
		opt.Kind = components.DropdownMenuCheckbox
		opt.Checked = spec.checked(r)
	}
	return fileMenuEntry{
		keepOpen: spec.keepOpen,
		option:   opt,
		action:   func() { r.executeFromMenu(id) },
	}
}

func (r commandRegistry) dropdownItem(controlID gfx.ID, id commandID) markdownMenuItem {
	spec := r.mustSpec(id)
	return r.dropdownItemDisabled(controlID, id, spec.enabled != nil && !spec.enabled(r))
}

func (r commandRegistry) dropdownItemDisabled(controlID gfx.ID, id commandID, disabled bool) markdownMenuItem {
	spec := r.mustSpec(id)
	item := markdownMenuItem{
		option: components.DropdownMenuItem{
			ID:       controlID,
			Label:    r.state.local(spec.zh, spec.en),
			Shortcut: r.shortcutLabel(spec.action),
			Disabled: disabled,
		},
		action: func() { r.executeFromMenu(id) },
	}
	if spec.checked != nil {
		item = item.checked(spec.checked(r))
	}
	return item
}

func (r commandRegistry) dropdownItemWithIcon(controlID gfx.ID, id commandID) markdownMenuItem {
	item := r.dropdownItem(controlID, id)
	item.option.Icon = r.mustSpec(id).icon
	return item
}

func (r commandRegistry) paletteEntry(id commandID) paletteEntry {
	spec := r.mustSpec(id)
	zh, en := spec.paletteLabels()
	return paletteEntry{
		zh:       zh,
		en:       en,
		shortcut: r.shortcutLabel(spec.action),
		run:      func() { r.execute(id) },
	}
}

func (r commandRegistry) canSave() bool {
	current := r.state.session.Current()
	return current != nil && !current.ReadOnly()
}

func (r commandRegistry) canExport() bool {
	current := r.state.session.Current()
	return current != nil && !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind)
}

func (r commandRegistry) canFormat() bool {
	return r.state.canFormatMarkdown()
}

func (r commandRegistry) canColorSelection() bool {
	_, _, ok := selectionColorSourceSelection(r.state)
	return ok
}

func (r commandRegistry) canEditTable() bool {
	if _, ok := r.state.csvBinding(r.state.session.Current()); ok {
		return r.state.table.active && r.state.mode == renderedMode
	}
	if !r.state.canFormatMarkdown() {
		return false
	}
	_, _, ok := r.formatTableCell(r.state.formatContext())
	return ok
}

func (r commandRegistry) canUseViewMode(mode viewMode) bool {
	current := r.state.session.Current()
	return mode == editMode || current != nil && !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind && mode != splitMode)
}

func (r commandRegistry) toggleSplitMode() {
	if r.state.mode == splitMode {
		if r.canUseViewMode(renderedMode) {
			r.setViewMode(renderedMode)
		} else {
			r.setViewMode(editMode)
		}
		return
	}
	r.setViewMode(splitMode)
}

func (r commandRegistry) setViewMode(mode viewMode) {
	state := r.state
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		state.focusRequest = focus
		return
	}
	if !r.canUseViewMode(mode) || !(activeSurfaceController{state: state}).FlushDraft() {
		return
	}
	state.sourceLocation.clearIfClean(&state.sourceLocation)
	if state.mode != mode {
		(activeSurfaceController{state: state}).DeactivateAll()
	}
	if state.mode != mode {
		state.stopPreviewGlide()
		if state.aux.diag != nil {
			state.aux.diag.IncModeSwitch()
		}
	}
	if mode == editMode {
		if _, ok := state.csvBinding(state.session.Current()); ok {
			state.switchCSVTableBackToRaw()
			return
		}
	}
	if state.mode == editMode && mode != editMode {
		// Leaving source mode any other way ends the Typora round trip.
		state.chrome.sourceReturn.forget(state.session.Current())
	}
	if mode == readMode && state.mode != readMode {
		state.chrome.modeBeforeLock = state.mode
		state.chrome.hasModeBeforeLock = true
	}
	state.mode = mode
	if current := state.session.Current(); current != nil && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind) && !current.ReadOnly() {
		state.chrome.preferredMarkdownMode = mode
		state.chrome.hasPreferredMarkdownMode = true
		state.chrome.forcedSourceMode = false
	}
	if mode != readMode {
		state.readingSelection.Clear()
		state.readingDragging = false
	}
	state.chrome.fontWheelDelta = 0
	if mode == editMode || mode == splitMode {
		state.deferEditingFocus()
	}
}

func (r commandRegistry) toggleReadMode() {
	mode := readMode
	if r.state.mode == readMode {
		mode = renderedMode
		if r.state.chrome.hasModeBeforeLock && r.canUseViewMode(r.state.chrome.modeBeforeLock) {
			mode = r.state.chrome.modeBeforeLock
		}
	}
	r.setViewMode(mode)
}

func (r commandRegistry) changeFormatPreference(update func(*session.Preferences)) {
	next := r.state.preferences
	update(&next)
	r.state.changeSettings(next)
}

func (r commandRegistry) setReadingTheme(themeKey string) {
	r.changeFormatPreference(func(next *session.Preferences) { next.ReadingTheme = themeKey })
}

func (r commandRegistry) setRichCopyTheme(styleKey string) {
	r.changeFormatPreference(func(next *session.Preferences) { next.RichCopyTheme = styleKey })
}

func (r commandRegistry) togglePDFTOC() {
	r.changeFormatPreference(func(next *session.Preferences) { next.HidePDFTOC = !next.HidePDFTOC })
}

func (r commandRegistry) disableGhostText() {
	r.changeFormatPreference(func(next *session.Preferences) {
		next.Labs.GhostText = false
		next.AIGhostText = false
	})
	r.state.aiCtrl().clearAIGhost()
}

func (r commandRegistry) registerFileAssociations() {
	if err := registerOSFileAssociations(); err != nil {
		message := r.state.local("文件关联失败：", "Association failed: ") + err.Error()
		r.state.showToast(message, message)
		return
	}
	r.state.showToast("已注册当前用户 .md / .csv 打开方式", "Registered .md / .csv file associations")
}

func (r commandRegistry) formatTableCell(context formatContext) (row, column int, ok bool) {
	state := r.state
	if context.block.Kind != markdownedit.Table || !markdownedit.CanEditTable([]byte(context.source), context.block) {
		return 0, 0, false
	}
	if state.mode == renderedMode && state.table.active {
		return state.table.row, state.table.column, state.table.structured
	}
	start := formatLineStart(context.source, context.caret)
	for _, cell := range context.block.Cells {
		if cell.Start < start || cell.Start > formatLineEnd(context.source, start) {
			continue
		}
		if cell.Start > context.caret {
			if cell.Column == 0 {
				return cell.Row, 0, true
			}
			break
		}
		row, column = cell.Row, cell.Column
	}
	return row, column, true
}

func (r commandRegistry) runFormatTableAction(action markdownedit.TableAction) {
	state := r.state
	if _, ok := state.csvBinding(state.session.Current()); ok {
		state.focusRequest = applyTableAction(state, action, false).Focus
		return
	}
	if !state.canFormatMarkdown() || state.refuseComposingFormat() {
		return
	}
	if state.mode == renderedMode && state.table.active {
		state.focusRequest = applyTableAction(state, action, false).Focus
		return
	}
	context := state.formatContext()
	row, column, ok := r.formatTableCell(context)
	if !ok {
		return
	}
	patch, err := markdownedit.PatchTable([]byte(context.source), context.block, row, column, action)
	if err != nil {
		state.message = err.Error()
		return
	}
	caret := patch.Cell.Start
	if patch.Text == "" {
		caret = patch.Start
	}
	state.commitFormat(context, patch.Start, patch.End, patch.Text, caret, patch.Start, "", -1)
}
