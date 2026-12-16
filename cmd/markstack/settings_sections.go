package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"

	"markstack/internal/i18n"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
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

func customThemePreviewSpec(pack CustomThemePack) ThemeFamilySpec {
	lightBase := workbenchPaletteForSpec(builtinThemeFamilies[0], false)
	darkBase := workbenchPaletteForSpec(builtinThemeFamilies[0], true)
	lightPal := applyCustomWorkbenchPaletteForPack(pack, false, lightBase)
	darkPal := applyCustomWorkbenchPaletteForPack(pack, true, darkBase)
	toVariant := func(p colors) ThemeVariantSpec {
		return ThemeVariantSpec{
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
	return ThemeFamilySpec{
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
	activeKey := canonicalThemeKey(prefs.ReadingTheme)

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

	customs := state.workspaceCustomThemes()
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
	iconButton(view.canvas, themeDirectoryID, icons.Folder, "", local("打开用户主题目录", "Open user theme directory"), ui.Rect{X: bounds.X + bounds.Width - 26, Y: bounds.Y - 3, Width: 24, Height: 22}, false, false, view.palette, state.openThemeDirectory)
	view.segments(view.rowAt(appCard, appCard.Y, rowH, false, local("外观模式", "Appearance"), "", settingsLongControl), currentAppearanceMode(state), []settingOption{
		{appearanceLightID, "light", local("浅色", "Light"), local("使用浅色外观", "Use light appearance")},
		{appearanceDarkID, "dark", local("深色", "Dark"), local("使用深色外观", "Use dark appearance")},
		{appearanceSystemID, "system", local("跟随系统", "System"), local("跟随系统外观", "Follow system appearance")},
	}, true, func(value string) {
		view.change(func(next *session.Preferences) {
			applyAppearanceMode(state, next, value)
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
	value := int(state.uiSize(session.DefaultUISize) + 0.5)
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
			err := setFolderMenu(!enabled, i18n.Text(state.effectiveLocale(), "ui.folder.open.with.markstack"))
			state.settings.folderMenuEnabled = folderMenuEnabled()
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
		err := chooseMarkdownDefault()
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
	card = view.groupSized(bounds, local("导航与专注", "Navigation & Focus"), 4*view.subRowH())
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
	stepperAt(y, true, int(state.codeSize()), local("代码字号", "Code text size"), local("减小代码字号", "Decrease code text size"), local("增大代码字号", "Increase code text size"), codeSizeDecreaseID, codeSizeIncreaseID, func(next *session.Preferences, size int) { next.CodeSize = size })
	y += rowH

	formatBarLabel := local("显示顶部格式工具栏", "Show formatting toolbar")
	formatBarDesc := state.keybindingHint(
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
	if state.aux.spellChecker != nil && !state.aux.spellChecker.Available() {
		spellSub = local("当前系统不可用：", "Unavailable on this system: ") + state.aux.spellChecker.Backend()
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

func (view settingsView) paintShortcuts(bounds ui.Rect) {
	state := view.state
	local := state.local
	for _, group := range shortcutGroups() {
		card := view.group(bounds, view.shortcutCategory(group.category), len(group.actions))
		for index, action := range group.actions {
			zh, en, _ := action.Labels()
			row := view.row(card, index, local(zh, en), 210)
			var labels []string
			for _, chord := range state.preferences.Shortcuts.Chords(action) {
				labels = append(labels, chord.Label())
			}
			caption := strings.Join(labels, " / ")
			if caption == "" {
				caption = local("未设置", "Not set")
			}
			capturing := state.settings.capturing == action
			if capturing {
				caption = local("按下新键…", "Press keys…")
			}
			keycapRect := ui.Rect{X: row.X, Y: row.Y + 1, Width: 146, Height: row.Height - 2}
			view.paintKeycapButton(shortcutBindingButtons.At(int(action)), caption, local(zh, en)+": "+caption, keycapRect, capturing, func() {
				if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
					state.settings.feedback = local("请先完成文字输入", "Finish typing first")
					return
				}
				state.settings.capturing = action
				state.settings.feedback = fmt.Sprintf(local("正在录制「%s」快捷键：请按下组合键，按 Esc 取消", "Recording %s: press a shortcut, Esc to cancel"), local(zh, en))
			})
			changed := state.preferences.Shortcuts != state.preferences.Shortcuts.Reset(action)
			resetLabel := local("重置", "Reset")
			resetVariant := btnGhost
			if changed {
				resetVariant = btnSecondary
			}
			view.buttonVariant(shortcutResetButtons.At(int(action)), resetLabel, gfx.Icon{}, ui.Rect{X: row.X + 154, Y: row.Y, Width: 56, Height: row.Height}, resetVariant, changed, func() {
				defaults := state.preferences.Shortcuts.Reset(action)
				if err := defaults.Validate(); err != nil {
					for _, chord := range defaults.Chords(action) {
						_, bindErr := state.preferences.Shortcuts.Bind(action, chord)
						var conflict *keybindings.ConflictError
						if errors.As(bindErr, &conflict) {
							ownerZH, ownerEN, _ := conflict.With.Labels()
							state.settings.feedback = fmt.Sprintf(local("与“%s”冲突，未修改", "Conflicts with %s; unchanged"), local(ownerZH, ownerEN))
							return
						}
					}
					state.settings.feedback = local("无法恢复默认快捷键，未修改", "Cannot restore shortcut; unchanged")
					return
				}
				if state.changeShortcutSettings(defaults) {
					state.settings.capturing = keybindings.None
					state.settings.feedback = local("已恢复默认快捷键", "Shortcut restored")
				}
			})
		}
		bounds.Y += view.groupHeight(len(group.actions), 0) + view.groupGap()
	}
	card := view.group(bounds, local("默认快捷键", "Default Shortcuts"), 1)
	view.buttonVariant(resetShortcutsID, local("全部重置", "Reset All"), gfx.Icon{}, view.row(card, 0, local("恢复出厂快捷键", "Restore default keybindings"), settingsShortControl), btnDangerSubtle, !state.preferences.Shortcuts.IsZero(), func() {
		state.settings.capturing = keybindings.None
		state.settings.shortcutsResetAll = true
		state.settings.feedback = ""
	})
}

func (state *model) changeShortcutSettings(shortcuts keybindings.Overrides) bool {
	next := state.preferences
	next.Shortcuts = shortcuts
	state.changeSettings(next)
	return state.settingsError == ""
}

func (state *model) onSettingsShortcut(event gfx.KeyEvent) gfx.EventResult {
	if !state.settingsOpen || state.settings.section != settingsShortcuts || state.settings.capturing == keybindings.None {
		return gfx.EventResult{Handled: state.settingsOpen}
	}
	return state.captureSettingsShortcut(event)
}

func (state *model) onSettingsKey(event gfx.KeyEvent) gfx.EventResult {
	if result := state.onFontPickerKey(event); result.Handled {
		return result
	}
	if result := state.onLanguagePreviewKey(event); result.Handled {
		return result
	}
	if !state.settingsOpen || state.settings.section != settingsShortcuts || state.settings.capturing == keybindings.None {
		return gfx.EventResult{}
	}
	if event.Release {
		return gfx.EventResult{Handled: true}
	}
	if event.Key == gfx.KeyEscape {
		state.settings.capturing = keybindings.None
		state.settings.feedback = ""
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return state.captureSettingsShortcut(event)
}

func (state *model) captureSettingsShortcut(event gfx.KeyEvent) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if event.Release {
		return result
	}
	if focus := state.pendingFormatCompositionFocus(); !focus.IsZero() {
		result.Focus = focus
		return result
	}
	chord, ok := keymap.FromEvent(event)
	if !ok || chord.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta|gfx.ModifierAlt) == 0 && (chord.Key < gfx.KeyF1 || chord.Key > gfx.KeyF12) {
		state.settings.feedback = state.local("需搭配修饰键（Cmd/Ctrl/Alt）或使用功能键 F1–F12", "Use a modifier (Cmd/Ctrl/Alt) or F1–F12")
		return result
	}
	updated, err := state.preferences.Shortcuts.Bind(state.settings.capturing, chord)
	if err != nil {
		var conflict *keybindings.ConflictError
		switch {
		case errors.As(err, &conflict):
			zh, en, _ := conflict.With.Labels()
			state.settings.feedback = fmt.Sprintf(state.local("与“%s”冲突，未修改", "Conflicts with %s; unchanged"), state.local(zh, en))
		case errors.Is(err, keybindings.ErrReservedChord):
			state.settings.feedback = state.local("该组合键为系统或文本编辑保留快捷键（如复制/粘贴/关闭窗口），不可占用", "Reserved by system or text editing; choose another")
		default:
			state.settings.feedback = state.local("无法识别该快捷键组合，请重试", "Unrecognized key combination; try again")
		}
		return result
	}
	if state.changeShortcutSettings(updated) {
		state.settings.capturing = keybindings.None
		state.settings.feedback = state.local("快捷键已更新", "Shortcut updated")
	}
	return result
}

func (view settingsView) paintResetShortcuts(bounds ui.Rect) {
	state := view.state
	local := state.local
	card := view.group(bounds, local("恢复默认快捷键？", "Restore default shortcuts?"), 2)
	view.label(local("只重置快捷键，不修改其他设置或文档。", "Only shortcuts are reset; other settings and documents stay unchanged."), view.cardRow(card, 0), 12, gfx.WeightRegular, view.palette.muted)
	actions := view.row(card, 1, "", 244)
	view.button(cancelResetShortcutsID, local("取消", "Cancel"), ui.Rect{X: actions.X, Y: actions.Y, Width: 90, Height: actions.Height}, false, true, func() {
		state.settings.shortcutsResetAll = false
	})
	actions.X, actions.Width = actions.X+98, 146
	view.buttonVariant(confirmResetShortcutsID, local("全部重置", "Reset All"), gfx.Icon{}, actions, btnDanger, true, func() {
		if state.changeShortcutSettings(keybindings.Overrides{}) {
			state.settings.shortcutsResetAll = false
			state.settings.feedback = local("已恢复默认快捷键", "Default shortcuts restored")
		}
	})
	view.canvas.SetInitialFocus(cancelResetShortcutsID)
	view.canvas.SetEscapeTarget(cancelResetShortcutsID)
}

var settingsPreviewThemeDots = controlTree.Sub(page, controlTree.Name("settings-preview-theme-dots"))

func (view settingsView) paintTypographyPreview(bounds ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences
	appearance := state.markdownAppearance(view.palette)
	titleSize, bodySize, codeSize, quoteSize, lineGap, bodyH := typographyPreviewMetrics(prefs)
	card := view.groupSized(bounds, local("排版实时预览", "Live Typography Preview"), bodyH)

	spec, _ := lookupThemeFamily(prefs.ReadingTheme)
	themeName := local(spec.Zh, spec.En)
	if customPack, ok := findWorkspaceCustomTheme(state, prefs.ReadingTheme); ok {
		themeName = customPack.Name
	}

	lineLabel := local("标准行距", "Standard")
	switch prefs.LineSpacing {
	case "compact":
		lineLabel = local("紧凑行距", "Compact")
	case "relaxed":
		lineLabel = local("宽松行距", "Relaxed")
	}
	widthLabel := local("标准栏宽", "Standard")
	switch prefs.EditorWidth {
	case "wide":
		widthLabel = local("宽屏栏宽", "Wide")
	case "full":
		widthLabel = local("全宽", "Full")
	}
	fontTag := ""
	switch prefs.BodyFont {
	case "serif":
		fontTag = local(" · 出版衬线", " · Serif")
	case "mono":
		fontTag = local(" · 等宽", " · Mono")
	}
	meta := themeName + " · " + local("正文 ", "Body ") + strconv.Itoa(prefs.ReadingSize) + "px · " +
		local("源码 ", "Source ") + strconv.Itoa(prefs.SourceSize) + "px · " +
		lineLabel + " · " + widthLabel + fontTag

	// Unified header bar inside the settings card with in-place 8-theme quick swatch dots.
	headerH := float32(34)
	headerRect := ui.Rect{X: card.X + settingsInset, Y: card.Y, Width: max(0, card.Width-2*settingsInset), Height: headerH}
	const dotSize = float32(14)
	const dotGap = float32(5)
	dotsW := float32(len(builtinThemeFamilies))*dotSize + float32(len(builtinThemeFamilies)-1)*dotGap
	dotsStartX := headerRect.Right() - dotsW
	metaRect := ui.Rect{X: headerRect.X, Y: headerRect.Y, Width: max(60, dotsStartX-headerRect.X-10), Height: headerH}
	view.canvas.Label(ellipsize(view.canvas, meta, metaRect.Width, state.uiSize(11)), metaRect, gfx.TextStyle{
		Size: state.uiSize(11), Weight: gfx.WeightMedium, Color: view.palette.muted,
	})

	dark := effectiveDarkMode(state)
	activeKey := canonicalThemeKey(prefs.ReadingTheme)
	hoveredDotIdx := -1
	var hoveredDotRect ui.Rect
	for i, fam := range builtinThemeFamilies {
		dotID := settingsPreviewThemeDots.At(i)
		dotRect := ui.Rect{
			X:      dotsStartX + float32(i)*(dotSize+dotGap),
			Y:      headerRect.Y + (headerH-dotSize)/2,
			Width:  dotSize,
			Height: dotSize,
		}
		v := fam.Variant(dark)
		paperCol := hexRGB(v.Paper)
		accentCol := hexRGB(v.Accent)
		isActive := activeKey == fam.Key
		isHover := view.canvas.Hovered() == dotID || view.canvas.FocusVisible() == dotID
		if isHover {
			hoveredDotIdx = i
			hoveredDotRect = dotRect
		}
		borderCol := softCardBorder(view.palette)
		borderW := float32(1)
		if isActive {
			borderCol = accentCol
			borderW = 1.8
		} else if isHover {
			borderCol = accentCol.WithAlpha(0.7)
			borderW = 1.4
		}
		view.canvas.RoundedBorder(dotRect, dotSize/2, borderW, borderCol, paperCol)
		innerSize := float32(5.5)
		if isActive {
			innerSize = 6.5
		}
		view.canvas.Rounded(ui.Rect{
			X:      dotRect.X + (dotRect.Width-innerSize)/2,
			Y:      dotRect.Y + (dotRect.Height-innerSize)/2,
			Width:  innerSize,
			Height: innerSize,
		}, innerSize/2, accentCol)
		themeKey := fam.Key
		title := local(fam.Zh, fam.En)
		view.control(dotID, title, dotRect, dotSize/2, isActive, true, func() {
			view.change(func(next *session.Preferences) { next.ReadingTheme = themeKey })
		})
	}
	if hoveredDotIdx >= 0 && hoveredDotIdx < len(builtinThemeFamilies) {
		fam := builtinThemeFamilies[hoveredDotIdx]
		tipLabel := local(fam.Zh, fam.En)
		tipFont := state.uiSize(11.5)
		tipW := view.canvas.TextWidthWeight(tipLabel, tipFont, gfx.WeightMedium) + 28
		tipH := float32(24)
		tipX := hoveredDotRect.X + (hoveredDotRect.Width-tipW)/2
		tipX = max(card.X+8, min(tipX, card.Right()-tipW-8))
		tipY := hoveredDotRect.Y - tipH - 6
		tipRect := ui.Rect{X: tipX, Y: tipY, Width: tipW, Height: tipH}
		v := fam.Variant(dark)
		view.canvas.Elevate(tipRect, radiusSM, gfx.ShadowSM)
		view.canvas.RoundedBorder(tipRect, radiusSM, 1, softCardBorder(view.palette), view.palette.elevated)
		swatchRect := ui.Rect{X: tipRect.X + 8, Y: tipRect.Y + (tipH-9)/2, Width: 9, Height: 9}
		view.canvas.RoundedBorder(swatchRect, 4.5, 1, hexRGB(v.Accent), hexRGB(v.Paper))
		view.canvas.Rounded(swatchRect.Inset(gfx.All(2.5)), 2, hexRGB(v.Accent))
		view.canvas.Label(tipLabel, ui.Rect{
			X: tipRect.X + 21, Y: tipRect.Y, Width: max(0, tipRect.Width-27), Height: tipRect.Height,
		}, gfx.TextStyle{Size: tipFont, Weight: gfx.WeightMedium, Color: view.palette.ink})
	}

	// Subtle theme-matched paper specimen inset inside the elevated card.
	paperRect := ui.Rect{
		X:      card.X + settingsInset,
		Y:      card.Y + headerH,
		Width:  max(0, card.Width-2*settingsInset),
		Height: max(40, card.Height-headerH-12),
	}
	view.canvas.RoundedBorder(paperRect, radiusMD, 1, softRowDivider(view.palette), appearance.palette.background)

	padX := float32(16)
	mono := prefs.BodyFont == "mono" && prefs.BodyFontFamily == ""
	serif := prefs.BodyFont == "serif" && prefs.BodyFontFamily == ""
	innerW := max(100, paperRect.Width-2*padX)
	y := paperRect.Y + 10

	titleH := titleSize * 1.32
	titleRect := ui.Rect{X: paperRect.X + padX, Y: y, Width: innerW, Height: titleH}
	titleStyle := gfx.TextStyle{Size: titleSize, Weight: gfx.WeightSemibold, Italic: serif, Color: appearance.palette.ink, Mono: mono, Face: state.bodyFace(), MonoFace: gfx.MonoFace(state.bodyFace())}
	view.canvas.Label(ellipsizeStyle(view.canvas, local("墨栈 · 排版预览", "MarkStack · Specimen"), titleRect.Width, titleStyle), titleRect, titleStyle)
	y += titleH + lineGap

	textH := bodySize * 1.38
	bodyRect := ui.Rect{X: paperRect.X + padX, Y: y, Width: innerW, Height: textH}
	bodyStyle := gfx.TextStyle{Size: bodySize, Weight: gfx.WeightRegular, Color: appearance.palette.inkSecondary, Mono: mono, Face: state.bodyFace(), MonoFace: gfx.MonoFace(state.bodyFace())}
	view.canvas.Label(ellipsizeStyle(view.canvas, local("纯文本之上见字如面，标题、脚注[^1]与引文皆遵循出版级排印韵律。", "Plain text calibrated for long-form focus — headings, footnotes[^1], and quiet rhythm."), bodyRect.Width, bodyStyle), bodyRect, bodyStyle)
	y += textH + lineGap

	codeH := codeSize*1.35 + 8
	codeSample := local("# 源码预览  `const mode = \"lossless\"`", "# Source sample  `const mode = \"lossless\"`")
	codeRect := ui.Rect{X: paperRect.X + padX, Y: y, Width: innerW, Height: codeH}
	view.canvas.RoundedBorder(codeRect, radiusSM, 1, appearance.codeBorder, appearance.codeFill)
	codeStyle := gfx.TextStyle{Size: codeSize, Weight: gfx.WeightRegular, Color: appearance.palette.inkSecondary, Mono: true, MonoFace: state.codeFace()}
	view.canvas.Label(ellipsizeStyle(view.canvas, codeSample, max(40, codeRect.Width-16), codeStyle), ui.Rect{
		X: codeRect.X + 8, Y: codeRect.Y, Width: max(40, codeRect.Width-16), Height: codeRect.Height,
	}, codeStyle)
	y += codeH + lineGap

	quoteH := quoteSize * 1.35
	view.canvas.Rounded(ui.Rect{X: paperRect.X + padX, Y: y + max(2, (quoteH-quoteSize)/2), Width: 2.5, Height: max(10, quoteSize)}, 1.25, appearance.quoteBar)
	quoteStyle := gfx.TextStyle{Size: quoteSize, Italic: true, Color: appearance.palette.muted, Mono: mono, Face: state.bodyFace(), MonoFace: gfx.MonoFace(state.bodyFace())}
	view.canvas.Label(ellipsizeStyle(view.canvas, local("“写作是在安静的纸面上梳理思想。”", "“Writing belongs on a calm sheet of paper.”"), innerW-12, quoteStyle), ui.Rect{
		X: paperRect.X + padX + 10, Y: y, Width: innerW - 12, Height: quoteH,
	}, quoteStyle)
}

func settingsFeedbackTone(feedback string) feedbackTone {
	lower := strings.ToLower(feedback)
	isError := strings.Contains(feedback, "冲突") ||
		strings.Contains(feedback, "不可") ||
		strings.Contains(feedback, "无法") ||
		strings.Contains(feedback, "失败") ||
		strings.Contains(feedback, "无效") ||
		strings.Contains(feedback, "需搭配") ||
		strings.Contains(feedback, "先完成") ||
		strings.Contains(lower, "conflict") ||
		strings.Contains(lower, "reserved") ||
		strings.Contains(lower, "unrecognized") ||
		strings.Contains(lower, "couldn't") ||
		strings.Contains(lower, "failed") ||
		strings.Contains(lower, "use a modifier") ||
		strings.Contains(lower, "finish typing") ||
		strings.Contains(lower, "invalid") ||
		strings.Contains(lower, "error") ||
		strings.Contains(lower, "unavailable")
	if isError {
		return feedbackError
	}
	if strings.HasSuffix(feedback, "…") {
		return feedbackInfo
	}
	return feedbackSuccess
}

func (view settingsView) paintFeedbackBanner(bounds ui.Rect, feedback string, tone feedbackTone) {
	state := view.state
	dark := effectiveDarkMode(state)
	toneCol := view.palette.success
	icon := icons.Check
	isRecording := state.settings.section == settingsShortcuts &&
		state.settings.capturing != keybindings.None &&
		(strings.HasPrefix(feedback, "正在录制") || strings.HasPrefix(feedback, "Recording "))
	switch {
	case tone == feedbackError:
		toneCol = view.palette.danger
		icon = icons.TriangleAlert
	case tone == feedbackWarning:
		toneCol = view.palette.warning
		icon = icons.TriangleAlert
	case isRecording:
		toneCol = view.palette.accent
		icon = icons.Keyboard
	case tone == feedbackInfo:
		toneCol = view.palette.accent
		icon = icons.Info
	}
	fill := view.palette.elevated.Mix(toneCol, 0.09)
	border := view.palette.elevated.Mix(toneCol, 0.36)
	if dark {
		fill = view.palette.elevated.Mix(toneCol, 0.16)
		border = view.palette.elevated.Mix(toneCol, 0.44)
	}
	view.canvas.RoundedBorder(bounds, radiusMD, 1, border, fill)
	view.canvas.DrawIcon(icon, ui.Rect{X: bounds.X + 11, Y: bounds.Y + (bounds.Height-15)/2, Width: 15, Height: 15}, toneCol)
	textX := bounds.X + 33
	view.label(feedback, ui.Rect{X: textX, Y: bounds.Y, Width: max(0, bounds.X+bounds.Width-textX-10), Height: bounds.Height}, 12, gfx.WeightMedium, toneCol)
}

func (view settingsView) paintKeycapButton(id gfx.ID, caption, label string, bounds ui.Rect, capturing bool, action func()) {
	dark := effectiveDarkMode(view.state)
	if capturing {
		fill := view.palette.elevated.Mix(view.palette.accent, 0.12)
		if dark {
			fill = view.palette.elevated.Mix(view.palette.accent, 0.22)
		}
		view.canvas.RoundedBorder(bounds, radiusMD, 1.5, view.palette.accent, fill)
		textSize := view.palette.textSize(11.5)
		view.canvas.LabelCenter(ellipsizeWeight(view.canvas, caption, bounds.Width-12, textSize, gfx.WeightSemibold), bounds, gfx.TextStyle{
			Size: textSize, Weight: gfx.WeightSemibold, Color: view.palette.accent, Mono: true,
		})
		view.control(id, label, bounds, radiusMD, false, true, action)
		return
	}
	if view.canvas.Hovered() == id {
		view.canvas.Rounded(bounds, radiusMD, view.palette.hover)
	}
	// Render individual tactile split keycaps right-aligned inside bounds (e.g. [Cmd] [Shift] [P]).
	chords := strings.Split(caption, " / ")
	tokens := strings.Split(chords[0], "+")
	if len(chords) > 1 || len(tokens) == 0 {
		tokens = []string{caption}
	}
	keySize := view.palette.textSize(11)
	keyStyle := gfx.TextStyle{Size: keySize, Weight: gfx.WeightSemibold, Color: view.palette.ink, Mono: true}
	var widths []float32
	totalW := float32(0)
	const gap = float32(4)
	for i, tok := range tokens {
		tok = strings.TrimSpace(tok)
		tokens[i] = tok
		w := max(float32(22), view.canvas.TextWidthStyle(tok, keyStyle)+13)
		widths = append(widths, w)
		totalW += w
		if i > 0 {
			totalW += gap
		}
	}
	if totalW > bounds.Width-4 {
		view.canvas.RoundedBorder(bounds, radiusSM, 1, view.palette.borderControl, view.palette.bar)
		view.canvas.LabelCenter(ellipsizeStyle(view.canvas, caption, bounds.Width-10, keyStyle), bounds, keyStyle)
		view.control(id, label, bounds, radiusSM, false, true, action)
		return
	}
	x := bounds.X + bounds.Width - totalW - 2
	capH := min(bounds.Height-2, float32(24))
	capY := bounds.Y + (bounds.Height-capH)/2
	keyFill := view.palette.bar
	if dark {
		keyFill = view.palette.elevated
	}
	for i, tok := range tokens {
		capRect := ui.Rect{X: x, Y: capY, Width: widths[i], Height: capH}
		view.canvas.RoundedBorder(capRect, radiusSM, 1, view.palette.borderControl, keyFill)
		view.canvas.LabelCenter(tok, capRect, keyStyle)
		x += widths[i] + gap
	}
	view.control(id, label, bounds, radiusSM, false, true, action)
}

type settingsSearchItem struct {
	section      settingsSection
	zh, en, keys string
}

func (view settingsView) paintSettingsSearch(bounds ui.Rect, query string) {
	state := view.state
	local := state.local
	q := strings.ToLower(strings.TrimSpace(query))
	catalog := []settingsSearchItem{
		{settingsGeneral, "外观与配色主题（浅色 / 深色 / 跟随系统）", "Appearance & Themes (Light / Dark / System)", "theme dark light system skin 外观 浅色 深色 跟随系统 主题 素纸 宣暖 暖陶 云雾 松烟 青松 石墨 樱染 樱雾 琥珀 北境 paper warm mist pine graphite sakura amber nord"},
		{settingsGeneral, "界面语言与字号", "Language & UI Text Size", "language chinese english font size 语言 中文 英文 缩放"},
		{settingsGeneral, "顶栏隐藏 .md 后缀与标签栏", "Hide .md Extension in Titlebar & Tabs", "tab numbers always show后缀 extension .md markdown titlebar 顶栏 文件名 标签 序号"},
		{settingsGeneral, "启动、单文档与外部文件策略", "Startup, Single Document & External Files", "startup blank restore session single document disk reload blur save newline line endings new file LF CRLF 启动 空白 恢复 会话 单文档 磁盘 重载 失焦 保存 阅读 新建文件 换行"},
		{settingsGeneral, "导航后缀、大纲与工具栏清晰度", "Navigation Suffixes, Outline & Toolbar Contrast", "navigation suffix outline toolbar quiet focus 导航 后缀 大纲 工具栏 淡化 专注"},
		{settingsWriting, "顶部格式工具栏开关", "Show Formatting Toolbar", "格式栏 格式工具栏 toolbar formatting bar 悬浮胶囊"},
		{settingsWriting, "正文字号与字体", "Editor Size & Body Font", "font mono serif reading source size 字体 字号 衬线 等宽"},
		{settingsWriting, "工作台与纸面阅读主题", "Workbench & Paper Themes", "theme standard soft github parchment nord paper warm mist pine graphite sakura amber 主题 素纸 宣暖 暖陶 云雾 松烟 青松 石墨 樱染 樱雾 琥珀 北境 羊皮纸"},
		{settingsWriting, "自动保存 / 打字机 / 专注模式", "Auto-save / Typewriter / Focus Mode", "autosave typewriter focus 保存 打字机 专注"},
		{settingsWriting, "PDF 导出与目录", "PDF Export & TOC", "pdf header footer toc academic emoji 页眉 页脚 目录 表情"},
		{settingsWriting, "导出外观与字体", "Export Appearance & Fonts", "export theme print html pdf docx png font 导出 主题 打印 字体"},
		{settingsExport, "导出模板", "Export Templates", "docx word office html css pdf template 导出 模板 样式 页眉 页脚 分页 默认"},
		{settingsWriting, "今日日记模板（自定义变量）", "Daily Note Template (Custom Variables)", "daily note template 日记 模板 date weekday 变量"},
		{settingsShortcuts, "自定义键盘快捷键", "Customize Keyboard Shortcuts", "shortcut keybinding keymap 快捷键 键位"},
		{settingsImageHost, "图片上传（本地 / 自定义 HTTP / S3）", "Image Upload (Local / HTTP / S3)", "image s3 http oss r2 minio 图床 上传"},
		{settingsSync, "加密备份与多端同步（WebDAV / S3 / Git）", "Encrypted Backup & Sync (WebDAV / S3 / Git)", "sync backup webdav s3 git aes 备份 同步 加密"},
		{settingsAI, "AI 助手、快速模型与生成偏好", "AI Assistant, Fast Model & Generation Preferences", "ai openai anthropic claude codex gemini openrouter model fast temperature system prompt 模型 快速 温度 风格 系统 提示词"},
		{settingsLabs, "实验室（实验性功能开关）", "Labs (Experimental Features)", "labs graph ghost csv timer pomodoro mcp 实验 图谱 幽灵 计时"},
		{settingsAbout, "版本信息、诊断与软件更新", "About, Diagnostics & Updates", "about version update channel diagnostics 下载源 cnb 镜像 download source mirror github 关于 更新 版本"},
	}
	if state.labEnabled(labMCPServer) {
		catalog = append(catalog, settingsSearchItem{settingsMCP, "本地 MCP 服务与外部源", "Local MCP Server & Sources", "mcp server token stdio claude cursor 工具"})
	}
	var matches []settingsSearchItem
	for _, item := range catalog {
		hay := strings.ToLower(item.zh + " " + item.en + " " + item.keys)
		if strings.Contains(hay, q) {
			matches = append(matches, item)
		}
	}
	if len(matches) == 0 {
		card := view.group(bounds, local("未找到匹配设置", "No matching settings"), 1)
		view.label(local("请尝试其他关键词，如“主题”“格式栏”“后缀”“字体”“AI”“PDF”。", "Try another keyword such as theme, toolbar, extension, font, AI, or PDF."), view.cardRow(card, 0), 12, gfx.WeightRegular, view.palette.muted)
		return
	}
	card := view.group(bounds, local("匹配结果", "Matches"), len(matches))
	for index, item := range matches {
		title := local(item.zh, item.en)
		btn := view.row(card, index, title, 86)
		targetSection := item.section
		view.buttonNamed(settingsSearchHits.At(index), local("前往", "Open"), title, btn, false, true, func() {
			state.selectSettingsSection(targetSection)
		})
	}
}

func (view settingsView) paintPDFExport(bounds ui.Rect) {
	local := view.state.local
	prefs := view.state.preferences
	card := view.group(bounds, local("PDF 导出", "PDF Export"), 6)
	label := local("自动生成正文目录", "Auto table of contents")
	view.toggle(pdfTOCID, view.row(card, 0, label, 48), label, !prefs.HidePDFTOC, func(next *session.Preferences) { next.HidePDFTOC = !next.HidePDFTOC })
	label = local("文档页眉", "Running header")
	view.toggle(pdfHeaderID, view.row(card, 1, label, 48), label, prefs.PDFHeader, func(next *session.Preferences) { next.PDFHeader = !next.PDFHeader })
	label = local("页脚页码", "Page numbers")
	view.toggle(pdfFooterID, view.row(card, 2, label, 48), label, prefs.PDFFooter, func(next *session.Preferences) { next.PDFFooter = !next.PDFFooter })
	label = local("Emoji 兼容符号替换", "Emoji symbol fallback")
	view.toggle(pdfEmojiFallbackID, view.row(card, 3, label, 48), label, prefs.PDFEmojiFallback, func(next *session.Preferences) { next.PDFEmojiFallback = !next.PDFEmojiFallback })
	pdfPresetW := min(float32(360), card.Width*0.68)
	view.options(view.row(card, 4, local("排版样式", "Layout preset"), pdfPresetW), prefs.PDFPreset, []settingOption{
		{pdfStandardID, "standard", local("标准", "Std"), local("标准 PDF 排版", "Standard PDF layout")},
		{pdfCompactID, "compact", local("紧凑", "Compact"), local("紧凑 PDF 排版", "Compact PDF layout")},
		{pdfTechID, "tech", local("技术", "Tech"), local("技术文章 PDF 排版", "Technical article PDF layout")},
		{pdfAcademicID, "academic", local("论文", "Academic"), local("课程/论文排版（1.5倍行距、首行缩进、GB/T 7714 / APA）", "Academic paper PDF (1.5x spacing, indent, GB/T 7714 / APA)")},
		{pdfOfficialID, "official", local("公文", "Memo"), local("公文版心预设（156×225mm 边距，优先系统宋体）", "Official margins preset (156×225mm box, prefers system serif)")},
	}, func(next *session.Preferences, value string) { next.PDFPreset = value })
	serifLabel := local("论文/公文使用系统宋体", "System serif for Academic/Memo")
	view.toggle(pdfSystemSerifID, view.row(card, 5, serifLabel, 48), serifLabel, !prefs.PDFDisableSystemSerif, func(next *session.Preferences) {
		next.PDFDisableSystemSerif = !next.PDFDisableSystemSerif
	})

	bounds.Y += view.groupHeight(6, 0) + view.groupGap()
	outputCard := view.groupSized(bounds, local("导出外观", "Export Appearance"), 2*view.subRowH())
	outputTheme := prefs.ExportTheme
	if outputTheme == "" {
		outputTheme = "publication"
	}
	view.options(view.rowAt(outputCard, outputCard.Y, view.subRowH(), false,
		local("页面样式", "Page style"), local("HTML / PDF / DOCX / PNG；打印始终使用白纸", "HTML / PDF / DOCX / PNG; print always uses white paper"), settingsLongControl), outputTheme, []settingOption{
		{exportThemePublicationID, "publication", local("出版默认", "Publication"), ""},
		{exportThemeReadingID, "reading", local("跟随阅读", "Reading theme"), ""},
	}, func(next *session.Preferences, value string) { next.ExportTheme = value })
	fontLabel := local("HTML 使用正文与代码字体", "Use body and code fonts in HTML")
	view.toggle(htmlExportFollowFontsID, view.rowAt(outputCard, outputCard.Y+view.subRowH(), view.subRowH(), true,
		fontLabel, local("需收件设备已安装；PDF / DOCX 保留出版字体", "Requires fonts on the receiving device; PDF / DOCX keep publication fonts"), 48),
		fontLabel, prefs.HTMLExportFollowFonts, func(next *session.Preferences) { next.HTMLExportFollowFonts = !next.HTMLExportFollowFonts })
	bounds.Y += view.groupHeight(0, 2) + view.groupGap()
	richTheme := prefs.RichCopyTheme
	if richTheme == "" {
		richTheme = "classic"
	}
	copyCard := view.group(bounds, local("富文本复制与双链语法", "Rich Copy & WikiLink Syntax"), 2)
	copyW := min(float32(344), copyCard.Width*0.64)
	view.options(view.rowAt(copyCard, copyCard.Y, view.rowH(), false, local("粘贴样式", "Clipboard theme"), "", copyW), richTheme, []settingOption{
		{richCopyClassicID, "classic", local("经典", "Classic"), ""},
		{richCopyBlueID, "wechat-blue", local("科技蓝", "Blue"), ""},
		{richCopyEditorialID, "editorial", local("社论红", "Editorial"), ""},
		{richCopyDarkID, "dark-code", local("暗夜", "Dark"), ""},
	}, func(next *session.Preferences, value string) { next.RichCopyTheme = value })
	wikiStyle := prefs.WikiLinkStyle
	if wikiStyle == "" {
		wikiStyle = "markdown"
	}
	view.options(view.rowAt(copyCard, copyCard.Y+view.rowH(), view.rowH(), true, local("双链补全语法", "WikiLink syntax"), "", settingsLongControl), wikiStyle, []settingOption{
		{wikiStyleMarkdownID, "markdown", local("标准链接", "Markdown"), local("补全为通用 [标题](路径.md)", "Insert portable [Title](path.md)")},
		{wikiStyleNativeID, "wikilink", "[[WikiLink]]", local("补全为原生 [[双链]]（兼容 Obsidian 库）", "Insert native [[WikiLink]] for Obsidian vaults")},
	}, func(next *session.Preferences, value string) {
		if value == "markdown" {
			value = ""
		}
		next.WikiLinkStyle = value
	})

	bounds.Y += view.groupHeight(2, 0) + view.groupGap()
	subRowH := view.subRowH()
	hasWorkspaceTpl, hasGlobalTpl := activeDailyTemplateState(view.state)
	dailyCard := view.groupSized(bounds, local("今日日记模板", "Daily Note Template"), 3*subRowH)
	btnPairW := min(float32(204), dailyCard.Width*0.46)
	paintTemplateRow := func(y float32, divider bool, title, sub string, editID, resetID gfx.ID, canEdit, hasCustom, global bool) {
		slot := view.rowAt(dailyCard, y, subRowH, divider, title, sub, btnPairW)
		if hasCustom {
			gap := float32(6)
			resetW := min(float32(84), (slot.Width-gap)*0.45)
			editW := max(48, slot.Width-gap-resetW)
			editRect := ui.Rect{X: slot.X, Y: slot.Y, Width: editW, Height: slot.Height}
			resetRect := ui.Rect{X: editRect.Right() + gap, Y: slot.Y, Width: resetW, Height: slot.Height}
			view.buttonVariant(editID, local("编辑模板", "Edit"), icons.NotebookPen, editRect, btnSecondary, canEdit, func() {
				openDailyTemplateForEdit(view.state, global)
			})
			view.buttonVariant(resetID, local("恢复默认", "Reset"), gfx.Icon{}, resetRect, btnDangerSubtle, true, func() {
				resetDailyTemplate(view.state, global)
			})
			return
		}
		view.buttonVariant(editID, local("自定义模板", "Customize"), icons.NotebookPen, slot, btnSecondary, canEdit, func() {
			openDailyTemplateForEdit(view.state, global)
		})
	}
	globalSub := local("当前使用内置默认（跨工作区生效）", "Using built-in default (applies across workspaces)")
	if hasGlobalTpl && hasWorkspaceTpl {
		globalSub = local("已自定义（当前被工作区模板覆盖）", "Customized (overridden by workspace template)")
	} else if hasGlobalTpl {
		globalSub = local("当前生效：全局自定义模板 (daily-template.md)", "Active: global template (daily-template.md)")
	}
	hasWorkspace := view.state.session.Root != ""
	wsSub := local("打开工作区后可按项目单独定制", "Open a workspace folder to customize per workspace")
	if hasWorkspace && hasWorkspaceTpl {
		wsSub = local("当前生效：.markstack/templates/daily.md（优先于全局）", "Active: .markstack/templates/daily.md (overrides global)")
	} else if hasWorkspace {
		wsSub = local("未设置（可创建 .markstack/templates/daily.md 覆盖全局）", "Not set (create .markstack/templates/daily.md to override)")
	}
	paintTemplateRow(dailyCard.Y, false, local("全局默认模板", "Global default template"), globalSub, dailyGlobalTemplateEditID, dailyGlobalTemplateResetID, true, hasGlobalTpl, true)
	paintTemplateRow(dailyCard.Y+subRowH, true, local("当前工作区模板", "Workspace template"), wsSub, dailyWorkspaceTemplateEditID, dailyWorkspaceTemplateResetID, hasWorkspace, hasWorkspaceTpl, false)
	view.rowAt(dailyCard, dailyCard.Y+2*subRowH, subRowH, true, local("可用模板变量", "Template variables"), session.DailyTemplateVariablesHint, 0)
}

func (view settingsView) paintReset(bounds ui.Rect) {
	state := view.state
	local := state.local
	card := view.group(bounds, local("恢复默认设置？", "Restore default settings?"), 2)
	view.label(local("只重置偏好设置，不修改文档或草稿。", "Only preferences are reset. Documents and drafts are unchanged."), view.cardRow(card, 0), 12, gfx.WeightRegular, view.palette.muted)
	cancel, confirm := local("取消", "Cancel"), local("恢复默认设置", "Restore defaults")
	actions := view.row(card, 1, "", 244)
	view.button(cancelResetPreferencesID, cancel, ui.Rect{X: actions.X, Y: actions.Y, Width: 90, Height: actions.Height}, false, true, state.dismissSettings)
	actions.X, actions.Width = actions.X+98, 146
	view.buttonVariant(confirmResetPreferencesID, confirm, gfx.Icon{}, actions, btnDanger, true, func() {
		state.settings.reset = false
		state.changeSettings(session.DefaultPreferences())
		if state.settingsError == "" {
			state.showToast("已恢复默认设置", "Settings restored")
		}
	})
	view.canvas.SetInitialFocus(cancelResetPreferencesID)
	view.canvas.SetEscapeTarget(cancelResetPreferencesID)
}

func (state *model) openConfigDirectory() {
	var store session.PreferencesStore
	var err error
	if state.settingsStore == nil {
		store, err = defaultPreferencesStore()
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
			err = app.RevealPath(target)
		}
	}
	state.settings.feedback = ""
	if err != nil {
		state.settings.feedback = state.local("无法打开配置目录：", "Couldn't open settings folder: ") + err.Error()
	}
}
