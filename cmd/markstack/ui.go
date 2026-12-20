package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/workspace"
	"math"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
	"weak"
)

const (
	topBarHeight    = 44
	tabBarHeight    = 36
	documentTop     = topBarHeight + tabBarHeight
	statusBarHeight = 26
	previewTopInset = 46
	formatBodyInset = 35
)

var (
	emptyRecentRows        = controlTree.Sub(page, controlTree.Name("empty-sidebar-recents"))
	emptyRecentRemoveIDs   = controlTree.Sub(page, controlTree.Name("empty-sidebar-recent-remove"))
	emptyNewDocID          = controlTree.ID(page, "empty-sidebar-new-doc")
	sidebarRecentID        = controlTree.ID(page, "sidebar-recent")
	sidebarMediaID         = controlTree.ID(page, "sidebar-media")
	docTitleMenuScope      = controlTree.ID(page, "doc-title-menu-scope")
	docTitleMenuBackdropID = controlTree.ID(page, "doc-title-menu-backdrop")
	docTitleSaveID         = controlTree.ID(page, "doc-title-save")
	docTitleReloadID       = controlTree.ID(page, "doc-title-reload")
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
	return propertySidebar(state) != nil || state.panels.publication.open || state.palette.query != nil || state.chrome.fileMenuOpen || state.chrome.appearanceOpen ||
		state.chrome.statsOpen || state.chrome.docTitleMenuOpen || state.chrome.inPaperTOCPopover ||
		state.gutter.menuOpen || state.tree.itemMenu.open || state.chrome.selectionColor.open ||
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

func syncQuietChromeForTyping(state *model, canvas *gfx.Canvas) {
	if _, clickPass := canvas.ClickTarget(); clickPass {
		return
	}
	if state.preferences.DisableQuietChrome || hasBlockingOverlay(state) || state.mode == readMode {
		state.chrome.quietChrome = false
		state.chrome.lastChromeWake = time.Time{}
		return
	}
	wokeThisFrame := !state.chrome.lastChromeWake.IsZero()
	state.chrome.lastChromeWake = time.Time{}
	if wokeThisFrame {
		return
	}
	current := state.session.Current()
	if current == nil || current.ReadOnly() || (!canvas.Focused().IsZero() && !isDocumentEditorTarget(canvas.Focused())) {
		state.chrome.quietChrome = false
		return
	}
	if canvas.Focused().IsZero() {
		return
	}
	if current.Dirty() && state.stats.lines > 0 && state.chrome.tabLastActive == state.session.Active {
		if committed := current.Editor.CommittedString(); committed != state.stats.source {
			state.chrome.quietChrome = true
		}
	}
}

func quietChromePalette(state *model, palette colors) colors {
	if state.preferences.DisableQuietChrome || !state.chrome.quietChrome || hasBlockingOverlay(state) || state.mode == readMode {
		return palette
	}
	bg := palette.background
	soft := palette
	soft.ink = bg.Mix(palette.ink, 0.38)
	soft.inkSecondary = bg.Mix(palette.inkSecondary, 0.38)
	soft.muted = bg.Mix(palette.muted, 0.38)
	soft.inkDisabled = bg.Mix(palette.inkDisabled, 0.38)
	soft.accent = bg.Mix(palette.accent, 0.42)
	soft.success = bg.Mix(palette.success, 0.42)
	soft.warning = bg.Mix(palette.warning, 0.42)
	soft.border = bg.Mix(palette.border, 0.55)
	soft.selected = bg.Mix(palette.selected, 0.45)
	return soft
}

func currentDocumentScrollTop(state *model) float32 {
	current := state.session.Current()
	if current == nil {
		return 0
	}
	if current.Kind == workspace.RichHTMLKind && state.mode != editMode {
		return max(0, state.html.scroll)
	}
	switch state.mode {
	case editMode:
		return max(0, state.source.ScrollY())
	case splitMode:
		return max(0, max(state.source.ScrollY(), state.previewScroll))
	default:
		return max(0, state.previewScroll)
	}
}

func currentReadingProgress(state *model) float32 {
	current := state.session.Current()
	if current == nil {
		return 0
	}
	if current.Kind == workspace.RichHTMLKind && state.mode != editMode {
		maxScroll := max(0, state.html.height-state.html.rect.Height)
		if maxScroll <= 1 {
			return 0
		}
		return min(1, max(0, state.html.scroll/maxScroll))
	}
	if state.mode == editMode {
		maxScroll := state.source.MaxScrollY()
		if maxScroll <= 1 {
			return 0
		}
		return min(1, max(0, state.source.ScrollY()/maxScroll))
	}
	_, maximum := state.previewLimits(state.previewRect)
	if maximum <= 1 {
		return 0
	}
	return min(1, max(0, state.previewScroll/maximum))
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
		if !state.chrome.forcedSourceMode {
			state.chrome.preferredMarkdownMode = splitMode
			state.chrome.hasPreferredMarkdownMode = true
		}
		state.chrome.forcedSourceMode = true
		state.mode = renderedMode
	}
	if current := state.session.Current(); current != nil && (current.ReadOnly() || current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind) {
		if _, grid := state.csvBinding(current); !grid && state.mode != editMode {
			if !state.chrome.forcedSourceMode {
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
			syncTableCell(state, current)
			perfTracePhase("syncRendered", tSync, "")
		}
	} else {
		state.codeBlock = codeBlockEditor{}
		state.table = tableEditor{}
	}
	syncDocumentFind(state)
	if eff := effectiveDarkMode(state); state.dark != eff {
		state.dark = eff
		state.applyNativeAppearance()
	}
	theme, palette := state.look()
	state.refreshTextMenuLabels()
	viewport := ui.Rect{Width: size.Width, Height: size.Height}
	canvas.Fill(viewport, palette.background)
	canvas.MoveRegion(ui.Rect{X: 0, Y: 0, Width: size.Width, Height: topBarHeight})
	statusHeight := palette.scaled(statusBarHeight)
	recoveryWarning := state.persistence.recoveryStatusWarning(state.local)
	if state.mode == readMode {
		statusHeight = 0
	} else if recoveryWarning != "" {
		statusHeight += 22
	}
	sidebarOpen := state.sidebar
	sidebarWidth, outlineWidth := state.paneWidths(size.Width)
	if sidebarOpen {
		state.paintSidebar(canvas, theme, palette, ui.Rect{X: 0, Y: 0, Width: sidebarWidth, Height: size.Height - statusHeight})
		if state.tree.dropActive && !hasBlockingOverlay(state) && !state.workspaceSearch.open {
			area := state.tree.rect
			canvas.PushLayer(layerChromeSurface)
			canvas.RoundedBorder(area, radiusCard, 1.5, palette.accent, palette.selected.WithAlpha(.96))
			hint := state.local("拖入文档或文件夹", "Drop documents or a folder")
			canvas.LabelCenter(ellipsize(canvas, hint, max(0, area.Width-12), 12), area, gfx.TextStyle{Size: 12, Color: palette.accent, Weight: gfx.WeightMedium})
			canvas.PopLayer()
		}
	} else {
		state.tree.rect = ui.Rect{}
		state.workspaceSearch.rect = ui.Rect{}
		state.workspaceSearch.resultsRect = ui.Rect{}
	}
	main := ui.Rect{X: sidebarWidth, Y: 0, Width: size.Width - sidebarWidth, Height: size.Height - statusHeight}
	showTabs := state.showTabBar()
	state.chrome.scrollTopY = currentDocumentScrollTop(state)
	syncQuietChromeForTyping(state, canvas)
	chromePalette := quietChromePalette(state, palette)
	menuCtrl.paintTopBar(canvas, size, chromePalette, sidebarWidth, sidebarOpen, showTabs)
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
		state.paintFormattingToolbar(canvas, chromePalette, ui.Rect{X: main.X, Y: content.Y, Width: main.Width, Height: formatBarHeight})
		content.Y += formatBarHeight
		content.Height = max(0, content.Height-formatBarHeight)
	}
	if outlineWidth > 0 {
		content.Width -= outlineWidth
	}
	editorBounds := state.paintImagePasteBanner(canvas, theme, palette, content)
	editorBounds = state.persistence.diskWatch.paintBanners(state, canvas, palette, editorBounds)
	tocRailBounds, docBounds, tocEntries, tocActive, showTOCRail := reserveInlinePaperTOC(state, editorBounds)
	state.paintDocument(canvas, theme, palette, docBounds)
	if showTOCRail {
		paintInPaperTOC(state, canvas, chromePalette, tocRailBounds, tocEntries, tocActive)
	}
	state.outlinePanel.filterRect, state.outlinePanel.rowsRect = ui.Rect{}, ui.Rect{}
	state.panels.backlinks.rows = ui.Rect{}
	state.tags.rows, state.tags.renameRect = ui.Rect{}, ui.Rect{}
	state.aiChat.messagesRect = ui.Rect{}
	if outlineWidth > 0 {
		state.paintRightPane(canvas, theme, palette, ui.Rect{X: content.X + content.Width, Y: content.Y, Width: outlineWidth, Height: content.Height})
	}
	state.paintSlashMenu(canvas, palette, docBounds)
	state.paintWikiLinkPopup(canvas, palette, viewport)
	state.paintHeadingToolbar(canvas, theme, palette, docBounds)
	paintSelectionFormat(state, canvas, palette)
	state.paintSourceLocation(canvas, palette, docBounds)
	paintDocumentFind(state, canvas, theme, palette, docBounds)
	state.paintProposalCard(canvas, palette, docBounds, viewport)
	state.aiCtrl().paintAIGhostOverlay(canvas, palette, docBounds)
	state.aiCtrl().paintAIBar(canvas, theme, palette, docBounds)
	state.mcpCoord().paintPicker(canvas, palette, docBounds)
	state.aiCtrl().paintAIMentionPopup(canvas, palette, viewport)
	state.aiCtrl().paintAISwitcher(canvas, palette, viewport)
	state.paintPaneResize(canvas, size, sidebarWidth, outlineWidth, statusHeight, topBarHeight)
	if state.focusRequest == rootSelectID && (!sidebarOpen || state.session.Root == "" || state.workspaceSearch.open) {
		state.focusRequest = gfx.ID{}
	}
	var appliedFocus gfx.ID
	if !state.focusRequest.IsZero() && state.focusRequest != aiChatInputID && (state.focusRequest == renderedModeID || state.focusRequest == renderedSelectionID || state.focusRequest == readModeID || state.focusRequest == rootSelectID || state.sourceRect.Width > 0 || state.rich.rect.Width > 0 || state.html.inputRect.Width > 0 || state.find.rect.Width > 0 || state.chrome.linkRect.Width > 0 || state.workspaceSearch.rect.Width > 0 || state.tree.nameRect.Width > 0 || state.tree.tabRename.open || state.outlinePanel.filterRect.Width > 0 || state.panels.vaultGraph.filterRect.Width > 0 || state.panels.manuscriptBinder.titleRect.Width > 0 || state.tags.renameRect.Width > 0 || state.codeBlock.active || state.table.active || state.media.imageInspector.open) {
		_, eventPass := canvas.ClickTarget()
		if !eventPass {
			if state.focusReset {
				state.focusReset = false
			} else {
				appliedFocus = state.focusRequest
				canvas.RequestFocus(state.focusRequest)
				state.focusRequest = gfx.ID{}
			}
			state.invalidator.Invalidate()
		}
	}
	if statusHeight > 0 {
		state.paintStatus(canvas, chromePalette, size, palette.scaled(statusBarHeight))
		if recoveryWarning != "" {
			state.paintRecoveryStatusWarning(canvas, palette, size, recoveryWarning)
		}
	} else if state.session.Current() != nil {
		canvas.PushLayer(layerStatusBar)
		statusH := palette.scaled(statusBarHeight)
		pillW := state.autoSavePillWidth(canvas, chromePalette)
		pillX := sidebarWidth + 14
		pillY := size.Height - statusH - 6
		card := ui.Rect{X: pillX - 2, Y: pillY + 1, Width: pillW + 4, Height: max(22, statusH-2)}
		canvas.Elevate(card, radiusSM, gfx.ShadowXS)
		canvas.RoundedBorder(card, radiusSM, 1, chromePalette.border, palette.elevated)
		state.paintAutoSavePill(canvas, chromePalette, pillX, pillY, pillW)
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
	paintDocInfoCard(state, canvas, palette, viewport, statusHeight)
	paintInPaperTOCPopover(state, canvas, palette, viewport, statusHeight)
	paintDocTitleActionMenu(state, canvas, theme, palette, viewport)
	if state.persistence.recentOpen {
		state.paintRecentPanel(canvas, palette, viewport)
	}
	if !state.persistence.recentOpen && state.persistence.recentPreviews != nil {
		state.persistence.stopRecentPreviews()
	}
	state.paintHoverPagePreview(canvas, theme, palette, viewport)
	state.paintGutterBlockMenu(canvas, palette, viewport)
	state.aux.paintCrashReportModal(state.local, state.showToast, canvas, palette, viewport)
	state.aux.logStartupMeasurement(state.session.Current() != nil)
	state.paintLocalHistory(canvas, palette, viewport)
	state.syncCoord().paintConflictModal(canvas, palette, viewport)
	state.paintVaultHealthModal(canvas, palette, viewport)
	state.paintVaultGraphModal(canvas, theme, palette, viewport)
	state.paintManuscriptBinderModal(canvas, theme, palette, viewport)
	if loc := propertySidebar(state); loc != nil {
		loc.paintProperties(state, canvas, palette, viewport)
	}
	state.panels.publication.paint(state, canvas, theme, palette, viewport)
	state.paintChangesetModal(canvas, palette, viewport)
	state.paintQuickCaptureModal(canvas, theme, palette, viewport)
	state.paintConfirmation(canvas, palette, viewport)
	if state.tree.fileAction == fileActionTrashConfirm {
		state.paintTreeTrashConfirmation(canvas, palette, viewport)
	}
	state.paintImageInspector(canvas, theme, palette, size)
	state.paintSettings(canvas, theme, palette, viewport)
	state.paintMediaManager(canvas, palette, viewport)
	state.persistence.diskWatch.paintReloadConfirmation(state, canvas, palette, viewport)
	state.paintPresentationOverlay(canvas, theme, palette, viewport)
	state.paintRenderedContextMenu(canvas, theme, viewport)
	paintFileContextMenu(state, canvas, theme, viewport)
	paintTabRenameModal(state, canvas, theme, palette, viewport)
	if !hasBlockingOverlay(state) || (state.settingsOpen && state.palette.query == nil && !state.chrome.fileMenuOpen && !state.renderedContext.open && !state.tree.itemMenu.open && !state.updates.prompt) {
		state.chrome.tooltip.ShowOnFocus()
		if !state.chrome.titleHint.paint(canvas, theme, viewport, state.tree.singleDocTitleRect) {
			state.chrome.tooltip.Paint(canvas, theme, viewport, chromeTooltipOptions, 420*time.Millisecond)
		}
	}
	paletteController{state: state}.paint(canvas, theme, palette, viewport)
	state.paintToast(canvas, palette, viewport, statusHeight)
	state.paintUpdatePrompt(canvas, palette, viewport)
	focusedForFileMenu := canvas.Focused()
	if !appliedFocus.IsZero() {
		focusedForFileMenu = appliedFocus
	}
	state.rememberFileMenuEditingFocus(focusedForFileMenu)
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
	if showTabs {
		canvas.Fill(bar, palette.bar)
		canvas.Fill(ui.Rect{X: bar.X, Y: topBarHeight - 1, Width: bar.Width, Height: 1}, palette.border)
	} else {
		// Paper-first seamless single-tab topbar: merge directly into document paper when near top.
		canvas.Fill(bar, palette.background)
		if state.chrome.scrollTopY > 8 || state.formatBarVisible() {
			canvas.Fill(ui.Rect{X: bar.X, Y: topBarHeight - 1, Width: bar.Width, Height: 1}, palette.border)
		}
	}
	if state.mode == readMode {
		if progress := currentReadingProgress(state); progress > 0 {
			canvas.Fill(ui.Rect{X: bar.X, Y: bar.Y + bar.Height - 1.5, Width: bar.Width * progress, Height: 1.5}, palette.accent.WithAlpha(0.55))
		}
	}

	left := bar.X + 8
	if !sidebarOpen {
		left = max(left, leading+8)
	}
	right := size.Width - trailing - 8
	availW := right - left

	controlWidth, controlHeight := float32(30), float32(30)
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

	// Unified clean cross-platform left icon cluster (macOS, Windows, and Linux).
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

	fileBtn := next(controlWidth)
	if !state.chrome.topExportOpen {
		state.chrome.fileMenuAnchor = fileBtn
	}
	iconButton(canvas, fileMenuID, icons.Menu, "", local("文件与文档菜单", "File menu"), fileBtn, state.chrome.fileMenuOpen && !state.chrome.topExportOpen, false, palette, func() { toggleFilePopover(state, false, fileBtn) })
	if !showTabs {
		iconButton(canvas, newFileID, icons.Plus, "", state.keybindingHint(local("新建文档", "New document"), keybindings.FileNew), next(controlWidth), false, false, palette, state.newDocumentFromControl)
	}

	leftUsed := left - gap

	// Restrained Single-Canvas mode switcher (Live Canvas / Source / Read Lock).
	type modeSpec struct {
		id          gfx.ID
		mode        viewMode
		icon        gfx.Icon
		label, hint string
	}
	lockLabel, lockHint := local("锁定", "Lock"), local("只读锁定模式", "Read-only lock mode")
	if state.mode == readMode {
		lockLabel, lockHint = local("解锁", "Unlock"), local("解除锁定，返回编辑", "Unlock and return to editing")
	}
	modes := [...]modeSpec{
		{renderedModeID, renderedMode, icons.PenLine, local("画布", "Canvas"), local("实时排版画布", "Live seamless canvas")},
		{editModeID, editMode, icons.CodeXml, local("源码", "Source"), local("源码模式", "Source mode")},
		{readModeID, readMode, icons.BookOpen, lockLabel, lockHint},
	}
	if state.mode == splitMode {
		modes[1].icon = icons.Columns2
		modes[1].label = local("分栏", "Split")
		modes[1].hint = local("分栏对照模式（点击切回纯源码模式）", "Split Mode (click to switch to Source)")
	}
	for _, control := range modes {
		active := state.mode == control.mode || (control.mode == editMode && state.mode == splitMode)
		if active {
			need := float32(int(canvas.TextWidthWeight(control.label, state.uiSize(12), gfx.WeightSemibold))+1) + 34
			labeledSegW = max(labeledSegW, need)
		}
	}
	expandedPillW := 2*iconSegW + labeledSegW + 2*modeInset
	// Keep the mode switcher pill anchored at a stable X position across 1-tab and
	// multi-tab transitions so clicking modes never shifts when tabs open/close.
	const minCenterReserve = float32(156)
	showActiveLabel := availW >= 540 && rightStart-leftUsed-2*clusterGap-expandedPillW >= minCenterReserve
	modePillW := minModePillW
	if showActiveLabel {
		modePillW = expandedPillW
	}
	minModeStart := leftUsed + clusterGap
	if singleDoc {
		minModeStart = leftUsed + gap + closeSingleW + clusterGap
	}
	modeStart := max(minModeStart, rightStart-modePillW-clusterGap)

	// Single-document optically centered quiet title + leading dirty/lock indicator + non-shifting close slot.
	state.tree.singleDocTitleRect = ui.Rect{}
	state.chrome.titleHint.value = ""
	if singleDoc {
		current := state.session.Tabs[0]
		zoneLeft := leftUsed + clusterGap
		zoneRight := modeStart - clusterGap
		titleAvail := max(0, zoneRight-zoneLeft)
		closeID := tabClose.At(0)
		closeDocument := func() {
			if !state.prepareDocumentNavigation() {
				return
			}
			state.session.RequestClose(0)
			state.resetDocumentView()
		}
		if titleAvail >= 72 {
			docTitle := displayDocumentTitle(current.Title, state.preferences.ShowTitleExt)
			titleSize := palette.textSize(12.5)
			leadW := float32(0)
			if current.Dirty() {
				leadW = 11
			} else if current.ReadOnly() {
				leadW = 16
			}
			textW := canvas.TextWidthWeight(docTitle, titleSize, gfx.WeightMedium)
			groupW := min(titleAvail, leadW+textW+closeSingleW+14)
			opticalX := bar.X + (bar.Width-groupW)/2
			groupX := max(zoneLeft, min(opticalX, zoneRight-groupW))
			groupRect := ui.Rect{X: groupX, Y: controlY, Width: groupW, Height: controlHeight}
			tx := groupRect.X + 4
			if current.Dirty() {
				canvas.Rounded(ui.Rect{X: tx, Y: groupRect.Y + (controlHeight-6)/2, Width: 6, Height: 6}, 3, palette.accent)
				tx += 11
			} else if current.ReadOnly() {
				canvas.DrawIcon(icons.BookOpen, ui.Rect{X: tx, Y: groupRect.Y + (controlHeight-11.5)/2, Width: 11.5, Height: 11.5}, palette.muted)
				tx += 16
			}
			closeRect := ui.Rect{X: groupRect.X + groupRect.Width - closeSingleW, Y: groupRect.Y + (controlHeight-closeSingleW)/2, Width: closeSingleW, Height: closeSingleW}
			labelW := max(0, closeRect.X-tx-4)
			// Leave singleDocTitleRect without a primary Hit so dragging the window works (app.PressMove);
			// secondary-button clicks open the Document Action Popover (docTitleMenuOpen).
			state.tree.singleDocTitleRect = ui.Rect{X: tx, Y: groupRect.Y, Width: labelW, Height: controlHeight}
			state.chrome.docTitleMenuAnchor = groupRect
			if textW > labelW {
				state.chrome.titleHint.value = tabTooltipHint(current, state.local)
			}
			canvas.Label(ellipsizeWeight(canvas, docTitle, labelW, titleSize, gfx.WeightMedium), state.tree.singleDocTitleRect, gfx.TextStyle{
				Size:   titleSize,
				Weight: gfx.WeightMedium,
				Color:  palette.inkSecondary,
			})
			closeHovered := canvas.Hovered() == closeID
			closeFocused := canvas.FocusVisible() == closeID
			if closeHovered {
				canvas.Rounded(closeRect, radiusSM, palette.hover)
			}
			if closeFocused {
				canvas.RoundedBorder(closeRect, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			closeInk := palette.muted.WithAlpha(0.32)
			if closeHovered || closeFocused {
				closeInk = palette.ink
			}
			canvas.DrawIcon(icons.X, closeRect.Inset(gfx.All(4)), closeInk)
			canvas.HitWithOptions(closeID, closeRect, local("关闭 ", "Close ")+current.Title, gfx.HitOptions{Role: gfx.RoleButton, Hint: local("关闭 ", "Close ") + current.Title})
			if canvas.Clicked(closeID) {
				closeDocument()
			}
		} else {
			closeRect := ui.Rect{X: left, Y: controlY + (controlHeight-closeSingleW)/2, Width: closeSingleW, Height: closeSingleW}
			closeHovered := canvas.Hovered() == closeID
			if closeHovered {
				canvas.Rounded(closeRect, radiusSM, palette.hover)
			}
			if current.Dirty() && !closeHovered {
				canvas.Rounded(ui.Rect{X: closeRect.X + (closeRect.Width-6)/2, Y: closeRect.Y + (closeRect.Height-6)/2, Width: 6, Height: 6}, 3, palette.accent)
			} else {
				closeInk := palette.muted.WithAlpha(0.45)
				if closeHovered {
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
	pillBg := palette.background.Mix(palette.well, 0.35)
	canvas.RoundedBorder(pillRect, radiusMD, 1, palette.border, pillBg)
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
		icon := control.icon
		label := control.label
		caption := ""
		hint := control.hint
		if showActiveLabel && active {
			segW = labeledSegW
			caption = label
		}
		disabled := !reg.canUseViewMode(control.mode)
		if disabled {
			if currentDoc != nil && currentDoc.ReadOnly() {
				hint += local("（超大文件只读预览仅支持源码模式）", " (Large read-only preview supports Source mode only)")
			} else {
				hint += local("（仅支持 Markdown / .mh 文档）", " (Available for Markdown / .mh documents only)")
			}
		}
		bounds := ui.Rect{X: segX, Y: pillRect.Y + modeInset, Width: segW, Height: pillRect.Height - 2*modeInset}
		segmentButtonLabeled(canvas, control.id, icon, caption, label, hint, bounds, active, disabled, palette, func() {
			if control.mode == readMode {
				reg.toggleReadMode()
			} else {
				reg.setViewMode(control.mode)
			}
		})
		segX += segW
	}

	// Paint Right Cluster
	left = rightStart
	iconButton(canvas, findDocumentID, icons.Search, "", state.keybindingHint(local("文内查找", "Find in document"), keybindings.SearchDocument), next(controlWidth), state.find.open, false, palette, func() {
		if state.find.open {
			state.focusRequest = closeDocumentFind(state)
		} else {
			openDocumentFind(state)
		}
	})

	aaBounds := next(controlWidth)
	iconButton(canvas, appearancePopoverID, icons.Appearance, "", local("外观、主题与字号排版", "Appearance, theme & typography"), aaBounds, state.chrome.appearanceOpen, false, palette, func() {
		state.toggleAppearancePopover(aaBounds)
	})

	exportBounds := next(controlWidth)
	if state.chrome.topExportOpen {
		state.chrome.fileMenuAnchor = exportBounds
	}
	iconButton(canvas, topExportMenuID, icons.FileDown, "", local("导出与发布 PDF / DOCX / HTML", "Export & publish PDF / DOCX / HTML"), exportBounds, state.chrome.fileMenuOpen && state.chrome.topExportOpen, !reg.canUseViewMode(renderedMode), palette, func() { toggleFilePopover(state, true, exportBounds) })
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

func toggleFilePopover(state *model, export bool, anchor ui.Rect) {
	openNext := !state.chrome.fileMenuOpen || state.chrome.topExportOpen != export
	dismissOtherPopoversForFileContext(state)
	dismissFileContextMenu(state)
	state.chrome.fileMenuOpen = openNext
	state.chrome.topExportOpen = export
	state.chrome.fileMenuAnchor = anchor
	state.chrome.fileMenuRect = ui.Rect{}
	state.chrome.fileMenuScroll = components.MenuScroll{}
	state.chrome.hasFileMenuPointer = false
	state.chrome.clearFileSubmenu()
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
	topPrintPreviewID        = controlTree.ID(page, "top-print-preview")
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

type menuKbdSlot struct {
	rowRect     ui.Rect
	icon        gfx.Icon
	rect        ui.Rect
	label       string
	disabled    bool
	destructive bool
	active      bool
	hovered     bool
}

func addMenuEntryWithKbd(menu *components.DropdownMenu, canvas *gfx.Canvas, entry fileMenuEntry, palette colors, slots *[]menuKbdSlot) ui.Rect {
	return addDropdownItemWithKbd(menu, canvas, entry.option, palette, slots)
}

func prepareDropdownItemKbd(canvas *gfx.Canvas, opt components.DropdownMenuItem, palette colors) components.DropdownMenuItem {
	if len(opt.Icon.Commands) > 0 {
		opt.Icon = gfx.Icon{}
		opt.Inset = true
	}
	if opt.Shortcut != "" {
		opt.TrailingWidth = kbdWidth(canvas, opt.Shortcut, true, palette) + 2
		opt.Shortcut = ""
	}
	return opt
}

func addDropdownItemWithKbd(menu *components.DropdownMenu, canvas *gfx.Canvas, opt components.DropdownMenuItem, palette colors, slots *[]menuKbdSlot) ui.Rect {
	icon := opt.Icon
	hasIcon := len(icon.Commands) > 0
	if hasIcon {
		opt.Icon = gfx.Icon{}
		opt.Inset = true
	}
	shortcut := opt.Shortcut
	var row, slot ui.Rect
	if shortcut == "" {
		row = menu.AddItem(opt)
	} else {
		opt.Shortcut = ""
		opt.TrailingWidth = kbdWidth(canvas, shortcut, true, palette) + 2
		row, slot = menu.AddItemSlot(opt)
	}
	if hasIcon || (slot.Width > 0 && slot.Height > 0) {
		*slots = append(*slots, menuKbdSlot{
			rowRect:     row,
			icon:        icon,
			rect:        slot,
			label:       shortcut,
			disabled:    opt.Disabled,
			destructive: opt.Variant == components.DropdownMenuItemDestructive,
			active:      canvas.FocusVisible() == opt.ID,
			hovered:     canvas.Hovered() == opt.ID,
		})
	}
	return row
}

func prepareContextMenuItemKbd(canvas *gfx.Canvas, item components.ContextMenuItem, palette colors) components.ContextMenuItem {
	if len(item.Icon.Commands) > 0 {
		item.Icon = gfx.Icon{}
		item.Inset = true
	}
	if item.Shortcut != "" {
		item.TrailingWidth = kbdWidth(canvas, item.Shortcut, true, palette) + 2
		item.Shortcut = ""
	}
	return item
}

func addContextMenuItemWithKbd(menu *components.ContextMenu, canvas *gfx.Canvas, item components.ContextMenuItem, palette colors, slots *[]menuKbdSlot) ui.Rect {
	icon := item.Icon
	hasIcon := len(icon.Commands) > 0
	if hasIcon {
		item.Icon = gfx.Icon{}
		item.Inset = true
	}
	shortcut := item.Shortcut
	var row, slot ui.Rect
	if shortcut == "" {
		row = menu.AddItem(item)
	} else {
		item.Shortcut = ""
		item.TrailingWidth = kbdWidth(canvas, shortcut, true, palette) + 2
		row, slot = menu.AddItemSlot(item)
	}
	if hasIcon || (slot.Width > 0 && slot.Height > 0) {
		*slots = append(*slots, menuKbdSlot{
			rowRect:     row,
			icon:        icon,
			rect:        slot,
			label:       shortcut,
			disabled:    item.Disabled,
			destructive: item.Variant == components.ContextMenuItemDestructive,
			active:      canvas.FocusVisible() == item.ID,
			hovered:     canvas.Hovered() == item.ID,
		})
	}
	return row
}

func paintMenuKbdSlots(canvas *gfx.Canvas, slots []menuKbdSlot, palette colors) {
	const iconSize = float32(14.5)
	for _, s := range slots {
		if len(s.icon.Commands) > 0 && s.rowRect.Height > 0 {
			iconCol := palette.muted
			switch {
			case s.disabled:
				iconCol = palette.inkDisabled
			case s.destructive:
				iconCol = palette.danger
			case s.active:
				iconCol = palette.accent
			case s.hovered:
				iconCol = palette.inkSecondary
			}
			canvas.DrawIcon(s.icon, ui.Rect{
				X:      s.rowRect.X + 8.75,
				Y:      s.rowRect.Y + (s.rowRect.Height-iconSize)/2,
				Width:  iconSize,
				Height: iconSize,
			}, iconCol)
		}
		if s.label != "" && s.rect.Width > 0 && s.rect.Height > 0 {
			p := palette
			if s.disabled {
				p.inkSecondary = palette.inkDisabled
				p.borderControl = palette.border
			}
			paintKbdRight(canvas, s.label, s.rect.X+s.rect.Width, s.rect.Y+s.rect.Height/2, true, s.active, p)
		}
	}
}

func measureFileMenu(canvas *gfx.Canvas, theme ui.Theme, entries []fileMenuEntry, minW, maxW, prefRowH, minRowH, maxH float32) (width, height, rowH float32) {
	return measureFileMenuWithExtra(canvas, theme, entries, colors{}, minW, maxW, prefRowH, minRowH, maxH, 0, false)
}

func measureFileMenuWithExtra(canvas *gfx.Canvas, theme ui.Theme, entries []fileMenuEntry, palette colors, minW, maxW, prefRowH, minRowH, maxH, extraH float32, useKbd bool) (width, height, rowH float32) {
	width = minW
	rows := 0
	fixed := 2*float32(components.DropdownMenuPadding) + extraH
	for _, entry := range entries {
		switch {
		case entry.separator:
			fixed += components.DropdownMenuSeparatorHeight
		case entry.group != "":
			fixed += components.DropdownMenuLabelHeight
			width = max(width, canvas.TextWidth(entry.group, theme.Metrics.FontSizeS)+40+2*float32(components.DropdownMenuPadding))
		default:
			rows++
			opt := entry.option
			if useKbd && len(opt.Icon.Commands) > 0 {
				opt.Icon = gfx.Icon{}
				opt.Inset = true
			}
			if useKbd && opt.Shortcut != "" {
				opt.TrailingWidth = kbdWidth(canvas, opt.Shortcut, true, palette) + 2
				opt.Shortcut = ""
			}
			width = max(width, components.DropdownMenuItemWidth(canvas, theme, opt))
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

// paintDocTitleActionMenu paints the compact Document Action Popover opened by
// right-clicking the optically centered single-document title in the topbar.
func paintDocTitleActionMenu(state *model, canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if !state.chrome.docTitleMenuOpen {
		return
	}
	if state.showTabBar() || len(state.session.Tabs) == 0 {
		state.chrome.docTitleMenuOpen = false
		return
	}
	doc := state.session.Tabs[0]
	local := state.local
	reg := state.cmdReg()
	renameDisabled := doc.Path != "" && !workspace.RenameAvailable()
	entries := []fileMenuEntry{
		{
			option: components.DropdownMenuItem{
				ID:       fileCtxRenameID,
				Label:    local("重命名…", "Rename…"),
				Icon:     icons.Pencil,
				Disabled: renameDisabled,
			},
			action: func() { openTabRenameModal(state, 0) },
		},
	}
	if doc.Path != "" {
		docPath := doc.Path
		entries = append(entries,
			fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxCopyPathID, Label: local("复制完整路径", "Copy Full Path"), Icon: icons.Copy},
				action: func() { copyPathWithToast(state, docPath) },
			},
			fileMenuEntry{
				option: components.DropdownMenuItem{ID: fileCtxRevealID, Label: revealInFileManagerLabel(state), Icon: icons.ExternalLink},
				action: func() { revealPathWithToast(state, docPath) },
			},
		)
	}
	entries = append(entries,
		fileMenuEntry{separator: true},
		reg.fileEntry(docTitleSaveID, cmdIDFileSave),
		fileMenuEntry{
			option: components.DropdownMenuItem{
				ID:       docTitleReloadID,
				Label:    local("重新载入", "Reload from Disk"),
				Icon:     icons.RefreshCw,
				Disabled: doc.Path == "",
			},
			action: func() {
				entry := state.observeDisk(doc, false)
				state.persistence.diskWatch.openReload(state, doc, entry.observed)
			},
		},
		fileMenuEntry{separator: true},
		fileMenuEntry{
			option: components.DropdownMenuItem{
				ID:    fileCtxCloseTabID,
				Label: local("关闭文档", "Close Document"),
				Icon:  icons.X,
			},
			action: func() {
				if state.prepareDocumentNavigation() {
					state.session.RequestClose(0)
					state.resetDocumentView()
				}
			},
		},
	)
	const bottomPadH = float32(4)
	theme.Metrics.FontSizeM = state.uiSize(12.5)
	availH := max(100, viewport.Height-topBarHeight-12)
	width, height, rowH := measureFileMenuWithExtra(canvas, theme, entries, palette, 208, max(208, min(280, viewport.Width-8)), 26, 22, availH, bottomPadH, true)
	anchor := state.chrome.docTitleMenuAnchor
	if anchor.Width <= 0 {
		anchor = state.tree.singleDocTitleRect
	}
	x := max(4, min(anchor.X+(anchor.Width-width)/2, viewport.Width-width-4))
	box := ui.Rect{X: x, Y: topBarHeight + 4, Width: width, Height: height}
	options := components.DropdownMenuOptions{
		ID:        docTitleMenuScope,
		Layer:     layerContextMenu,
		Scope:     docTitleMenuScope,
		DismissID: docTitleMenuBackdropID,
		Viewport:  viewport,
		Scroll:    &state.chrome.fileMenuScroll,
		RowHeight: rowH,
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(docTitleMenuBackdropID) {
		state.chrome.docTitleMenuOpen = false
		state.focusRequest = (eventRouter{state: state}).activeEditorFocus()
		return
	}
	var first gfx.ID
	var kbdSlots []menuKbdSlot
	for _, entry := range entries {
		if entry.separator {
			menu.AddSeparator()
			continue
		}
		if first.IsZero() && !entry.option.Disabled {
			first = entry.option.ID
		}
		addMenuEntryWithKbd(&menu, canvas, entry, palette, &kbdSlots)
		if !entry.option.Disabled && canvas.Clicked(entry.option.ID) && entry.action != nil {
			act := entry.action
			state.chrome.docTitleMenuOpen = false
			act()
		}
	}
	menu.AddContent(bottomPadH)
	if len(kbdSlots) > 0 {
		menu.BeginContent()
		paintMenuKbdSlots(canvas, kbdSlots, palette)
		menu.EndContent()
	}
	if state.chrome.docTitleMenuOpen && !first.IsZero() {
		canvas.PushFocusScope(docTitleMenuScope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}

func (m menuBarController) buildTopExportMenuEntries() []fileMenuEntry {
	reg := m.registry()
	local := m.state.local
	entries := []fileMenuEntry{
		reg.fileEntry(publicationOpenID, cmdIDPublication),
		reg.fileEntry(topPrintPreviewID, cmdIDFilePrintPreview),
		reg.fileEntry(topExportPNGID, cmdIDFileExportPNG),
		reg.fileEntry(topExportShareCardID, cmdIDFileExportShareCard),
		reg.fileEntry(topExportBinderID, cmdIDFileManuscriptBinder),
	}
	if reg.visible(cmdIDFileImportCSV) {
		entries = append(entries, reg.fileEntry(topExportImportCSVID, cmdIDFileImportCSV))
	}
	return append(entries,
		fileMenuEntry{separator: true},
		fileMenuEntry{group: local("发布与富文本复制", "Publish & Rich Copy")},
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
	reg := m.registry()
	local := state.local
	theme, palette := state.look()
	theme.Metrics.FontSizeM = state.uiSize(12.5)
	entries := m.buildTopExportMenuEntries()
	const (
		tileSectionH = float32(76)
		chipSectionH = float32(56)
		bottomPadH   = float32(4)
	)
	availH := max(140, viewport.Height-topBarHeight-12)
	cardMinW := min(float32(288), max(224, viewport.Width-8))
	width, height, rowH := measureFileMenuWithExtra(canvas, theme, entries, palette, cardMinW, max(cardMinW, min(320, viewport.Width-8)), 27, 20, availH, tileSectionH+chipSectionH+bottomPadH, true)
	anchor := state.chrome.fileMenuAnchor
	box := ui.Rect{X: max(4, min(anchor.X+anchor.Width-width, viewport.Width-width-4)), Y: topBarHeight + 4, Width: width, Height: height}
	compositionFocus := state.pendingCompositionFocus()
	options := components.DropdownMenuOptions{
		ID:        topExportMenuID,
		Layer:     layerDropdownMenu,
		DismissID: fileMenuBackdropID,
		Viewport:  viewport,
		Scroll:    &state.chrome.fileMenuScroll,
		RowHeight: rowH,
	}
	if compositionFocus.IsZero() {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	state.chrome.fileMenuRect = menu.Bounds()
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.chrome.fileMenuOpen = false
		state.chrome.clearFileSubmenu()
		state.focusRequest = topExportMenuID
		if !compositionFocus.IsZero() {
			state.focusRequest = compositionFocus
		}
	}

	tilesRect := menu.AddContent(tileSectionH)
	var chipsRect ui.Rect
	var first gfx.ID
	var kbdSlots []menuKbdSlot
	for _, entry := range entries {
		switch {
		case entry.separator:
			menu.AddSeparator()
		case entry.group != "":
			menu.AddLabel(entry.group, false)
		default:
			if first.IsZero() && !entry.option.Disabled {
				first = entry.option.ID
			}
			addMenuEntryWithKbd(&menu, canvas, entry, palette, &kbdSlots)
			if !entry.option.Disabled && canvas.Clicked(entry.option.ID) && entry.action != nil {
				if !entry.keepOpen {
					state.chrome.fileMenuOpen = false
					state.chrome.clearFileSubmenu()
				}
				entry.action()
			}
			if entry.option.ID == topExportRichHTMLID {
				chipsRect = menu.AddContent(chipSectionH)
			}
		}
	}
	menu.AddContent(bottomPadH)

	// Custom card regions: top 3 tactile format tiles + 2x2 rich-copy style chip grid + kbd badges.
	type exportTileSpec struct {
		id     gfx.ID
		cmd    commandID
		icon   gfx.Icon
		title  string
		subZh  string
		subEn  string
		active bool
	}
	tiles := [3]exportTileSpec{
		{id: topExportPDFID, cmd: cmdIDFileExportPDF, icon: icons.FileDown, title: "PDF", subZh: "排版文档", subEn: "Print"},
		{id: topExportDOCXID, cmd: cmdIDFileExportDOCX, icon: icons.FileType2, title: "DOCX", subZh: "Word 文档", subEn: "Word"},
		{id: topExportHTMLID, cmd: cmdIDFileExportHTML, icon: icons.FileCode2, title: "HTML", subZh: "网页文件", subEn: "Web"},
	}
	type richChipSpec struct {
		id    gfx.ID
		cmd   commandID
		zh    string
		en    string
		color ui.Color
	}
	richChips := [4]richChipSpec{
		{id: menuRichStyleClassicID, cmd: cmdIDRichStyleClassic, zh: "经典简约", en: "Classic", color: palette.inkSecondary},
		{id: menuRichStyleBlueID, cmd: cmdIDRichStyleWeChatBlue, zh: "科技蓝", en: "WeChat Blue", color: hexRGB(0x2563EB)},
		{id: menuRichStyleEditorialID, cmd: cmdIDRichStyleEditorial, zh: "雅致社论红", en: "Editorial", color: hexRGB(0xB91C1C)},
		{id: menuRichStyleDarkID, cmd: cmdIDRichStyleDarkCode, zh: "暗夜代码框", en: "Dark Code", color: hexRGB(0x334155)},
	}

	menu.BeginContent()
	if tilesRect.Height > 0 && tilesRect.Width > 0 {
		padX := float32(6)
		canvas.Label(local("导出与发布", "Export & Publish"), ui.Rect{X: tilesRect.X + padX + 2, Y: tilesRect.Y + 2, Width: max(0, tilesRect.Width-2*padX-4), Height: 16}, gfx.TextStyle{
			Size:   palette.textSize(10.5),
			Weight: gfx.WeightSemibold,
			Color:  palette.muted,
		})
		const tileGap = float32(6)
		tileW := max(48, (tilesRect.Width-2*padX-2*tileGap)/3)
		tileY := tilesRect.Y + 21
		tileH := max(40, tilesRect.Height-25)
		for i, t := range tiles {
			entry := reg.fileEntry(t.id, t.cmd)
			disabled := entry.option.Disabled
			if first.IsZero() && !disabled {
				first = t.id
			}
			tr := ui.Rect{X: tilesRect.X + padX + float32(i)*(tileW+tileGap), Y: tileY, Width: tileW, Height: tileH}
			hovered := !disabled && canvas.Hovered() == t.id
			pressed := !disabled && canvas.Pressed() == t.id
			bg := palette.background.Mix(palette.well, 0.5)
			border := palette.border
			iconCol := palette.accent
			titleCol := palette.ink
			subCol := palette.muted
			switch {
			case disabled:
				bg = palette.well.WithAlpha(0.35)
				iconCol, titleCol, subCol = palette.inkDisabled, palette.inkDisabled, palette.inkDisabled
			case pressed:
				bg = palette.pressed
				border = palette.accent.WithAlpha(0.45)
			case hovered:
				bg = palette.hover
				border = palette.borderControl
			}
			canvas.RoundedBorder(tr, radiusMD, 1, border, bg)
			if canvas.FocusVisible() == t.id {
				canvas.RoundedBorder(tr, radiusMD, 1.5, palette.accent, ui.Color{})
			}
			canvas.DrawIcon(t.icon, ui.Rect{X: tr.X + (tr.Width-16)/2, Y: tr.Y + 7, Width: 16, Height: 16}, iconCol)
			canvas.LabelCenter(t.title, ui.Rect{X: tr.X + 2, Y: tr.Y + 25, Width: tr.Width - 4, Height: 13}, gfx.TextStyle{
				Size:   palette.textSize(11),
				Weight: gfx.WeightSemibold,
				Color:  titleCol,
			})
			canvas.LabelCenter(local(t.subZh, t.subEn), ui.Rect{X: tr.X + 2, Y: tr.Y + 37, Width: tr.Width - 4, Height: 11}, gfx.TextStyle{
				Size:  palette.textSize(9.5),
				Color: subCol,
			})
			hint := entry.option.Label
			if entry.option.Shortcut != "" {
				hint += " (" + entry.option.Shortcut + ")"
			}
			canvas.HitWithOptions(t.id, tr, entry.option.Label, gfx.HitOptions{
				Role:     gfx.RoleMenuItem,
				Disabled: disabled,
				Hint:     hint,
			})
			if !disabled && canvas.Clicked(t.id) && entry.action != nil {
				state.chrome.fileMenuOpen = false
				state.chrome.clearFileSubmenu()
				entry.action()
			}
		}
	}

	if chipsRect.Height > 0 && chipsRect.Width > 0 {
		padX := float32(8)
		const colGap = float32(6)
		const rowGap = float32(4)
		chipW := max(60, (chipsRect.Width-2*padX-colGap)/2)
		chipH := float32(22)
		baseY := chipsRect.Y + max(2, (chipsRect.Height-(2*chipH+rowGap))/2)
		chipFont := palette.textSize(10.5)
		for i, chip := range richChips {
			col, row := i%2, i/2
			active := reg.checked(chip.cmd)
			cr := ui.Rect{
				X:      chipsRect.X + padX + float32(col)*(chipW+colGap),
				Y:      baseY + float32(row)*(chipH+rowGap),
				Width:  chipW,
				Height: chipH,
			}
			hovered := canvas.Hovered() == chip.id
			bg := palette.well.WithAlpha(0.55)
			border := palette.border
			fg := palette.inkSecondary
			if active {
				bg = palette.selected
				border = palette.accent.WithAlpha(0.42)
				fg = palette.accent
			} else if hovered {
				bg = palette.hover
				fg = palette.ink
			}
			canvas.RoundedBorder(cr, radiusSM, 1, border, bg)
			if canvas.FocusVisible() == chip.id {
				canvas.RoundedBorder(cr, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			label := local(chip.zh, chip.en)
			tw := canvas.TextWidthWeight(label, chipFont, gfx.WeightMedium)
			totalW := 10 + tw
			sx := cr.X + max(4, (cr.Width-totalW)/2)
			canvas.Rounded(ui.Rect{X: sx, Y: cr.Y + (cr.Height-6)/2, Width: 6, Height: 6}, 3, chip.color)
			canvas.Label(ellipsizeWeight(canvas, label, max(0, cr.Right()-sx-12), chipFont, gfx.WeightMedium), ui.Rect{X: sx + 10, Y: cr.Y, Width: max(0, cr.Right()-sx-12), Height: cr.Height}, gfx.TextStyle{
				Size:   chipFont,
				Weight: gfx.WeightMedium,
				Color:  fg,
			})
			canvas.HitWithOptions(chip.id, cr, local("富文本风格：", "Rich copy style: ")+label, gfx.HitOptions{
				Role:     gfx.RoleMenuItem,
				Selected: active,
				Checked:  active,
			})
			if canvas.Clicked(chip.id) {
				reg.executeFromMenu(chip.cmd)
			}
		}
	}

	paintMenuKbdSlots(canvas, kbdSlots, palette)
	menu.EndContent()

	if !compositionFocus.IsZero() {
		canvas.RequestFocus(compositionFocus)
		if !state.chrome.fileMenuOpen && state.focusRequest == compositionFocus {
			state.focusRequest = gfx.ID{}
		}
		return
	}
	if state.chrome.fileMenuOpen && !first.IsZero() {
		canvas.PushFocusScope(fileMenuScope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}

func (m menuBarController) buildFileMenuEntries() []fileMenuEntry {
	reg := m.registry()
	entries := []fileMenuEntry{
		reg.fileEntry(menuNewID, cmdIDFileNew),
		reg.fileEntry(controlTree.ID(page, "menu-new-window"), cmdIDFileNewWindow),
		reg.fileEntry(menuDailyNoteID, cmdIDFileDailyNote),
		{separator: true},
		reg.fileEntry(openFileID, cmdIDFileOpen),
		reg.fileEntry(openFolderID, cmdIDFileOpenFolder),
		reg.fileEntry(menuCloseWorkspaceID, cmdIDFileCloseWorkspace),
		reg.fileEntry(recentMenuID, cmdIDFileOpenRecent),
		{separator: true},
		reg.fileEntry(saveID, cmdIDFileSave),
		reg.fileEntry(saveAsID, cmdIDFileSaveAs),
		reg.fileEntry(menuHistoryID, cmdIDFileLocalHistory),
		reg.fileEntry(controlTree.ID(page, "menu-document-encoding"), cmdIDFileEncoding),
		reg.fileEntry(controlTree.ID(page, "menu-retry-backup"), cmdIDFileRetryBackup),
		{separator: true},
		reg.fileEntry(splitModeID, cmdIDViewSplit),
		reg.fileEntry(mediaMenuID, cmdIDFileManageImages),
		reg.fileEntry(menuVaultHealthID, cmdIDFileVaultHealth),
	}
	if reg.visible(cmdIDFileRegisterAssociations) {
		entries = append(entries, reg.fileEntry(menuFileAssocID, cmdIDFileRegisterAssociations))
	}
	entries = append(entries,
		fileMenuEntry{separator: true},
		reg.fileEntry(menuSettingsID, cmdIDAppSettings),
	)
	return entries
}

// buildFileSubmenuEntries is retained as a stub for overlay_stack.go after
// slimming the File menu into a clean single-level popover.
func (m menuBarController) buildFileSubmenuEntries(trigger gfx.ID) []fileMenuEntry {
	return nil
}

func (m menuBarController) firstFileSubmenuItemID(trigger gfx.ID) gfx.ID {
	return gfx.ID{}
}

func onFileMenuPointer(state *model, event gfx.PointerEvent) gfx.EventResult {
	return gfx.EventResult{}
}

func (m menuBarController) paintFileMenu(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state := m.state
	reg := m.registry()
	local := state.local
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.uiSize(12.5)
	entries := m.buildFileMenuEntries()
	const (
		templateStripH = float32(28)
		bottomPadH     = float32(4)
	)
	availH := max(120, viewport.Height-topBarHeight-12)
	width, height, rowH := measureFileMenuWithExtra(canvas, theme, entries, palette, 248, max(248, min(336, viewport.Width-8)), 26, 18, availH, templateStripH+bottomPadH, true)
	anchor := state.chrome.fileMenuAnchor
	box := ui.Rect{X: max(4, min(anchor.X, viewport.Width-width-4)), Y: topBarHeight + 4, Width: width, Height: height}
	compositionFocus := state.pendingCompositionFocus()
	options := components.DropdownMenuOptions{
		ID:        fileMenuID,
		Layer:     layerDropdownMenu,
		DismissID: fileMenuBackdropID,
		Viewport:  viewport,
		Scroll:    &state.chrome.fileMenuScroll,
		RowHeight: rowH,
	}
	if compositionFocus == (gfx.ID{}) {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	state.chrome.fileMenuRect = menu.Bounds()
	state.chrome.clearFileSubmenu()
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.chrome.fileMenuOpen = false
		state.chrome.clearFileSubmenu()
		state.focusRequest = fileMenuID
		if compositionFocus != (gfx.ID{}) {
			state.focusRequest = compositionFocus
		}
	}
	var templateStripRect ui.Rect
	var kbdSlots []menuKbdSlot
	var first gfx.ID
	for _, entry := range entries {
		if entry.separator {
			menu.AddSeparator()
			continue
		}
		if first.IsZero() && !entry.option.Disabled {
			first = entry.option.ID
		}
		addMenuEntryWithKbd(&menu, canvas, entry, palette, &kbdSlots)
		id := entry.option.ID
		if !entry.option.Disabled && canvas.Clicked(id) && entry.action != nil {
			state.chrome.fileMenuOpen = false
			state.chrome.clearFileSubmenu()
			entry.action()
		}
		if id == menuDailyNoteID {
			templateStripRect = menu.AddContent(templateStripH)
		}
	}
	menu.AddContent(bottomPadH)

	menu.BeginContent()
	if templateStripRect.Height > 0 && templateStripRect.Width > 0 {
		padX := float32(8)
		const pillGap = float32(6)
		pillW := max(60, (templateStripRect.Width-2*padX-pillGap)/2)
		pillY := templateStripRect.Y + 3
		pillH := max(20, templateStripRect.Height-6)
		tplFont := palette.textSize(11)
		type tplPill struct {
			id   gfx.ID
			cmd  commandID
			icon gfx.Icon
			zh   string
			en   string
		}
		pills := [2]tplPill{
			{id: noteTemplateID, cmd: cmdIDFileTemplateNote, icon: icons.NotebookPen, zh: "笔记模板", en: "Note"},
			{id: proposalTemplateID, cmd: cmdIDFileTemplateProposal, icon: icons.PanelsTopLeft, zh: "方案模板", en: "Proposal"},
		}
		for i, p := range pills {
			pr := ui.Rect{X: templateStripRect.X + padX + float32(i)*(pillW+pillGap), Y: pillY, Width: pillW, Height: pillH}
			hovered := canvas.Hovered() == p.id
			bg := palette.well.WithAlpha(0.48)
			fg := palette.inkSecondary
			if hovered {
				bg = palette.hover
				fg = palette.ink
			}
			canvas.RoundedBorder(pr, radiusSM, 1, palette.border, bg)
			if canvas.FocusVisible() == p.id {
				canvas.RoundedBorder(pr, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			label := local(p.zh, p.en)
			tw := canvas.TextWidthWeight(label, tplFont, gfx.WeightMedium)
			sx := pr.X + max(6, (pr.Width-(15+tw))/2)
			canvas.DrawIcon(p.icon, ui.Rect{X: sx, Y: pr.Y + (pr.Height-11.5)/2, Width: 11.5, Height: 11.5}, fg)
			canvas.Label(ellipsizeWeight(canvas, label, max(0, pr.Right()-sx-18), tplFont, gfx.WeightMedium), ui.Rect{X: sx + 15, Y: pr.Y, Width: max(0, pr.Right()-sx-18), Height: pr.Height}, gfx.TextStyle{
				Size:   tplFont,
				Weight: gfx.WeightMedium,
				Color:  fg,
			})
			canvas.HitWithOptions(p.id, pr, reg.fileEntry(p.id, p.cmd).option.Label, gfx.HitOptions{Role: gfx.RoleMenuItem})
			if canvas.Clicked(p.id) {
				state.chrome.fileMenuOpen = false
				state.chrome.clearFileSubmenu()
				reg.executeFromMenu(p.cmd)
			}
		}
	}
	paintMenuKbdSlots(canvas, kbdSlots, palette)
	menu.EndContent()

	if compositionFocus != (gfx.ID{}) {
		canvas.RequestFocus(compositionFocus)
		if !state.chrome.fileMenuOpen && state.focusRequest == compositionFocus {
			state.focusRequest = gfx.ID{}
		}
		return
	}
	if state.chrome.fileMenuOpen {
		if first.IsZero() {
			first = menuNewID
		}
		canvas.PushFocusScope(fileMenuScope)
		canvas.SetInitialFocus(first)
		canvas.PopFocusScope()
	}
}

func ellipsize(canvas *gfx.Canvas, value string, width, size float32) string {
	return ellipsizeWeight(canvas, value, width, size, gfx.WeightRegular)
}

func ellipsizeWeight(canvas *gfx.Canvas, value string, width, size, weight float32) string {
	return ellipsizeStyle(canvas, value, width, gfx.TextStyle{Size: size, Weight: weight})
}

const (
	ellipsizeCacheMaxEntries = 512
	ellipsizeCacheMaxValue   = 1024
)

type ellipsizeCacheKey struct {
	canvas         weak.Pointer[gfx.Canvas]
	value          string
	widthBits      uint32
	sizeBits       uint32
	weightBits     uint32
	italic         bool
	face           gfx.FontFace
	mono           bool
	monoFace       gfx.MonoFace
	direction      gfx.TextDirection
	fontGeneration uint32
	pixelScaleBits uint32
	snapScaleBits  uint32
	ellipsisWBits  uint32
}

type ellipsizeTwoGenCache struct {
	mu   sync.Mutex
	cur  map[ellipsizeCacheKey]string
	prev map[ellipsizeCacheKey]string
}

var ellipsizeCache ellipsizeTwoGenCache

func (c *ellipsizeTwoGenCache) get(key ellipsizeCacheKey) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.cur[key]; ok {
		return v, true
	}
	if v, ok := c.prev[key]; ok {
		if c.cur == nil {
			c.cur = make(map[ellipsizeCacheKey]string, 64)
		}
		if len(c.cur) >= ellipsizeCacheMaxEntries {
			c.prev = c.cur
			c.cur = make(map[ellipsizeCacheKey]string, 64)
		}
		c.cur[key] = v
		return v, true
	}
	return "", false
}

func (c *ellipsizeTwoGenCache) put(key ellipsizeCacheKey, result string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur == nil {
		c.cur = make(map[ellipsizeCacheKey]string, 64)
	}
	if len(c.cur) >= ellipsizeCacheMaxEntries {
		c.prev = c.cur
		c.cur = make(map[ellipsizeCacheKey]string, 64)
	}
	c.cur[key] = result
}

func isMonotonicMonoText(value string) bool {
	for _, r := range value {
		if unicode.IsMark(r) ||
			unicode.Is(unicode.Cf, r) ||
			(r >= 0xFE00 && r <= 0xFE0F) ||
			(r >= 0xE0100 && r <= 0xE01EF) {
			return false
		}
	}
	return true
}

func ellipsizeStyleWithMeasure(value string, width float32, style gfx.TextStyle, measure func(string) float32) string {
	if width <= 0 {
		return ""
	}
	if value == "" || measure(value) <= width {
		return value
	}
	if measure("…") > width {
		return "…"
	}
	const ellipsis = "…"
	if style.Mono && isMonotonicMonoText(value) {
		var stackOffsets [256]int
		offsets := stackOffsets[:0]
		for i := range value {
			offsets = append(offsets, i)
		}
		buf := make([]byte, len(value)+len(ellipsis))
		lo, hi, best := 0, len(offsets)-1, 0
		for lo <= hi {
			mid := lo + (hi-lo)/2
			end := offsets[mid]
			n := copy(buf, value[:end])
			n += copy(buf[n:], ellipsis)
			if measure(string(buf[:n])) <= width {
				best = end
				lo = mid + 1
			} else {
				hi = mid - 1
			}
		}
		return value[:best] + ellipsis
	}
	buf := make([]byte, len(value)+len(ellipsis))
	copy(buf, value)
	end := len(value)
	for end > 0 {
		copy(buf[end:], ellipsis)
		candidate := string(buf[:end+len(ellipsis)])
		if measure(candidate) <= width {
			return candidate
		}
		_, runeSize := utf8.DecodeLastRuneInString(value[:end])
		end -= runeSize
	}
	return ellipsis
}

func ellipsizeStyle(canvas *gfx.Canvas, value string, width float32, style gfx.TextStyle) string {
	if width <= 0 {
		return ""
	}
	if value == "" {
		return ""
	}
	ellipsisWidth := canvas.TextWidthStyle("…", style)
	if len(value) <= ellipsizeCacheMaxValue {
		key := ellipsizeCacheKey{
			canvas:         weak.Make(canvas),
			value:          value,
			widthBits:      math.Float32bits(width),
			sizeBits:       math.Float32bits(style.Size),
			weightBits:     math.Float32bits(style.Weight),
			italic:         style.Italic,
			face:           style.Face,
			mono:           style.Mono,
			monoFace:       style.MonoFace,
			direction:      style.Direction,
			fontGeneration: canvas.FontGeneration(),
			pixelScaleBits: math.Float32bits(canvas.PixelScale()),
			snapScaleBits:  math.Float32bits(canvas.SnapScale()),
			ellipsisWBits:  math.Float32bits(ellipsisWidth),
		}
		if cached, ok := ellipsizeCache.get(key); ok {
			return cached
		}
		result := ellipsizeStyleWithMeasure(value, width, style, func(s string) float32 {
			if s == "…" {
				return ellipsisWidth
			}
			return canvas.TextWidthStyle(s, style)
		})
		ellipsizeCache.put(key, result)
		return result
	}
	return ellipsizeStyleWithMeasure(value, width, style, func(s string) float32 {
		if s == "…" {
			return ellipsisWidth
		}
		return canvas.TextWidthStyle(s, style)
	})
}
