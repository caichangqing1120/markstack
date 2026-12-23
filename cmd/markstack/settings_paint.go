package main

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
)

func paintRailRestoreButton(view settingsView, id gfx.ID, caption string, bounds ui.Rect, enabled bool, onClick func()) {
	hovered := enabled && view.canvas.Hovered() == id
	pressed := enabled && view.canvas.Pressed() == id
	fg := view.palette.muted
	iconCol := view.palette.muted
	if !enabled {
		fg = view.palette.inkDisabled
		iconCol = view.palette.inkDisabled
	} else if pressed {
		view.canvas.Rounded(bounds, radiusMD, view.palette.pressed)
		fg = view.palette.danger
		iconCol = view.palette.danger
	} else if hovered {
		view.canvas.Rounded(bounds, radiusMD, view.palette.hover)
		fg = view.palette.ink
		iconCol = view.palette.inkSecondary
	}
	const iconSize = float32(13.5)
	view.canvas.DrawIcon(icons.Undo2, ui.Rect{
		X:      bounds.X + 10,
		Y:      bounds.Y + (bounds.Height-iconSize)/2,
		Width:  iconSize,
		Height: iconSize,
	}, iconCol)
	view.label(caption, bounds.Inset(gfx.Insets{Left: 30, Right: 8}), 12, gfx.WeightRegular, fg)
	view.control(id, caption, bounds, radiusMD, false, enabled, onClick)
}
func (state *model) paintSettings(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if !state.settingsOpen {
		return
	}
	canvas.PushLayer(layerSettingsModal)
	canvas.PushFocusScope(settingsScope)
	defer canvas.PopLayer()
	defer canvas.PopFocusScope()
	canvas.TrapFocus(settingsScope)
	view := settingsView{state: state, canvas: canvas, theme: theme, palette: palette}
	canDismiss := !state.updates.installing
	closeLabel := state.local("关闭设置", "Close Settings")

	// Full-canvas Editorial Studio surface: declare top MoveRegion under Backdrop so window dragging works cleanly.
	leading, trailing := canvas.TitlebarInsets()
	topSafe := max(float32(topBarHeight), 38)
	canvas.Fill(viewport, palette.bar)
	if dragW := viewport.Width - leading - trailing; dragW > 0 {
		canvas.MoveRegion(ui.Rect{X: viewport.X + leading, Y: viewport.Y, Width: dragW, Height: topSafe})
	}
	canvas.HitWithOptions(settingsBackdropID, viewport, closeLabel, gfx.HitOptions{Role: gfx.RoleButton, Backdrop: true, SkipFocus: true})

	local := state.local
	type settingsTabSpec struct {
		section        settingsSection
		group          uint8
		id             gfx.ID
		icon           gfx.Icon
		name, subtitle string
	}
	tabs := []settingsTabSpec{
		{settingsGeneral, 0, settingsGeneralID, icons.Settings2, local("外观与通用", "General"), local("全工作台日夜配色主题、界面语言与顶栏标签行为", "Whole-workbench appearance, paired themes, language, and titlebar behavior")},
		{settingsWriting, 0, settingsWritingID, icons.Writing, local("写作与导出", "Typography & Export"), local("正文字体与实时排版预览、格式栏开关、PDF 导出与富文本复制", "Body font, live specimen, formatting toolbar, PDF export & rich copy")},
		{settingsExport, 0, settingsExportID, icons.Template, state.effectiveLocale().ExportTemplate("title"), state.effectiveLocale().ExportTemplate("intro")},
		{settingsShortcuts, 0, settingsShortcutsID, icons.Keyboard, local("快捷键", "Shortcuts"), local("为写作、格式与命令面板定制高效键位", "Customize tactile keyboard shortcuts for writing and commands")},
		{settingsImageHost, 1, settingsImageHostID, icons.CloudUpload, local("图片上传", "Image Upload"), local("管理本地 assets/ 保存，或配置自定义 HTTP / S3 对象存储自动上传", "Save images locally in assets/ or auto-upload to HTTP / S3 storage")},
		{settingsSync, 1, settingsSyncID, icons.RefreshCw, local("备份与同步", "Vault & Sync"), local("端到端 AES-256-GCM 本地加密保险库与多端云同步", "End-to-end encrypted vault backups and multi-device sync")},
		{settingsAI, 2, settingsAIID, icons.AIAssistant, local("AI 助手", "AI Assistant"), local("连接本地 CLI 与云端模型，作为你的写作搭档", "AI writing partner powered by local CLIs or model APIs")},
	}
	if state.labEnabled(labMCPServer) {
		tabs = append(tabs, settingsTabSpec{settingsMCP, 2, settingsMCPID, icons.MCP, "MCP", local("向外部工具开放当前工作区或接入只读资料源", "Expose workspace over MCP or connect external read-only sources")})
	}
	tabs = append(tabs,
		settingsTabSpec{settingsLabs, 2, settingsLabsID, icons.FlaskConical, local("实验室", "Labs"), local("默认关闭的实验性功能开关，按需开启", "Opt-in experimental features (off by default)")},
		settingsTabSpec{settingsAbout, 2, settingsAboutID, icons.Info, local("关于与更新", "About & Updates"), local("版本印记、运行环境诊断与静默增量更新通道", "Edition colophon, diagnostics, and delta updates")},
	)

	// Reserve space for the longest translated label in its selected weight.
	// Keep the content pane usable even at minimum window width.
	sidebarWidth := min(float32(224), max(float32(198), viewport.Width*0.20))
	maxRail := min(float32(252), viewport.Width-488)
	for _, tab := range tabs {
		textWidth := canvas.TextWidthWeight(tab.name, state.preferences.UISize(settingsNavTextSize), gfx.WeightSemibold)
		sidebarWidth = max(sidebarWidth, min(maxRail, textWidth+2*settingsNavMargin+settingsNavTextInset+settingsNavTextEnd+2))
	}
	canvas.Fill(ui.Rect{X: viewport.X, Y: viewport.Y, Width: sidebarWidth, Height: viewport.Height}, palette.sidebar)
	canvas.Fill(ui.Rect{X: viewport.X + sidebarWidth, Y: viewport.Y, Width: 1, Height: viewport.Height}, softCardBorder(palette))

	panel := &state.settings
	panel.ensureSearch()
	// Quiet sidebar header clear of macOS traffic lights + subtle return button
	view.canvas.DrawIcon(icons.MarkstackMark, ui.Rect{X: viewport.X + 16, Y: viewport.Y + topSafe + 6, Width: iconSizeMD, Height: iconSizeMD}, palette.inkSecondary)
	view.label(local("墨栈设置", "Settings"), ui.Rect{X: viewport.X + 42, Y: viewport.Y + topSafe + 2, Width: sidebarWidth - 80, Height: 26}, 14.5, gfx.WeightSemibold, palette.ink)
	backBtn := ui.Rect{X: viewport.X + sidebarWidth - 34, Y: viewport.Y + topSafe + 3, Width: 24, Height: 24}
	if canDismiss && canvas.Hovered() == settingsBackID {
		canvas.Rounded(backBtn, radiusSM, palette.hover)
	}
	canvas.DrawIcon(icons.ArrowLeft, backBtn.Inset(gfx.All(5)), palette.muted)
	backHint := local("返回编辑器", "Back to Editor")
	canvas.HitWithOptions(settingsBackID, backBtn, backHint, gfx.HitOptions{Role: gfx.RoleButton, Hint: backHint, Disabled: !canDismiss, SkipFocus: true})
	if canDismiss && canvas.Clicked(settingsBackID) {
		state.dismissSettings()
	}

	searchRect := ui.Rect{X: viewport.X + 12, Y: viewport.Y + topSafe + 32, Width: sidebarWidth - 24, Height: 28}
	view.paintSearchInput(searchRect, settingsSearchID, local("搜索设置", "Search settings"), local("搜索设置项…", "Search settings…"), panel.search.String())

	rightX := viewport.X + sidebarWidth + 1
	rightW := max(0, viewport.Width-sidebarWidth-1)
	colW := min(float32(720), max(float32(320), rightW-44))
	const gutter = float32(6)
	bodyW := min(rightW-8, colW+gutter+10)
	colX := rightX + max(4, (rightW-bodyW)/2)
	contentWidth := max(0, bodyW-gutter-10)

	closeX := min(colX+contentWidth-30, viewport.X+viewport.Width-max(float32(46), trailing+16))
	closeBounds := ui.Rect{X: max(colX+120, closeX), Y: viewport.Y + topSafe + 4, Width: 30, Height: 30}
	escW := paintKbdRight(canvas, "Esc", closeBounds.X-6, closeBounds.Y+closeBounds.Height/2, true, false, palette)
	rightControlsLeft := closeBounds.X - 6 - escW

	if canvas.Hovered() == settingsCloseID {
		canvas.Rounded(closeBounds, radiusMD, palette.hover)
	}
	canvas.DrawIcon(icons.X, closeBounds.Inset(gfx.All(7.5)), palette.muted)
	if canDismiss && canvas.FocusVisible() == settingsCloseID {
		canvas.RoundedBorder(closeBounds, radiusMD, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(settingsCloseID, closeBounds, closeLabel, gfx.HitOptions{Role: gfx.RoleButton, Hint: closeLabel, Disabled: !canDismiss})
	if canDismiss && canvas.Clicked(settingsCloseID) {
		state.dismissSettings()
	}
	if canDismiss {
		canvas.SetInitialFocus(settingsCloseID)
		canvas.SetEscapeTarget(settingsCloseID)
	}

	navEnabled := canDismiss && !panel.reset && !panel.shortcutsResetAll && panel.shortcuts.resetPending == keybindings.None
	if navEnabled {
		for _, item := range tabs {
			if item.section != panel.section && canvas.Clicked(item.id) {
				state.selectSettingsSection(item.section)
				panel.ensureSearch()
				break
			}
		}
	}
	panel.ensureSearch()
	navY := viewport.Y + topSafe + 66
	groupLabels := [3]string{
		local("写作空间", "STUDIO"),
		local("资产与同步", "LIBRARY"),
		local("智能与版本", "SYSTEM"),
	}
	// Spend spare height on section spacing before increasing the row pitch.
	room := max(0, viewport.Height-44-(navY-viewport.Y)-float32(len(tabs))*30)
	microH := min(palette.scaled(23), max(palette.scaled(15), room/5))
	groupGap := min(palette.scaled(10), max(3, (room-3*microH)/2))
	navSpace := viewport.Height - 44 - (navY - viewport.Y) - 3*microH - 2*groupGap
	navStep := min(palette.scaled(36), navSpace/float32(len(tabs)))
	navHeight := min(palette.scaled(32), navStep-2)
	searching := strings.TrimSpace(panel.search.String()) != ""
	activeTab := tabs[0]
	var prevGroup uint8 = 255
	for _, item := range tabs {
		if item.section == panel.section {
			activeTab = item
		}
		if item.group != prevGroup {
			if prevGroup != 255 {
				navY += groupGap
			}
			view.label(groupLabels[item.group], ui.Rect{X: viewport.X + 18, Y: navY, Width: sidebarWidth - 32, Height: microH}, 10.5, gfx.WeightSemibold, palette.muted)
			navY += microH
			prevGroup = item.group
		}
		bounds := ui.Rect{X: viewport.X + settingsNavMargin, Y: navY, Width: sidebarWidth - 2*settingsNavMargin, Height: navHeight}
		view.navigation(item.id, item.icon, item.name, bounds, !searching && panel.section == item.section, navEnabled)
		navY += navStep
	}

	// Quiet bottom-left Restore Defaults button anchored cleanly in the navigation rail
	canvas.Fill(ui.Rect{X: viewport.X + 12, Y: viewport.Y + viewport.Height - 44, Width: sidebarWidth - 24, Height: 1}, softRowDivider(palette))
	resetRect := ui.Rect{X: viewport.X + 10, Y: viewport.Y + viewport.Height - 37, Width: sidebarWidth - 20, Height: 28}
	paintRailRestoreButton(view, resetPreferencesID, local("恢复默认设置", "Restore defaults"), resetRect, navEnabled, func() {
		state.settings.reset = true
	})

	headerTitle := activeTab.name
	headerSub := activeTab.subtitle
	if searching {
		headerTitle = local("搜索偏好", "Search Studio")
		headerSub = local("快速跳转至匹配的写作偏好与工具配置", "Jump directly to matching settings and preferences")
	}
	headerW := max(80, rightControlsLeft-colX-14)
	feedbackValue := &panel.feedback
	if panel.section == settingsImageHost && state.imageHost.form != nil {
		feedbackValue = &state.imageHost.form.feedback
	} else if panel.section == settingsSync && state.sync.form != nil {
		feedbackValue = &state.sync.form.feedback
	} else if (panel.section == settingsAI || panel.section == settingsMCP) && state.ai.form != nil {
		feedbackValue = &state.ai.form.feedback
	} else if state.settingsError != "" {
		feedbackValue = &state.settingsError
	}
	feedback := *feedbackValue
	// A preference failure has a known severity in every language. Never
	// let a translated error fall through to the expiring success banner.
	var tone feedbackTone
	switch {
	case feedbackValue == &state.settingsError:
		tone = feedbackError
	case panel.section == settingsSync && state.sync.form != nil:
		tone = state.sync.feedbackTone
	default:
		tone = settingsFeedbackTone(feedback)
	}
	notice := &panel.feedbackNotice
	if notice.label != feedback || notice.tone != tone {
		*notice = toastState{label: feedback, tone: tone}
	}
	if feedback != "" && tone == feedbackSuccess && panel.capturing == keybindings.None {
		now := canvas.Now()
		if notice.expires == 0 {
			notice.expires = now + toastDuration
		}
		if now >= notice.expires {
			*feedbackValue, feedback = "", ""
			*notice = toastState{}
			if panel.section == settingsSync {
				state.sync.setSyncFeedback("", feedbackInfo)
			}
		} else {
			canvas.RequestFrameIn(notice.expires - now)
		}
	}
	titleH, subH := max(26, palette.scaled(26)), max(17, palette.scaled(17))
	titleY := viewport.Y + topSafe - 2
	bodyY := titleY + titleH + subH + 7
	body := ui.Rect{X: colX, Y: bodyY, Width: bodyW, Height: max(80, viewport.Bottom()-bodyY-6)}
	inlineBanner := false
	var bannerRect ui.Rect
	if feedback != "" {
		pillW := min(max(float32(220), canvas.TextWidthWeight(feedback, state.preferences.UISize(12), gfx.WeightMedium)+48), max(float32(220), rightControlsLeft-colX-190))
		if rightControlsLeft-colX >= 460 {
			inlineBanner = true
			bannerRect = ui.Rect{X: rightControlsLeft - pillW - 12, Y: viewport.Y + topSafe + 2, Width: pillW, Height: palette.scaled(32)}
			headerW = min(headerW, max(80, bannerRect.X-colX-12))
		} else {
			w := min(body.Width-24, pillW)
			bannerRect = ui.Rect{X: body.X + (body.Width-w)/2, Y: body.Y + body.Height - palette.scaled(42), Width: w, Height: palette.scaled(34)}
		}
	}
	view.label(headerTitle, ui.Rect{X: colX, Y: titleY, Width: headerW, Height: titleH}, 20, gfx.WeightSemibold, palette.ink)
	view.label(headerSub, ui.Rect{X: colX, Y: titleY + titleH, Width: headerW, Height: subH}, 12, gfx.WeightRegular, palette.muted)
	if feedback != "" {
		if inlineBanner {
			view.paintFeedbackBanner(bannerRect, feedback, tone)
		} else {
			defer func(rect ui.Rect, msg string, tone feedbackTone) {
				canvas.PushLayer(layerSettingsBanner)
				canvas.Elevate(rect, radiusMD, gfx.ShadowMD)
				view.paintFeedbackBanner(rect, msg, tone)
				canvas.PopLayer()
			}(bannerRect, feedback, tone)
		}
	}
	contentWidth = max(0, body.Width-gutter-10)
	if panel.reset {
		panel.scrollbar = components.ScrollAreaGeometry{}
		body.Width = contentWidth
		view.paintReset(body)
		return
	}
	if panel.shortcutsResetAll {
		panel.scrollbar = components.ScrollAreaGeometry{}
		body.Width = contentWidth
		view.paintResetShortcuts(body)
		return
	}
	if panel.shortcuts.resetPending != keybindings.None {
		panel.scrollbar = components.ScrollAreaGeometry{}
		body.Width = contentWidth
		view.paintResetSuspendedShortcut(body)
		return
	}
	if searching {
		panel.scrollbar = components.ScrollAreaGeometry{}
		body.Width = contentWidth
		view.paintSettingsSearch(body, panel.search.String())
		return
	}
	scrollTheme := theme
	scrollTheme.Border = palette.scrollbar
	if panel.dragging || canvas.Hovered() == settingsScrollbarID {
		scrollTheme.Border = palette.scrollbarHot
	}
	area := components.BeginScrollArea(canvas, scrollTheme, body, ui.Size{Width: contentWidth, Height: view.contentHeight()}).
		Offset(0, panel.scroll).ScrollbarSize(gutter).ReserveScrollbars().
		VerticalScrollbar(settingsScrollbarID, local("滚动设置", "Scroll settings"), "")
	geometry := area.BeginContent()
	panel.scrollbar, panel.scroll = geometry, geometry.OffsetY
	content := ui.Rect{X: body.X, Y: body.Y - panel.scroll, Width: contentWidth}
	switch panel.section {
	case settingsGeneral:
		view.paintGeneral(content)
	case settingsWriting:
		view.paintWriting(content)
	case settingsExport:
		view.paintTemplates(content)
	case settingsShortcuts:
		view.paintShortcuts(content)
	case settingsImageHost:
		view.paintImageHost(content)
	case settingsSync:
		view.paintSyncSection(content)
	case settingsAbout:
		view.paintAbout(content)
	case settingsAI:
		view.paintAISection(content)
	case settingsMCP:
		if state.labEnabled(labMCPServer) {
			view.paintMCPSection(content)
		} else {
			view.paintLabs(content)
		}
	case settingsLabs:
		view.paintLabs(content)
	}
	area.EndContent()
	view.paintFontPicker(viewport)
	if (panel.section == settingsAI || panel.section == settingsMCP) && state.ai.form != nil {
		view.paintAIMCPPopover(viewport)
	} else if panel.section == settingsSync && state.sync.form != nil {
		view.paintSyncPopover(viewport)
		view.paintSyncPassphraseDialog(viewport)
	}
}
func (panel *settingsPanel) scrollTo(offset float32) gfx.EventResult {
	next := max(0, min(offset, panel.scrollbar.MaxOffsetY))
	changed := next != panel.scroll
	panel.scroll = next
	return gfx.EventResult{Handled: true, Repaint: changed}
}
func (panel *settingsPanel) scrollPointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Target != settingsScrollbarID || event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		thumb := panel.scrollbar.VerticalThumb
		panel.dragging = true
		panel.thumbGrab = thumb.Height / 2
		if event.Y >= thumb.Y && event.Y < thumb.Y+thumb.Height {
			panel.thumbGrab = event.Y - thumb.Y
		}
	case gfx.PointerMove:
		if !panel.dragging {
			return gfx.EventResult{}
		}
	default:
		panel.dragging = false
		return gfx.EventResult{}
	}
	return panel.scrollTo(panel.scrollbar.VerticalOffsetForThumb(event.Y - panel.thumbGrab))
}
