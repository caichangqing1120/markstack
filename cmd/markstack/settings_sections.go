package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/desktopintegration"
	"markstack/internal/i18n"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/themepack"
)

func colorToHex24(c ui.Color) uint32 {
	clampByte := func(v float32) uint32 {
		if v <= 0 {
			return 0
		}
		if v >= 1 {
			return 255
		}
		return uint32(v*255 + 0.5)
	}
	return (clampByte(c.Red) << 16) | (clampByte(c.Green) << 8) | clampByte(c.Blue)
}

func customThemePreviewSpec(pack CustomThemePack) themepack.Family {
	lightBase := workbenchPaletteForSpec(builtinThemeFamilies[0], false)
	darkBase := workbenchPaletteForSpec(builtinThemeFamilies[0], true)
	lightPal := applyCustomWorkbenchPaletteForPack(pack, false, lightBase)
	darkPal := applyCustomWorkbenchPaletteForPack(pack, true, darkBase)
	toVariant := func(p colors) themepack.Variant {
		return themepack.Variant{
			Paper:        colorToHex24(p.background),
			Sidebar:      colorToHex24(p.sidebar),
			Bar:          colorToHex24(p.bar),
			Elevated:     colorToHex24(p.elevated),
			Well:         colorToHex24(p.well),
			Ink:          colorToHex24(p.ink),
			InkSecondary: colorToHex24(p.inkSecondary),
			Muted:        colorToHex24(p.muted),
			Accent:       colorToHex24(p.accent),
			AccentFill:   colorToHex24(p.accentFill),
		}
	}
	return themepack.Family{
		Key:   pack.Key,
		Zh:    pack.Name,
		En:    pack.Name,
		Light: toVariant(lightPal),
		Dark:  toVariant(darkPal),
	}
}

func builtinThemeControlIDs() [8]gfx.ID {
	return [8]gfx.ID{
		readingStandardID,  // paper
		readingSoftID,      // warm
		readingGitHubID,    // mist
		readingPineID,      // pine
		readingGraphiteID,  // graphite
		readingSakuraID,    // sakura
		readingParchmentID, // amber
		readingNordID,      // nord
	}
}

func (view settingsView) paintThemeCardsGrid(topLeft ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences
	dark := effectiveDarkMode(state)
	activeKey := themepack.CanonicalKey(prefs.ReadingTheme)

	const cols = 4
	const gap = float32(8)
	cardH := view.themeCardH()
	cardW := max(48, (topLeft.Width-float32(cols-1)*gap)/float32(cols))

	ids := builtinThemeControlIDs()
	for index, spec := range builtinThemeFamilies {
		col := index % cols
		row := index / cols
		box := ui.Rect{
			X:      topLeft.X + float32(col)*(cardW+gap),
			Y:      topLeft.Y + float32(row)*(cardH+gap),
			Width:  cardW,
			Height: cardH,
		}
		themeKey := spec.Key
		active := activeKey == themeKey
		title := local(spec.Zh, spec.En)
		paintThemePreviewCard(view.canvas, ids[index], box, spec, dark, active, true, title, view.palette, func() {
			view.change(func(next *session.Preferences) { next.ReadingTheme = themeKey })
		})
	}

	customs := state.chrome.workspaceThemes(state.session.Root, state.settingsStore)
	for cIdx, pack := range customs {
		slot := len(builtinThemeFamilies) + cIdx
		col := slot % cols
		row := slot / cols
		box := ui.Rect{
			X:      topLeft.X + float32(col)*(cardW+gap),
			Y:      topLeft.Y + float32(row)*(cardH+gap),
			Width:  cardW,
			Height: cardH,
		}
		themeKey := pack.Key
		active := prefs.ReadingTheme == themeKey
		spec := customThemePreviewSpec(pack)
		paintThemePreviewCard(view.canvas, readingCustomThemes.At(cIdx), box, spec, dark, active, true, pack.Name, view.palette, func() {
			view.change(func(next *session.Preferences) { next.ReadingTheme = themeKey })
		})
	}
}

