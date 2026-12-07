package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"time"
	"unicode/utf8"
)

const (
	topBarHeight    = 40
	tabBarHeight    = 34
	documentTop     = topBarHeight + tabBarHeight
	statusBarHeight = 26
	previewTopInset = 46
	formatBodyInset = 35
)

var (
	emptyRecentRows      = controlTree.Sub(page, controlTree.Name("empty-sidebar-recents"))
	emptyRecentRemoveIDs = controlTree.Sub(page, controlTree.Name("empty-sidebar-recent-remove"))
	emptyNewDocID        = controlTree.ID(page, "empty-sidebar-new-doc")
	sidebarRecentID      = controlTree.ID(page, "sidebar-recent")
	sidebarMediaID       = controlTree.ID(page, "sidebar-media")
)

func (state *model) showTabBar() bool {
	return len(state.session.Tabs) > 1 || state.preferences.AlwaysShowTabs
}

var chromeTooltipOptions = components.TooltipOptions{Layer: 20, MaxWidth: 360}

func (state *model) paint(canvas *gfx.Canvas, size ui.Size) {
	tPaint := perfTraceStart()
	defer func() {
		perfTracePhase("paint.total", tPaint, "")
	}()
	defer state.runtime.enterUI()()
	state.drainUIQueue()
	state.syncDocumentView()
	defer state.syncNativeMenuBar()
	defer state.syncBacklinks()
	defer state.syncDiskWatch()
	defer state.scheduleSessionManifest()
	defer func() {
		tRec := perfTraceStart()
		state.scheduleRecovery()
		perfTracePhase("recovery", tRec, "")
	}()
	defer state.scheduleAutoSave()
	state.chrome.paneViewport = size.Width
	state.chrome.dropHeight = size.Height
	if current := state.session.Current(); current != nil && current.Kind == workspace.RichHTMLKind && state.mode == splitMode {
		state.mode = renderedMode
	}
	if current := state.session.Current(); current != nil && (current.ReadOnly() || current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind) {
		state.mode = editMode
	}
	if current := state.session.Current(); current != nil && current.Kind == workspace.RichHTMLKind {
		state.html.sync(current)
	}
	if state.mode == renderedMode {
		if current := state.session.Current(); current != nil {
			tSync := perfTraceStart()
			state.syncRendered(current)
			state.syncCodeBlock(current)
			state.syncTableCell(current)
			perfTracePhase("syncRendered", tSync, "")
		}
	} else {
		state.codeBlock = codeBlockEditor{}
		state.table = tableEditor{}
	}
	state.syncDocumentFind()
	theme, palette := state.look()
	state.refreshTextMenuLabels()
	viewport := ui.Rect{Width: size.Width, Height: size.Height}
	canvas.Fill(viewport, palette.background)
	canvas.MoveRegion(ui.Rect{X: 0, Y: 0, Width: size.Width, Height: topBarHeight})
	statusHeight := palette.scaled(statusBarHeight)
	recoveryWarning := state.recoveryStatusWarning()
	if state.mode == readMode {
		statusHeight = 0
	} else if recoveryWarning != "" {
		statusHeight += 22
	}
	sidebarOpen := state.sidebar
	sidebarWidth, outlineWidth := state.paneWidths(size.Width)
	if sidebarOpen {
		state.paintSidebar(canvas, theme, palette, ui.Rect{X: 0, Y: 0, Width: sidebarWidth, Height: size.Height - statusHeight})
	} else {
		state.tree.rect = ui.Rect{}
		state.workspaceSearch.rect = ui.Rect{}
		state.workspaceSearch.resultsRect = ui.Rect{}
	}
	main := ui.Rect{X: sidebarWidth, Y: 0, Width: size.Width - sidebarWidth, Height: size.Height - statusHeight}
	showTabs := state.showTabBar()
	state.paintTopBar(canvas, size, palette, sidebarWidth, sidebarOpen, showTabs)
	contentY := float32(topBarHeight)
	if showTabs {
		state.paintTabs(canvas, palette, ui.Rect{X: main.X, Y: topBarHeight, Width: main.Width, Height: tabBarHeight})
		contentY += tabBarHeight
	}
	content := ui.Rect{X: main.X, Y: contentY, Width: main.Width, Height: max(0, size.Height-contentY-statusHeight)}
	state.chrome.formatBarRect = ui.Rect{}
	if state.formatBarVisible() {
		state.paintFormattingToolbar(canvas, palette, ui.Rect{X: main.X, Y: content.Y, Width: main.Width, Height: formatBarHeight})
		content.Y += formatBarHeight
		content.Height = max(0, content.Height-formatBarHeight)
	}
	if outlineWidth > 0 {
		content.Width -= outlineWidth
	}
	editorBounds := state.paintImagePasteBanner(canvas, theme, palette, content)
	editorBounds = state.paintDocumentBanners(canvas, palette, editorBounds)
	state.paintDocument(canvas, theme, palette, editorBounds)
	state.outlinePanel.filterRect, state.outlinePanel.rowsRect = ui.Rect{}, ui.Rect{}
	state.panels.backlinks.rows = ui.Rect{}
	state.tags.rows, state.tags.renameRect = ui.Rect{}, ui.Rect{}
	state.aiChat.messagesRect = ui.Rect{}
	if outlineWidth > 0 {
		state.paintRightPane(canvas, theme, palette, ui.Rect{X: content.X + content.Width, Y: content.Y, Width: outlineWidth, Height: content.Height})
	}
	state.paintSlashMenu(canvas, palette, editorBounds)
	state.paintWikiLinkPopup(canvas, palette, viewport)
	state.paintHeadingToolbar(canvas, theme, palette, editorBounds)
	state.paintSelectionFormat(canvas, palette)
	state.paintSourceLocation(canvas, palette, editorBounds)
	state.paintDocumentFind(canvas, theme, palette, editorBounds)
	state.paintProposalCard(canvas, palette, editorBounds)
	state.paintAIGhostOverlay(canvas, palette, editorBounds)
	state.paintAIBar(canvas, theme, palette, editorBounds)
	state.paintMCPPicker(canvas, palette, editorBounds)
	state.paintAIMentionPopup(canvas, palette, viewport)
	state.paintAISwitcher(canvas, palette, viewport)
	state.paintPaneResize(canvas, size, sidebarWidth, outlineWidth, statusHeight, topBarHeight)
	if !state.focusRequest.IsZero() && state.focusRequest != aiChatInputID && (state.focusRequest == renderedModeID || state.focusRequest == renderedSelectionID || state.focusRequest == readModeID || state.sourceRect.Width > 0 || state.rich.rect.Width > 0 || state.html.inputRect.Width > 0 || state.find.rect.Width > 0 || state.chrome.linkRect.Width > 0 || state.workspaceSearch.rect.Width > 0 || state.tree.nameRect.Width > 0 || state.outlinePanel.filterRect.Width > 0 || state.panels.vaultGraph.filterRect.Width > 0 || state.panels.manuscriptBinder.titleRect.Width > 0 || state.tags.renameRect.Width > 0 || state.codeBlock.active || state.table.active || state.media.imageInspector.open) {
		_, eventPass := canvas.ClickTarget()
		if !eventPass {
			if state.focusReset {
				state.focusReset = false
			} else {
				canvas.RequestFocus(state.focusRequest)
				state.focusRequest = gfx.ID{}
			}
			state.invalidator.Invalidate()
		}
	}
	if statusHeight > 0 {
		state.paintStatus(canvas, palette, size, statusHeight)
		if recoveryWarning != "" {
			state.paintRecoveryStatusWarning(canvas, palette, size, recoveryWarning)
		}
	} else if state.session.Current() != nil {
		state.paintAutoSavePill(canvas, palette, sidebarWidth+14, size.Height-statusBarHeight, state.autoSavePillWidth(canvas, palette))
	}
	if state.chrome.fileMenuOpen {
		if state.chrome.topExportOpen {
			state.paintTopExportMenu(canvas, viewport)
		} else {
			state.paintFileMenu(canvas, palette, viewport)
		}
	}
	state.paintMarkdownMenu(canvas, theme, palette, viewport)
	state.paintAppearancePopover(canvas, theme, palette, viewport)
	state.paintStatsPopover(canvas, palette, viewport, statusHeight)
	if state.persistence.recentOpen {
		state.paintRecentPanel(canvas, palette, viewport)
	}
	state.paintHoverPagePreview(canvas, theme, palette, viewport)
	state.paintGutterBlockMenu(canvas, palette, viewport)
	paintCrashReportModal(state, canvas, palette, viewport)
	logStartupMeasurementIfNeeded(state)
	state.paintLocalHistory(canvas, palette, viewport)
	state.paintSyncConflictModal(canvas, palette, viewport)
	state.paintVaultHealthModal(canvas, palette, viewport)
	state.paintVaultGraphModal(canvas, theme, palette, viewport)
	state.paintManuscriptBinderModal(canvas, theme, palette, viewport)
	state.paintChangesetModal(canvas, palette, viewport)
	state.paintQuickCaptureModal(canvas, theme, palette, viewport)
	state.paintConfirmation(canvas, palette, viewport)
	if state.tree.fileAction == fileActionTrashConfirm {
		state.paintTreeTrashConfirmation(canvas, palette, viewport)
	}
	state.paintImageInspector(canvas, theme, palette, size)
	state.paintSettings(canvas, theme, palette, viewport)
	state.paintMediaManager(canvas, palette, viewport)
	state.paintDiskReloadConfirmation(canvas, palette, viewport)
	state.paintPresentationOverlay(canvas, theme, palette, viewport)
	state.paintRenderedContextMenu(canvas, theme, viewport)
	if state.palette.query == nil && !state.chrome.fileMenuOpen && !state.chrome.appearanceOpen && !state.chrome.statsOpen && !state.gutter.menuOpen && state.chrome.formatMenu.trigger.IsZero() && !state.settingsOpen && !state.persistence.recentOpen && !state.panels.localHistory.open && !state.sync.conflictModal.open && !state.panels.presentation.open && !state.panels.vaultHealth.open && !state.panels.vaultGraph.open && !state.panels.manuscriptBinder.open && !state.panels.hoverPreview.open && !state.panels.changeset.open && state.session.Pending() == nil && state.tree.fileAction != fileActionTrashConfirm && !state.media.imageInspector.open && !state.media.manager.open && state.persistence.diskWatch.confirm == nil {
		state.chrome.tooltip.ShowOnFocus()
		state.chrome.tooltip.Paint(canvas, theme, viewport, chromeTooltipOptions, 420*time.Millisecond)
	}
	state.paintCommandPalette(canvas, theme, palette, viewport)
	state.paintToast(canvas, palette, viewport, statusHeight)
	state.paintUpdatePrompt(canvas, palette, viewport)
	state.rememberFileMenuEditingFocus(canvas.Focused())
}

