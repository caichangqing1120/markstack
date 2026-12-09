package main

import (
	"errors"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (view settingsView) paintGeneral(bounds ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences

	// 1. Visual Desk Appearance Dual Cards
	view.heading(bounds, local("外观与书案氛围", "Studio Appearance"))
	const cardGap = float32(12)
	cardW := max(120, (bounds.Width-cardGap)/2)
	cardH := view.appearanceCardsH()
	cardsY := bounds.Y + view.headingH()
	modes := [...]struct {
		id         gfx.ID
		dark       bool
		title, sub string
		label      string
		icon       gfx.Icon
	}{
		{appearanceLightID, false, local("晴日素纸", "Paper Light"), local("纯净瓷白", "Crisp porcelain"), local("使用浅色外观", "Use light appearance"), icons.Sun},
		{appearanceDarkID, true, local("深色夜景", "Studio Dark"), local("低眩暗灰", "Low-glare night"), local("使用深色外观", "Use dark appearance"), icons.Moon},
	}
	for idx, mode := range modes {
		box := ui.Rect{X: bounds.X + float32(idx)*(cardW+cardGap), Y: cardsY, Width: cardW, Height: cardH}
		active := prefs.Dark == mode.dark
		border, stroke := view.palette.border, float32(1)
		if active {
			border, stroke = view.palette.accent, 1.5
		}
		fill := view.palette.elevated
		if !active && view.canvas.Hovered() == mode.id {
			fill = view.palette.elevated.Mix(view.palette.ink, 0.025)
			border = view.palette.borderControl
		}
		view.canvas.RoundedBorder(box, radiusCard, stroke, border, fill)

		// Miniature studio mockup inside card
		mini := ui.Rect{X: box.X + 10, Y: box.Y + 10, Width: box.Width - 20, Height: cardH - view.palette.scaled(46)}
		var winBg, sideBg, lineAccent, lineInk, lineMuted, miniBorder ui.Color
		if mode.dark {
			winBg, sideBg = ui.RGB(32, 33, 37), ui.RGB(25, 26, 30)
			lineAccent = ui.RGB(108, 168, 255)
			lineInk = ui.RGBA(232, 234, 240, 0.65)
			lineMuted = ui.RGBA(168, 174, 188, 0.30)
			miniBorder = ui.RGBA(255, 255, 255, 0.11)
		} else {
			winBg, sideBg = ui.RGB(255, 255, 255), ui.RGB(243, 244, 246)
			lineAccent = ui.RGB(47, 107, 235)
			lineInk = ui.RGBA(24, 25, 28, 0.58)
			lineMuted = ui.RGBA(130, 134, 144, 0.30)
			miniBorder = ui.RGBA(17, 24, 39, 0.10)
		}
		view.canvas.RoundedBorder(mini, radiusSM, 1, miniBorder, winBg)
		sideW := min(float32(50), mini.Width*0.26)
		view.canvas.Rounded(ui.Rect{X: mini.X + 1, Y: mini.Y + 1, Width: sideW, Height: mini.Height - 2}, radiusSM-1, sideBg)
		view.canvas.Fill(ui.Rect{X: mini.X + sideW, Y: mini.Y + 1, Width: 1, Height: mini.Height - 2}, miniBorder)
		for d := range 3 {
			view.canvas.Rounded(ui.Rect{X: mini.X + 7 + float32(d)*5.5, Y: mini.Y + 7, Width: 3, Height: 3}, 1.5, lineMuted)
		}
		view.canvas.Rounded(ui.Rect{X: mini.X + 7, Y: mini.Y + 17, Width: sideW - 14, Height: 3.5}, 1.5, lineAccent.WithAlpha(0.65))
		view.canvas.Rounded(ui.Rect{X: mini.X + 7, Y: mini.Y + 24, Width: sideW - 20, Height: 3}, 1.5, lineMuted)
		view.canvas.Rounded(ui.Rect{X: mini.X + 7, Y: mini.Y + 31, Width: sideW - 16, Height: 3}, 1.5, lineMuted)
		edX := mini.X + sideW + 14
		edW := max(30, mini.Width-sideW-28)
		view.canvas.Rounded(ui.Rect{X: edX, Y: mini.Y + 12, Width: edW * 0.45, Height: 4}, 2, lineAccent)
		view.canvas.Rounded(ui.Rect{X: edX, Y: mini.Y + 22, Width: edW * 0.90, Height: 3}, 1.5, lineInk)
		view.canvas.Rounded(ui.Rect{X: edX, Y: mini.Y + 29, Width: edW * 0.76, Height: 3}, 1.5, lineMuted)
		view.canvas.Rounded(ui.Rect{X: edX, Y: mini.Y + 36, Width: edW * 0.84, Height: 3}, 1.5, lineMuted)

		// Footer strip inside card
		footY := mini.Y + mini.Height + 6
		view.canvas.DrawIcon(mode.icon, ui.Rect{X: box.X + 12, Y: footY + 3, Width: 14, Height: 14}, func() ui.Color {
			if active {
				return view.palette.accent
			}
			return view.palette.inkSecondary
		}())
		checkSpace := float32(12)
		if active {
			view.canvas.DrawIcon(icons.Check, ui.Rect{X: box.X + box.Width - 26, Y: footY + 3, Width: 14, Height: 14}, view.palette.accent)
			checkSpace = 32
		}
		textX := box.X + 31
		textW := max(40, box.X+box.Width-checkSpace-textX)
		titleW := min(textW, view.canvas.TextWidthWeight(mode.title, state.uiSize(12.5), gfx.WeightSemibold)+4)
		view.label(mode.title, ui.Rect{X: textX, Y: footY, Width: titleW, Height: 19}, 12.5, gfx.WeightSemibold, view.palette.ink)
		if subAvail := textW - titleW - 8; subAvail > 36 {
			view.label("· "+mode.sub, ui.Rect{X: textX + titleW + 4, Y: footY + 1, Width: subAvail, Height: 18}, 11, gfx.WeightRegular, view.palette.muted)
		}
		targetDark := mode.dark
		view.control(mode.id, mode.label, box, radiusCard, active, true, func() {
			view.change(func(next *session.Preferences) { next.Dark = targetDark })
		})
	}
	bounds.Y += view.headingH() + view.appearanceCardsH() + view.groupGap()

	// 2. Language & Workspace Card
	rowH, subRowH := view.rowH(), view.subRowH()
	card := view.groupSized(bounds, local("语言与工作台", "Language & Workspace"), 2*rowH+2*subRowH)
	y := card.Y
	view.options(view.rowAt(card, y, rowH, false, local("界面语言", "Language"), "", settingsLongControl), prefs.Language, []settingOption{
		{languageSystemID, "system", local("跟随系统", "System"), ""}, {languageChineseID, "zh-CN", "简体中文", ""}, {languageEnglishID, "en", "English", ""},
	}, func(next *session.Preferences, value string) { next.Language = value })
	y += rowH
	view.options(view.rowAt(card, y, rowH, true, local("界面字号", "UI text size"), "", settingsLongControl), prefs.UITextSize, []settingOption{
		{textSmallID, "small", local("小", "Small"), ""}, {textMediumID, "medium", local("中", "Medium"), ""}, {textLargeID, "large", local("大", "Large"), ""},
	}, func(next *session.Preferences, value string) { next.UITextSize = value })
	y += rowH
	alwaysTabsLabel := local("始终显示标签栏", "Always show tab bar")
	view.toggle(alwaysShowTabsID, view.rowAt(card, y, subRowH, true, alwaysTabsLabel, local("仅打开 1 篇文档时也保持标签栏常驻", "Keep the tab bar visible even for a single open document"), 48), alwaysTabsLabel, prefs.AlwaysShowTabs, func(next *session.Preferences) { next.AlwaysShowTabs = !next.AlwaysShowTabs })
	y += subRowH
	tabNumLabel := local("显示标签编号", "Show tab numbers")
	view.toggle(tabNumbersID, view.rowAt(card, y, subRowH, true, tabNumLabel, local("在标签标题前显示序号，配合 Alt+1..9 快捷切换", "Display 1–9 tab indices for Alt+1..9 switching"), 48), tabNumLabel, prefs.ShowTabNumbers, func(next *session.Preferences) { next.ShowTabNumbers = !next.ShowTabNumbers })

	bounds.Y += view.groupHeight(2, 2) + view.groupGap()
	card = view.group(bounds, local("数据与系统集成", "Data & System Integration"), 3)
	openLabel, cliLabel, resetLabel := local("打开配置目录", "Open settings folder"), local("安装 markstack 命令", "Install 'markstack' CLI"), local("恢复默认设置", "Restore defaults")
	view.buttonVariant(configDirectoryID, openLabel, icons.ExternalLink, view.row(card, 0, local("配置文件", "Configuration files"), settingsShortControl), btnSecondary, true, state.openConfigDirectory)
	view.buttonVariant(installCLICommandID, cliLabel, icons.Code, view.row(card, 1, local("终端命令行启动", "Terminal CLI launcher"), settingsShortControl), btnSecondary, true, state.installCLICommand)
	view.buttonVariant(resetPreferencesID, resetLabel, gfx.Icon{}, view.row(card, 2, local("重置偏好设置", "Reset preferences"), settingsShortControl), btnDangerSubtle, true, func() { state.settings.reset = true })
}

func (view settingsView) paintWriting(bounds ui.Rect) {
	local := view.state.local
	prefs := view.state.preferences
	rowH, subRowH := view.rowH(), view.subRowH()
	card := view.groupSized(bounds, local("写作与编辑", "Writing & Editing"), 6*rowH+subRowH)
	stepper := func(index int, size int, label, minus, plus string, decrease, increase gfx.ID, apply func(*session.Preferences, int)) {
		row := view.row(card, index, label, 116)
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
	stepper(0, prefs.SourceSize, local("源码字号", "Source text size"), local("减小源码字号", "Decrease source text size"), local("增大源码字号", "Increase source text size"), sourceSizeDecreaseID, sourceSizeIncreaseID, func(next *session.Preferences, size int) { next.SourceSize = size })
	stepper(1, prefs.ReadingSize, local("正文字号", "Editor & reading size"), local("减小正文字号", "Decrease editor & reading size"), local("增大正文字号", "Increase editor & reading size"), readingSizeDecreaseID, readingSizeIncreaseID, func(next *session.Preferences, size int) { next.ReadingSize = size })
	label := local("自动保存", "Auto-save")
	view.toggle(autoSaveToggleID, view.row(card, 2, label, 48), label, prefs.AutoSave, func(next *session.Preferences) { next.AutoSave = !next.AutoSave })
	label = local("打字机模式", "Typewriter mode")
	view.toggle(typewriterToggleID, view.row(card, 3, label, 48), label, prefs.TypewriterMode, func(next *session.Preferences) { next.TypewriterMode = !next.TypewriterMode })
	label = local("专注模式", "Focus mode")
	view.toggle(focusModeToggleID, view.row(card, 4, label, 48), label, prefs.FocusMode, func(next *session.Preferences) { next.FocusMode = !next.FocusMode })
	spellSub := local("检查英文/西文拼写，自动跳过中文、代码、公式与链接", "Check Latin words; skips CJK, code, math, and links")
	if view.state.aux.spellChecker != nil && !view.state.aux.spellChecker.Available() {
		spellSub = local("当前系统不可用：", "Unavailable on this system: ") + view.state.aux.spellChecker.Backend()
	}
	spellLabel := local("拼写检查", "Spell check")
	view.toggle(spellCheckToggleID, view.rowAt(card, card.Y+5*rowH, subRowH, true, spellLabel, spellSub, 48), spellLabel, prefs.SpellCheckEnabled(), func(next *session.Preferences) {
		next.DisableSpellCheck = !next.DisableSpellCheck
	})
	smartLabel := local("智能标点（输入时转换引号/省略号/破折号）", "Smart punctuation (quotes, ellipsis, dashes)")
	view.toggle(smartPunctToggleID, view.rowAt(card, card.Y+5*rowH+subRowH, rowH, true, smartLabel, "", 48), smartLabel, prefs.SmartPunctuation, func(next *session.Preferences) {
		next.SmartPunctuation = !next.SmartPunctuation
	})
	bounds.Y += view.groupHeight(6, 1) + view.groupGap()

	view.paintReadingThemes(bounds)
	bounds.Y += view.headingH() + view.swatchesH() + view.groupGap()
	view.paintTypographyPreview(bounds)
	bounds.Y += view.typographyPreviewH() + view.groupGap()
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
				state.settings.feedback = local("正在录制「"+zh+"」快捷键：请按下组合键，按 Esc 取消", "Recording "+en+": press a shortcut, Esc to cancel")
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
							state.settings.feedback = local("与“"+ownerZH+"”冲突，未修改", "Conflicts with "+ownerEN+"; unchanged")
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
			state.settings.feedback = state.local("与“"+zh+"”冲突，未修改", "Conflicts with "+en+"; unchanged")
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

func (view settingsView) paintTypographyPreview(bounds ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences
	appearance := readingAppearance(prefs.ReadingTheme, state.dark, view.palette)
	card := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: view.typographyPreviewH()}
	view.canvas.RoundedBorder(card, radiusCard, 1, appearance.tableBorder, appearance.palette.background)

	themeName := local("标准", "Standard")
	switch prefs.ReadingTheme {
	case "soft":
		themeName = local("柔和", "Soft Sage")
	case "github":
		themeName = "GitHub"
	case "parchment":
		themeName = local("羊皮纸", "Parchment")
	case "academic":
		themeName = local("典雅", "Classic")
	case "nord":
		themeName = "Nord"
	}
	lineLabel := local("标准行距", "Standard")
	lineStep := float32(19)
	switch prefs.LineSpacing {
	case "compact":
		lineLabel = local("紧凑行距", "Compact")
		lineStep = 16
	case "relaxed":
		lineLabel = local("宽松行距", "Relaxed")
		lineStep = 22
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
	meta := themeName + " · " + strconv.Itoa(prefs.ReadingSize) + "px · " + lineLabel + " · " + widthLabel + fontTag

	// Quiet paper specimen: clean top caption without busy pill/ruler clutter
	padX := float32(20)
	mono := prefs.BodyFont == "mono"
	serif := prefs.BodyFont == "serif"
	innerW := max(120, card.Width-2*padX)
	view.canvas.Label(ellipsize(view.canvas, meta, innerW, state.uiSize(10.5)), ui.Rect{X: card.X + padX, Y: card.Y + 10, Width: innerW, Height: 14}, gfx.TextStyle{
		Size: state.uiSize(10.5), Weight: gfx.WeightMedium, Color: appearance.palette.muted,
	})

	titleRect := ui.Rect{X: card.X + padX, Y: card.Y + 29, Width: innerW, Height: view.palette.scaled(19)}
	view.canvas.Label(ellipsizeWeight(view.canvas, local("墨栈 · 排版预览", "MarkStack · Specimen"), titleRect.Width, state.uiSize(14), gfx.WeightSemibold), titleRect, gfx.TextStyle{
		Size: state.uiSize(14), Weight: gfx.WeightSemibold, Italic: serif, Color: appearance.palette.ink, Mono: mono,
	})
	bodyY := titleRect.Y + titleRect.Height + 2
	bodyRect := ui.Rect{X: card.X + padX, Y: bodyY, Width: innerW, Height: view.palette.scaled(16)}
	view.canvas.Label(ellipsize(view.canvas, local("纯文本之上见字如面，标题、脚注[^1]与引文皆遵循出版级排印韵律。", "Plain text calibrated for long-form focus — headings, footnotes[^1], and quiet rhythm."), bodyRect.Width, state.uiSize(11.5)), bodyRect, gfx.TextStyle{
		Size: state.uiSize(11.5), Weight: gfx.WeightRegular, Color: appearance.palette.inkSecondary, Mono: mono,
	})
	quoteY := min(card.Y+card.Height-19, bodyY+lineStep)
	view.canvas.Rounded(ui.Rect{X: card.X + padX, Y: quoteY + 2, Width: 2.5, Height: 11}, 1.25, appearance.link)
	view.canvas.Label(ellipsize(view.canvas, local("“写作是在安静的纸面上梳理思想。”", "“Writing belongs on a calm sheet of paper.”"), innerW-12, state.uiSize(10.5)), ui.Rect{X: card.X + padX + 9, Y: quoteY, Width: innerW - 12, Height: 15}, gfx.TextStyle{
		Size: state.uiSize(10.5), Italic: true, Color: appearance.palette.muted, Mono: mono,
	})
}

func (view settingsView) paintFeedbackBanner(bounds ui.Rect, feedback string) {
	state := view.state
	toneCol := view.palette.success
	icon := icons.Check
	isRecording := state.settings.section == settingsShortcuts &&
		state.settings.capturing != keybindings.None &&
		(strings.HasPrefix(feedback, "正在录制") || strings.HasPrefix(feedback, "Recording "))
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
	switch {
	case isError:
		toneCol = view.palette.danger
		icon = icons.TriangleAlert
	case isRecording:
		toneCol = view.palette.accent
		icon = icons.Keyboard
	}
	fill := view.palette.elevated.Mix(toneCol, 0.09)
	border := view.palette.elevated.Mix(toneCol, 0.36)
	if state.dark {
		fill = view.palette.elevated.Mix(toneCol, 0.16)
		border = view.palette.elevated.Mix(toneCol, 0.44)
	}
	view.canvas.RoundedBorder(bounds, radiusMD, 1, border, fill)
	view.canvas.DrawIcon(icon, ui.Rect{X: bounds.X + 11, Y: bounds.Y + (bounds.Height-15)/2, Width: 15, Height: 15}, toneCol)
	textX := bounds.X + 33
	view.label(feedback, ui.Rect{X: textX, Y: bounds.Y, Width: max(0, bounds.X+bounds.Width-textX-10), Height: bounds.Height}, 12, gfx.WeightMedium, toneCol)
}

func (view settingsView) paintKeycapButton(id gfx.ID, caption, label string, bounds ui.Rect, capturing bool, action func()) {
	if capturing {
		fill := view.palette.elevated.Mix(view.palette.accent, 0.12)
		if view.state.dark {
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
	// Fallback single cap if tokens exceed bounds width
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
	if view.state.dark {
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
		{settingsGeneral, "外观（浅色/深色）", "Appearance (Light / Dark)", "theme dark light skin 外观 浅色 深色"},
		{settingsGeneral, "界面语言与字号", "Language & UI Text Size", "language chinese english font size 语言 中文 英文 缩放"},
		{settingsGeneral, "标签栏与编号", "Tabs & Tab Numbers", "tab numbers always show 标签 序号"},
		{settingsWriting, "正文字号与字体", "Editor Size & Body Font", "font mono reading source size 字体 字号 等宽"},
		{settingsWriting, "阅读主题风格", "Reading Themes", "theme standard soft github parchment nord 主题 羊皮纸"},
		{settingsWriting, "自动保存 / 打字机 / 专注模式", "Auto-save / Typewriter / Focus Mode", "autosave typewriter focus 保存 打字机 专注"},
		{settingsWriting, "PDF 导出与目录", "PDF Export & TOC", "pdf header footer toc academic emoji 页眉 页脚 目录 表情"},
		{settingsWriting, "今日日记模板（自定义变量）", "Daily Note Template (Custom Variables)", "daily note template 日记 模板 date weekday 变量"},
		{settingsShortcuts, "自定义键盘快捷键", "Customize Keyboard Shortcuts", "shortcut keybinding keymap 快捷键 键位"},
		{settingsImageHost, "图片上传（本地 / 自定义 HTTP / S3）", "Image Upload (Local / HTTP / S3)", "image s3 http oss r2 minio 图床 上传"},
		{settingsSync, "加密备份与多端同步（WebDAV / S3 / Git）", "Encrypted Backup & Sync (WebDAV / S3 / Git)", "sync backup webdav s3 git aes 备份 同步 加密"},
		{settingsAI, "AI 助手与模型服务商", "AI Assistant & Providers", "ai openai anthropic claude codex model 模型"},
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
		view.label(local("请尝试其他关键词，如“主题”“字体”“AI”“PDF”。", "Try another keyword such as theme, font, AI, or PDF."), view.cardRow(card, 0), 12, gfx.WeightRegular, view.palette.muted)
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

func (view settingsView) paintReadingThemes(bounds ui.Rect) {
	local := view.state.local
	view.heading(bounds, local("纸面阅读主题", "Reading Specimens"))
	const gap = float32(8)
	height := (view.swatchesH() - gap) / 2
	width := (bounds.Width - 2*gap) / 3
	for index, spec := range []struct {
		opt   settingOption
		zhSub string
		enSub string
	}{
		{settingOption{readingStandardID, "standard", local("标准", "Standard"), local("标准阅读主题", "Standard reading theme")}, "纯净素白", "Crisp white"},
		{settingOption{readingSoftID, "soft", local("柔和", "Soft"), local("柔和阅读主题", "Soft reading theme")}, "护眼淡青", "Quiet sage"},
		{settingOption{readingGitHubID, "github", "GitHub", local("GitHub 阅读主题", "GitHub reading theme")}, "技术文档", "Clean docs"},
		{settingOption{readingParchmentID, "parchment", local("羊皮纸", "Parchment"), local("羊皮纸阅读主题", "Parchment reading theme")}, "暖黄旧书", "Warm book"},
		{settingOption{readingAcademicID, "academic", local("典雅", "Classic"), local("典雅阅读主题", "Classic reading theme")}, "长文刊物", "Editorial"},
		{settingOption{readingNordID, "nord", "Nord", local("Nord 阅读主题", "Nord reading theme")}, "极地冷蓝", "Arctic frost"},
	} {
		option := spec.opt
		box := ui.Rect{X: bounds.X + float32(index%3)*(width+gap), Y: bounds.Y + view.headingH() + float32(index/3)*(height+gap), Width: width, Height: height}
		appearance := readingAppearance(option.value, view.state.dark, view.palette)
		active := view.state.preferences.ReadingTheme == option.value
		border, stroke, fill := view.palette.border, float32(1), view.palette.elevated
		if active {
			border, stroke = view.palette.accent, 1.5
		} else if view.canvas.Hovered() == option.id {
			border = view.palette.borderControl
			fill = view.palette.elevated.Mix(view.palette.ink, 0.025)
		}
		view.canvas.RoundedBorder(box, radiusMD, stroke, border, fill)
		miniPage := ui.Rect{X: box.X + 8, Y: box.Y + (box.Height-30)/2, Width: 34, Height: 30}
		view.canvas.RoundedBorder(miniPage, radiusSM, 1, appearance.tableBorder, appearance.palette.background)
		view.canvas.Label("Aa", ui.Rect{X: miniPage.X + 6, Y: miniPage.Y + 3, Width: 22, Height: 14}, gfx.TextStyle{
			Size: 11, Weight: gfx.WeightSemibold, Color: appearance.palette.ink,
		})
		view.canvas.Rounded(ui.Rect{X: miniPage.X + 6, Y: miniPage.Y + 19, Width: 20, Height: 2}, 1, appearance.palette.muted.WithAlpha(0.45))
		view.canvas.Rounded(ui.Rect{X: miniPage.X + 6, Y: miniPage.Y + 23, Width: 14, Height: 2}, 1, appearance.palette.muted.WithAlpha(0.28))

		rightInset := float32(8)
		if active {
			view.canvas.DrawIcon(icons.Check, ui.Rect{X: box.X + box.Width - 21, Y: box.Y + (box.Height-13)/2, Width: 13, Height: 13}, view.palette.accent)
			rightInset = 25
		}
		textX := miniPage.X + miniPage.Width + 8
		textW := max(20, box.X+box.Width-rightInset-textX)
		topY := box.Y + (box.Height-view.palette.scaled(30))/2
		view.label(option.caption, ui.Rect{X: textX, Y: topY, Width: textW, Height: 16}, 12, gfx.WeightSemibold, view.palette.ink)
		view.label(local(spec.zhSub, spec.enSub), ui.Rect{X: textX, Y: topY + 16, Width: textW, Height: 14}, 10, gfx.WeightRegular, view.palette.muted)
		view.control(option.id, option.label, box, radiusMD, active, true, func() {
			view.change(func(next *session.Preferences) { next.ReadingTheme = option.value })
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