func (view settingsView) paintGeneral(bounds ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences
	rowH, subRowH := view.rowH(), view.subRowH()

	// 1. 3-way Appearance Mode & 2x4 Whole-Workbench Theme Preview Cards
	appCard := view.group(bounds, local("外观与配色", "Appearance & Theme"), 1)
	iconButton(view.canvas, themeDirectoryID, icons.Folder, "", local("打开用户主题目录", "Open user theme directory"), ui.Rect{X: bounds.X + bounds.Width - 26, Y: bounds.Y - 3, Width: 24, Height: 22}, false, false, view.palette, func() {
		openUserThemeDirectory(state.settingsStore, &state.settings, state.local)
	})
	view.segments(view.rowAt(appCard, appCard.Y, rowH, false, local("外观模式", "Appearance"), "", settingsLongControl), state.preferences.AppearanceChoice(state.dark), []settingOption{
		{appearanceLightID, "light", local("浅色", "Light"), local("使用浅色外观", "Use light appearance")},
		{appearanceDarkID, "dark", local("深色", "Dark"), local("使用深色外观", "Use dark appearance")},
		{appearanceSystemID, "system", local("跟随系统", "System"), local("跟随系统外观", "Follow system appearance")},
	}, true, func(value string) {
		view.change(func(next *session.Preferences) {
			applyAppearanceMode(next, value, state.dark)
		})
	})
	gridTop := ui.Rect{
		X:     bounds.X,
		Y:     bounds.Y + view.groupHeight(1, 0) + 10,
		Width: bounds.Width,
	}
	view.paintThemeCardsGrid(gridTop)
	bounds.Y = gridTop.Y + view.swatchesH() + view.groupGap()

	// 2. Language & Workspace Card (including user-requested titlebar .md extension toggle)
	card := view.groupSized(bounds, local("语言与工作台", "Language & Workspace"), 3*rowH+3*subRowH)
	y := card.Y
	view.languageOptions(view.rowAt(card, y, rowH, false, local("界面语言", "Language"), "", settingsLongControl))
	y += 2 * rowH

	options := []settingOption{
		{textSmallID, "small", local("小", "Small"), ""},
		{textMediumID, "medium", local("中", "Medium"), ""},
		{textLargeID, "large", local("大", "Large"), ""},
	}
	presetWidth := float32(172)
	for _, option := range options {
		labelWidth := view.canvas.TextWidthWeight(option.caption, view.palette.textSize(12), gfx.WeightSemibold)
		presetWidth = max(presetWidth, 3*(labelWidth+10)+4)
	}
	row := view.rowAt(card, y, rowH, true, local("界面字号", "UI text size"), "", presetWidth+130)
	presets := row
	presets.Width = max(0, row.Width-130)
	preset := prefs.UITextSize
	if prefs.UIZoom != 0 {
		preset = ""
	}
	view.options(presets, preset, options, func(next *session.Preferences, value string) { next.UITextSize, next.UIZoom = value, 0 })
	value := int(state.preferences.UISize(session.DefaultUISize) + 0.5)
	buttons := ui.Rect{X: row.Right() - 120, Y: row.Y, Width: 120, Height: row.Height}
	view.canvas.Rounded(buttons, radiusMD, view.palette.well)
	button := ui.Rect{X: buttons.X + 2, Y: buttons.Y + 2, Width: 28, Height: buttons.Height - 4}
	iconButton(view.canvas, uiSizeDecreaseID, icons.Minus, "", i18n.Text(state.effectiveLocale(), "ui.zoom.interface.decrease"), button, false, value <= session.MinUISize, view.palette, func() { state.zoomInterface(-1) })
	view.center(strconv.Itoa(value)+" px", buttons.Inset(gfx.Insets{Left: 28, Right: 28}), 12, gfx.WeightSemibold, view.palette.ink)
	button.X = buttons.Right() - 30
	iconButton(view.canvas, uiSizeIncreaseID, icons.Plus, "", i18n.Text(state.effectiveLocale(), "ui.zoom.interface.increase"), button, false, value >= session.MaxUISize, view.palette, func() { state.zoomInterface(1) })
	y += rowH

	hideExtLabel := local("单文档顶栏隐藏 .md 后缀", "Hide .md extension in titlebar")
	hideExtDesc := local("仅打开 1 篇文档时在顶栏隐藏 .md 后缀，文件树仍显示完整文件名", "Hide .md suffix in single-document titlebar while keeping full names in file tree")
	view.toggle(hideTitleExtID, view.rowAt(card, y, subRowH, true, hideExtLabel, hideExtDesc, 48), hideExtLabel, !prefs.ShowTitleExt, func(next *session.Preferences) {
		next.ShowTitleExt = !next.ShowTitleExt
	})
	y += subRowH

	alwaysTabsLabel := local("始终显示标签栏", "Always show tab bar")
	view.toggle(alwaysShowTabsID, view.rowAt(card, y, subRowH, true, alwaysTabsLabel, local("仅打开 1 篇文档时也保持标签栏常驻", "Keep the tab bar visible even for a single open document"), 48), alwaysTabsLabel, prefs.AlwaysShowTabs, func(next *session.Preferences) {
		next.AlwaysShowTabs = !next.AlwaysShowTabs
	})
	y += subRowH

	tabNumLabel := local("显示标签编号", "Show tab numbers")
	view.toggle(tabNumbersID, view.rowAt(card, y, subRowH, true, tabNumLabel, local("在标签标题前显示序号，配合 Alt+1..9 快捷切换", "Display 1–9 tab indices for Alt+1..9 switching"), 48), tabNumLabel, prefs.ShowTabNumbers, func(next *session.Preferences) {
		next.ShowTabNumbers = !next.ShowTabNumbers
	})

	// 3. Data & System Integration Card (Restore defaults lives quietly at the bottom-left of the navigation rail)
	bounds.Y += view.groupHeight(3, 3) + view.groupGap()
	bounds.Y = view.paintWorkbenchPreferences(bounds)
	card = view.group(bounds, local("数据与系统集成", "Data & System Integration"), integrationRows())
	openLabel := local("打开配置目录", "Open settings folder")
	cliLabel := local("安装 markstack 命令", "Install 'markstack' CLI")
	actionW := max(settingsShortControl, view.palette.scaled(182))
	view.buttonVariant(configDirectoryID, openLabel, icons.ExternalLink, view.row(card, 0, local("配置文件", "Configuration files"), actionW), btnSecondary, true, state.openConfigDirectory)
	view.buttonVariant(installCLICommandID, cliLabel, icons.Code, view.row(card, 1, local("终端命令行启动", "Terminal CLI launcher"), actionW), btnSecondary, true, state.installCLICommand)
	if canConfigureFolderMenu() {
		label := i18n.Text(state.effectiveLocale(), "ui.folder.context.menu")
		if runtime.GOOS == "linux" {
			label += " (GNOME / KDE)"
		}
		enabled := state.settings.folderMenuEnabled
		if view.switchControl(controlTree.ID(page, "folder-context-menu"), view.row(card, 2, label, 48), label, enabled, true) {
			err := desktopintegration.SetFolderMenu(!enabled, i18n.Text(state.effectiveLocale(), "ui.folder.open.with.markstack"))
			state.settings.folderMenuEnabled = desktopintegration.FolderMenuEnabled()
			if err != nil {
				state.settings.feedback = i18n.Text(state.effectiveLocale(), "ui.folder.context.error", err)
			} else {
				state.settings.feedback = ""
			}
		}
		caption := i18n.Text(state.effectiveLocale(), "ui.default.markdown.choose")
		if runtime.GOOS == "linux" {
			caption = i18n.Text(state.effectiveLocale(), "ui.default.markdown.apply")
		}
		label = i18n.Text(state.effectiveLocale(), "ui.default.markdown.editor")
		view.buttonVariant(controlTree.ID(page, "markdown-default-editor"), caption, icons.ExternalLink, view.row(card, 3, label, actionW), btnSecondary, !state.settings.choosingDefaultApp, state.chooseDefaultEditor)
	}
}

