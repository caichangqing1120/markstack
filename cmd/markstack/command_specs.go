package main

import (
	"markstack/internal/desktopintegration"
	"markstack/internal/exporthtml"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
)

func commandSpecsFileWorkspace() []commandSpec {
	return []commandSpec{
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
	}
}

func commandSpecsExportPublish() []commandSpec {
	return []commandSpec{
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
			visible: func(commandRegistry) bool { return desktopintegration.CanRegisterOSFileAssociations() },
			run:     commandRegistry.registerFileAssociations,
		},
	}
}

func commandSpecsSettingsHelp() []commandSpec {
	return []commandSpec{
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
	}
}
