package main

import (
	"sync"
	"time"
	"weak"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/workspace"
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

func hasBlockingOverlay(state *model) bool {
	return overlayDispatcher{state: state}.blocksCanvas()
}

func (state *model) paint(canvas *gfx.Canvas, size ui.Size) {
	tPaint := perfTraceStart()
	defer func() {
		perfTracePhase("paint.total", tPaint, "")
	}()
	defer state.runtime.enterUI()()
	state.drainUIQueue()
	state.media.beginAnimations(canvas, &state.preview, &state.panels.refPane)
	defer state.preview.asyncImage.player.End()
	defer state.panels.refPane.preview.asyncImage.player.End()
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
	state.outlinePanel.peek.visible = false
	state.chrome.viewport = size
	if current := state.session.Current(); current != nil && current.Kind == workspace.RichHTMLKind && state.mode == splitMode {
		if !state.chrome.view.ForcedSourceMode {
			state.chrome.view.PreferredMarkdownMode = splitMode
			state.chrome.view.HasPreferredMarkdownMode = true
		}
		state.chrome.view.ForcedSourceMode = true
		state.mode = renderedMode
	}
	if current := state.session.Current(); current != nil && (current.ReadOnly() || current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind) {
		if _, grid := state.csvBinding(current); !grid && state.mode != editMode {
			if !state.chrome.view.ForcedSourceMode {
				state.chrome.view.PreferredMarkdownMode = state.mode
				state.chrome.view.HasPreferredMarkdownMode = true
			}
			state.chrome.view.ForcedSourceMode = true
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
			state.syncCodeBlockEdit(current, nil)
			syncTableCell(state, current)
			perfTracePhase("syncRendered", tSync, "")
		}
	} else {
		state.codeBlock = codeBlockEditor{}
		state.table = tableEditor{}
	}
	// Save acknowledgements can outlive the toast or a language change.
	// Never infer them from a translated prefix shared with other messages.
	if status := state.chrome.savedStatus; status != "" {
		if state.message != status {
			state.chrome.savedStatus = ""
		} else if doc := state.session.Current(); doc == nil || doc.Dirty() || state.documentComposing(doc) || state.hasCommittedProjectionFor(doc) {
			state.message, state.chrome.savedStatus = "", ""
		}
	}
	syncDocumentFind(state)
	if eff := effectiveDarkMode(state); state.dark != eff {
		state.dark = eff
		state.applyNativeAppearance()
	}
	theme, palette := state.look()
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
	sidebarOpen := state.panes.Sidebar
	sidebarWidth, outlineWidth := state.panes.Widths(size.Width, state.aiChat.selected)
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
	state.chrome.view.ScrollTopY = currentDocumentScrollTop(state)
	syncQuietChromeForTyping(state, canvas)
	chromePalette := quietChromePalette(state, palette)
	menuCtrl.paintTopBar(canvas, size, chromePalette, sidebarWidth, sidebarOpen, showTabs)
	contentY := float32(topBarHeight)
	if showTabs {
		state.paintTabs(canvas, palette, ui.Rect{X: main.X, Y: topBarHeight, Width: main.Width, Height: tabBarHeight})
		contentY += tabBarHeight
	} else {
		state.chrome.tabBarRect = ui.Rect{}
		state.chrome.view.SetTabViewport(len(state.session.Tabs), state.session.Active, 0)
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
	if rp := &state.panels.refPane; rp.open && rp.rect.Width > 0 {
		docBounds = rp.mainBounds
	}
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
	if !hasBlockingOverlay(state) || (state.settingsOpen && state.palette.query == nil && !state.chrome.fileMenuOpen && !state.renderedContext.open && !state.tree.itemMenu.open && !state.updates.Prompt) {
		state.chrome.tooltip.ShowOnFocus()
		if !state.chrome.titleHint.paint(canvas, theme, viewport, state.tree.singleDocTitleRect) && !state.outlinePanel.peek.visible {
			state.chrome.tooltip.Paint(canvas, theme, viewport, chromeTooltipOptions, 420*time.Millisecond)
		}
	}
	paletteController{state: state}.paint(canvas, theme, palette, viewport)
	// A command earlier in this frame may have changed the active tab.
	if id := state.toast.savedDocumentID; id != 0 {
		current := state.session.Current()
		if current == nil || current.ID != id || state.chrome.savedStatus == "" || state.message != state.chrome.savedStatus || current.Dirty() {
			state.toast = toastState{}
		}
	}
	state.toast.paint(canvas, palette, viewport, statusHeight)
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
		if state.chrome.view.ScrollTopY > 8 || state.formatBarVisible() {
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
	refTitle, refWidth := state.panels.refPane.toggleWidth(state, palette, availW, controlWidth)
	if refWidth > 0 {
		rightClusterW += refWidth + gap
	}
	rightStart := right - rightClusterW

	const modeInset = float32(2)
	minModePillW := 3*iconSegW + 2*modeInset

	// Unified clean cross-platform left icon cluster (macOS, Windows, and Linux).
	if !sidebarOpen {
		iconButton(canvas, sidebarToggleID, icons.PanelLeft, "", state.preferences.Shortcuts.Hint(local("展开侧边栏", "Show sidebar"), keybindings.ViewSidebar), next(controlWidth), false, false, palette, func() { state.panes.Sidebar = true })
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
		iconButton(canvas, newFileID, icons.Plus, "", state.preferences.Shortcuts.Hint(local("新建文档", "New document"), keybindings.FileNew), next(controlWidth), false, false, palette, state.newDocumentFromControl)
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
		modes[1].icon = icons.SourcePreview
		modes[1].label = local("分栏", "Split")
		modes[1].hint = local("源码与预览（点击切回源码）", "Source and Preview (click for Source only)")
	}
	for _, control := range modes {
		active := state.mode == control.mode || (control.mode == editMode && state.mode == splitMode)
		if active {
			need := float32(int(canvas.TextWidthWeight(control.label, state.preferences.UISize(12), gfx.WeightSemibold))+1) + 34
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
			docTitle := session.DisplayDocumentTitle(current.Title, state.preferences.ShowTitleExt)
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
				state.chrome.titleHint.value = session.TabTooltipHint(current, state.local)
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
			animX := state.viewport.Motion.Step(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "topbar-mode-x", segX, 140*time.Millisecond)
			animW := state.viewport.Motion.Step(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "topbar-mode-w", segW, 140*time.Millisecond)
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
	if refWidth > 0 {
		state.panels.refPane.paintToggle(state, canvas, palette, refTitle, next(refWidth))
	}
	iconButton(canvas, findDocumentID, icons.Search, "", state.preferences.Shortcuts.Hint(local("文内查找", "Find in document"), keybindings.SearchDocument), next(controlWidth), state.find.open, false, palette, func() {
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
	iconButton(canvas, topExportMenuID, icons.Export, "", local("导出与发布 PDF / DOCX / HTML", "Export & publish PDF / DOCX / HTML"), exportBounds, state.chrome.fileMenuOpen && state.chrome.topExportOpen, !reg.canUseViewMode(renderedMode), palette, func() { toggleFilePopover(state, true, exportBounds) })
	iconButton(canvas, settingsToggleID, icons.Settings2, "", state.preferences.Shortcuts.Hint(local("设置", "Settings"), keybindings.AppSettings), next(controlWidth), state.settingsOpen, false, palette, func() {
		if state.settingsOpen {
			state.settingsOpen = false
			state.settings.reset = false
		} else {
			openSettingsClean(state, settingsGeneral)
		}
	})
	iconButton(canvas, outlineToggleID, icons.PanelRight, "", state.preferences.Shortcuts.Hint(local("大纲与反向链接", "Outline & backlinks"), keybindings.ViewOutline), next(controlWidth), state.panes.Outline && !state.aiChat.selected, false, palette, state.aiCtrl().toggleOutlinePane)
	iconButton(canvas, aiChatToggleID, icons.AIAssistant, "", state.preferences.Shortcuts.Hint(local("AI 助手", "AI Assistant"), keybindings.ViewAIChat), next(controlWidth), state.panes.Outline && state.aiChat.selected, false, palette, state.aiCtrl().toggleAIChatPanel)
}

func (state *model) cmdReg() commandRegistry {
	return commandRegistry{state: state}
}

func (state *chromePopoverState) clearFileSubmenu() {
	state.fileMenuSub = components.SubmenuState{}
	state.fileMenuSubRect = ui.Rect{}
	state.fileMenuSubScroll = components.MenuScroll{}
}

func toggleFilePopover(state *model, export bool, anchor ui.Rect) {
	openNext := !state.chrome.fileMenuOpen || state.chrome.topExportOpen != export
	dismissOtherPopoversForFileContext(state)
	state.tree.dismissMenu()
	state.chrome.fileMenuOpen = openNext
	state.chrome.topExportOpen = export
	state.chrome.fileMenuAnchor = anchor
	state.chrome.fileMenuRect = ui.Rect{}
	state.chrome.fileMenuScroll = components.MenuScroll{}
	state.chrome.clearFileSubmenu()
}

func (state *chromePopoverState) fileMenuTrigger() gfx.ID {
	if state.topExportOpen {
		return topExportMenuID
	}
	return fileMenuID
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
	canvas          weak.Pointer[gfx.Canvas]
	value           string
	widthBits       uint32
	sizeBits        uint32
	weightBits      uint32
	italic, tabular bool
	face            gfx.FontFace
	mono            bool
	monoFace        gfx.MonoFace
	direction       gfx.TextDirection
	fontGeneration  uint32
	pixelScaleBits  uint32
	snapScaleBits   uint32
	ellipsisWBits   uint32
}

type ellipsizeTwoGenCache struct {
	mu   sync.Mutex
	cur  map[ellipsizeCacheKey]string
	prev map[ellipsizeCacheKey]string
}