func (state *model) chooseDefaultEditor() {
	if state.settings.choosingDefaultApp {
		return
	}
	state.settings.choosingDefaultApp = true
	state.settings.feedback = ""
	state.invalidator.Invalidate()
	go func() {
		err := desktopintegration.ChooseMarkdownDefault()
		_ = state.dispatchUIAsync(context.Background(), func() {
			state.settings.choosingDefaultApp = false
			if !state.settingsOpen || state.settings.section != settingsGeneral {
				return
			}
			locale := state.effectiveLocale()
			if err != nil {
				state.settings.feedback = i18n.Text(locale, "ui.association.failed") + err.Error()
			} else if runtime.GOOS == "linux" {
				state.settings.feedback = i18n.Text(locale, "ui.default.markdown.applied")
			} else {
				state.settings.feedback = i18n.Text(locale, "ui.default.markdown.settings")
			}
		})
	}()
}

func canConfigureFolderMenu() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "linux"
}

func integrationRows() int {
	if canConfigureFolderMenu() {
		return 4
	}
	return 2
}

func (view settingsView) paintWorkbenchPreferences(bounds ui.Rect) float32 {
	prefs, local := view.state.preferences, view.state.local
	card := view.groupSized(bounds, local("启动与文件", "Startup & Files"), 3*view.rowH()+3*view.subRowH())
	y := card.Y
	startup := prefs.StartupBehavior
	if startup == "restore" {
		startup = ""
	}
	view.options(view.rowAt(card, y, view.rowH(), false, local("启动时", "On startup"), "", settingsLongControl), startup, []settingOption{
		{startupRestoreID, "", local("恢复会话", "Restore session"), ""},
		{startupBlankID, "blank", local("空白文档", "Blank document"), local("未保存草稿始终恢复", "Unsaved drafts always recover")},
	}, func(next *session.Preferences, value string) { next.StartupBehavior = value })
	y += view.rowH()
	policy := prefs.ExternalChangePolicy
	if policy == "prompt" {
		policy = ""
	}
	view.options(view.rowAt(card, y, view.rowH(), true, local("磁盘文件变化", "External changes"), "", settingsLongControl), policy, []settingOption{
		{externalPromptID, "", local("先询问", "Ask first"), ""},
		{externalReloadID, "auto_reload", local("自动重载", "Auto-reload"), local("只重载没有编辑的文档", "Reload only unedited documents")},
	}, func(next *session.Preferences, value string) { next.ExternalChangePolicy = value })
	y += view.rowH()
	label := local("单文档模式", "Single document mode")
	view.toggle(singleDocumentModeID, view.rowAt(card, y, view.subRowH(), true, label, local("替换干净标签；未保存草稿始终保留", "Replace clean tabs; keep all unsaved drafts"), 48), label, prefs.SingleDocumentMode, func(next *session.Preferences) { next.SingleDocumentMode = !next.SingleDocumentMode })
	y += view.subRowH()
	label = local("切换应用时保存", "Save when leaving the app")
	view.toggle(saveOnBlurID, view.rowAt(card, y, view.subRowH(), true, label, local("只保存已命名稿，不提交输入法组合", "Save named files; leave IME composition untouched"), 48), label, prefs.AutoSaveOnBlur, func(next *session.Preferences) { next.AutoSaveOnBlur = !next.AutoSaveOnBlur })
	y += view.subRowH()
	label = local("外部文档以阅读模式打开", "Open external files for reading")
	view.toggle(externalReadModeID, view.rowAt(card, y, view.subRowH(), true, label, local("仅新开的系统、命令行及拖入文档", "Only new files from the OS, CLI, or drag and drop"), 48), label, prefs.OpenExternalInReadMode, func(next *session.Preferences) { next.OpenExternalInReadMode = !next.OpenExternalInReadMode })
	y += view.subRowH()
	closeBehavior := prefs.CloseBehavior
	if closeBehavior == "quit" {
		closeBehavior = ""
	}
	view.options(view.rowAt(card, y, view.rowH(), true, local("关闭窗口时", "When closing a window"), "", settingsLongControl), closeBehavior, []settingOption{
		{controlTree.ID(page, "close-quit"), "", local("正常关闭", "Close normally"), local("未保存内容继续按原流程确认", "Keep the existing unsaved-change confirmation")},
		{controlTree.ID(page, "close-minimize"), "minimize", local("最小化", "Minimize"), local("窗口和草稿继续保留；退出命令仍退出", "Keep the window and drafts; Quit still exits")},
	}, func(next *session.Preferences, value string) { next.CloseBehavior = value })
	bounds.Y = card.Y + card.Height + view.groupGap()
	card = view.groupSized(bounds, local("导航与专注", "Navigation & Focus"), 5*view.subRowH())
	y = card.Y
	label = local("打开文档时显示大纲", "Show outline when opening a file")
	view.toggle(outlineAutoOpenID, view.rowAt(card, y, view.subRowH(), false, label, local("文档包含标题时自动展开大纲", "Open the outline for documents with headings"), 48), label, prefs.OutlineAutoOpen, func(next *session.Preferences) { next.OutlineAutoOpen = !next.OutlineAutoOpen })
	y += view.subRowH()
	label = local("保持工具栏清晰", "Keep toolbar controls visible")
	view.toggle(disableQuietChromeID, view.rowAt(card, y, view.subRowH(), true, label, local("输入时不淡化顶部工具与状态信息", "Keep controls at full contrast while typing"), 48), label, prefs.DisableQuietChrome, func(next *session.Preferences) { next.DisableQuietChrome = !next.DisableQuietChrome })
	y += view.subRowH()
	label = local("导航列表隐藏 .md 后缀", "Hide .md suffix in navigation")
	view.toggle(hideNavigationExtID, view.rowAt(card, y, view.subRowH(), true, label, local("标签、文件树、最近与命令面板；真实路径不变", "Tabs, files, recents, and palette; real paths stay intact"), 48), label, prefs.HideNavigationExtensions, func(next *session.Preferences) { next.HideNavigationExtensions = !next.HideNavigationExtensions })
	y += view.subRowH()
	label = local("隐藏空文件夹", "Hide empty folders")
	view.toggle(controlTree.ID(page, "prune-empty-folders"), view.rowAt(card, y, view.subRowH(), true, label, local("保留含代码、HTML 文档和尚未加载的目录", "Keep folders containing code, HTML documents, or unloaded content"), 48), label, prefs.PruneEmptyFolders, func(next *session.Preferences) { next.PruneEmptyFolders = !next.PruneEmptyFolders })
	y += view.subRowH()
	label = local("将目录合并到文件侧栏", "Merge outline into file sidebar")
	view.toggle(controlTree.ID(page, "outline-in-sidebar"), view.rowAt(card, y, view.subRowH(), true, label, local("在左侧以文件 / 目录标签切换，避免三栏并列", "Switch between Files and Outline in the left sidebar instead of using a third column"), 48), label, prefs.OutlineInSidebar, func(next *session.Preferences) { next.OutlineInSidebar = !next.OutlineInSidebar })
	bounds.Y = card.Y + card.Height + view.groupGap()
	return view.paintEditorBehavior(bounds)
}

