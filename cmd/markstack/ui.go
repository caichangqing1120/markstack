package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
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

var chromeTooltipOptions = components.TooltipOptions{
	Layer:    layerTooltip,
	MaxWidth: 360,
	SideOf: func(id gfx.ID) components.TooltipSide {
		switch id {
		case rootSelectID:
			return components.TooltipRight
		case fileNewID, folderNewID, refreshID:
			return components.TooltipTop
		}
		return components.TooltipBottom
	},
}

func hasBlockingOverlay(state *model) bool {
	return state.palette.query != nil || state.chrome.fileMenuOpen || state.chrome.appearanceOpen ||
		state.chrome.statsOpen || state.gutter.menuOpen || state.tree.itemMenu.open ||
		state.tree.tabRename.open || !state.chrome.formatMenu.trigger.IsZero() ||
		state.settingsOpen || state.persistence.recentOpen || state.panels.localHistory.open ||
		state.sync.conflictModal.open || state.panels.presentation.open || state.panels.vaultHealth.open ||
		state.panels.vaultGraph.open || state.panels.manuscriptBinder.open || state.panels.hoverPreview.open ||
		state.panels.changeset.open || state.session.Pending() != nil ||
		state.tree.fileAction == fileActionTrashConfirm || state.media.imageInspector.open ||
		state.media.manager.open || state.persistence.diskWatch.confirm != nil ||
		state.quickCapture.open || state.ai.switcher.open || state.ai.mention.open ||
		state.mcpCoord().visiblePicker() != nil || state.updates.prompt ||
		state.renderedContext.open || state.aux.crashModalOpen
}