func button(canvas *gfx.Canvas, id gfx.ID, label string, bounds ui.Rect, active bool, palette colors, action func()) {
	labeledButton(canvas, id, label, label, bounds, active, palette, action)
}

func labeledButton(canvas *gfx.Canvas, id gfx.ID, caption, label string, bounds ui.Rect, active bool, palette colors, action func()) {
	if icon, ok := captionIcon(caption); ok {
		iconButton(canvas, id, icon, "", label, bounds, active, false, palette, action)
		return
	}
	ink := palette.inkSecondary
	if active {
		canvas.Rounded(bounds, radiusSM, palette.selected)
		ink = palette.accent
	} else if canvas.Pressed() == id {
		canvas.Rounded(bounds, radiusSM, palette.pressed)
		ink = palette.ink
	} else if canvas.Hovered() == id {
		canvas.Rounded(bounds, radiusSM, palette.hover)
		ink = palette.ink
	}
	canvas.LabelCenter(ellipsizeWeight(canvas, caption, bounds.Width-6, palette.textSize(12), gfx.WeightMedium), bounds, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: ink})
	if canvas.FocusVisible() == id {
		canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label, Selected: active})
	if canvas.Clicked(id) && action != nil {
		action()
	}
}

func (state *model) paintTopBar(canvas *gfx.Canvas, size ui.Size, palette colors, sidebarWidth float32, sidebarOpen, showTabs bool) {
	local := state.local
	leading, trailing := canvas.TitlebarInsets()
	bar := ui.Rect{X: sidebarWidth, Y: 0, Width: size.Width - sidebarWidth, Height: topBarHeight}
	canvas.Fill(bar, palette.bar)
	canvas.Fill(ui.Rect{X: bar.X, Y: topBarHeight - 1, Width: bar.Width, Height: 1}, palette.border)

	left := bar.X + 8
	if !sidebarOpen {
		left = max(left, leading+8)
	}
	right := size.Width - trailing - 8
	availW := right - left

	controlWidth, controlHeight := float32(28), float32(26)
	gap, clusterGap := float32(4), float32(10)
	iconSegW, labeledSegW := float32(30), float32(66)
	if availW < 560 {
		gap, clusterGap = 3, 6
	}
	if availW < 460 {
		controlWidth, gap, clusterGap = 22, 2, 4
		iconSegW = 22
	}
	if availW < 380 {
		controlWidth, gap, clusterGap = 20, 1, 3
		iconSegW = 20
	}
	controlY := (topBarHeight - controlHeight) / 2
	next := func(width float32) ui.Rect {
		bounds := ui.Rect{X: left, Y: controlY, Width: width, Height: controlHeight}
		left += width + gap
		return bounds
	}

	rightClusterW := 6*controlWidth + 5*gap
	rightStart := right - rightClusterW

	const modeInset = float32(2)
	minModePillW := 3*iconSegW + 2*modeInset

	// Left cluster: Sidebar toggle (when collapsed) + Menu(s) + New tab / Single-doc close
	if !sidebarOpen {
		iconButton(canvas, sidebarToggleID, icons.PanelLeft, "", state.keybindingHint(local("展开侧边栏", "Show sidebar"), keybindings.ViewSidebar), next(controlWidth), false, false, palette, func() { state.sidebar = true })
	}

	singleDoc := !showTabs && len(state.session.Tabs) > 0
	closeSingleW := float32(20)
	if availW >= 460 {
		closeSingleW = 22
	} else if availW < 380 {
		closeSingleW = 18
	}

	if state.chrome.nativeMenuActive {
		fileBtn := next(controlWidth)
		if !state.chrome.topExportOpen {
			state.chrome.fileMenuAnchor = fileBtn
		}
		iconButton(canvas, fileMenuID, icons.Menu, "", local("文件与文档菜单", "File menu"), fileBtn, state.chrome.fileMenuOpen && !state.chrome.topExportOpen, false, palette, func() { state.chrome.toggleFilePopover(false, fileBtn) })
		if !showTabs {
			iconButton(canvas, newFileID, icons.Plus, "", state.keybindingHint(local("新建文档", "New document"), keybindings.FileNew), next(controlWidth), false, false, palette, state.newDocumentFromControl)
		}
	} else {
		menuSize := state.uiSize(12)
		extraLeft := float32(0)
		if !showTabs {
			extraLeft += controlWidth + gap
			if singleDoc {
				extraLeft += closeSingleW + gap
			}
		}
		maxMenusArea := max(0, rightStart-minModePillW-2*clusterGap-left-extraLeft)
		menuLabels := [5]string{local("文件", "File"), local("段落", "Paragraph"), local("格式", "Format"), local("显示", "View"), local("主题", "Themes")}
		var menuWidths [5]float32
		sumW := float32(0)
		for i, lbl := range menuLabels {
			menuWidths[i] = max(32, canvas.TextWidthWeight(lbl, menuSize, gfx.WeightMedium)+12)
			sumW += menuWidths[i]
		}
		if sumW+4*gap > maxMenusArea {
			avail := max(0, maxMenusArea-4*gap)
			minMenuW := float32(18)
			if availW < 380 {
				minMenuW = 14
			}
			for i := range menuWidths {
				menuWidths[i] = max(minMenuW, menuWidths[i]*avail/max(1, sumW))
			}
		}
		file := next(menuWidths[0])
		if !state.chrome.topExportOpen {
			state.chrome.fileMenuAnchor = file
		}
		fileLabel := menuLabels[0]
		if file.Width < canvas.TextWidthWeight(fileLabel, menuSize, gfx.WeightMedium)+4 {
			iconButton(canvas, fileMenuID, icons.Menu, "", fileLabel, file, state.chrome.fileMenuOpen && !state.chrome.topExportOpen, false, palette, func() { state.chrome.toggleFilePopover(false, file) })
		} else {
			button(canvas, fileMenuID, fileLabel, file, state.chrome.fileMenuOpen && !state.chrome.topExportOpen, palette, func() { state.chrome.toggleFilePopover(false, file) })
		}
		state.paintTopMenuTriggers(canvas, palette, next, [4]float32{menuWidths[1], menuWidths[2], menuWidths[3], menuWidths[4]})
		if !showTabs {
			iconButton(canvas, newFileID, icons.Plus, "", state.keybindingHint(local("新建文档", "New document"), keybindings.FileNew), next(controlWidth), false, false, palette, state.newDocumentFromControl)
		}
	}

	// Reserve room for single-doc close button when tab bar is auto-collapsed
	leftUsed := left - gap
	closeReserve := float32(0)
	if singleDoc {
		closeReserve = gap + closeSingleW
	}

	// Center cluster: restrained Single-Canvas switcher (Live Canvas / Source / Read Lock)
	type modeSpec struct {
		id          gfx.ID
		mode        viewMode
		icon        gfx.Icon
		label, hint string
	}
	modes := [...]modeSpec{
		{renderedModeID, renderedMode, icons.PenLine, local("画布", "Canvas"), local("实时排版画布", "Live seamless canvas")},
		{editModeID, editMode, icons.CodeXml, local("源码", "Source"), local("源码模式", "Source mode")},
		{readModeID, readMode, icons.BookOpen, local("锁定", "Lock"), local("只读锁定模式", "Read-only lock mode")},
	}
	for _, control := range modes {
		active := state.mode == control.mode || (control.mode == editMode && state.mode == splitMode)
		if active {
			need := float32(int(canvas.TextWidthWeight(control.label, state.uiSize(12), gfx.WeightSemibold))+1) + 34
			labeledSegW = max(labeledSegW, need)
		}
	}
	showActiveLabel := availW >= 520 && rightStart-(leftUsed+closeReserve)-2*clusterGap >= 2*iconSegW+labeledSegW+2*modeInset+26
	modePillW := minModePillW
	if showActiveLabel {
		modePillW = 2*iconSegW + labeledSegW + 2*modeInset
	}
	idealCenter := bar.X + (bar.Width-modePillW)/2
	modeStart := max(leftUsed+closeReserve+clusterGap, min(idealCenter, rightStart-modePillW-clusterGap))

	// In single-document mode (auto-collapsed tab bar), render quiet document title + dirty/close control
	if singleDoc {
		current := state.session.Tabs[0]
		titleAvail := modeStart - left - clusterGap
		closeID := tabClose.At(0)
		closeDocument := func() {
			if !state.prepareDocumentNavigation() {
				return
			}
			state.session.RequestClose(0)
			state.resetDocumentView()
		}
		if titleAvail >= 88 {
			titleSize := palette.textSize(12)
			titleW := min(titleAvail, canvas.TextWidthWeight(current.Title, titleSize, gfx.WeightMedium)+closeSingleW+24)
			titleRect := ui.Rect{X: left + 2, Y: controlY, Width: titleW, Height: controlHeight}
			tx := titleRect.X + 4
			if current.Dirty() {
				canvas.Rounded(ui.Rect{X: tx, Y: titleRect.Y + (controlHeight-6)/2, Width: 6, Height: 6}, 3, palette.warning)
				tx += 11
			}
			closeRect := ui.Rect{X: titleRect.X + titleRect.Width - closeSingleW, Y: titleRect.Y + (controlHeight-closeSingleW)/2, Width: closeSingleW, Height: closeSingleW}
			labelW := max(0, closeRect.X-tx-4)
			canvas.Label(ellipsizeWeight(canvas, current.Title, labelW, titleSize, gfx.WeightMedium), ui.Rect{X: tx, Y: titleRect.Y, Width: labelW, Height: controlHeight}, gfx.TextStyle{Size: titleSize, Weight: gfx.WeightMedium, Color: palette.inkSecondary})
			if canvas.Hovered() == closeID {
				canvas.Rounded(closeRect, radiusSM, palette.hover)
			}
			closeInk := palette.muted
			if canvas.Hovered() == closeID {
				closeInk = palette.ink
			}
			canvas.DrawIcon(icons.X, closeRect.Inset(gfx.All(4)), closeInk)
			canvas.HitWithOptions(closeID, closeRect, local("关闭 ", "Close ")+current.Title, gfx.HitOptions{Role: gfx.RoleButton, Hint: local("关闭 ", "Close ") + current.Title})
			if canvas.Clicked(closeID) {
				closeDocument()
			}
		} else {
			closeRect := ui.Rect{X: left, Y: controlY + (controlHeight-closeSingleW)/2, Width: closeSingleW, Height: closeSingleW}
			if canvas.Hovered() == closeID {
				canvas.Rounded(closeRect, radiusSM, palette.hover)
			}
			if current.Dirty() && canvas.Hovered() != closeID {
				canvas.Rounded(ui.Rect{X: closeRect.X + (closeRect.Width-6)/2, Y: closeRect.Y + (closeRect.Height-6)/2, Width: 6, Height: 6}, 3, palette.warning)
			} else {
				closeInk := palette.muted
				if canvas.Hovered() == closeID {
					closeInk = palette.ink
				}
				canvas.DrawIcon(icons.X, closeRect.Inset(gfx.All(4)), closeInk)
			}
			canvas.HitWithOptions(closeID, closeRect, local("关闭 ", "Close ")+current.Title, gfx.HitOptions{Role: gfx.RoleButton, Hint: local("关闭 ", "Close ") + current.Title})
			if canvas.Clicked(closeID) {
				closeDocument()
			}
		}
	}

	pillRect := ui.Rect{X: modeStart, Y: (topBarHeight - 30) / 2, Width: modePillW, Height: 30}
	canvas.Rounded(pillRect, radiusMD, palette.well)
	segX := modeStart + modeInset
	for _, control := range modes {
		active := state.mode == control.mode || (control.mode == editMode && state.mode == splitMode)
		segW := iconSegW
		if showActiveLabel && active {
			segW = labeledSegW
		}
		if active && state.canUseViewMode(control.mode) {
			animX := state.motion.step(canvas, "topbar-mode-x", segX, 140*time.Millisecond)
			animW := state.motion.step(canvas, "topbar-mode-w", segW, 140*time.Millisecond)
			canvas.Rounded(ui.Rect{X: animX, Y: pillRect.Y + modeInset, Width: animW, Height: pillRect.Height - 2*modeInset}, radiusSM, palette.elevated)
		}
		segX += segW
	}
	segX = modeStart + modeInset
	for _, control := range modes {
		active := state.mode == control.mode || (control.mode == editMode && state.mode == splitMode)
		segW := iconSegW
		caption := ""
		if showActiveLabel && active {
			segW = labeledSegW
			caption = control.label
		}
		bounds := ui.Rect{X: segX, Y: pillRect.Y + modeInset, Width: segW, Height: pillRect.Height - 2*modeInset}
		segmentButtonLabeled(canvas, control.id, control.icon, caption, control.label, control.hint, bounds, active, !state.canUseViewMode(control.mode), palette, func() { state.setViewMode(control.mode) })
		segX += segW
	}

	// Paint Right Cluster
	left = rightStart
	iconButton(canvas, findDocumentID, icons.Search, "", state.keybindingHint(local("文内查找", "Find in document"), keybindings.SearchDocument), next(controlWidth), state.find.open, false, palette, state.openDocumentFind)

	aaBounds := next(controlWidth)
	iconButton(canvas, appearancePopoverID, icons.Type, "", local("外观、主题与字号排版", "Appearance, theme & typography"), aaBounds, state.chrome.appearanceOpen, false, palette, func() {
		state.toggleAppearancePopover(aaBounds)
	})

	exportBounds := next(controlWidth)
	if state.chrome.topExportOpen {
		state.chrome.fileMenuAnchor = exportBounds
	}
	iconButton(canvas, topExportMenuID, icons.FileDown, "", local("导出 PDF / DOCX / HTML", "Export PDF / DOCX / HTML"), exportBounds, state.chrome.fileMenuOpen && state.chrome.topExportOpen, !state.canUseViewMode(renderedMode), palette, func() { state.chrome.toggleFilePopover(true, exportBounds) })
	iconButton(canvas, settingsToggleID, icons.Settings2, "", state.keybindingHint(local("设置", "Settings"), keybindings.AppSettings), next(controlWidth), state.settingsOpen, false, palette, func() {
		if state.settingsOpen {
			state.settingsOpen = false
			state.settings.reset = false
		} else {
			state.openSettings()
		}
	})
	iconButton(canvas, outlineToggleID, icons.PanelRight, "", state.keybindingHint(local("大纲与反向链接", "Outline & backlinks"), keybindings.ViewOutline), next(controlWidth), state.outline && !state.aiChat.selected, false, palette, state.toggleOutlinePane)
	iconButton(canvas, aiChatToggleID, icons.NotebookPen, "", state.keybindingHint(local("AI 助手", "AI Assistant"), keybindings.ViewAIChat), next(controlWidth), state.outline && state.aiChat.selected, false, palette, state.toggleAIChatPanel)
}