func (view settingsView) paintWriting(bounds ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences
	rowH, subRowH := view.rowH(), view.subRowH()
	card := view.groupSized(bounds, local("写作与编辑", "Writing & Editing"), 8*rowH+2*subRowH)
	stepperAt := func(y float32, divider bool, size int, label, minus, plus string, decrease, increase gfx.ID, apply func(*session.Preferences, int)) {
		row := view.rowAt(card, y, rowH, divider, label, "", 116)
		view.canvas.Rounded(row, radiusMD, view.palette.well)
		button := ui.Rect{X: row.X + 2, Y: row.Y + 2, Width: 28, Height: row.Height - 4}
		iconButton(view.canvas, decrease, icons.Minus, "", minus, button, false, size <= session.MinFontSize, view.palette, func() {
			view.change(func(next *session.Preferences) { apply(next, max(session.MinFontSize, size-2)) })
		})
		value := ui.Rect{X: row.X + 30, Y: row.Y, Width: row.Width - 60, Height: row.Height}
		view.center(strconv.Itoa(size)+" px", value, 12, gfx.WeightSemibold, view.palette.ink)
		button.X = row.X + row.Width - 30
		iconButton(view.canvas, increase, icons.Plus, "", plus, button, false, size >= session.MaxFontSize, view.palette, func() {
			view.change(func(next *session.Preferences) { apply(next, min(session.MaxFontSize, size+2)) })
		})
	}
	y := card.Y
	stepperAt(y, false, prefs.SourceSize, local("源码字号", "Source text size"), local("减小源码字号", "Decrease source text size"), local("增大源码字号", "Increase source text size"), sourceSizeDecreaseID, sourceSizeIncreaseID, func(next *session.Preferences, size int) { next.SourceSize = size })
	y += rowH
	stepperAt(y, true, prefs.ReadingSize, local("正文字号", "Editor & reading size"), local("减小正文字号", "Decrease editor & reading size"), local("增大正文字号", "Increase editor & reading size"), readingSizeDecreaseID, readingSizeIncreaseID, func(next *session.Preferences, size int) { next.ReadingSize = size })
	y += rowH
	stepperAt(y, true, int(state.preferences.CodeFontSize()), local("代码字号", "Code text size"), local("减小代码字号", "Decrease code text size"), local("增大代码字号", "Increase code text size"), codeSizeDecreaseID, codeSizeIncreaseID, func(next *session.Preferences, size int) { next.CodeSize = size })
	y += rowH

	formatBarLabel := local("显示顶部格式工具栏", "Show formatting toolbar")
	formatBarDesc := state.preferences.Shortcuts.Hint(
		local("常驻显示顶部格式栏（关闭时使用选中文字悬浮胶囊与 / 菜单）", "Pin the top formatting bar (use selection bubble & / menu when hidden)"),
		keybindings.ViewFormatBar,
	)
	view.toggle(showFormatBarToggleID, view.rowAt(card, y, subRowH, true, formatBarLabel, formatBarDesc, 48), formatBarLabel, !prefs.HideFormatBar, func(next *session.Preferences) {
		next.HideFormatBar = !next.HideFormatBar
	})
	y += subRowH

	autoSaveLabel := local("自动保存", "Auto-save")
	view.toggle(autoSaveToggleID, view.rowAt(card, y, rowH, true, autoSaveLabel, "", 48), autoSaveLabel, prefs.AutoSave, func(next *session.Preferences) {
		next.AutoSave = !next.AutoSave
	})
	y += rowH

	typewriterLabel := local("打字机模式", "Typewriter mode")
	view.toggle(typewriterToggleID, view.rowAt(card, y, rowH, true, typewriterLabel, "", 48), typewriterLabel, prefs.TypewriterMode, func(next *session.Preferences) {
		next.TypewriterMode = !next.TypewriterMode
	})
	y += rowH

	focusLabel := local("专注模式", "Focus mode")
	view.toggle(focusModeToggleID, view.rowAt(card, y, rowH, true, focusLabel, "", 48), focusLabel, prefs.FocusMode, func(next *session.Preferences) {
		next.FocusMode = !next.FocusMode
	})
	y += rowH

	spellSub := local("检查英文/西文拼写，自动跳过中文、代码、公式与链接", "Check Latin words; skips CJK, code, math, and links")
	if ch := state.aux.ensureRuntime().SpellChecker(); ch != nil && !ch.Available() {
		spellSub = local("当前系统不可用：", "Unavailable on this system: ") + ch.Backend()
	}
	spellLabel := local("拼写检查", "Spell check")
	view.toggle(spellCheckToggleID, view.rowAt(card, y, subRowH, true, spellLabel, spellSub, 48), spellLabel, prefs.SpellCheckEnabled(), func(next *session.Preferences) {
		next.DisableSpellCheck = !next.DisableSpellCheck
	})
	y += subRowH

	smartLabel := local("智能标点（输入时转换引号/省略号/破折号）", "Smart punctuation (quotes, ellipsis, dashes)")
	view.toggle(smartPunctToggleID, view.rowAt(card, y, rowH, true, smartLabel, "", 48), smartLabel, prefs.SmartPunctuation, func(next *session.Preferences) {
		next.SmartPunctuation = !next.SmartPunctuation
	})
	y += rowH
	pairLabel := i18n.Text(state.effectiveLocale(), "ui.auto_pairs")
	view.toggle(autoPairsToggleID, view.rowAt(card, y, rowH, true, pairLabel, "", 48), pairLabel, prefs.AutoPairs, func(next *session.Preferences) {
		next.AutoPairs = !next.AutoPairs
	})
	bounds.Y += view.groupHeight(8, 2) + view.groupGap()

	view.paintTypographyPreview(bounds)
	bounds.Y += view.headingH() + view.typographyPreviewH() + view.groupGap()
	view.paintFontSlots(bounds)
	bounds.Y += view.groupHeight(3, 0) + view.groupGap()

	card = view.group(bounds, local("Markdown 排版", "Markdown layout"), 4)
	bodyFont := prefs.BodyFont
	if bodyFont == "" {
		bodyFont = "system"
	}
	view.options(view.row(card, 0, local("正文字体", "Body font"), settingsLongControl), bodyFont, []settingOption{
		{bodyFontSystemID, "system", local("系统默认", "Sans"), local("使用系统默认无衬线正文字体", "Use system sans-serif body font")},
		{bodyFontSerifID, "serif", local("出版衬线", "Serif"), local("使用屏显宋体/思源宋体/Georgia 衬线字体进行长文写作与阅读", "Use editorial serif font (Songti / Noto Serif / Georgia)")},
		{bodyFontMonoID, "mono", local("等宽打字机", "Mono"), local("使用等宽打字机字体进行编辑与阅读", "Use monospace typewriter font for editing and reading")},
	}, func(next *session.Preferences, value string) {
		if value == "system" {
			value = ""
		}
		next.BodyFont = value
		next.BodyFontFamily = ""
	})
	view.options(view.row(card, 1, local("行距", "Line spacing"), settingsLongControl), prefs.LineSpacing, []settingOption{
		{lineSpacingCompactID, "compact", local("紧凑", "Compact"), ""},
		{lineSpacingStandardID, "standard", local("标准", "Standard"), ""},
		{lineSpacingRelaxedID, "relaxed", local("宽松", "Relaxed"), ""},
	}, func(next *session.Preferences, value string) { next.LineSpacing = value })
	view.options(view.row(card, 2, local("页面宽度", "Page width"), settingsLongControl), prefs.EditorWidth, []settingOption{
		{editorWidthStandardID, "standard", local("标准", "Standard"), ""},
		{editorWidthWideID, "wide", local("宽屏", "Wide"), ""},
		{editorWidthFullID, "full", local("全宽", "Full"), ""},
	}, func(next *session.Preferences, value string) { next.EditorWidth = value })
	view.options(view.row(card, 3, local("导出标点挤压", "Export punct trim"), settingsLongControl), prefs.EffectivePunctCompression(), []settingOption{
		{punctCompAllID, "all", local("全部", "All"), local("PDF/HTML 导出挤压相邻标点及行首行尾（CLREQ）", "Compress adjacent & edge CJK punctuation in PDF/HTML exports (CLREQ)")},
		{punctCompEdgesID, "edges", local("仅首尾", "Edges"), local("导出仅挤压行首开始类与行尾结束类标点", "Trim opening/closing punctuation at line edges in exports")},
		{punctCompOffID, "off", local("关闭", "Off"), local("关闭导出标点挤压", "Disable CJK punctuation compression in exports")},
	}, func(next *session.Preferences, value string) {
		if value == "all" {
			value = ""
		}
		next.PunctCompression = value
	})
	bounds.Y += view.groupHeight(4, 0) + view.groupGap()
	view.paintPDFExport(bounds)
}