func (state *model) paint(canvas *gfx.Canvas, size ui.Size) {
	tPaint := perfTraceStart()
	defer func() {
		perfTracePhase("paint.total", tPaint, "")
	}()
	defer state.runtime.enterUI()()
	state.drainUIQueue()
	state.syncDocumentView()
	menuCtrl := menuBarController{state: state}
	defer menuCtrl.syncNativeMenuBar()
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
		if !state.chrome.hasPreferredMarkdownMode {
			state.chrome.preferredMarkdownMode = splitMode
			state.chrome.hasPreferredMarkdownMode = true
		}
		state.chrome.forcedSourceMode = true
		state.mode = renderedMode
	}
	if current := state.session.Current(); current != nil && (current.ReadOnly() || current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind) {
		if state.mode != editMode {
			if !state.chrome.hasPreferredMarkdownMode {
				state.chrome.preferredMarkdownMode = state.mode
				state.chrome.hasPreferredMarkdownMode = true
			}
			state.chrome.forcedSourceMode = true
			state.mode = editMode
		}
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
	menuCtrl.paintTopBar(canvas, size, palette, sidebarWidth, sidebarOpen, showTabs)
	contentY := float32(topBarHeight)
	if showTabs {
		state.paintTabs(canvas, palette, ui.Rect{X: main.X, Y: topBarHeight, Width: main.Width, Height: tabBarHeight})
		contentY += tabBarHeight
	} else {
		state.chrome.tabBarRect = ui.Rect{}
		state.chrome.tabVisibleCap = 0
		state.chrome.tabLastActive = state.session.Active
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
	state.aiCtrl().paintAIGhostOverlay(canvas, palette, editorBounds)
	state.aiCtrl().paintAIBar(canvas, theme, palette, editorBounds)
	state.mcpCoord().paintPicker(canvas, palette, editorBounds)
	state.aiCtrl().paintAIMentionPopup(canvas, palette, viewport)
	state.aiCtrl().paintAISwitcher(canvas, palette, viewport)
	state.paintPaneResize(canvas, size, sidebarWidth, outlineWidth, statusHeight, topBarHeight)
	if state.focusRequest == rootSelectID && (!sidebarOpen || state.session.Root == "" || state.workspaceSearch.open) {
		state.focusRequest = gfx.ID{}
	}
	if !state.focusRequest.IsZero() && state.focusRequest != aiChatInputID && (state.focusRequest == renderedModeID || state.focusRequest == renderedSelectionID || state.focusRequest == readModeID || state.focusRequest == rootSelectID || state.sourceRect.Width > 0 || state.rich.rect.Width > 0 || state.html.inputRect.Width > 0 || state.find.rect.Width > 0 || state.chrome.linkRect.Width > 0 || state.workspaceSearch.rect.Width > 0 || state.tree.nameRect.Width > 0 || state.tree.tabRename.open || state.outlinePanel.filterRect.Width > 0 || state.panels.vaultGraph.filterRect.Width > 0 || state.panels.manuscriptBinder.titleRect.Width > 0 || state.tags.renameRect.Width > 0 || state.codeBlock.active || state.table.active || state.media.imageInspector.open) {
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
		state.paintStatus(canvas, palette, size, palette.scaled(statusBarHeight))
		if recoveryWarning != "" {
			state.paintRecoveryStatusWarning(canvas, palette, size, recoveryWarning)
		}
	} else if state.session.Current() != nil {
		canvas.PushLayer(layerStatusBar)
		statusH := palette.scaled(statusBarHeight)
		pillW := state.autoSavePillWidth(canvas, palette)
		pillX := sidebarWidth + 14
		pillY := size.Height - statusH - 6
		card := ui.Rect{X: pillX - 2, Y: pillY + 1, Width: pillW + 4, Height: max(22, statusH-2)}
		canvas.Elevate(card, radiusSM, gfx.ShadowXS)
		canvas.RoundedBorder(card, radiusSM, 1, palette.border, palette.elevated)
		state.paintAutoSavePill(canvas, palette, pillX, pillY, pillW)
		canvas.PopLayer()
	}
	if state.chrome.fileMenuOpen {
		if state.chrome.topExportOpen {
			menuCtrl.paintTopExportMenu(canvas, viewport)
		} else {
			menuCtrl.paintFileMenu(canvas, palette, viewport)
		}
	}
	menuCtrl.paintMarkdownMenu(canvas, theme, palette, viewport)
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
	state.syncCoord().paintConflictModal(canvas, palette, viewport)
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
	paintFileContextMenu(state, canvas, theme, viewport)
	paintTabRenameModal(state, canvas, theme, palette, viewport)
	if !hasBlockingOverlay(state) {
		state.chrome.tooltip.ShowOnFocus()
		state.chrome.tooltip.Paint(canvas, theme, viewport, chromeTooltipOptions, 420*time.Millisecond)
	}
	paletteController{state: state}.paint(canvas, theme, palette, viewport)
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

func (m menuBarController) paintTopBar(canvas *gfx.Canvas, size ui.Size, palette colors, sidebarWidth float32, sidebarOpen, showTabs bool) {
	state := m.state
	reg := m.registry()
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
		var menuLabels [6]string
		for i, spec := range topMenuSpecs {
			menuLabels[i] = local(spec.zh, spec.en)
		}
		var menuWidths [6]float32
		sumW := float32(0)
		for i, lbl := range menuLabels {
			menuWidths[i] = max(32, canvas.TextWidthWeight(lbl, menuSize, gfx.WeightMedium)+12)
			sumW += menuWidths[i]
		}
		if sumW+5*gap > maxMenusArea {
			avail := max(0, maxMenusArea-5*gap)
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
		m.paintTopMenuTriggers(canvas, palette, next, [5]float32{menuWidths[1], menuWidths[2], menuWidths[3], menuWidths[4], menuWidths[5]})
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
	state.tree.singleDocTitleRect = ui.Rect{}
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
			state.tree.singleDocTitleRect = ui.Rect{X: tx, Y: titleRect.Y, Width: labelW, Height: controlHeight}
			canvas.Label(ellipsizeWeight(canvas, current.Title, labelW, titleSize, gfx.WeightMedium), state.tree.singleDocTitleRect, gfx.TextStyle{Size: titleSize, Weight: gfx.WeightMedium, Color: palette.inkSecondary})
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
		if active && reg.canUseViewMode(control.mode) {
			animX := state.motion.step(canvas, "topbar-mode-x", segX, 140*time.Millisecond)
			animW := state.motion.step(canvas, "topbar-mode-w", segW, 140*time.Millisecond)
			activeRect := ui.Rect{X: animX, Y: pillRect.Y + modeInset, Width: animW, Height: pillRect.Height - 2*modeInset}
			canvas.Elevate(activeRect, radiusSM, gfx.ShadowXS)
			canvas.Rounded(activeRect, radiusSM, palette.elevated)
		}
		segX += segW
	}
	segX = modeStart + modeInset
	currentDoc := state.session.Current()
	for _, control := range modes {
		active := state.mode == control.mode || (control.mode == editMode && state.mode == splitMode)
		segW := iconSegW
		caption := ""
		if showActiveLabel && active {
			segW = labeledSegW
			caption = control.label
		}
		disabled := !reg.canUseViewMode(control.mode)
		hint := control.hint
		if disabled {
			if currentDoc != nil && currentDoc.ReadOnly() {
				hint += local("（超大文件只读预览仅支持源码模式）", " (Large read-only preview supports Source mode only)")
			} else {
				hint += local("（仅支持 Markdown / .mh 文档）", " (Available for Markdown / .mh documents only)")
			}
		}
		bounds := ui.Rect{X: segX, Y: pillRect.Y + modeInset, Width: segW, Height: pillRect.Height - 2*modeInset}
		segmentButtonLabeled(canvas, control.id, control.icon, caption, control.label, hint, bounds, active, disabled, palette, func() { reg.setViewMode(control.mode) })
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
	iconButton(canvas, topExportMenuID, icons.FileDown, "", local("导出 PDF / DOCX / HTML", "Export PDF / DOCX / HTML"), exportBounds, state.chrome.fileMenuOpen && state.chrome.topExportOpen, !reg.canUseViewMode(renderedMode), palette, func() { state.chrome.toggleFilePopover(true, exportBounds) })
	iconButton(canvas, settingsToggleID, icons.Settings2, "", state.keybindingHint(local("设置", "Settings"), keybindings.AppSettings), next(controlWidth), state.settingsOpen, false, palette, func() {
		if state.settingsOpen {
			state.settingsOpen = false
			state.settings.reset = false
		} else {
			openSettingsClean(state, settingsGeneral)
		}
	})
	iconButton(canvas, outlineToggleID, icons.PanelRight, "", state.keybindingHint(local("大纲与反向链接", "Outline & backlinks"), keybindings.ViewOutline), next(controlWidth), state.outline && !state.aiChat.selected, false, palette, state.aiCtrl().toggleOutlinePane)
	iconButton(canvas, aiChatToggleID, icons.Sparkles, "", state.keybindingHint(local("AI 助手", "AI Assistant"), keybindings.ViewAIChat), next(controlWidth), state.outline && state.aiChat.selected, false, palette, state.aiCtrl().toggleAIChatPanel)
}

func (state *model) cmdReg() commandRegistry {
	return commandRegistry{state: state}
}

func (state *chromePopoverState) clearFileSubmenu() {
	state.fileMenuSub = components.SubmenuState{}
	state.fileMenuSubTriggerRect = ui.Rect{}
	state.fileMenuSubRect = ui.Rect{}
	state.fileMenuSubScroll = components.MenuScroll{}
}

func (state *chromePopoverState) toggleFilePopover(export bool, anchor ui.Rect) {
	state.formatMenu = markdownMenu{}
	state.appearanceOpen = false
	state.statsOpen = false
	state.fileMenuOpen = !state.fileMenuOpen || state.topExportOpen != export
	state.topExportOpen = export
	state.fileMenuAnchor = anchor
	state.fileMenuRect = ui.Rect{}
	state.fileMenuScroll = components.MenuScroll{}
	state.hasFileMenuPointer = false
	state.clearFileSubmenu()
}

func (state *chromePopoverState) fileMenuTrigger() gfx.ID {
	if state.topExportOpen {
		return topExportMenuID
	}
	return fileMenuID
}

var (
	topExportBinderID        = controlTree.ID(page, "top-export-binder")
	topExportImportCSVID     = controlTree.ID(page, "top-export-import-csv")
	topExportPNGID           = controlTree.ID(page, "top-export-png")
	topExportShareCardID     = controlTree.ID(page, "top-export-share-card")
	topExportWeChatID        = controlTree.ID(page, "top-export-wechat")
	topExportZhihuID         = controlTree.ID(page, "top-export-zhihu")
	topExportRichGenericID   = controlTree.ID(page, "top-export-rich-generic")
	topExportRichHTMLID      = controlTree.ID(page, "top-export-rich-html")
	menuDailyNoteID          = controlTree.ID(page, "menu-daily-note")
	menuDailyTemplateID      = controlTree.ID(page, "menu-daily-template")
	menuTemplatesSubID       = controlTree.ID(page, "menu-templates-sub")
	menuWorkspaceTemplates   = controlTree.Sub(page, controlTree.Name("menu-workspace-template"))
	menuMoreExportSubID      = controlTree.ID(page, "menu-more-export-sub")
	menuManuscriptBinderID   = controlTree.ID(page, "menu-manuscript-binder")
	menuImportCSVID          = controlTree.ID(page, "menu-import-csv")
	menuExportPNGID          = controlTree.ID(page, "menu-export-png")
	menuExportShareCardID    = controlTree.ID(page, "menu-export-share-card")
	menuCopyWeChatID         = controlTree.ID(page, "menu-copy-wechat")
	menuCopyZhihuID          = controlTree.ID(page, "menu-copy-zhihu")
	menuCopyRichGenericID    = controlTree.ID(page, "menu-copy-rich-generic")
	menuCopyRichHTMLID       = controlTree.ID(page, "menu-copy-rich-html")
	menuRichStyleClassicID   = controlTree.ID(page, "menu-rich-style-classic")
	menuRichStyleBlueID      = controlTree.ID(page, "menu-rich-style-blue")
	menuRichStyleEditorialID = controlTree.ID(page, "menu-rich-style-editorial")
	menuRichStyleDarkID      = controlTree.ID(page, "menu-rich-style-dark")
	menuPDFTOCID             = controlTree.ID(page, "menu-pdf-toc")
	menuVaultHealthID        = controlTree.ID(page, "menu-vault-health")
	menuLabsID               = controlTree.ID(page, "menu-labs")
	menuFileAssocID          = controlTree.ID(page, "menu-file-assoc")
	menuHistoryID            = controlTree.ID(page, "menu-history")
	menuWelcomeID            = controlTree.ID(page, "menu-welcome")
	emptyWelcomeID           = controlTree.ID(page, "empty-sidebar-welcome")
)

type fileMenuEntry struct {
	separator bool
	group     string
	keepOpen  bool
	option    components.DropdownMenuItem
	action    func()
}

func measureFileMenu(canvas *gfx.Canvas, theme ui.Theme, entries []fileMenuEntry, minW, maxW, prefRowH, minRowH, maxH float32) (width, height, rowH float32) {
	width = minW
	rows := 0
	fixed := 2 * float32(components.DropdownMenuPadding)
	for _, entry := range entries {
		switch {
		case entry.separator:
			fixed += components.DropdownMenuSeparatorHeight
		case entry.group != "":
			fixed += components.DropdownMenuLabelHeight
			width = max(width, canvas.TextWidth(entry.group, theme.Metrics.FontSizeS)+40+2*float32(components.DropdownMenuPadding))
		default:
			rows++
			width = max(width, components.DropdownMenuItemWidth(canvas, theme, entry.option))
		}
	}
	if maxW > 0 {
		width = min(width, maxW)
	}
	rowH = prefRowH
	natural := fixed + float32(rows)*rowH
	if maxH > 0 && natural > maxH && rows > 0 && minRowH < prefRowH {
		fit := float32(int((maxH - fixed) / float32(rows)))
		rowH = max(minRowH, min(prefRowH, fit))
		natural = fixed + float32(rows)*rowH
	}
	height = natural
	if maxH > 0 {
		height = min(height, maxH)
	}
	return width, height, rowH
}

func (m menuBarController) buildTopExportMenuEntries() []fileMenuEntry {
	reg := m.registry()
	entries := []fileMenuEntry{
		reg.fileEntry(topExportPDFID, cmdIDFileExportPDF),
		reg.fileEntry(topExportDOCXID, cmdIDFileExportDOCX),
		reg.fileEntry(topExportBinderID, cmdIDFileManuscriptBinder),
	}
	if reg.visible(cmdIDFileImportCSV) {
		entries = append(entries, reg.fileEntry(topExportImportCSVID, cmdIDFileImportCSV))
	}
	return append(entries,
		reg.fileEntry(topExportHTMLID, cmdIDFileExportHTML),
		reg.fileEntry(topExportPNGID, cmdIDFileExportPNG),
		reg.fileEntry(topExportShareCardID, cmdIDFileExportShareCard),
		fileMenuEntry{separator: true},
		reg.fileEntry(topExportWeChatID, cmdIDFileCopyWeChat),
		reg.fileEntry(topExportZhihuID, cmdIDFileCopyZhihu),
		reg.fileEntry(topExportRichGenericID, cmdIDFileCopyRichGeneric),
		reg.fileEntry(topExportRichHTMLID, cmdIDFileCopyRichHTML),
		fileMenuEntry{separator: true},
		reg.fileEntry(topExportTOCID, cmdIDFileTogglePDFTOC),
		reg.fileEntry(topExportSettingsID, cmdIDFileExportSettings),
	)
}

func (m menuBarController) paintTopExportMenu(canvas *gfx.Canvas, viewport ui.Rect) {
	state := m.state
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.uiSize(13)
	entries := m.buildTopExportMenuEntries()
	availH := max(120, viewport.Height-topBarHeight-12)
	width, height, rowH := measureFileMenu(canvas, theme, entries, 224, max(224, viewport.Width-8), 26, 21, availH)
	anchor := state.chrome.fileMenuAnchor
	box := ui.Rect{X: max(4, min(anchor.X+anchor.Width-width, viewport.Width-width-4)), Y: topBarHeight + 4, Width: width, Height: height}
	compositionFocus := state.pendingCompositionFocus()
	options := components.DropdownMenuOptions{Layer: layerDropdownMenu, DismissID: fileMenuBackdropID, Viewport: viewport, Scroll: &state.chrome.fileMenuScroll, RowHeight: rowH}
	if compositionFocus.IsZero() {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.chrome.fileMenuOpen = false
		state.chrome.clearFileSubmenu()
		state.focusRequest = topExportMenuID
		if !compositionFocus.IsZero() {
			state.focusRequest = compositionFocus
		}
	}
	var first gfx.ID
	for _, entry := range entries {
		if entry.separator {
			menu.AddSeparator()
			continue
		}
		if first.IsZero() && !entry.option.Disabled {
			first = entry.option.ID
		}
		menu.AddItem(entry.option)
		if !entry.option.Disabled && canvas.Clicked(entry.option.ID) && entry.action != nil {
			if !entry.keepOpen {
				state.chrome.fileMenuOpen = false
				state.chrome.clearFileSubmenu()
			}
			entry.action()
		}
	}
	if compositionFocus.IsZero() && !first.IsZero() {
		canvas.PushFocusScope(fileMenuScope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}

func (m menuBarController) buildFileMenuEntries() []fileMenuEntry {
	state := m.state
	reg := m.registry()
	local := state.local
	submenu := func(id gfx.ID, label string, icon gfx.Icon) fileMenuEntry {
		return fileMenuEntry{
			option: components.DropdownMenuItem{
				ID:       id,
				Label:    label,
				Icon:     icon,
				Kind:     components.DropdownMenuSubmenu,
				Expanded: state.chrome.fileMenuSub.IsOpen(id),
			},
		}
	}
	entries := []fileMenuEntry{
		reg.fileEntry(menuNewID, cmdIDFileNew),
		reg.fileEntry(noteTemplateID, cmdIDFileTemplateNote),
		reg.fileEntry(proposalTemplateID, cmdIDFileTemplateProposal),
		reg.fileEntry(menuDailyNoteID, cmdIDFileDailyNote),
		submenu(menuTemplatesSubID, local("更多模板与日记", "More Templates & Daily"), icons.LayoutTemplate),
		{separator: true},
		reg.fileEntry(openFolderID, cmdIDFileOpenFolder),
		reg.fileEntry(menuCloseWorkspaceID, cmdIDFileCloseWorkspace),
		reg.fileEntry(openFileID, cmdIDFileOpen),
		reg.fileEntry(recentMenuID, cmdIDFileOpenRecent),
		reg.fileEntry(menuHistoryID, cmdIDFileLocalHistory),
		{separator: true},
		reg.fileEntry(saveID, cmdIDFileSave),
		reg.fileEntry(saveAsID, cmdIDFileSaveAs),
		{separator: true},
		reg.fileEntry(menuExportPDFID, cmdIDFileExportPDF),
		reg.fileEntry(menuExportDOCXID, cmdIDFileExportDOCX),
		reg.fileEntry(menuExportHTMLID, cmdIDFileExportHTML),
		submenu(menuMoreExportSubID, local("更多导出与发布", "More Export & Publish"), icons.Share2),
		{separator: true},
		reg.fileEntry(mediaMenuID, cmdIDFileManageImages),
		reg.fileEntry(menuVaultHealthID, cmdIDFileVaultHealth),
	}
	if reg.visible(cmdIDFileRegisterAssociations) {
		entries = append(entries, reg.fileEntry(menuFileAssocID, cmdIDFileRegisterAssociations))
	}
	entries = append(entries,
		fileMenuEntry{separator: true},
		reg.fileEntry(menuSettingsID, cmdIDAppSettings),
		reg.fileEntry(menuLabsID, cmdIDAppLabs),
		reg.fileEntry(menuCheckUpdatesID, cmdIDAppCheckUpdates),
	)
	return entries
}

func (m menuBarController) buildFileSubmenuEntries(trigger gfx.ID) []fileMenuEntry {
	state := m.state
	reg := m.registry()
	local := state.local
	switch trigger {
	case menuTemplatesSubID:
		entries := []fileMenuEntry{
			reg.fileEntry(menuDailyTemplateID, cmdIDFileDailyTemplate),
		}
		if customTemplates := state.workspaceCustomTemplates(); len(customTemplates) > 0 {
			entries = append(entries, fileMenuEntry{separator: true}, fileMenuEntry{group: local("工作区模板", "Workspace Templates")})
			for i, tpl := range customTemplates {
				tCopy := tpl
				entries = append(entries, fileMenuEntry{
					option: components.DropdownMenuItem{ID: menuWorkspaceTemplates.At(i), Label: tCopy.Name, Icon: icons.FileText},
					action: func() { state.newFromWorkspaceTemplate(tCopy) },
				})
			}
		}
		entries = append(entries,
			fileMenuEntry{separator: true},
			reg.fileEntry(menuWelcomeID, cmdIDFileOpenWelcome),
		)
		return entries
	case menuMoreExportSubID:
		entries := []fileMenuEntry{
			reg.fileEntry(menuManuscriptBinderID, cmdIDFileManuscriptBinder),
		}
		if reg.visible(cmdIDFileImportCSV) {
			entries = append(entries, reg.fileEntry(menuImportCSVID, cmdIDFileImportCSV))
		}
		entries = append(entries,
			fileMenuEntry{separator: true},
			reg.fileEntry(menuExportPNGID, cmdIDFileExportPNG),
			reg.fileEntry(menuExportShareCardID, cmdIDFileExportShareCard),
			fileMenuEntry{separator: true},
			reg.fileEntry(menuCopyWeChatID, cmdIDFileCopyWeChat),
			reg.fileEntry(menuCopyZhihuID, cmdIDFileCopyZhihu),
			reg.fileEntry(menuCopyRichGenericID, cmdIDFileCopyRichGeneric),
			reg.fileEntry(menuCopyRichHTMLID, cmdIDFileCopyRichHTML),
			fileMenuEntry{separator: true},
			fileMenuEntry{group: local("富文本复制风格", "Rich Copy Style")},
		)
		for _, s := range richCopyStyleSpecs {
			entries = append(entries, reg.fileEntry(s.controlID, s.id))
		}
		entries = append(entries,
			fileMenuEntry{separator: true},
			reg.fileEntry(menuPDFTOCID, cmdIDFileTogglePDFTOC),
		)
		return entries
	default:
		return nil
	}
}

func (m menuBarController) firstFileSubmenuItemID(trigger gfx.ID) gfx.ID {
	for _, entry := range m.buildFileSubmenuEntries(trigger) {
		if !entry.separator && entry.group == "" && !entry.option.Disabled && !entry.option.ID.IsZero() {
			return entry.option.ID
		}
	}
	return gfx.ID{}
}

func fileSubmenuPointerInAimStrip(parentBox, triggerRect, subRect ui.Rect, pt gfx.Point, hasPt bool) bool {
	if !hasPt || triggerRect.Width <= 0 || subRect.Width <= 0 {
		return false
	}
	if !components.SubmenuSafe(triggerRect, subRect, pt) {
		return false
	}
	// Only the 28px trailing edge facing the open submenu acts as a diagonal aim zone;
	// hovering vertically onto the main body of a sibling parent row dismisses immediately.
	if subRect.X < parentBox.X {
		return pt.X <= parentBox.X+28
	}
	return pt.X >= parentBox.X+parentBox.Width-28
}

func onFileMenuPointer(state *model, event gfx.PointerEvent) gfx.EventResult {
	if !state.chrome.fileMenuOpen || state.chrome.topExportOpen {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerMove {
		pt := gfx.Point{X: event.X, Y: event.Y}
		state.chrome.fileMenuPointer = pt
		state.chrome.hasFileMenuPointer = true
		if state.chrome.fileMenuSub.IsAnyOpen() && state.chrome.fileMenuSubRect.Width > 0 {
			if event.Target == fileMenuBackdropID &&
				!components.SubmenuSafe(state.chrome.fileMenuSubTriggerRect, state.chrome.fileMenuSubRect, pt) {
				state.chrome.clearFileSubmenu()
				return gfx.EventResult{Repaint: true}
			}
			if !contains(state.chrome.fileMenuSubRect, pt) &&
				contains(state.chrome.fileMenuRect, pt) &&
				!contains(state.chrome.fileMenuSubTriggerRect, pt) &&
				event.Target != menuTemplatesSubID &&
				event.Target != menuMoreExportSubID &&
				!fileSubmenuPointerInAimStrip(state.chrome.fileMenuRect, state.chrome.fileMenuSubTriggerRect, state.chrome.fileMenuSubRect, pt, true) {
				state.chrome.clearFileSubmenu()
				return gfx.EventResult{Repaint: true}
			}
		}
	}
	return gfx.EventResult{}
}

func (m menuBarController) paintFileSubmenu(canvas *gfx.Canvas, theme ui.Theme, parentBox, viewport ui.Rect, compositionFocus gfx.ID) {
	state := m.state
	trigger := state.chrome.fileMenuSub.Trigger()
	entries := m.buildFileSubmenuEntries(trigger)
	if len(entries) == 0 {
		state.chrome.clearFileSubmenu()
		return
	}
	availH := max(120, viewport.Height-topBarHeight-12)
	width, height, rowH := measureFileMenu(canvas, theme, entries, 212, max(212, min(320, viewport.Width-8)), 25, 20, availH)
	x := parentBox.X + parentBox.Width + 2
	if x+width > viewport.Width-4 {
		x = max(4, parentBox.X-width-2)
	}
	y := state.chrome.fileMenuSubY - float32(components.DropdownMenuPadding)
	if y < topBarHeight+4 {
		y = topBarHeight + 4
	}
	if y+height > viewport.Height-6 {
		y = max(topBarHeight+4, viewport.Height-height-6)
	}
	subBox := ui.Rect{X: x, Y: y, Width: width, Height: height}
	options := components.DropdownMenuOptions{
		ID:        trigger,
		Layer:     layerDropdownSubmenu,
		Viewport:  viewport,
		Scroll:    &state.chrome.fileMenuSubScroll,
		Submenu:   true,
		RowHeight: rowH,
	}
	if compositionFocus == (gfx.ID{}) {
		// Share fileMenuScope with the parent File menu so TrapFocus never locks out
		// sibling parent rows or fileMenuBackdropID outside-click dismissal.
		options.Scope = fileMenuScope
	}
	sub := components.BeginDropdownMenu(canvas, theme, subBox, options)
	state.chrome.fileMenuSubRect = sub.Bounds()
	defer sub.End()
	for _, entry := range entries {
		switch {
		case entry.separator:
			sub.AddSeparator()
		case entry.group != "":
			sub.AddLabel(entry.group, true)
		default:
			sub.AddItem(entry.option)
			if !entry.option.Disabled && canvas.Clicked(entry.option.ID) && entry.action != nil {
				if !entry.keepOpen {
					state.chrome.fileMenuOpen = false
					state.chrome.clearFileSubmenu()
				}
				entry.action()
			}
		}
	}
}

func (m menuBarController) paintFileMenu(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state := m.state
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.uiSize(13)
	entries := m.buildFileMenuEntries()
	availH := max(120, viewport.Height-topBarHeight-12)
	width, height, rowH := measureFileMenu(canvas, theme, entries, 240, max(240, min(340, viewport.Width-8)), 26, 17, availH)
	anchor := state.chrome.fileMenuAnchor
	box := ui.Rect{X: max(4, min(anchor.X, viewport.Width-width-4)), Y: topBarHeight + 4, Width: width, Height: height}
	compositionFocus := state.pendingCompositionFocus()
	options := components.DropdownMenuOptions{Layer: layerDropdownMenu, DismissID: fileMenuBackdropID, Viewport: viewport, Scroll: &state.chrome.fileMenuScroll, RowHeight: rowH}
	if compositionFocus == (gfx.ID{}) {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	menuBounds := menu.Bounds()
	state.chrome.fileMenuRect = menuBounds
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.chrome.fileMenuOpen = false
		state.chrome.clearFileSubmenu()
		state.focusRequest = fileMenuID
		if compositionFocus != (gfx.ID{}) {
			state.focusRequest = compositionFocus
		}
	}
	prevTriggerRect := state.chrome.fileMenuSubTriggerRect
	prevSubRect := state.chrome.fileMenuSubRect
	var activeTriggerRect ui.Rect
	hovered := canvas.Hovered()
	hoverCrossed := canvas.HoverCrossed()
	for _, entry := range entries {
		if entry.separator {
			menu.AddSeparator()
			continue
		}
		row := menu.AddItem(entry.option)
		id := entry.option.ID
		if entry.option.Kind == components.DropdownMenuSubmenu {
			if state.chrome.fileMenuSub.IsOpen(id) && row.Height > 0 {
				state.chrome.fileMenuSubY = row.Y
				activeTriggerRect = row
			}
			if hoverCrossed && hovered == id && row.Height > 0 {
				if !state.chrome.fileMenuSub.IsOpen(id) {
					state.chrome.fileMenuSub = state.chrome.fileMenuSub.Open(id)
					state.chrome.fileMenuSubScroll = components.MenuScroll{}
					state.chrome.fileMenuSubRect = ui.Rect{}
					canvas.RequestFrame()
				}
				state.chrome.fileMenuSubY = row.Y
				activeTriggerRect = row
			}
			if canvas.Clicked(id) {
				if !state.chrome.fileMenuSub.IsOpen(id) {
					state.chrome.fileMenuSub = state.chrome.fileMenuSub.Open(id)
					state.chrome.fileMenuSubScroll = components.MenuScroll{}
					state.chrome.fileMenuSubRect = ui.Rect{}
				}
				if row.Height > 0 {
					state.chrome.fileMenuSubY = row.Y
					activeTriggerRect = row
				}
				if canvas.FocusVisible() == id {
					if first := m.firstFileSubmenuItemID(id); !first.IsZero() {
						canvas.RequestFocusOnce(first)
					}
				}
			}
			continue
		}
		if hoverCrossed && hovered == id && state.chrome.fileMenuSub.IsAnyOpen() &&
			(!state.chrome.hasFileMenuPointer ||
				!fileSubmenuPointerInAimStrip(menuBounds, prevTriggerRect, prevSubRect, state.chrome.fileMenuPointer, state.chrome.hasFileMenuPointer)) {
			state.chrome.clearFileSubmenu()
			activeTriggerRect = ui.Rect{}
			canvas.RequestFrame()
		}
		if !entry.option.Disabled && canvas.Clicked(id) && entry.action != nil {
			state.chrome.fileMenuOpen = false
			state.chrome.clearFileSubmenu()
			activeTriggerRect = ui.Rect{}
			entry.action()
		}
	}
	if state.chrome.fileMenuOpen && state.chrome.fileMenuSub.IsAnyOpen() {
		state.chrome.fileMenuSubTriggerRect = activeTriggerRect
		m.paintFileSubmenu(canvas, theme, menuBounds, viewport, compositionFocus)
	} else {
		state.chrome.fileMenuSubTriggerRect = ui.Rect{}
		state.chrome.fileMenuSubRect = ui.Rect{}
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