func (state *model) canUseViewMode(mode viewMode) bool {
	current := state.session.Current()
	return mode == editMode || current != nil && !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind && mode != splitMode)
}

func (state *model) setViewMode(mode viewMode) {
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		state.focusRequest = focus
		return
	}
	if !state.canUseViewMode(mode) || !state.flushCardDraft() {
		return
	}
	if state.mode != mode && state.aux.diag != nil {
		state.aux.diag.IncModeSwitch()
	}
	state.mode = mode
	if mode != readMode {
		state.readingSelection.Clear()
		state.readingDragging = false
	}
	state.chrome.fontWheelDelta = 0
	if mode == editMode || mode == splitMode {
		state.deferEditingFocus()
	}
}

func (state *chromePopoverState) toggleFilePopover(export bool, anchor ui.Rect) {
	state.formatMenu = markdownMenu{}
	state.appearanceOpen = false
	state.statsOpen = false
	state.fileMenuOpen = !state.fileMenuOpen || state.topExportOpen != export
	state.topExportOpen = export
	state.fileMenuAnchor = anchor
	state.fileMenuScroll = components.MenuScroll{}
}

func (state *chromePopoverState) fileMenuTrigger() gfx.ID {
	if state.topExportOpen {
		return topExportMenuID
	}
	return fileMenuID
}

