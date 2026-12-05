package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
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
	emptyRecentRows = controlTree.Sub(page, controlTree.Name("empty-sidebar-recents"))
	emptyNewDocID   = controlTree.ID(page, "empty-sidebar-new-doc")
	sidebarRecentID = controlTree.ID(page, "sidebar-recent")
	sidebarMediaID  = controlTree.ID(page, "sidebar-media")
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
	defer state.enterUI()()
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
	state.paneViewport = size.Width
	state.dropHeight = size.Height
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
		state.treeRect = ui.Rect{}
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
	state.formatBarRect = ui.Rect{}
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
	state.backlinks.rows = ui.Rect{}
	state.tags.rows = ui.Rect{}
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
	state.paintAIBar(canvas, theme, palette, editorBounds)
	state.paintMCPPicker(canvas, palette, editorBounds)
	state.paintAISwitcher(canvas, palette, viewport)
	state.paintPaneResize(canvas, size, sidebarWidth, outlineWidth, statusHeight, topBarHeight)
	if !state.focusRequest.IsZero() && state.focusRequest != aiChatInputID && (state.focusRequest == renderedModeID || state.focusRequest == renderedSelectionID || state.focusRequest == readModeID || state.sourceRect.Width > 0 || state.rich.rect.Width > 0 || state.html.inputRect.Width > 0 || state.findRect.Width > 0 || state.linkRect.Width > 0 || state.workspaceSearch.rect.Width > 0 || state.treeNameRect.Width > 0 || state.outlinePanel.filterRect.Width > 0 || state.codeBlock.active || state.table.active || state.imageInspector.open) {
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
	if state.fileMenuOpen {
		if state.topExportOpen {
			state.paintTopExportMenu(canvas, viewport)
		} else {
			state.paintFileMenu(canvas, palette, viewport)
		}
	}
	state.paintMarkdownMenu(canvas, theme, palette, viewport)
	state.paintAppearancePopover(canvas, theme, palette, viewport)
	state.paintStatsPopover(canvas, palette, viewport, statusHeight)
	if state.recentOpen {
		state.paintRecentPanel(canvas, palette, viewport)
	}
	state.paintLocalHistory(canvas, palette, viewport)
	state.paintSyncConflictModal(canvas, palette, viewport)
	state.paintConfirmation(canvas, palette, viewport)
	if state.fileAction == fileActionTrashConfirm {
		state.paintTreeTrashConfirmation(canvas, palette, viewport)
	}
	state.paintImageInspector(canvas, theme, palette, size)
	state.paintSettings(canvas, theme, palette, viewport)
	state.paintMediaManager(canvas, palette, viewport)
	state.paintDiskReloadConfirmation(canvas, palette, viewport)
	state.paintRenderedContextMenu(canvas, theme, viewport)
	if state.palette.query == nil && !state.fileMenuOpen && !state.appearanceOpen && !state.statsOpen && state.formatMenu.trigger.IsZero() && !state.settingsOpen && !state.recentOpen && !state.localHistory.open && !state.sync.conflictModal.open && state.session.Pending() == nil && state.fileAction != fileActionTrashConfirm && !state.imageInspector.open && !state.mediaManager.open && state.diskWatch.confirm == nil {
		state.chromeTooltip.ShowOnFocus()
		state.chromeTooltip.Paint(canvas, theme, viewport, chromeTooltipOptions, 420*time.Millisecond)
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
	controlY := (topBarHeight - controlHeight) / 2
	next := func(width float32) ui.Rect {
		bounds := ui.Rect{X: left, Y: controlY, Width: width, Height: controlHeight}
		left += width + gap
		return bounds
	}

	rightClusterW := 6*controlWidth + 5*gap
	rightStart := right - rightClusterW

	const modeInset = float32(2)
	minModePillW := 4*iconSegW + 2*modeInset

	// Left cluster: Sidebar toggle (when collapsed) + Menu(s) + New tab / Single-doc close
	if !sidebarOpen {
		iconButton(canvas, sidebarToggleID, icons.PanelLeft, "", state.keybindingHint(local("展开侧边栏", "Show sidebar"), keybindings.ViewSidebar), next(controlWidth), false, false, palette, func() { state.sidebar = true })
	}

	singleDoc := !showTabs && len(state.session.Tabs) > 0
	closeSingleW := float32(20)
	if availW >= 460 {
		closeSingleW = 22
	}

	if state.nativeMenuActive {
		fileBtn := next(controlWidth)
		if !state.topExportOpen {
			state.fileMenuAnchor = fileBtn
		}
		iconButton(canvas, fileMenuID, icons.Menu, "", local("文件与文档菜单", "File menu"), fileBtn, state.fileMenuOpen && !state.topExportOpen, false, palette, func() { state.toggleFilePopover(false, fileBtn) })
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
			for i := range menuWidths {
				menuWidths[i] = max(18, menuWidths[i]*avail/max(1, sumW))
			}
		}
		file := next(menuWidths[0])
		if !state.topExportOpen {
			state.fileMenuAnchor = file
		}
		fileLabel := menuLabels[0]
		if file.Width < canvas.TextWidthWeight(fileLabel, menuSize, gfx.WeightMedium)+4 {
			iconButton(canvas, fileMenuID, icons.Menu, "", fileLabel, file, state.fileMenuOpen && !state.topExportOpen, false, palette, func() { state.toggleFilePopover(false, file) })
		} else {
			button(canvas, fileMenuID, fileLabel, file, state.fileMenuOpen && !state.topExportOpen, palette, func() { state.toggleFilePopover(false, file) })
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

	// Center cluster: 4-mode segmented switcher (active mode expands to show short label when space allows)
	type modeSpec struct {
		id          gfx.ID
		mode        viewMode
		icon        gfx.Icon
		label, hint string
	}
	modes := [...]modeSpec{
		{renderedModeID, renderedMode, icons.PenLine, local("排版", "Edit"), local("排版模式", "Rendered mode")},
		{splitModeID, splitMode, icons.Columns2, local("分栏", "Split"), local("分栏模式", "Split mode")},
		{editModeID, editMode, icons.CodeXml, local("源码", "Source"), local("源码模式", "Source mode")},
		{readModeID, readMode, icons.BookOpen, local("阅读", "Read"), local("阅读模式", "Reading mode")},
	}
	showActiveLabel := availW >= 540 && rightStart-(leftUsed+closeReserve)-2*clusterGap >= 196
	modePillW := minModePillW
	if showActiveLabel {
		modePillW = 3*iconSegW + labeledSegW + 2*modeInset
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
		active := state.mode == control.mode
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
	iconButton(canvas, findDocumentID, icons.Search, "", state.keybindingHint(local("文内查找", "Find in document"), keybindings.SearchDocument), next(controlWidth), state.findOpen, false, palette, state.openDocumentFind)

	aaBounds := next(controlWidth)
	iconButton(canvas, appearancePopoverID, icons.Type, "", local("外观、主题与字号排版", "Appearance, theme & typography"), aaBounds, state.appearanceOpen, false, palette, func() {
		state.toggleAppearancePopover(aaBounds)
	})

	exportBounds := next(controlWidth)
	if state.topExportOpen {
		state.fileMenuAnchor = exportBounds
	}
	iconButton(canvas, topExportMenuID, icons.FileDown, "", local("导出 PDF / DOCX / HTML", "Export PDF / DOCX / HTML"), exportBounds, state.fileMenuOpen && state.topExportOpen, !state.canUseViewMode(renderedMode), palette, func() { state.toggleFilePopover(true, exportBounds) })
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
	state.mode = mode
	if mode != readMode {
		state.readingSelection.Clear()
		state.readingDragging = false
	}
	state.fontWheelDelta = 0
	if mode == editMode || mode == splitMode {
		state.deferEditingFocus()
	}
}

func (state *model) toggleFilePopover(export bool, anchor ui.Rect) {
	state.formatMenu = markdownMenu{}
	state.appearanceOpen = false
	state.statsOpen = false
	state.fileMenuOpen = !state.fileMenuOpen || state.topExportOpen != export
	state.topExportOpen = export
	state.fileMenuAnchor = anchor
	state.fileMenuScroll = components.MenuScroll{}
}

func (state *model) fileMenuTrigger() gfx.ID {
	if state.topExportOpen {
		return topExportMenuID
	}
	return fileMenuID
}

var (
	topExportPNGID      = controlTree.ID(page, "top-export-png")
	topExportRichHTMLID = controlTree.ID(page, "top-export-rich-html")
	menuExportPNGID     = controlTree.ID(page, "menu-export-png")
	menuCopyRichHTMLID  = controlTree.ID(page, "menu-copy-rich-html")
	menuHistoryID       = controlTree.ID(page, "menu-history")
	menuWelcomeID       = controlTree.ID(page, "menu-welcome")
	emptyWelcomeID      = controlTree.ID(page, "empty-sidebar-welcome")
)

func (state *model) paintTopExportMenu(canvas *gfx.Canvas, viewport ui.Rect) {
	const width = 224
	anchor := state.fileMenuAnchor
	box := ui.Rect{X: max(4, anchor.X+anchor.Width-width), Y: topBarHeight, Width: width, Height: 214}
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.uiSize(14)
	options := components.DropdownMenuOptions{Layer: 9, DismissID: fileMenuBackdropID, Viewport: viewport, Scroll: &state.fileMenuScroll, RowHeight: 26}
	if state.pendingCompositionFocus().IsZero() {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.fileMenuOpen = false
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
		{topExportRichHTMLID, state.local("复制为富文本 HTML", "Copy as Rich HTML"), icons.Copy, state.copyActiveAsRichHTML},
	} {
		menu.AddItem(components.DropdownMenuItem{ID: item.id, Label: item.label, Icon: item.icon})
		if canvas.Clicked(item.id) {
			state.fileMenuOpen = false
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
		state.fileMenuOpen = false
		state.openSettingsSection(settingsWriting)
	}
}

func (state *model) paintFileMenu(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	theme, _ := state.look()
	theme.Metrics.FontSizeM = state.uiSize(14)
	local := state.local
	anchor := state.fileMenuAnchor
	box := ui.Rect{X: max(4, anchor.X+anchor.Width/2-36), Y: topBarHeight + 4, Width: 248, Height: min(viewport.Height-topBarHeight-12, 646)}
	compositionFocus := state.pendingCompositionFocus()
	options := components.DropdownMenuOptions{Layer: 9, DismissID: fileMenuBackdropID, Viewport: viewport, Scroll: &state.fileMenuScroll, RowHeight: 23}
	if compositionFocus == (gfx.ID{}) {
		options.Scope = fileMenuScope
	}
	menu := components.BeginDropdownMenu(canvas, theme, box, options)
	defer menu.End()
	if canvas.Clicked(fileMenuBackdropID) {
		state.fileMenuOpen = false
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
		{newRichHTMLID, local("新建富文本", "New rich text"), icons.FileType2, "", state.newRichHTML},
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
			state.fileMenuOpen = false
			item.action()
		}
		switch id {
		case newRichHTMLID, menuCheckUpdatesID, saveAsID, menuExportDOCXID, menuFocusModeID:
			menu.AddSeparator()
		}
	}
	if compositionFocus != (gfx.ID{}) {
		canvas.RequestFocus(compositionFocus)
		if !state.fileMenuOpen && state.focusRequest == compositionFocus {
			state.focusRequest = gfx.ID{}
		}
		return
	}
	canvas.PushFocusScope(fileMenuScope)
	canvas.SetInitialFocus(openFolderID)
	canvas.PopFocusScope()
}

func (state *model) paintSidebar(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	if state.workspaceSearch.open {
		state.paintWorkspaceSearch(canvas, theme, palette, bounds)
		return
	}
	local := state.local
	state.workspaceSearch.rect = ui.Rect{}
	state.workspaceSearch.resultsRect = ui.Rect{}
	canvas.Fill(bounds, palette.sidebar)
	canvas.Fill(ui.Rect{X: bounds.Width - 1, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)

	// Full-height sidebar topbar (macOS traffic lights sit naturally in leading area)
	iconButton(canvas, sidebarToggleID, icons.PanelLeft, "", state.keybindingHint(local("收起侧边栏", "Hide sidebar"), keybindings.ViewSidebar), ui.Rect{X: bounds.Width - 36, Y: (topBarHeight - 26) / 2, Width: 26, Height: 26}, true, false, palette, func() { state.sidebar = false })

	const footerHeight = float32(40)
	footerTop := bounds.Y + bounds.Height - footerHeight

	if state.session.Root == "" {
		iconButton(canvas, workspaceOpenID, icons.Search, "", local("工作区全文搜索", "Search workspace content"), ui.Rect{X: bounds.Width - 66, Y: (topBarHeight - 26) / 2, Width: 26, Height: 26}, false, false, palette, state.openWorkspaceSearch)
		state.treeNameRect = ui.Rect{}
		emptyTop := float32(topBarHeight + 8)
		query := state.search.String()
		if canvas.Focused() == searchID || state.focusRequest == searchID || query != "" {
			searchBounds := ui.Rect{X: 10, Y: topBarHeight + 6, Width: max(40, bounds.Width-20), Height: 28}
			searchTheme := theme
			searchTheme.Metrics.FontSizeM = palette.textSize(12)
			components.PaintInput(canvas, searchTheme, searchBounds, components.InputSnapshot{
				ID: searchID, Label: local("筛选文件名", "Filter files"), Value: query, Placeholder: local("筛选文件…", "Filter files…"), Focused: canvas.Focused() == searchID,
				PlatformEditing: canvas.Focused() == searchID && query != "", ShowCaret: canvas.Focused() == searchID && query == "",
			})
			emptyTop = searchBounds.Y + searchBounds.Height + 8
		}
		state.treeRect = ui.Rect{X: 8, Y: emptyTop, Width: bounds.Width - 16, Height: max(0, footerTop-emptyTop-8)}
		state.paintEmptySidebar(canvas, palette, state.treeRect)
		state.visible = nil
		state.paintSidebarFooter(canvas, palette, ui.Rect{X: 0, Y: footerTop, Width: bounds.Width - 1, Height: footerHeight})
		return
	}

	// Workspace header row: Folder name + compact New File / New Folder / Refresh
	headerY := float32(topBarHeight + 6)
	root := filepath.Base(state.session.Root)
	rootBounds := ui.Rect{X: 14, Y: headerY, Width: max(20, bounds.Width-104), Height: 26}
	canvas.Label(ellipsizeWeight(canvas, root, rootBounds.Width, palette.textSize(12.5), gfx.WeightSemibold), rootBounds, gfx.TextStyle{Size: palette.textSize(12.5), Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.HitWithOptions(rootSelectID, rootBounds, root, gfx.HitOptions{Role: gfx.RoleButton, Hint: local("选择工作区根目录", "Select workspace root")})
	if canvas.Clicked(rootSelectID) {
		state.treeSelection = ""
	}
	iconButton(canvas, fileNewID, icons.FilePlus2, "", local("新建 Markdown 文件", "New Markdown file"), ui.Rect{X: bounds.Width - 88, Y: headerY, Width: 24, Height: 24}, false, false, palette, func() { state.beginFileAction(fileActionCreateFile) })
	iconButton(canvas, folderNewID, icons.FolderPlus, "", local("新建文件夹", "New folder"), ui.Rect{X: bounds.Width - 62, Y: headerY, Width: 24, Height: 24}, false, false, palette, func() { state.beginFileAction(fileActionCreateFolder) })
	iconButton(canvas, refreshID, icons.RefreshCw, "", local("刷新工作区", "Refresh workspace"), ui.Rect{X: bounds.Width - 36, Y: headerY, Width: 24, Height: 24}, false, false, palette, state.refresh)

	// Unified search bar: Filename filter input + trailing [全文] switch
	searchY := headerY + 32
	const fullSearchW = float32(38)
	query := state.search.String()
	searchBounds := ui.Rect{X: 10, Y: searchY, Width: max(40, bounds.Width-20-fullSearchW-4), Height: 28}
	searchTheme := theme
	searchTheme.Metrics.FontSizeM = palette.textSize(12)
	components.PaintInput(canvas, searchTheme, searchBounds, components.InputSnapshot{
		ID: searchID, Label: local("筛选文件名", "Filter files"), Value: query, Placeholder: local("筛选文件…", "Filter files…"), Focused: canvas.Focused() == searchID,
		PlatformEditing: canvas.Focused() == searchID && query != "", ShowCaret: canvas.Focused() == searchID && query == "",
	})
	paintStyledButton(canvas, workspaceOpenID, local("全文", "All"), local("工作区全文搜索", "Search workspace content"), gfx.Icon{}, ui.Rect{X: searchBounds.X + searchBounds.Width + 4, Y: searchY, Width: fullSearchW, Height: 28}, btnSecondary, false, false, palette, state.openWorkspaceSearch)

	treeTop := state.paintTreeInlineInput(canvas, theme, palette, bounds.Width, searchY+34)
	state.treeRect = ui.Rect{X: 6, Y: treeTop, Width: bounds.Width - 12, Height: max(0, footerTop-treeTop-6)}
	state.visible = state.visibleNodes(query)
	rowH := palette.scaled(29)
	state.treeScroll = min(state.treeScroll, max(0, float32(len(state.visible))*rowH-state.treeRect.Height))

	// Determine which single row (if any) displays inline rename/trash hover actions without ID collision
	hovered := canvas.Hovered()
	hoveredPath := ""
	if idx, ok := hovered.In(folderRows); ok {
		folderSeen := 0
		for _, n := range state.visible {
			if n.Dir {
				if folderSeen == idx || folderSeen+100000 == idx {
					hoveredPath = n.Path
					break
				}
				folderSeen++
			}
		}
	} else if idx, ok := hovered.In(fileRows); ok {
		fileSeen := 0
		for _, n := range state.visible {
			if !n.Dir {
				if fileSeen == idx {
					hoveredPath = n.Path
					break
				}
				fileSeen++
			}
		}
	} else if hovered == treeRenameID || hovered == treeTrashID {
		hoveredPath = state.treeActionNode
	}
	actionPath := hoveredPath
	if actionPath == "" {
		actionPath = state.selectedTreeNode()
	}
	state.treeActionNode = actionPath

	canvas.Clip(state.treeRect)
	tree := components.BeginTree(canvas, theme, ui.Rect{
		X: state.treeRect.X, Y: state.treeRect.Y - state.treeScroll,
		Width: state.treeRect.Width, Height: max(state.treeRect.Height, float32(len(state.visible))*rowH),
	}).RowHeight(rowH).Indent(13)
	fileIndex, folderIndex := 0, 0
	textSize := palette.textSize(12.5)
	for _, node := range state.visible {
		showActions := node.Path != "" && node.Path == actionPath
		rightReserve := float32(8)
		if showActions {
			rightReserve = 52
		}
		if node.Dir {
			index := folderIndex
			folderIndex++
			selected := state.treeSelection == node.Path
			expanded := !state.collapsed[node.Path]
			row := tree.Item(components.TreeItem{
				ID: folderRows.At(index), DisclosureID: folderRows.At(index + 100000), Label: node.Name,
				Depth: uint8(max(node.Depth-1, 0)), Branch: true, Expanded: expanded, Selected: selected,
			})
			icon := icons.Folder
			if expanded {
				icon = icons.FolderOpen
			}
			iconColor := palette.muted
			textColor := palette.ink
			if selected {
				iconColor = palette.accent
			}
			canvas.DrawIcon(icon, ui.Rect{X: row.Content.X + 2, Y: row.Content.Y + (row.Content.Height-14)/2, Width: 14, Height: 14}, iconColor)
			labelRect := ui.Rect{X: row.Content.X + 21, Y: row.Content.Y, Width: max(0, row.Content.Width-21-rightReserve), Height: row.Content.Height}
			canvas.Label(ellipsizeWeight(canvas, node.Name, labelRect.Width, textSize, gfx.WeightMedium), labelRect, gfx.TextStyle{Size: textSize, Weight: gfx.WeightMedium, Color: textColor})
			if showActions {
				state.paintTreeRowActions(canvas, palette, ui.Rect{X: state.treeRect.X, Y: row.Content.Y, Width: state.treeRect.Width, Height: row.Content.Height}, node.Path)
			}
			if canvas.Clicked(folderRows.At(index)) || canvas.Clicked(folderRows.At(index+100000)) {
				state.treeSelection = node.Path
				state.collapsed[node.Path] = !state.collapsed[node.Path]
			}
			continue
		}
		index := fileIndex
		fileIndex++
		isCurrent := state.session.Current() != nil && state.session.Current().Path == node.Path
		selected := isCurrent || state.treeSelection == node.Path
		row := tree.Item(components.TreeItem{ID: fileRows.At(index), Label: node.Name, Depth: uint8(node.Depth), Selected: selected})
		icon := icons.FileText
		if workspace.KindOf(node.Path) == workspace.CodeKind {
			icon = icons.FileCode2
		}
		iconColor, textColor, weight := palette.muted, palette.ink, float32(gfx.WeightRegular)
		if isCurrent {
			iconColor, textColor, weight = palette.accent, palette.accent, gfx.WeightMedium
		}
		canvas.DrawIcon(icon, ui.Rect{X: row.Content.X + 4, Y: row.Content.Y + (row.Content.Height-14)/2, Width: 14, Height: 14}, iconColor)
		labelRect := ui.Rect{X: row.Content.X + 23, Y: row.Content.Y, Width: max(0, row.Content.Width-23-rightReserve), Height: row.Content.Height}
		canvas.Label(ellipsizeWeight(canvas, node.Name, labelRect.Width, textSize, weight), labelRect, gfx.TextStyle{Size: textSize, Weight: weight, Color: textColor})
		if showActions {
			state.paintTreeRowActions(canvas, palette, ui.Rect{X: state.treeRect.X, Y: row.Content.Y, Width: state.treeRect.Width, Height: row.Content.Height}, node.Path)
		}
		if canvas.Clicked(fileRows.At(index)) {
			state.treeSelection = node.Path
			state.openFile(node.Path)
		}
	}
	canvas.Unclip()
	state.paintSidebarFooter(canvas, palette, ui.Rect{X: 0, Y: footerTop, Width: bounds.Width - 1, Height: footerHeight})
}

func (state *model) paintSidebarFooter(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	local := state.local
	canvas.Fill(ui.Rect{X: bounds.X + 10, Y: bounds.Y, Width: max(0, bounds.Width-20), Height: 1}, palette.border)
	half := (bounds.Width - 20) / 2
	btnY := bounds.Y + (bounds.Height-26)/2
	paintStyledButton(canvas, sidebarRecentID, local("最近", "Recent"), local("最近打开", "Open recent"), icons.History, ui.Rect{X: bounds.X + 8, Y: btnY, Width: half - 2, Height: 26}, btnGhost, state.recentOpen, false, palette, state.openRecentPanel)
	paintStyledButton(canvas, sidebarMediaID, local("图片", "Media"), local("图片资源管理", "Manage workspace images"), icons.Image, ui.Rect{X: bounds.X + 12 + half, Y: btnY, Width: half - 2, Height: 26}, btnGhost, state.mediaManager.open, false, palette, state.openMediaManager)
}

var emptySidebarOpenID = controlTree.ID(page, "empty-sidebar-open-folder")

func (state *model) paintEmptySidebar(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	local := state.local
	center := bounds.X + bounds.Width/2
	recents := state.recents.Workspaces
	if len(recents) > 3 {
		recents = recents[:3]
	}
	blockH := float32(158)
	if len(recents) > 0 {
		blockH += float32(34 + len(recents)*28)
	}
	top := bounds.Y + max(20, (bounds.Height-blockH)*0.38)

	badge := ui.Rect{X: center - 22, Y: top, Width: 44, Height: 44}
	canvas.Rounded(badge, radiusLG, palette.selected)
	canvas.DrawIcon(icons.FolderOpen, ui.Rect{X: center - 11, Y: top + 11, Width: 22, Height: 22}, palette.accent)

	title, subtitle := local("未打开工作区", "No workspace open"), local("打开文件夹整理笔记与文档", "Open a folder to organize notes")
	if current := state.session.Current(); current != nil && current.Path != "" {
		title, subtitle = local("独立文档", "Standalone file"), local("尚未关联本地工作区", "Not linked to a workspace")
	}
	titleSize := palette.textSize(13.5)
	subSize := palette.textSize(11.5)
	canvas.LabelCenter(ellipsizeWeight(canvas, title, bounds.Width-12, titleSize, gfx.WeightSemibold), ui.Rect{X: bounds.X + 6, Y: top + 52, Width: bounds.Width - 12, Height: 22}, gfx.TextStyle{Size: titleSize, Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.LabelCenter(ellipsize(canvas, subtitle, bounds.Width-12, subSize), ui.Rect{X: bounds.X + 6, Y: top + 74, Width: bounds.Width - 12, Height: 20}, gfx.TextStyle{Size: subSize, Color: palette.muted})

	label := local("打开文件夹", "Open Folder")
	btnW := min(bounds.Width-24, max(124, canvas.TextWidthWeight(label, palette.textSize(12), gfx.WeightSemibold)+36))
	openRect := ui.Rect{X: center - btnW/2, Y: top + 104, Width: btnW, Height: 32}
	paintStyledButton(canvas, emptySidebarOpenID, label, label, icons.FolderOpen, openRect, btnPrimary, false, false, palette, func() {
		canvas.AfterPaint(state.openFolder)
	})

	curY := openRect.Y + openRect.Height + 10
	if len(recents) > 0 {
		canvas.Fill(ui.Rect{X: bounds.X + 12, Y: curY + 4, Width: bounds.Width - 24, Height: 1}, palette.border)
		curY += 14
		canvas.Label(local("最近工作区", "Recent Workspaces"), ui.Rect{X: bounds.X + 12, Y: curY, Width: bounds.Width - 24, Height: 18}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.muted})
		curY += 20
		for i, wsPath := range recents {
			row := ui.Rect{X: bounds.X + 6, Y: curY, Width: bounds.Width - 12, Height: 26}
			id := emptyRecentRows.At(i)
			if canvas.Hovered() == id {
				canvas.Rounded(row, radiusSM, palette.hover)
			}
			canvas.DrawIcon(icons.Folder, ui.Rect{X: row.X + 8, Y: row.Y + 6, Width: 14, Height: 14}, palette.muted)
			canvas.Label(ellipsize(canvas, filepath.Base(wsPath), row.Width-30, palette.textSize(12)), ui.Rect{X: row.X + 27, Y: row.Y, Width: row.Width - 32, Height: row.Height}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
			canvas.HitWithOptions(id, row, filepath.Base(wsPath), gfx.HitOptions{Role: gfx.RoleButton, Hint: wsPath})
			if canvas.Clicked(id) {
				target := wsPath
				canvas.AfterPaint(func() { state.openRecentWorkspace(target) })
			}
			curY += 28
		}
	} else {
		newLabel := local("新建空白文档", "New Document")
		newRect := ui.Rect{X: center - btnW/2, Y: curY, Width: btnW, Height: 28}
		paintStyledButton(canvas, emptyNewDocID, newLabel, newLabel, icons.FilePlus2, newRect, btnGhost, false, false, palette, state.newDocumentFromControl)
		curY += 32
	}
	guideLabel := local("欢迎指南", "Welcome Guide")
	guideRect := ui.Rect{X: center - btnW/2, Y: curY + 4, Width: btnW, Height: 28}
	paintStyledButton(canvas, emptyWelcomeID, guideLabel, guideLabel, icons.Info, guideRect, btnGhost, false, false, palette, state.openWelcomeGuide)
}

func (state *model) visibleNodes(query string) []workspace.Node {
	query = strings.ToLower(strings.TrimSpace(query))
	var shown []workspace.Node
	if query != "" {
		ancestors := make(map[string]bool)
		for _, node := range state.session.Nodes {
			if node.Dir || !strings.Contains(strings.ToLower(node.Name), query) {
				continue
			}
			for dir := filepath.Dir(node.Path); dir != state.session.Root && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
				ancestors[dir] = true
			}
		}
		for _, node := range state.session.Nodes {
			if node.Dir && ancestors[node.Path] || !node.Dir && strings.Contains(strings.ToLower(node.Name), query) {
				shown = append(shown, node)
			}
		}
		return shown
	}
	collapsedDepth := 0
	for _, node := range state.session.Nodes {
		if collapsedDepth != 0 {
			if node.Depth > collapsedDepth {
				continue
			}
			collapsedDepth = 0
		}
		shown = append(shown, node)
		if node.Dir && state.collapsed[node.Path] {
			collapsedDepth = node.Depth
		}
	}
	return shown
}

func (state *model) paintTabs(canvas *gfx.Canvas, palette colors, main ui.Rect) {
	changeDocument := func(action func()) {
		if !state.prepareDocumentNavigation() {
			return
		}
		action()
		state.resetDocumentView()
	}
	bar := ui.Rect{X: main.X, Y: main.Y, Width: main.Width, Height: tabBarHeight}
	canvas.Fill(bar, palette.bar)
	canvas.Fill(ui.Rect{X: bar.X, Y: bar.Y + bar.Height - 1, Width: bar.Width, Height: 1}, palette.border)
	canvas.Clip(bar)
	tabsWidth := bar.Width
	if state.mode == readMode && state.session.Current() != nil && state.session.Current().Kind == workspace.MarkdownKind {
		reserve := min(float32(320), bar.Width*0.45)
		tabsWidth -= reserve
		info := state.statisticsLabel()
		if state.message != "" {
			info = state.message + "  ·  " + info
		}
		bounds := ui.Rect{X: bar.X + tabsWidth + 4, Y: bar.Y + 5, Width: reserve - 12, Height: 22}
		canvas.Rounded(bounds, 5, palette.sidebar)
		canvas.Label(ellipsize(canvas, info, bounds.Width-16, 11), bounds.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11, Color: palette.muted})
	}
	const newTabWidth = 28
	available := tabsWidth - 12 - newTabWidth
	capacity := max(1, int(available/108))
	if len(state.session.Tabs) > capacity {
		available -= 58
		capacity = max(1, int(available/136))
		state.tabStart = min(max(state.tabStart, 0), max(0, len(state.session.Tabs)-capacity))
		if state.session.Active < state.tabStart {
			state.tabStart = state.session.Active
		} else if state.session.Active >= state.tabStart+capacity {
			state.tabStart = state.session.Active - capacity + 1
		}
		labeledButton(canvas, tabPreviousID, "‹", "上一标签页", ui.Rect{X: bar.X + tabsWidth - 57, Y: bar.Y + 4, Width: 25, Height: 25}, false, palette, func() {
			changeDocument(func() { state.session.Active = max(0, state.session.Active-1) })
		})
		labeledButton(canvas, tabNextID, "›", "下一标签页", ui.Rect{X: bar.X + tabsWidth - 30, Y: bar.Y + 4, Width: 25, Height: 25}, false, palette, func() {
			changeDocument(func() { state.session.Active = min(len(state.session.Tabs)-1, state.session.Active+1) })
		})
	} else {
		state.tabStart = 0
	}
	visibleEnd := min(len(state.session.Tabs), state.tabStart+capacity)
	width := min(float32(184), available/float32(max(1, visibleEnd-state.tabStart)))
	activeBg := palette.background
	if state.mode == renderedMode || state.mode == readMode {
		activeBg = state.markdownAppearance(palette).palette.background
	}
	for index := state.tabStart; index < visibleEnd && index < len(state.session.Tabs); index++ {
		document := state.session.Tabs[index]
		x := bar.X + 8 + float32(index-state.tabStart)*width
		isActive := index == state.session.Active
		tab := ui.Rect{X: x, Y: bar.Y + 4, Width: width - 4, Height: bar.Height - 4}
		tabHovered := canvas.Hovered() == tabRows.At(index) || canvas.Hovered() == tabClose.At(index)
		if isActive {
			// Seamless paper-merged active tab without harsh cobalt top stripe
			tabBox := ui.Rect{X: tab.X, Y: tab.Y, Width: tab.Width, Height: tab.Height + 6}
			canvas.RoundedBorder(tabBox, radiusMD, 1, palette.border, activeBg)
			canvas.Fill(ui.Rect{X: tab.X + 1, Y: bar.Y + bar.Height - 1, Width: max(0, tab.Width-2), Height: 2}, activeBg)
		} else {
			if tabHovered {
				canvas.Rounded(ui.Rect{X: tab.X, Y: tab.Y + 1, Width: tab.Width, Height: tab.Height - 5}, radiusSM, palette.hover)
			}
			if index+1 < visibleEnd && index+1 != state.session.Active {
				canvas.Fill(ui.Rect{X: tab.X + tab.Width + 1, Y: bar.Y + 10, Width: 1, Height: 14}, palette.border)
			}
		}
		caption := document.Title
		if state.preferences.ShowTabNumbers && index < 9 {
			caption = strconv.Itoa(index+1) + ". " + caption
		}
		textSize := state.uiSize(12)
		textColor, textWeight := palette.inkSecondary, float32(gfx.WeightRegular)
		if isActive {
			textColor, textWeight = palette.ink, gfx.WeightMedium
		}
		canvas.Label(ellipsizeWeight(canvas, caption, tab.Width-38, textSize, textWeight), ui.Rect{X: tab.X + 11, Y: tab.Y, Width: max(0, tab.Width-36), Height: tab.Height - 1}, gfx.TextStyle{Size: textSize, Weight: textWeight, Color: textColor})
		canvas.HitWithOptions(tabRows.At(index), ui.Rect{X: tab.X, Y: tab.Y, Width: max(0, tab.Width-24), Height: tab.Height}, caption, gfx.HitOptions{Role: gfx.RoleTab, Selected: isActive})
		if canvas.Clicked(tabRows.At(index)) {
			changeDocument(func() { state.session.Active = index })
		}
		closeRect := ui.Rect{X: tab.X + tab.Width - 23, Y: tab.Y + (tab.Height-20)/2 - 1, Width: 19, Height: 19}
		closeID := tabClose.At(index)
		showClose := tabHovered || (isActive && !document.Dirty())
		if document.Dirty() && !tabHovered {
			canvas.Rounded(ui.Rect{X: closeRect.X + 6.5, Y: closeRect.Y + 6.5, Width: 6, Height: 6}, 3, palette.warning)
		} else if showClose {
			if canvas.Hovered() == closeID {
				canvas.Rounded(closeRect, radiusSM, palette.hover)
			}
			closeInk := palette.muted
			if canvas.Hovered() == closeID {
				closeInk = palette.ink
			}
			canvas.DrawIcon(icons.X, closeRect.Inset(gfx.All(3.5)), closeInk)
		}
		canvas.HitWithOptions(closeID, closeRect, state.local("关闭 ", "Close ")+document.Title, gfx.HitOptions{Role: gfx.RoleButton, Hint: state.local("关闭 ", "Close ") + document.Title})
		if canvas.Clicked(closeID) {
			changeDocument(func() { state.session.RequestClose(index) })
		}
	}
	newTab := ui.Rect{X: bar.X + 10 + float32(visibleEnd-state.tabStart)*width, Y: bar.Y + 4, Width: 26, Height: 26}
	iconButton(canvas, newFileID, icons.Plus, "", state.keybindingHint(state.local("新建文档", "New document"), keybindings.FileNew), newTab, false, false, palette, state.newDocumentFromControl)
	canvas.Unclip()
}

func (state *model) paintDocument(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	if !state.readingSelection.Empty() && !state.readingSelectionValid() {
		state.readingSelection.Clear()
		state.readingDragging = false
	}
	state.sourceRect, state.previewRect = ui.Rect{}, ui.Rect{}
	state.previewLinkHits = state.previewLinkHits[:0]
	state.rich.rect = ui.Rect{}
	if state.mode != renderedMode {
		if state.selection.active || state.rich.active {
			state.deactivateRenderedView(state.session.Current())
		}
		state.headingMenuOpen = false
	}
	current := state.session.Current()
	if state.mode == editMode || current == nil || current.Kind != workspace.MarkdownKind {
		state.preview.layoutKey = previewLayoutKey{}
		state.preview.prevStyleKey = previewStyleKey{}
	}
	if current == nil || bounds.Width < 1 || bounds.Height < 1 {
		return
	}
	if current.ReadOnly() {
		top := float32(12)
		if state.findOpen {
			top = 96
		}
		state.paintSource(canvas, theme, palette, ui.Rect{X: bounds.X + 14, Y: bounds.Y + top, Width: bounds.Width - 28, Height: bounds.Height - top - 12})
		return
	}
	if current.Kind == workspace.RichHTMLKind {
		if state.mode == readMode && state.preferences.ReadingTheme == "soft" {
			palette = state.readingPalette(palette)
			canvas.Fill(bounds, palette.background)
		}
		state.paintRichHTML(canvas, theme, palette, bounds)
		return
	}
	if current.Kind == workspace.CodeKind || current.Kind == workspace.PlainKind {
		width := min(float32(1050), max(0, bounds.Width-36))
		x := bounds.X + (bounds.Width-width)/2
		topInset := float32(16)
		if state.findOpen {
			topInset = 96
		}
		state.paintSource(canvas, theme, palette, ui.Rect{X: x, Y: bounds.Y + topInset, Width: width, Height: bounds.Height - topInset - 14})
		return
	}
	if state.mode == splitMode {
		if bounds.Width >= 640 {
			half := bounds.Width / 2
			canvas.Fill(ui.Rect{X: bounds.X + half, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
			state.paintSource(canvas, theme, palette, ui.Rect{X: bounds.X + 18, Y: bounds.Y + 40, Width: half - 36, Height: bounds.Height - 55})
			state.paintPreview(canvas, theme, palette, ui.Rect{X: bounds.X + half + 1, Y: bounds.Y, Width: half - 1, Height: bounds.Height})
			return
		}
		half := bounds.Height / 2
		canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + half, Width: bounds.Width, Height: 1}, palette.border)
		state.paintSource(canvas, theme, palette, ui.Rect{X: bounds.X + 18, Y: bounds.Y + 20, Width: bounds.Width - 36, Height: half - 30})
		state.paintPreview(canvas, theme, palette, ui.Rect{X: bounds.X, Y: bounds.Y + half + 1, Width: bounds.Width, Height: bounds.Height - half - 1})
		return
	}
	if state.mode == readMode {
		state.paintPreview(canvas, theme, palette, bounds)
		return
	}
	if state.mode == renderedMode {
		state.paintRendered(canvas, theme, palette, bounds)
		return
	}
	x, width := centeredEditorColumn(bounds, 872, 26)
	switch state.preferences.EditorWidth {
	case "wide":
		x, width = centeredEditorColumn(bounds, 1112, 26)
	case "full":
		x, width = centeredEditorColumn(bounds, bounds.Width, 32)
	}
	topInset := float32(45)
	if state.findOpen {
		topInset = 96
	}
	state.paintSource(canvas, theme, palette, ui.Rect{X: x, Y: bounds.Y + topInset, Width: width, Height: bounds.Height - (topInset + 24)})
}

func (state *model) paintSource(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	if bounds.Width < 40 || bounds.Height < 64 {
		return
	}
	state.sourceRect = bounds
	sourceTheme := theme
	sourceTheme.Border = palette.background
	sourceTheme.Ring = palette.background
	sourceTheme.Input = ui.Color{}
	sourceTheme.Metrics.FontSizeM = state.sourceSize()
	current := state.session.Current()
	value := current.Text()
	focused := canvas.Focused() == sourceID
	selection := current.Editor.Selection()
	byteAt := func(offset int) int { return byteOffsetOfRune(value, offset) }
	if current.Kind == workspace.MarkdownKind && !current.ReadOnly() && !current.Composing() {
		state.stats.updateSummary(value)
		byteAt = state.stats.byteAt
	}
	label := "Markdown 源码编辑器"
	switch current.Kind {
	case workspace.RichHTMLKind:
		label = "HTML 原文编辑器"
	case workspace.CodeKind:
		label = "代码编辑器"
	case workspace.PlainKind:
		label = "纯文本编辑器"
	}
	snapshot := components.CodeEditorSnapshot{
		ID: sourceID, Label: label, Value: value,
		ScrollbarID: sourceScrollbarID,
		Placeholder: "开始写作…", Focused: focused, ShowCaret: focused,
		SelectionStart: byteAt(selection.Start),
		SelectionEnd:   byteAt(selection.End),
		Caret:          byteAt(current.Editor.Caret()),
	}
	if current.ReadOnly() {
		snapshot.Label = largePreviewText
		snapshot.ReadOnly = true
		snapshot.ShowCaret = false
		snapshot.Wrap = true
		snapshot.FontSize = state.sourceSize()
		state.source.Paint(canvas, sourceTheme, bounds, snapshot)
		return
	}
	if marked, composing := current.Editor.Composition(); composing {
		snapshot.CompositionStart = byteOffsetOfRune(value, marked.Start)
		snapshot.CompositionEnd = byteOffsetOfRune(value, marked.End)
	}
	canvas.Clip(bounds.Inset(gfx.All(4)))
	snapshot.FontSize, snapshot.Wrap, snapshot.Language = state.sourceSize(), true, "markdown"
	if current.Kind == workspace.RichHTMLKind {
		snapshot.Language, snapshot.LineNumbers = "html", true
	} else if current.Kind == workspace.CodeKind {
		snapshot.HorizontalScrollbarID = sourceHorizontalScrollbarID
		language := codeLanguage(current.Path)
		if language == "" {
			language = codeLanguage(current.Title)
		}
		state.codeHighlight.Prepare(current.ID, value, language, palette, state.dark)
		snapshot.Language, snapshot.LineNumbers, snapshot.CurrentLine, snapshot.MatchBrackets, snapshot.Wrap = language, true, true, true, false
		if len(state.codeHighlight.lines) > 0 {
			snapshot.HighlightLine = func(_ string, lineIndex int, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return state.codeHighlight.Runs(lineIndex, line, runs)
			}
		}
	} else if current.Kind == workspace.PlainKind {
		snapshot.Language = ""
	} else if current.Kind == workspace.MarkdownKind {
		if state.preferences.FocusMode && !current.Composing() {
			first, last := state.sourceFocusLines(snapshot.Caret)
			snapshot.HighlightLine = func(_ string, index int, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return state.sourceFocusRuns(line, palette, runs, index < first || index > last)
			}
		} else {
			snapshot.Highlight = func(_ string, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return markdownSourceRuns(line, palette, runs)
			}
		}
	}
	composingConfirmation := state.confirmationCompositionFocus() == sourceID
	if composingConfirmation {
		canvas.PushFocusScope(confirmScope)
	}
	frame := bounds
	if current.Kind == workspace.MarkdownKind && state.preferences.TypewriterMode {
		frame.Y += state.sourceShift
	}
	state.source.Paint(canvas, sourceTheme, frame, snapshot)
	if maxScroll := state.source.MaxScrollY(); maxScroll > 0 {
		height := max(0, bounds.Height-16)
		if !snapshot.HorizontalScrollbarID.IsZero() {
			height = max(0, height-12)
		}
		track := ui.Rect{X: frame.X + frame.Width - 13, Y: frame.Y + 8, Width: 10, Height: height}
		geometry := components.BeginScrollArea(nil, sourceTheme, track, ui.Size{Width: 10, Height: height + maxScroll}).Offset(0, state.source.ScrollY()).Geometry()
		thumb := palette.muted
		thumb.Alpha *= 0.65
		canvas.Rounded(geometry.VerticalThumb, 5, thumb)
	}
	if current.Kind == workspace.MarkdownKind && !state.paintSourceAnchor(canvas, snapshot.Caret) && focused && state.preferences.TypewriterMode {
		key := writingCaret{document: current.ID, mode: state.mode, offset: snapshot.Caret, viewport: bounds, source: value}
		if caret, ok := state.source.CaretBounds(); ok {
			previous := state.sourceWritingScroll()
			target := previous + caret.Y + caret.Height/2 - (bounds.Y + bounds.Height/2)
			state.setSourceWritingScroll(state.followWritingCaret(canvas, key, previous, target))
			if previous != state.sourceWritingScroll() {
				canvas.RequestFrame()
			}
		}
	}
	if composingConfirmation {
		canvas.PopFocusScope()
	}
	canvas.Unclip()
}

func (state *model) paintPreview(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) (string, []markdownedit.Block) {
	state.previewRect = bounds
	appearance := state.markdownAppearance(palette)
	state.preview.appearance = appearance
	palette = appearance.palette
	canvas.Fill(bounds, palette.background)
	current := state.session.Current()
	source := current.Text()
	readingSize := state.readingSize()
	bodyLineHeight := state.markdownBodyLineHeight(readingSize)
	x, width := state.markdownColumn(bounds)
	if source == "" && !(state.mode == renderedMode && state.rich.active && state.rich.virtual) {
		hint := state.local("开始写作，或键入 / 插入标题、表格与代码块…", "Start writing, or type / to insert blocks…")
		hintY := bounds.Y + previewTopInset
		if state.mode == renderedMode && state.formatBarRect.Height > 0 {
			hintY = bounds.Y + formatBodyInset
		}
		canvas.Label(ellipsize(canvas, hint, width, readingSize), ui.Rect{X: x, Y: hintY, Width: width, Height: max(28, bodyLineHeight)}, gfx.TextStyle{Size: readingSize, Color: palette.muted.WithAlpha(0.75)})
	}
	var activeTable *tableEditor
	if state.table.active && state.table.documentID == current.ID {
		activeTable = &state.table
	}
	composing := state.rich.input != nil && state.richComposing()
	editingInline := -1
	if state.mode == renderedMode && state.rich.active && state.rich.documentID == current.ID {
		editingInline = state.rich.index
	}
	cacheable := !composing && !state.virtualParagraphNeedsPlaceholder() && state.selection.anchorVirtual == nil
	formatted := state.mode == renderedMode && state.formatBarRect.Height > 0
	key := previewLayoutKey{
		documentID: current.ID, path: current.Path, source: source,
		width: width, size: readingSize, scale: canvas.PixelScale(), readingTheme: state.preferences.ReadingTheme, night: state.dark, mode: state.mode, editingInline: editingInline,
		lineSpacing: state.preferences.LineSpacing, editorWidth: state.preferences.EditorWidth, bodyFont: state.preferences.BodyFont, formatted: formatted,
	}
	if activeTable != nil {
		key.tableActive = true
		key.tableIndex = activeTable.renderedIndex
		key.tableRow = activeTable.row
		key.tableCol = activeTable.column
		if activeTable.input != nil {
			key.tableValue = activeTable.input.String()
		}
	}
	code := &state.codeBlock
	if state.mode == renderedMode && code.active && code.documentID == current.ID && code.input != nil && code.renderedIndex >= 0 {
		codeVal := code.input.String()
		wrap := !state.preferences.DisableCodeWrap
		lineNumbers := !state.preferences.HideCodeLineNumbers
		key.codeBlockActive, key.codeBlockIndex = true, code.renderedIndex
		key.codeBlockWrap, key.codeBlockLineNums = wrap, lineNumbers
		key.codeBlockLines = activeCodeBlockVisualLines(canvas, theme, codeVal, width, readingSize-1, wrap, lineNumbers)
	}
	if !cacheable || state.preview.layoutKey != key || state.markdownMediaBlocks == nil {
		if state.tryApplyLocalPreviewPatch(canvas, current, source, width, readingSize, bodyLineHeight, key) {
			state.preview.layoutKey = key
		} else {
			tProj := perfTraceStart()
			if state.markdownMediaBlocks == nil {
				state.preview.prevStyleKey = previewStyleKey{}
			}
			sourceBlocks := state.parseMarkdownProjectionWithBlocks(source)
			perfTracePhase("parseProjection", tProj, "")
			state.preview.documentID = current.ID
			state.preview.readingTheme = state.preferences.ReadingTheme
			state.preview.mode = state.mode
			state.preview.source = source
			state.preview.editingInline = editingInline
			state.preview.composingInline = composing
			tLinks := perfTraceStart()
			state.localLinks.update(source)
			state.localLinks.project(&state.parsed)
			perfTracePhase("localLinks", tLinks, "")
			state.preview.sourceBlocks = sourceBlocks
			normalizeRenderedTasks(&state.parsed, sourceBlocks)
			state.projectRenderedComposition()
			images := state.markdownPreviewImages(current)
			state.preview.night = state.dark
			state.preview.topOffset = 0
			if formatted {
				state.preview.topOffset = formatBodyInset - previewTopInset
			}
			tLayout := perfTraceStart()
			state.preview.Layout(canvas, components.MarkdownStyle{Size: readingSize, LineHeight: bodyLineHeight, MonoFace: markdownCodeFace, Highlight: markdownCodeRuns}, &state.parsed, width, images, state.markdownInlineBlocks, activeTable)
			perfTracePhase("previewLayout", tLayout, "")
			if state.mode == renderedMode {
				state.preview.mapping = renderedMapping(&state.parsed, sourceBlocks)
			}
			state.preview.taskMarkers = state.preview.taskMarkers[:0]
			renderedTasks(&state.parsed, sourceBlocks, func(index int, block markdownedit.Block) {
				state.preview.taskMarkers = append(state.preview.taskMarkers, previewTaskMarker{index: index, checked: block.Checked, label: "任务 " + renderedPlain(&state.parsed, index)})
			})
			if cacheable {
				state.preview.layoutKey = key
			}
		}
	}
	activeTableIdx, activeCodeIdx, activeRichIdx := -1, -1, -1
	if activeTable != nil {
		activeTableIdx = activeTable.renderedIndex
	}
	if state.mode == renderedMode && state.codeBlock.active && state.codeBlock.documentID == current.ID {
		activeCodeIdx = state.codeBlock.renderedIndex
	}
	if state.mode == renderedMode && state.rich.active && state.rich.documentID == current.ID {
		activeRichIdx = state.rich.index
	}
	state.preview.ensureVisibleLaidOut(canvas, state.previewScroll, bounds.Height, activeTableIdx, activeCodeIdx, activeRichIdx)
	sourceBlocks := state.preview.sourceBlocks
	if activeTable != nil && activeTable.renderedIndex < len(state.preview.blocks) && state.preview.blocks[activeTable.renderedIndex].kind == markdown.Table {
		layout := &state.preview.blocks[activeTable.renderedIndex]
		activeTable.columns = append(activeTable.columns[:0], layout.table.columns...)
		activeTable.layoutWidth = width
	}
	if key.codeBlockActive && key.codeBlockIndex < len(state.preview.blocks) {
		index := key.codeBlockIndex
		fontSize := state.readingSize() - 1
		_, cellHeight := canvas.MonoCellSize(fontSize, markdownCodeFace)
		lineHeight := max(cellHeight, float32(int(fontSize*1.5+0.5)))
		minimum := max(float32(64), float32(key.codeBlockLines)*lineHeight+26)
		layout := &state.preview.blocks[index]
		layout.editorHeight = minimum + codeHeaderHeight
		if technicalBlock(&state.parsed.Blocks[index], state.preview.displayMath[index]) {
			minimum = layout.editorHeight + 30
			if layout.vector.Width > 0 {
				minimum = layout.editorHeight + float32(layout.vector.Height)*layout.vectorScale + 16
			}
			state.preview.reserveBlockHeight(index, minimum)
		} else {
			state.preview.reserveBlockHeight(index, layout.editorHeight)
		}
	}
	if state.mode == renderedMode && state.rich.active && !state.virtualParagraphNeedsPlaceholder() && state.rich.documentID == current.ID && state.rich.index >= 0 && state.rich.index < len(state.preview.blocks) {
		index := state.rich.index
		block := &state.parsed.Blocks[index]
		textInset, size, weight := renderedTextGeometry(&state.parsed, index, ui.Rect{Width: width}, state.dark, readingSize)
		textInset -= state.revealedTaskInset(index, width, readingSize)
		lineHeight := bodyLineHeight
		if block.Kind == markdown.Heading {
			_, lineHeight = markdownHeadingGeometry(block.Level, state.dark, readingSize)
		}
		minimum := lineHeight
		if state.rich.markers != nil {
			minimum = state.rich.layoutMarkerView(canvas, width-textInset, size, lineHeight, weight)
		} else if !state.activeMixedSpan() {
			available := width - textInset
			if state.rich.block.IsCard() {
				available -= markdownCardInset
			}
			state.rich.wrapRows = canvas.WrapRows(state.rich.wrapRows[:0], state.rich.input.String(), size, weight, available)
			minimum = float32(max(1, len(state.rich.wrapRows))) * lineHeight
		}
		if state.rich.block.IsCard() {
			minimum += markdownCardHeader + markdownCardBottom
		}
		if state.preview.blocks[index].rule > 0 {
			minimum += 6
		}
		state.preview.reserveBlockHeight(index, minimum)
	}
	virtualIndex, virtualDepth := -1, 0
	textHeight := bodyLineHeight
	if state.mode == renderedMode && state.rich.active && state.virtualParagraphNeedsPlaceholder() {
		virtualWidth := width
		if state.rich.block.Kind == markdownedit.Quote {
			virtualWidth -= 14
		}
		state.rich.wrapRows = canvas.WrapRows(state.rich.wrapRows[:0], state.rich.input.String(), readingSize, gfx.WeightRegular, virtualWidth)
		textHeight = float32(max(1, len(state.rich.wrapRows))) * bodyLineHeight
		virtualIndex, virtualDepth = state.rich.index, state.virtualParagraphDepth()
	} else if state.mode == renderedMode && state.selection.active && state.selection.anchorVirtual != nil && state.selection.documentID == current.ID && state.selection.source == current.Text() {
		virtualIndex, virtualDepth = state.selection.anchorIndex, state.selection.anchorVirtual.depth
	}
	if virtualIndex >= 0 && virtualIndex <= len(state.preview.blocks) {
		state.preview.layoutKey = previewLayoutKey{}
		paragraphGap := markdownParagraphGap(state.dark, 0)
		gap := float32(virtualDepth)*(bodyLineHeight+paragraphGap) + textHeight + paragraphGap
		state.preview.shiftBlocks(virtualIndex, gap)
	}
	state.anchorInlineReveal(canvas, bounds)
	state.restoreTableLayoutAnchor(bounds, current)
	state.revealRenderedHistoryTarget(canvas, theme, bounds)
	minimum, maximum := state.previewLimits(bounds)
	state.previewScroll = max(minimum, min(state.previewScroll, maximum))
	state.preview.ensureVisibleLaidOut(canvas, state.previewScroll, bounds.Height)
	state.previewAnchor(canvas, bounds)
	markdownLook := components.MarkdownLookFor(theme)
	markdownLook.Text = palette.ink
	markdownLook.Muted = palette.muted
	markdownLook.Link = appearance.link
	if state.mode == renderedMode && state.selection.active || state.mode == readMode && !state.readingSelection.Empty() {
		markdownLook.Selection = palette.accent
		markdownLook.Selection.Alpha = 0.25
	}
	markdownLook.CodeFill = appearance.codeFill
	markdownLook.InlineCodeFill = appearance.inlineCodeBackground
	markdownLook.Line = palette.border
	appearance.applyCodeLook(&markdownLook, state.dark)
	paint := components.MarkdownPaint{
		Look: markdownLook, X: x, Y: bounds.Y + previewTopInset - state.previewScroll, Clip: bounds, Links: previewLinks,
	}
	state.preview.readingCanvas = canvas
	if state.mode == readMode {
		for index := state.preview.firstVisible(bounds.Y - paint.Y); index < len(state.preview.blocks); index++ {
			block := &state.preview.blocks[index]
			top := paint.Y + block.top
			if top >= bounds.Y+bounds.Height {
				break
			}
			if state.readingVisibleLength(index) == 0 || top+block.height < bounds.Y {
				continue
			}
			label := renderedPlain(&state.parsed, index)
			if block.card.label != "" {
				label = block.card.readingText()
			} else if block.kind == markdown.Table {
				label = block.table.readingText()
			} else if len(block.inline) > 0 {
				label = block.inlineText
			}
			canvas.HitWithOptions(readingRows.At(index), ui.Rect{X: x, Y: top, Width: width, Height: block.height}, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorText})
		}
	}
	firstHit := len(canvas.Hits())
	if state.mode == renderedMode && state.codeBlock.active && state.codeBlock.documentID == current.ID {
		state.preview.PaintExcept(canvas, paint, state.codeBlock.renderedIndex)
	} else if state.mode == renderedMode && state.rich.active && !state.virtualParagraphNeedsPlaceholder() {
		if state.rich.markers == nil && state.activeMixedSpan() {
			selection := state.rich.input.Selection()
			value := state.rich.input.String()
			state.preview.PaintSelected(canvas, paint, state.rich.index, base.TextRange{
				Anchor: byteOffsetOfRune(value, selection.Start), Focus: byteOffsetOfRune(value, selection.End),
			})
			if marked, composing := state.rich.input.Composition(); composing {
				start, end := byteOffsetOfRune(value, marked.Start), byteOffsetOfRune(value, marked.End)
				block := &state.parsed.Blocks[state.rich.index]
				level := 0
				if block.Kind == markdown.Heading {
					level = block.Level
				}
				color := appearance.headingColor(level, state.dark)
				if block.Quote > 0 {
					color = palette.muted
				}
				offset := 0
				for _, span := range state.parsed.Spans(block) {
					if start >= offset && end <= offset+len(span.Text) {
						if span.Link != "" {
							color = appearance.link
						}
						break
					}
					offset += len(span.Text)
				}
				state.preview.PaintMarked(canvas, paint, state.rich.index, base.TextRange{Anchor: start, Focus: end}, color)
			}
		} else {
			state.preview.PaintExcept(canvas, paint, state.rich.index)
		}
	} else if state.mode == renderedMode && state.table.active && canvas.Focused() == tableInputID && state.table.documentID == current.ID && state.table.renderedIndex < len(state.preview.blocks) {
		columns := len(state.preview.blocks[state.table.renderedIndex].table.columns)
		state.preview.PaintExceptTableCell(canvas, paint, state.table.renderedIndex, state.table.row*columns+state.table.column)
	} else if state.mode == renderedMode && state.selection.active {
		state.preview.PaintSelectionRange(canvas, paint, &state.selection)
	} else if state.mode == readMode && !state.readingSelection.Empty() {
		selection := state.readingHighlight()
		state.preview.PaintSelectionRange(canvas, paint, &selection)
	} else {
		state.preview.Paint(canvas, paint)
	}
	state.captureMarkdownLinkHits(canvas, firstHit)
	if state.preview.clickedImage >= 0 {
		state.openImageInspector(current, state.preview.clickedImage)
	}
	if state.preview.clickedInlineValid {
		state.openImageInspectorBitmap(current, state.preview.clickedInline)
	}
	if state.mode == readMode {
		canvas.Clip(paint.Clip)
		state.paintTaskMarkers(canvas, palette, paint.Clip, x, paint.Y)
		canvas.Unclip()
	}
	if state.mode != renderedMode {
		canvas.Clip(paint.Clip)
		state.paintCodeControls(canvas, theme, palette, paint.Clip, x, paint.Y, sourceBlocks)
		for index := state.preview.firstVisible(bounds.Y - paint.Y); index < len(state.preview.blocks); index++ {
			block := state.preview.blocks[index]
			top := paint.Y + block.top
			if top >= bounds.Y+bounds.Height {
				break
			}
			if block.vector.Width > 0 || block.mathFallback {
				canvas.HitWithOptions(technicalPreviewRows.At(index), ui.Rect{X: x, Y: top, Width: width, Height: block.height}, "编辑公式或图表源码", gfx.HitOptions{Role: gfx.RoleButton})
			}
		}
		canvas.Unclip()
	}
	return source, sourceBlocks
}

func codeDecimalDigits(value int) int {
	digits := 1
	for value >= 10 {
		value /= 10
		digits++
	}
	return digits
}

func activeCodeBlockVisualLines(canvas *gfx.Canvas, theme ui.Theme, value string, blockWidth, fontSize float32, wrap, lineNumbers bool) int {
	logical := strings.Count(value, "\n") + 1
	if !wrap {
		return logical
	}
	cellWidth, _ := canvas.MonoCellSize(fontSize, markdownCodeFace)
	if cellWidth <= 0 {
		return logical
	}
	editorWidth := max(0, blockWidth-14)
	inset := theme.Metrics.TextInsetX()
	var numberLane float32
	if lineNumbers {
		numberLane = float32(max(codeDecimalDigits(logical), 2)+2) * cellWidth
	}
	contentWidth := max(0, editorWidth-2*inset-numberLane)
	cols := max(1, int(contentWidth/cellWidth))
	visual := 0
	for line := range strings.SplitSeq(value, "\n") {
		cells := 0
		for _, r := range line {
			switch {
			case r == '\t':
				cells += 4 - (cells % 4)
			case r >= 0x1100 && (unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana) ||
				r >= 0x3000 && r <= 0x303f || r >= 0xff00 && r <= 0xffef || r >= 0x1f300):
				cells += 2
			default:
				cells++
			}
		}
		visual += max(1, (cells+cols-1)/cols)
	}
	return max(logical, visual)
}

func (state *model) paintStatus(canvas *gfx.Canvas, palette colors, size ui.Size, height float32) {
	bar := ui.Rect{Y: size.Height - height, Width: size.Width, Height: height}
	canvas.Fill(bar, palette.sidebar)
	canvas.Fill(ui.Rect{Y: bar.Y, Width: size.Width, Height: 1}, palette.border)
	current := state.session.Current()
	if current == nil {
		return
	}
	fontSize := state.uiSize(11.5)
	style := gfx.TextStyle{Size: fontSize, Color: palette.muted}
	local := state.local
	left, right := float32(14), size.Width-14
	row := func(x, width float32) ui.Rect { return ui.Rect{X: x, Y: bar.Y + 1, Width: width, Height: height - 2} }
	textWidth := func(label string) float32 { return canvas.TextWidth(label, fontSize) + 2 }
	labelRight := func(label string) {
		width := textWidth(label)
		right -= width
		canvas.Label(label, row(right, width), style)
	}
	separator := func() {
		right -= 8
		canvas.Fill(ui.Rect{X: right, Y: bar.Y + (height-11)/2, Width: 1, Height: 11}, palette.border)
		right -= 8
	}

	// Right side: Line ending & encoding | Caret L:C | Clickable stats | Optional active mode chips | Restore toolbar
	message := state.message
	if current.Dirty() && (strings.HasPrefix(message, "已保存 ") || strings.HasPrefix(message, "Saved ")) {
		message = ""
	}
	if current.ReadOnly() {
		labelRight(local("局部预览 · UTF-8", "Partial preview · UTF-8"))
		if message == "" {
			message = largePreviewText
		}
	} else {
		eol := "LF"
		if current.Newline() == "\r\n" {
			eol = "CRLF"
		}
		labelRight(eol + " · UTF-8")
		separator()
		tStats := perfTraceStart()
		line, column := state.statusCaret(canvas.Focused())
		labelRight(fmt.Sprintf("L%d:C%d", line, column))
		separator()

		// Clickable word stats pill
		statsText := state.statusDocumentStats(message == "")
		perfTracePhase("stats", tStats, "")
		statsW := min(size.Width*.32, textWidth(statsText)+12)
		right -= statsW
		statsRect := ui.Rect{X: right, Y: bar.Y + 3, Width: statsW, Height: height - 6}
		state.statsAnchor = statsRect
		statsColor := palette.muted
		if state.statsOpen {
			canvas.Rounded(statsRect, radiusSM, palette.selected)
			statsColor = palette.accent
		} else if canvas.Hovered() == statusStatsID {
			canvas.Rounded(statsRect, radiusSM, palette.hover)
			statsColor = palette.ink
		}
		canvas.LabelCenter(ellipsize(canvas, statsText, statsRect.Width-8, fontSize), statsRect, gfx.TextStyle{Size: fontSize, Color: statsColor})
		canvas.HitWithOptions(statusStatsID, statsRect, local("查看文档统计详情", "View document statistics"), gfx.HitOptions{Role: gfx.RoleButton, Hint: local("点击查看详细字数与阅读时长", "Click for detailed word count and reading time"), Selected: state.statsOpen})
		if canvas.Clicked(statusStatsID) {
			state.appearanceOpen = false
			state.fileMenuOpen = false
			state.statsOpen = !state.statsOpen
		}

		// Optional active writing-mode chips (only when enabled)
		paintChip := func(id gfx.ID, caption string, toggle func()) {
			chipW := canvas.TextWidthWeight(caption, fontSize, gfx.WeightMedium) + 12
			if right-chipW-8 <= left+180 {
				return
			}
			right -= chipW + 6
			rect := ui.Rect{X: right, Y: bar.Y + 3, Width: chipW, Height: height - 6}
			canvas.Rounded(rect, radiusSM, palette.selected)
			canvas.LabelCenter(caption, rect, gfx.TextStyle{Size: fontSize, Weight: gfx.WeightMedium, Color: palette.accent})
			canvas.HitWithOptions(id, rect, caption, gfx.HitOptions{Role: gfx.RoleButton, Selected: true})
			if canvas.Clicked(id) {
				toggle()
			}
		}
		if state.preferences.FocusMode {
			paintChip(statusFocusChipID, local("专注", "Focus"), func() { state.toggleWritingMode(false) })
		}
		if state.preferences.TypewriterMode {
			paintChip(statusTypewriterChipID, local("打字机", "Typewriter"), func() { state.toggleWritingMode(true) })
		}
		if state.preferences.HideFormatBar && (state.canFormatMarkdown() || state.htmlFormatBarVisible()) {
			restoreLabel := local("显示格式栏", "Show toolbar")
			rw := textWidth(restoreLabel) + 10
			if right-rw-8 > left+180 {
				right -= rw + 6
				rect := ui.Rect{X: right, Y: bar.Y + 3, Width: rw, Height: height - 6}
				rInk := palette.muted
				if canvas.Hovered() == statusFormatRestoreID {
					canvas.Rounded(rect, radiusSM, palette.hover)
					rInk = palette.ink
				}
				canvas.LabelCenter(restoreLabel, rect, gfx.TextStyle{Size: fontSize, Color: rInk})
				canvas.HitWithOptions(statusFormatRestoreID, rect, restoreLabel, gfx.HitOptions{Role: gfx.RoleButton})
				if canvas.Clicked(statusFormatRestoreID) {
					state.changeFormatPreference(func(next *session.Preferences) { next.HideFormatBar = false })
				}
			}
		}
	}

	// Left side: Stable Auto-save switch | Save dot/status | Transient message
	autoSaveWidth := state.autoSavePillWidth(canvas, palette)
	state.paintAutoSavePill(canvas, palette, left, bar.Y, autoSaveWidth)
	left += autoSaveWidth + 8

	if current.Dirty() {
		badge := local("未保存", "Unsaved")
		bw := textWidth(badge) + 18
		rect := ui.Rect{X: left, Y: bar.Y + 3, Width: bw, Height: height - 6}
		if canvas.Hovered() == statusSaveID {
			canvas.Rounded(rect, radiusSM, palette.hover)
		}
		canvas.Rounded(ui.Rect{X: rect.X + 4, Y: rect.Y + (rect.Height-6)/2, Width: 6, Height: 6}, 3, palette.warning)
		canvas.Label(badge, ui.Rect{X: rect.X + 14, Y: rect.Y, Width: rect.Width - 16, Height: rect.Height}, gfx.TextStyle{Size: fontSize, Weight: gfx.WeightMedium, Color: palette.warning})
		canvas.HitWithOptions(statusSaveID, rect, local("保存当前文档", "Save document"), gfx.HitOptions{Role: gfx.RoleButton, Hint: state.keybindingHint(local("立即保存", "Save now"), keybindings.FileSave)})
		if canvas.Clicked(statusSaveID) {
			state.saveFromFileMenu(false)
		}
		left += bw + 8
	} else if current.Path != "" && !current.ReadOnly() {
		badge := local("已保存", "Saved")
		bw := textWidth(badge) + 14
		canvas.Rounded(ui.Rect{X: left + 2, Y: bar.Y + (height-6)/2, Width: 6, Height: 6}, 3, palette.success.WithAlpha(0.8))
		canvas.Label(badge, row(left+12, bw-12), style)
		left += bw + 8
	}

	if message != "" && right-left > 40 {
		canvas.Fill(ui.Rect{X: left - 4, Y: bar.Y + (height-11)/2, Width: 1, Height: 11}, palette.border)
		width := max(0, right-left-8)
		canvas.Label(ellipsize(canvas, message, width, fontSize), row(left+4, width), style)
	}
}

func (state *model) autoSavePillWidth(canvas *gfx.Canvas, palette colors) float32 {
	size := state.uiSize(11.5)
	return canvas.TextWidthWeight(state.local("自动保存: 关", "Auto-save: Off"), size, gfx.WeightMedium) + 16
}

func (state *model) paintAutoSavePill(canvas *gfx.Canvas, palette colors, x, y, width float32) {
	label := state.local("自动保存: 关", "Auto-save: Off")
	if state.preferences.AutoSave {
		label = state.local("自动保存: 开", "Auto-save: On")
	}
	height := palette.scaled(statusBarHeight)
	bounds := ui.Rect{X: x, Y: y + 3, Width: width, Height: max(18, height-6)}
	ink := palette.muted
	if canvas.Hovered() == topAutoSaveID {
		canvas.Rounded(bounds, radiusSM, palette.hover)
		ink = palette.ink
	} else if state.preferences.AutoSave {
		canvas.Rounded(bounds, radiusSM, palette.selected)
		ink = palette.accent
	}
	if canvas.FocusVisible() == topAutoSaveID {
		canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	canvas.LabelCenter(label, bounds, gfx.TextStyle{Size: state.uiSize(11.5), Weight: gfx.WeightMedium, Color: ink})
	canvas.HitWithOptions(topAutoSaveID, bounds, label, gfx.HitOptions{Role: gfx.RoleSwitch, Checked: state.preferences.AutoSave})
	if canvas.Clicked(topAutoSaveID) {
		state.runFileMenuEditingAction(func() {
			next := state.preferences
			next.AutoSave = !next.AutoSave
			state.changeSettings(next)
		})
	}
}

func (state *model) recoveryStatusWarning() string {
	if state.recoveryLoadErr != nil {
		return state.local("恢复快照不可用：", "Recovery snapshot unavailable: ") + state.recoveryLoadErr.Error()
	}
	if state.recoveryWriteErr != nil {
		return state.local("恢复快照失败：", "Recovery snapshot failed: ") + state.recoveryWriteErr.Error()
	}
	return ""
}

func (state *model) paintRecoveryStatusWarning(canvas *gfx.Canvas, palette colors, size ui.Size, warning string) {
	statusH := palette.scaled(statusBarHeight)
	bounds := ui.Rect{Y: size.Height - statusH - 22, Width: size.Width, Height: 22}
	canvas.Fill(bounds, palette.warningBg)
	canvas.Fill(ui.Rect{Y: bounds.Y, Width: bounds.Width, Height: 1}, palette.warning.WithAlpha(0.3))
	textSize := state.uiSize(11)
	textBounds := bounds.Inset(gfx.Insets{Left: 14, Right: 14})
	canvas.Label(ellipsize(canvas, warning, textBounds.Width, textSize), textBounds, gfx.TextStyle{Size: textSize, Weight: gfx.WeightMedium, Color: palette.warning})
}

func (state *model) paintConfirmation(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	confirmation := state.session.Pending()
	if _, clickPass := canvas.ClickTarget(); !clickPass {
		state.confirmationShown = confirmation
	}
	if confirmation == nil {
		return
	}
	compositionFocus := state.confirmationCompositionFocus()
	canvas.PushLayer(10)
	canvas.PushFocusScope(confirmScope)
	backdropID := gfx.ID{}
	if compositionFocus != (gfx.ID{}) {
		backdropID = confirmBackdropID
	}
	width := min(float32(440), viewport.Width-40)
	box, _ := paintModalSurface(canvas, palette, viewport, backdropID, state.local("退出确认背景", "Save dialog backdrop"), false, width, 174, palette.elevated)
	title := state.local("保存对文档的更改？", "Save changes to this document?")
	if state.updates.autoInstall && state.updates.quitPending {
		title = state.local("安装更新前请保存文档", "Save this document before updating")
	}
	canvas.Label(title, ui.Rect{X: box.X + 24, Y: box.Y + 20, Width: width - 48, Height: 28}, gfx.TextStyle{Size: state.uiSize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	canvas.Label(ellipsize(canvas, confirmation.Document.Title, width-48, state.uiSize(13)), ui.Rect{X: box.X + 24, Y: box.Y + 54, Width: width - 48, Height: 24}, gfx.TextStyle{Size: state.uiSize(13), Color: palette.muted})
	resolve := func(id gfx.ID, decision session.Decision) func() {
		return func() {
			press := state.confirmationPress
			state.confirmationPress = nil
			byKey := canvas.ClickedByKey(id)
			if byKey {
				press = state.confirmationShown
			}
			if press != nil && *press == *confirmation && (byKey || state.confirmationButton == id) {
				state.resolve(decision)
			}
		}
	}
	paintStyledButton(canvas, cancelConfirmID, state.local("取消", "Cancel"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 274, Y: box.Y + 118, Width: 74, Height: 32}, btnSecondary, false, false, palette, resolve(cancelConfirmID, session.Cancel))
	if !state.updates.autoInstall {
		paintStyledButton(canvas, discardConfirmID, state.local("不保存", "Discard"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 192, Y: box.Y + 118, Width: 78, Height: 32}, btnDangerSubtle, false, false, palette, resolve(discardConfirmID, session.Discard))
	}
	paintStyledButton(canvas, saveConfirmID, state.local("保存", "Save"), "", gfx.Icon{}, ui.Rect{X: box.X + width - 106, Y: box.Y + 118, Width: 82, Height: 32}, btnPrimary, false, false, palette, resolve(saveConfirmID, session.Save))
	if compositionFocus == (gfx.ID{}) {
		canvas.SetInitialFocus(cancelConfirmID)
		canvas.SetEscapeTarget(cancelConfirmID)
	} else {
		canvas.RequestFocus(compositionFocus)
	}
	canvas.TrapFocus(confirmScope)
	canvas.PopFocusScope()
	canvas.PopLayer()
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
