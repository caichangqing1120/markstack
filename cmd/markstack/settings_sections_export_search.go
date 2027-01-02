package main

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/themepack"
)

func (view settingsView) paintTypographyPreview(bounds ui.Rect) {
	state := view.state
	local := state.local
	prefs := state.preferences
	appearance := state.markdownAppearance(view.palette)
	titleSize, bodySize, codeSize, quoteSize, lineGap, bodyH := typographyPreviewMetrics(prefs)
	card := view.groupSized(bounds, local("排版实时预览", "Live Typography Preview"), bodyH)

	spec, _ := themepack.LookupFamily(prefs.ReadingTheme)
	themeName := local(spec.Zh, spec.En)
	if customPack, ok := themepack.Find(state.chrome.workspaceThemes(state.session.Root, state.settingsStore), prefs.ReadingTheme); ok {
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
	view.canvas.Label(ellipsize(view.canvas, meta, metaRect.Width, state.preferences.UISize(11)), metaRect, gfx.TextStyle{
		Size: state.preferences.UISize(11), Weight: gfx.WeightMedium, Color: view.palette.muted,
	})

	dark := effectiveDarkMode(state)
	activeKey := themepack.CanonicalKey(prefs.ReadingTheme)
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
		tipFont := state.preferences.UISize(11.5)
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
		{settingsShortcuts, "自定义键盘快捷键", "Customize Keyboard Shortcuts", "shortcut keybinding keymap style typora vscode vs code 快捷键 键位 风格 快捷键风格"},
		{settingsImageHost, "图片上传（本地 / 自定义 HTTP / S3）", "Image Upload (Local / HTTP / S3)", "image s3 http oss r2 minio 图床 上传"},
		{settingsSync, "加密备份与多端同步（WebDAV / S3 / Git）", "Encrypted Backup & Sync (WebDAV / S3 / Git)", "sync backup webdav s3 git aes 备份 同步 加密"},
		{settingsAI, "AI 助手、快速模型与生成偏好", "AI Assistant, Fast Model & Generation Preferences", "ai openai anthropic claude codex gemini openrouter model fast temperature system prompt 模型 快速 温度 风格 系统 提示词"},
		{settingsLabs, "实验室（实验性功能开关）", "Labs (Experimental Features)", "labs graph ghost csv timer pomodoro mcp 实验 图谱 幽灵 计时"},
		{settingsAbout, "版本信息、诊断与软件更新", "About, Diagnostics & Updates", "about version update channel diagnostics 下载源 cnb 镜像 download source mirror github 关于 更新 版本"},
	}
	if state.labEnabled(labMCPServer) {
		catalog = append(catalog, settingsSearchItem{settingsMCP, "本地 MCP 服务与外部源", "Local MCP Server & Sources", "mcp server token stdio claude cursor 工具"})
	}
	var matches, phonetic []settingsSearchItem
	for _, item := range catalog {
		hay := strings.ToLower(item.zh + " " + item.en + " " + item.keys)
		if strings.Contains(hay, q) {
			matches = append(matches, item)
		} else if matchPinyin(hay, q) {
			phonetic = append(phonetic, item)
		}
	}
	matches = append(matches, phonetic...)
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
	hasWorkspaceTpl, hasGlobalTpl := session.DailyTemplateState(view.state.session.Root, view.state.settingsStore)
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
		state.finishSettingsChange(state.commitPreferences(session.DefaultPreferences(), true))
		if state.settingsError == "" {
			state.showToast("已恢复默认设置", "Settings restored")
		}
	})
	view.canvas.SetInitialFocus(cancelResetPreferencesID)
	view.canvas.SetEscapeTarget(cancelResetPreferencesID)
}