var (
	topExportPNGID       = controlTree.ID(page, "top-export-png")
	topExportShareCardID = controlTree.ID(page, "top-export-share-card")
	topExportRichHTMLID  = controlTree.ID(page, "top-export-rich-html")
	menuExportPNGID      = controlTree.ID(page, "menu-export-png")
	menuCopyRichHTMLID   = controlTree.ID(page, "menu-copy-rich-html")
	menuHistoryID        = controlTree.ID(page, "menu-history")
	menuWelcomeID        = controlTree.ID(page, "menu-welcome")
	emptyWelcomeID       = controlTree.ID(page, "empty-sidebar-welcome")
)

func (state *model) paintTopExportMenu(canvas *gfx.Canvas, viewport ui.Rect) {
	const width = 224
	anchor := state.chrome.fileMenuAnchor
	box := ui.Rect{X: max(4, anchor.X+anchor.Width-width), Y: topBarHeight, Width: width, Height: 214}
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.uiSize(14)
	options := components.DropdownMenuOptions{Layer: 9, DismissID: fileMenuBackdropID, Viewport: viewport, Scroll: &state.chrome.fileMenuScroll, RowHeight: 26}
	if state.pendingCompositionFocus().IsZero() {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.chrome.fileMenuOpen = false
		state.focusRequest = topExportMenuID
		if focus := state.pendingCompositionFocus(); !focus.IsZero() {
			state.focusRequest = focus
		}
	}
	for _, item := range []struct {
		id     gfx.ID
		label  string
		icon   gfx.Icon
		action func()
	}{
		{topExportPDFID, state.local("导出 PDF", "Export PDF"), icons.FileDown, state.exportActivePDF},
		{topExportDOCXID, state.local("导出 DOCX", "Export DOCX"), icons.FileDown, state.exportActiveDOCX},
		{topExportHTMLID, state.local("导出 HTML", "Export HTML"), icons.FileCode2, state.exportActiveHTML},
		{topExportPNGID, state.local("导出长图 PNG", "Export Long PNG"), icons.Image, state.exportActivePNG},
		{topExportShareCardID, state.local("导出分享卡片 PNG", "Export Share Card PNG"), icons.Image, state.exportActiveShareCard},
		{topExportRichHTMLID, state.local("复制为富文本 HTML", "Copy as Rich HTML"), icons.Copy, state.copyActiveAsRichHTML},
	} {
		menu.AddItem(components.DropdownMenuItem{ID: item.id, Label: item.label, Icon: item.icon})
		if canvas.Clicked(item.id) {
			state.chrome.fileMenuOpen = false
			state.runFileMenuEditingAction(item.action)
		}
	}
	menu.AddSeparator()
	tocIcon := gfx.Icon{}
	if !state.preferences.HidePDFTOC {
		tocIcon = icons.Check
	}
	menu.AddItem(components.DropdownMenuItem{
		ID:    topExportTOCID,
		Label: state.local("PDF 自动包含目录", "PDF Auto Table of Contents"),
		Icon:  tocIcon,
	})
	if canvas.Clicked(topExportTOCID) {
		state.changeFormatPreference(func(next *session.Preferences) { next.HidePDFTOC = !next.HidePDFTOC })
	}
	menu.AddItem(components.DropdownMenuItem{
		ID:    topExportSettingsID,
		Label: state.local("导出设置…", "Export Settings…"),
		Icon:  icons.Settings2,
	})
	if canvas.Clicked(topExportSettingsID) {
		state.chrome.fileMenuOpen = false
		state.openSettingsSection(settingsWriting)
	}
}