type shortcutGroup struct {
	category string
	actions  []keybindings.Action
}

func shortcutGroups() []shortcutGroup {
	var groups []shortcutGroup
	indices := make(map[string]int)
	for _, action := range keybindings.Actions() {
		_, _, category := action.Labels()
		index, found := indices[category]
		if !found {
			index = len(groups)
			indices[category] = index
			groups = append(groups, shortcutGroup{category: category})
		}
		groups[index].actions = append(groups[index].actions, action)
	}
	return groups
}

func (view settingsView) shortcutCategory(category string) string {
	switch category {
	case "palette":
		return view.state.local("命令面板", "Command Palette")
	case "file":
		return view.state.local("文件", "File")
	case "search":
		return view.state.local("搜索", "Search")
	case "navigation":
		return view.state.local("标签导航", "Tab Navigation")
	case "view":
		return view.state.local("视图", "View")
	case "source":
		return view.state.local("源码选区", "Source Selection")
	case "writing":
		return view.state.local("写作", "Writing")
	case "format":
		return view.state.local("Markdown 格式", "Markdown Formatting")
	case "table":
		return view.state.local("表格", "Table")
	case "insert":
		return view.state.local("插入", "Insert")
	case "code":
		return view.state.local("代码块", "Code Block")
	case "ai":
		return view.state.local("AI 助手", "AI Assistant")
	default:
		return category
	}
}

var settingsPreviewThemeDots = controlTree.Sub(page, controlTree.Name("settings-preview-theme-dots"))

func (state *model) openConfigDirectory() {
	var store session.PreferencesStore
	var err error
	if state.settingsStore == nil {
		store, err = session.DefaultPreferencesStore()
	} else {
		store = *state.settingsStore
	}
	if err == nil {
		var directory string
		directory, err = store.Directory()
		if err == nil {
			target := directory
			if info, statErr := os.Lstat(store.Path); statErr == nil && info.Mode().IsRegular() {
				target = filepath.Join(directory, filepath.Base(store.Path))
			}
			err = vivaapp.RevealPath(target)
		}
	}
	state.settings.feedback = ""
	if err != nil {
		state.settings.feedback = state.local("无法打开配置目录：", "Couldn't open settings folder: ") + err.Error()
	}
}