func (state *model) paintFileMenu(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.uiSize(14)
	local := state.local
	anchor := state.chrome.fileMenuAnchor
	box := ui.Rect{X: max(4, anchor.X+anchor.Width/2-36), Y: topBarHeight + 4, Width: 248, Height: min(viewport.Height-topBarHeight-12, 646)}
	compositionFocus := state.pendingCompositionFocus()
	options := components.DropdownMenuOptions{Layer: 9, DismissID: fileMenuBackdropID, Viewport: viewport, Scroll: &state.chrome.fileMenuScroll, RowHeight: 23}
	if compositionFocus == (gfx.ID{}) {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.chrome.fileMenuOpen = false
		state.focusRequest = fileMenuID
		if compositionFocus != (gfx.ID{}) {
			state.focusRequest = compositionFocus
		}
	}
	items := []struct {
		id       gfx.ID
		label    string
		icon     gfx.Icon
		shortcut string
		action   func()
	}{
		{menuNewID, local("新建文档", "New document"), icons.FilePlus2, state.keybindingLabel(keybindings.FileNew), state.newDocumentFromControl},
		{noteTemplateID, local("笔记模板", "Note template"), icons.NotebookPen, "", func() { state.newFromTemplate(session.TemplateNote) }},
		{proposalTemplateID, local("方案模板", "Proposal template"), icons.PanelsTopLeft, "", func() { state.newFromTemplate(session.TemplateProposal) }},
		{openFolderID, local("打开文件夹", "Open folder"), icons.FolderOpen, "", state.openFolder},
		{openFileID, local("打开文件", "Open file"), icons.FileInput, state.keybindingLabel(keybindings.FileOpen), state.openFiles},
		{mediaMenuID, local("图片资源管理", "Manage images"), icons.FolderOpen, "", state.openMediaManager},
		{menuHistoryID, local("本地历史版本…", "Version History…"), icons.History, "", state.openLocalHistory},
		{menuCheckUpdatesID, local("检查更新...", "Check for Updates..."), icons.FileDown, "", func() { state.openSettingsSection(settingsAbout) }},
		{saveID, local("保存", "Save"), icons.Save, state.keybindingLabel(keybindings.FileSave), func() { state.saveFromFileMenu(false) }},
		{saveAsID, local("另存为", "Save as"), icons.SaveAll, state.keybindingLabel(keybindings.FileSaveAs), func() { state.saveFromFileMenu(true) }},
		{menuExportHTMLID, local("导出 HTML", "Export HTML"), icons.FileCode2, "", func() { state.runFileMenuEditingAction(state.exportActiveHTML) }},
		{menuExportPDFID, local("导出 PDF", "Export PDF"), icons.FileDown, "", func() { state.runFileMenuEditingAction(state.exportActivePDF) }},
		{menuExportDOCXID, local("导出 DOCX", "Export DOCX"), icons.FileDown, "", func() { state.runFileMenuEditingAction(state.exportActiveDOCX) }},
		{menuTypewriterID, local("打字机模式", "Typewriter mode"), gfx.Icon{}, state.keybindingLabel(keybindings.WritingTypewriter), func() { state.toggleWritingMode(true) }},
		{menuFocusModeID, local("专注模式", "Focus mode"), gfx.Icon{}, state.keybindingLabel(keybindings.WritingFocus), func() { state.toggleWritingMode(false) }},
		{menuSettingsID, local("设置", "Settings"), icons.Settings2, "", state.openSettings},
		{recentMenuID, local("最近打开", "Open recent"), icons.History, "", state.openRecentPanel},
	}
	for _, item := range items {
		id := item.id
		enabled := true
		if id == menuExportHTMLID || id == menuExportPDFID || id == menuExportDOCXID {
			current := state.session.Current()
			enabled = current != nil && !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind)
		}
		if id == menuTypewriterID || id == menuFocusModeID {
			current := state.session.Current()
			enabled = current != nil && !current.ReadOnly() && current.Kind == workspace.MarkdownKind
		}
		if id == saveID || id == saveAsID {
			current := state.session.Current()
			enabled = current != nil && !current.ReadOnly()
		}
		option := components.DropdownMenuItem{ID: id, Label: item.label, Icon: item.icon, Shortcut: item.shortcut, Disabled: !enabled}
		if id == menuTypewriterID || id == menuFocusModeID {
			option.Kind = components.DropdownMenuCheckbox
			option.Checked = id == menuTypewriterID && state.preferences.TypewriterMode || id == menuFocusModeID && state.preferences.FocusMode
		}
		menu.AddItem(option)
		if enabled && canvas.Clicked(id) {
			state.chrome.fileMenuOpen = false
			item.action()
		}
		switch id {
		case proposalTemplateID, menuCheckUpdatesID, saveAsID, menuExportDOCXID, menuFocusModeID:
			menu.AddSeparator()
		}
	}
	if compositionFocus != (gfx.ID{}) {
		canvas.RequestFocus(compositionFocus)
		if !state.chrome.fileMenuOpen && state.focusRequest == compositionFocus {
			state.focusRequest = gfx.ID{}
		}
		return
	}
	canvas.PushFocusScope(fileMenuScope)
	canvas.SetInitialFocus(openFolderID)
	canvas.PopFocusScope()
}

func ellipsize(canvas *gfx.Canvas, value string, width, size float32) string {
	return ellipsizeWeight(canvas, value, width, size, gfx.WeightRegular)
}

func ellipsizeWeight(canvas *gfx.Canvas, value string, width, size, weight float32) string {
	return ellipsizeStyle(canvas, value, width, gfx.TextStyle{Size: size, Weight: weight})
}

func ellipsizeStyle(canvas *gfx.Canvas, value string, width float32, style gfx.TextStyle) string {
	if width <= 0 {
		return ""
	}
	if canvas.TextWidthStyle(value, style) <= width {
		return value
	}
	for len(value) > 0 && canvas.TextWidthStyle(value+"…", style) > width {
		_, runeSize := utf8.DecodeLastRuneInString(value)
		value = value[:len(value)-runeSize]
	}
	return value + "…"
}
