package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	statusMessageID       = controlTree.ID(page, "status-message")
	statusTOCToggleID     = controlTree.ID(page, "status-toc-toggle")
	inPaperTOCHideID      = controlTree.ID(page, "inpaper-toc-hide")
	inPaperTOCRows        = controlTree.Sub(page, controlTree.Name("inpaper-toc-rows"))
	inPaperTOCBackdropID  = controlTree.ID(page, "inpaper-toc-backdrop")
	inPaperTOCDockRightID = controlTree.ID(page, "inpaper-toc-dock-right")
	inPaperTOCPopRows     = controlTree.Sub(page, controlTree.Name("inpaper-toc-pop-rows"))
)

func (state *model) paintTabs(canvas *gfx.Canvas, palette colors, main ui.Rect) {
	canvas.PushLayer(layerChromeSurface)
	defer canvas.PopLayer()
	changeDocument := func(action func()) {
		if !state.prepareDocumentNavigation() {
			return
		}
		action()
		state.resetDocumentView()
	}
	bar := ui.Rect{X: main.X, Y: main.Y, Width: main.Width, Height: tabBarHeight}
	state.chrome.tabBarRect = bar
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
		bounds := ui.Rect{X: bar.X + tabsWidth + 4, Y: bar.Y + 5, Width: max(0, reserve-12), Height: 22}
		canvas.Rounded(bounds, 5, palette.sidebar)
		canvas.Label(ellipsize(canvas, info, bounds.Width-16, 11), bounds.Inset(gfx.Insets{Left: 8, Right: 8}), gfx.TextStyle{Size: 11, Color: palette.muted})
	}
	const (
		newTabWidth = float32(28)
		minTabWidth = float32(112)
	)
	available := max(float32(60), tabsWidth-12-newTabWidth)
	capacity := max(1, int(available/minTabWidth))
	if len(state.session.Tabs) > capacity {
		available = max(float32(60), available-58)
		capacity = max(1, int(available/minTabWidth))
		maxStart := max(0, len(state.session.Tabs)-capacity)
		state.tabStart = min(max(state.tabStart, 0), maxStart)
		if state.session.Active != state.chrome.view.TabLastActive || capacity != state.chrome.view.TabVisibleCap {
			if state.session.Active < state.tabStart {
				state.tabStart = state.session.Active
			} else if state.session.Active >= state.tabStart+capacity {
				state.tabStart = state.session.Active - capacity + 1
			}
		}
		state.tabStart = min(max(state.tabStart, 0), maxStart)
		panTabs := func(delta int) {
			if focus := state.pendingCompositionFocus(); !focus.IsZero() {
				state.focusRequest = focus
				return
			}
			state.tabStart = min(max(state.tabStart+delta, 0), maxStart)
		}
		iconButton(canvas, tabPreviousID, icons.ChevronLeft, "", state.local("向左滚动标签页", "Scroll tabs left"), ui.Rect{X: bar.X + tabsWidth - 57, Y: bar.Y + 4, Width: 25, Height: 25}, false, state.tabStart <= 0, palette, func() {
			panTabs(-1)
		})
		iconButton(canvas, tabNextID, icons.ChevronRight, "", state.local("向右滚动标签页", "Scroll tabs right"), ui.Rect{X: bar.X + tabsWidth - 30, Y: bar.Y + 4, Width: 25, Height: 25}, false, state.tabStart >= maxStart, palette, func() {
			panTabs(1)
		})
	} else {
		state.tabStart = 0
	}
	state.chrome.view.TabVisibleCap = capacity
	state.chrome.view.TabLastActive = state.session.Active
	visibleEnd := min(len(state.session.Tabs), state.tabStart+capacity)
	width := min(float32(184), available/float32(max(1, visibleEnd-state.tabStart)))
	activeBg := palette.background
	if state.mode == renderedMode || state.mode == readMode {
		activeBg = state.markdownAppearance(palette).palette.background
	}
	displayLabels := tabDisplayLabels(state.session.Tabs, state.local)
	for index := state.tabStart; index < visibleEnd && index < len(state.session.Tabs); index++ {
		document := state.session.Tabs[index]
		x := bar.X + 8 + float32(index-state.tabStart)*width
		isActive := index == state.session.Active
		tab := ui.Rect{X: x, Y: bar.Y + 4, Width: max(0, width-4), Height: bar.Height - 8}
		closeID := tabClose.At(index)
		tabHovered := canvas.Hovered() == tabRows.At(index) || canvas.Hovered() == closeID
		if isActive {
			canvas.RoundedBorder(tab, radiusSM, 1, palette.border, activeBg)
		} else {
			if tabHovered {
				canvas.Rounded(ui.Rect{X: tab.X, Y: tab.Y + 1, Width: tab.Width, Height: tab.Height - 4}, radiusSM, palette.hover)
			}
			if index+1 < visibleEnd && index+1 != state.session.Active {
				canvas.Fill(ui.Rect{X: tab.X + tab.Width + 1, Y: bar.Y + 9, Width: 1, Height: 14}, palette.border)
			}
		}
		caption := state.navigationDocumentTitle(displayLabels[index])
		if state.preferences.ShowTabNumbers && index < 9 {
			caption = strconv.Itoa(index+1) + ". " + caption
		}
		textSize := state.uiSize(12)
		textColor, textWeight := palette.inkSecondary, float32(gfx.WeightRegular)
		if isActive {
			textColor, textWeight = palette.ink, gfx.WeightMedium
		}
		// Always reserve a constant dirty/close slot so tab titles never jitter on hover.
		const labelRightPad = float32(56)
		rowHitW := max(0, tab.Width-24)
		tabIcon := icons.FileText
		if document.Kind == workspace.CodeKind {
			tabIcon = icons.FileCode2
		}
		canvas.DrawIcon(tabIcon, ui.Rect{X: tab.X + 10, Y: tab.Y + (tab.Height-iconSizeSM)/2, Width: iconSizeSM, Height: iconSizeSM}, palette.muted)
		canvas.Label(ellipsizeWeight(canvas, caption, max(0, tab.Width-labelRightPad-2), textSize, textWeight), ui.Rect{X: tab.X + 31, Y: tab.Y, Width: max(0, tab.Width-labelRightPad), Height: tab.Height - 1}, gfx.TextStyle{Size: textSize, Weight: textWeight, Color: textColor})
		canvas.HitWithOptions(tabRows.At(index), ui.Rect{X: tab.X, Y: tab.Y, Width: rowHitW, Height: tab.Height}, caption, gfx.HitOptions{
			Role:     gfx.RoleTab,
			Selected: isActive,
			Hint:     tabTooltipHint(document, state.local),
		})
		if canvas.Clicked(tabRows.At(index)) {
			changeDocument(func() { state.session.Active = index })
		}
		closeRect := ui.Rect{X: tab.X + tab.Width - 23, Y: tab.Y + (tab.Height-19)/2, Width: 19, Height: 19}
		showClose := tabHovered || (isActive && !document.Dirty()) || canvas.FocusVisible() == closeID
		if document.Dirty() && !tabHovered {
			canvas.Rounded(ui.Rect{X: closeRect.X + 6.5, Y: closeRect.Y + 6.5, Width: 6, Height: 6}, 3, palette.accent)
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
		if canvas.FocusVisible() == closeID {
			canvas.RoundedBorder(closeRect, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.HitWithOptions(closeID, closeRect, state.local("关闭 ", "Close ")+document.Title, gfx.HitOptions{Role: gfx.RoleButton, Hint: state.local("关闭 ", "Close ") + document.Title})
		if canvas.Clicked(closeID) {
			changeDocument(func() { state.session.RequestClose(index) })
			break
		}
	}
	newTab := ui.Rect{X: bar.X + 10 + float32(visibleEnd-state.tabStart)*width, Y: bar.Y + (bar.Height-25)/2, Width: 25, Height: 25}
	iconButton(canvas, newFileID, icons.Plus, "", state.keybindingHint(state.local("新建文档", "New document"), keybindings.FileNew), newTab, false, false, palette, state.newDocumentFromControl)
	canvas.Unclip()
}

func syncDocumentOutlines(state *model) ([]outlineEntry, int) {
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		return nil, -1
	}
	switch current.Kind {
	case workspace.MarkdownKind:
		committed := current.CommittedText()
		// Avoid O(N) full-document re-indexing on every keystroke for huge (>=256 KiB) documents
		// while actively typing in a non-heading block or quiet chrome; refresh once typing settles.
		if len(committed) >= largeDocumentStatsThreshold && state.outlinePanel.documentID == current.ID && len(state.outlinePanel.entries) > 0 && state.outlinePanel.source != committed {
			if state.chrome.view.QuietChrome || (state.mode == renderedMode && state.rich.active && state.rich.block.Kind != markdownedit.Heading) {
				entries := state.outlinePanel.entries
				if !state.outline {
					state.outlines = entries
				}
				pos := state.outlinePosition()
				active := sort.Search(len(entries), func(i int) bool { return entries[i].start > pos }) - 1
				return entries, active
			}
		}
		var parsed *markdown.Document
		if state.mode != editMode && state.preview.layoutKey.source == committed && len(state.parsed.Blocks) > 0 {
			parsed = &state.parsed
		}
		state.outlinePanel.indexParsed(current.ID, committed, parsed)
		if !state.outline {
			state.outlines = state.outlinePanel.entries
		}
		entries := state.outlinePanel.entries
		pos := state.outlinePosition()
		active := sort.Search(len(entries), func(i int) bool { return entries[i].start > pos }) - 1
		return entries, active
	case workspace.RichHTMLKind:
		entries := state.html.richHTMLHeadingEntries()
		if !state.outline {
			state.outlines = entries
		}
		return entries, -1
	default:
		return nil, -1
	}
}

func canShowInlinePaperTOC(state *model, editorWidth float32, headingCount int) bool {
	current := state.session.Current()
	return current != nil && current.Kind == workspace.MarkdownKind && !current.ReadOnly() &&
		!state.outline && !state.chrome.view.InPaperTOCHidden &&
		state.mode != splitMode && !state.panels.refPane.open &&
		state.preferences.EditorWidth != "full" &&
		editorWidth >= 1040 && headingCount >= 2
}

func reserveInlinePaperTOC(state *model, editorBounds ui.Rect) (railBounds, docBounds ui.Rect, entries []outlineEntry, active int, showRail bool) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() ||
		state.outline || state.chrome.view.InPaperTOCHidden ||
		state.mode == splitMode || state.panels.refPane.open ||
		state.preferences.EditorWidth == "full" || editorBounds.Width < 1040 {
		return ui.Rect{}, editorBounds, nil, -1, false
	}
	entries, active = syncDocumentOutlines(state)
	if len(entries) < 2 {
		return ui.Rect{}, editorBounds, nil, -1, false
	}
	railBounds = ui.Rect{
		X:      editorBounds.X + 12,
		Y:      editorBounds.Y,
		Width:  168,
		Height: editorBounds.Height,
	}
	docLeft := railBounds.X + railBounds.Width + 16
	docBounds = ui.Rect{
		X:      docLeft,
		Y:      editorBounds.Y,
		Width:  max(200, editorBounds.X+editorBounds.Width-docLeft),
		Height: editorBounds.Height,
	}
	return railBounds, docBounds, entries, active, true
}

func paintInPaperTOC(state *model, canvas *gfx.Canvas, palette colors, railBounds ui.Rect, entries []outlineEntry, active int) {
	if railBounds.Width <= 0 || railBounds.Height < 64 || len(entries) < 2 {
		return
	}
	local := state.local
	headerY := railBounds.Y + 22
	headerRect := ui.Rect{X: railBounds.X + 8, Y: headerY, Width: railBounds.Width - 32, Height: 20}
	canvas.Label(local("目录", "Contents"), headerRect, gfx.TextStyle{
		Size:   palette.textSize(10.5),
		Weight: gfx.WeightMedium,
		Color:  palette.muted.WithAlpha(0.75),
	})
	hideRect := ui.Rect{X: railBounds.X + railBounds.Width - 22, Y: headerY, Width: 20, Height: 20}
	hideInk := palette.muted.WithAlpha(0.65)
	if canvas.Hovered() == inPaperTOCHideID {
		canvas.Rounded(hideRect, radiusSM, palette.hover)
		hideInk = palette.ink
	}
	if canvas.FocusVisible() == inPaperTOCHideID {
		canvas.RoundedBorder(hideRect, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	canvas.DrawIcon(icons.ChevronLeft, hideRect.Inset(gfx.All(3.5)), hideInk)
	canvas.HitWithOptions(inPaperTOCHideID, hideRect, local("收起页内目录", "Hide in-paper TOC"), gfx.HitOptions{
		Role: gfx.RoleButton,
		Hint: local("收起页内目录", "Hide in-paper TOC"),
	})
	if canvas.Clicked(inPaperTOCHideID) {
		state.chrome.view.InPaperTOCHidden = true
		state.invalidator.Invalidate()
	}

	rowsTop := headerY + 24
	rowsClip := ui.Rect{X: railBounds.X, Y: rowsTop, Width: railBounds.Width, Height: max(0, railBounds.Y+railBounds.Height-rowsTop-12)}
	if rowsClip.Height < 24 {
		return
	}
	const rowH = float32(25)
	maxVisible := max(1, int(rowsClip.Height/rowH))
	startIdx := 0
	if len(entries) > maxVisible && active > maxVisible/2 {
		startIdx = min(len(entries)-maxVisible, active-maxVisible/2)
	}
	canvas.Clip(rowsClip)
	defer canvas.Unclip()
	fontSize := palette.textSize(11.5)
	for i := startIdx; i < len(entries); i++ {
		ry := rowsTop + float32(i-startIdx)*rowH
		if ry+rowH > rowsClip.Y+rowsClip.Height+2 {
			break
		}
		entry := entries[i]
		id := inPaperTOCRows.At(i)
		row := ui.Rect{X: railBounds.X, Y: ry, Width: railBounds.Width, Height: rowH - 1}
		isActive := i == active
		hovered := canvas.Hovered() == id
		if hovered {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		if isActive {
			canvas.Rounded(ui.Rect{X: row.X + 2, Y: row.Y + 4.5, Width: 2, Height: row.Height - 9}, 1, palette.accent)
		}
		if canvas.FocusVisible() == id {
			canvas.RoundedBorder(row, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		indent := float32(min(max(entry.Level-1, 0), 4)) * 9
		textX := row.X + 9 + indent
		textW := max(0, row.X+row.Width-textX-4)
		ink := palette.muted
		weight := float32(gfx.WeightRegular)
		if entry.Level == 1 {
			ink = palette.inkSecondary
			weight = gfx.WeightMedium
		}
		if hovered {
			ink = palette.ink
		}
		if isActive {
			ink = palette.accent
			weight = gfx.WeightMedium
		}
		shown := ellipsizeWeight(canvas, entry.Title, textW, fontSize, weight)
		canvas.Label(shown, ui.Rect{
			X: textX, Y: row.Y, Width: textW, Height: row.Height,
		}, gfx.TextStyle{Size: fontSize, Weight: weight, Color: ink})
		hint := ""
		if shown != entry.Title {
			hint = entry.Title
		}
		canvas.HitWithOptions(id, row, entry.Title, gfx.HitOptions{
			Role:     gfx.RoleButton,
			Hint:     hint,
			Selected: isActive,
		})
		if canvas.Clicked(id) {
			state.navigateOutline(i)
			if state.mode == editMode {
				state.deferEditingFocus()
			}
		}
	}
}

func (state *model) paintStatus(canvas *gfx.Canvas, palette colors, size ui.Size, height float32) {
	canvas.PushLayer(layerStatusBar)
	defer canvas.PopLayer()
	bar := ui.Rect{Y: size.Height - height, Width: size.Width, Height: height}
	canvas.Clip(bar)
	defer canvas.Unclip()
	footerBg := palette.background.Mix(palette.sidebar, 0.32)
	canvas.Fill(bar, footerBg)
	canvas.Fill(ui.Rect{Y: bar.Y, Width: size.Width, Height: 1}, palette.border)
	current := state.session.Current()
	if current == nil {
		return
	}
	fontSize := state.uiSize(11)
	style := gfx.TextStyle{Size: fontSize, Color: palette.muted}
	local := state.local
	left, right := float32(12), size.Width-12
	row := func(x, width float32) ui.Rect { return ui.Rect{X: x, Y: bar.Y + 1, Width: width, Height: height - 2} }
	textWidth := func(label string) float32 { return canvas.TextWidth(label, fontSize) + 2 }
	labelRight := func(label string) {
		width := textWidth(label)
		right -= width
		canvas.Label(label, row(right, width), style)
	}
	separator := func() {
		right -= 7
		canvas.Fill(ui.Rect{X: right, Y: bar.Y + (height-10)/2, Width: 1, Height: 10}, palette.border)
		right -= 7
	}

	message := state.message
	if current.Dirty() && (strings.HasPrefix(message, "已保存 ") || strings.HasPrefix(message, "Saved ")) {
		message = ""
	}
	if current.ReadOnly() {
		encoding := documentEncodingLabel(current)
		labelRight(local("局部预览 · ", "Partial preview · ") + encoding)
		if message == "" {
			message = largeFilePreviewLabel(state.local)
		}
	} else {
		// Right side: Cursor line (第 X 行 · L1:C1) | Tabular word count | Quiet clickable mode pills
		tStats := perfTraceStart()
		line, column := state.statusCaret(canvas.Focused())
		caretLabel := fmt.Sprintf("L%d:C%d", line, column)
		if size.Width >= 820 {
			caretLabel = fmt.Sprintf(local("第 %d 行 · L%d:C%d", "Ln %d · L%d:C%d"), line, line, column)
		}
		labelRight(caretLabel)
		separator()

		// Clickable tabular word stats pill
		statsText := state.statusDocumentStats(message == "")
		perfTracePhase("stats", tStats, "")
		statsW := min(size.Width*0.28, canvas.TextWidthWeight(statsText, fontSize, gfx.WeightMedium)+12)
		right -= statsW
		statsRect := ui.Rect{X: right, Y: bar.Y + 3, Width: statsW, Height: height - 6}
		state.chrome.statsAnchor = statsRect
		statsColor := palette.muted
		if state.chrome.statsOpen {
			canvas.RoundedBorder(statsRect, radiusSM, 1, palette.accent.WithAlpha(.25), palette.selected)
			statsColor = palette.accent
		} else if canvas.Hovered() == statusStatsID {
			canvas.Rounded(statsRect, radiusSM, palette.hover)
			statsColor = palette.ink
		}
		if canvas.FocusVisible() == statusStatsID {
			canvas.RoundedBorder(statsRect, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.LabelCenter(ellipsizeWeight(canvas, statsText, statsRect.Width-8, fontSize, gfx.WeightMedium), statsRect, gfx.TextStyle{
			Size:   fontSize,
			Weight: gfx.WeightMedium,
			Color:  statsColor,
		})
		canvas.HitWithOptions(statusStatsID, statsRect, local("查看文档统计详情", "View document statistics"), gfx.HitOptions{
			Role:     gfx.RoleButton,
			Hint:     local("点击查看字数、段落、编码与阅读时长", "Click for words, paragraphs, encoding, and reading time"),
			Selected: state.chrome.statsOpen,
			Expanded: state.chrome.statsOpen,
		})
		if canvas.Clicked(statusStatsID) {
			wasOpen := state.chrome.statsOpen
			dismissOtherPopoversForFileContext(state)
			dismissFileContextMenu(state)
			state.chrome.statsOpen = !wasOpen
		}

		// Quiet clickable writing-mode pills (Focus / Typewriter / Toolbar restore)
		paintModePill := func(id gfx.ID, icon gfx.Icon, caption string, active, showAlways bool, toggle func()) {
			if !active && !showAlways {
				return
			}
			hasIcon := len(icon.Commands) > 0
			iconSpace := float32(0)
			if hasIcon {
				iconSpace = 15
			}
			chipW := iconSpace + canvas.TextWidthWeight(caption, fontSize, gfx.WeightMedium) + 12
			if right-chipW-8 <= left+196 {
				return
			}
			right -= chipW + 4
			rect := ui.Rect{X: right, Y: bar.Y + 3, Width: chipW, Height: height - 6}
			fg := palette.muted
			if active {
				canvas.Rounded(rect, radiusSM, palette.selected)
				fg = palette.accent
			} else if canvas.Hovered() == id {
				canvas.Rounded(rect, radiusSM, palette.hover)
				fg = palette.ink
			}
			if canvas.FocusVisible() == id {
				canvas.RoundedBorder(rect, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			tx := rect.X + 6
			if hasIcon {
				canvas.DrawIcon(icon, ui.Rect{X: tx, Y: rect.Y + (rect.Height-11.5)/2, Width: 11.5, Height: 11.5}, fg)
				tx += 14.5
			}
			canvas.Label(caption, ui.Rect{X: tx, Y: rect.Y, Width: max(0, rect.Right()-tx-4), Height: rect.Height}, gfx.TextStyle{
				Size:   fontSize,
				Weight: gfx.WeightMedium,
				Color:  fg,
			})
			canvas.HitWithOptions(id, rect, caption, gfx.HitOptions{Role: gfx.RoleButton, Selected: active})
			if canvas.Clicked(id) {
				toggle()
			}
		}
		paintModePill(statusUTF8CopyID, gfx.Icon{}, local("另存 UTF-8 副本", "Save UTF-8 Copy"), false, state.chrome.view.EncodingFailureID == current.ID, state.saveUTF8Copy)
		canShowOptionalModes := size.Width >= 960 && message == ""
		paintModePill(statusFocusChipID, icons.ParagraphFocus, local("专注", "Focus"), state.preferences.FocusMode, canShowOptionalModes, func() {
			state.toggleWritingMode(false)
		})
		paintModePill(statusTypewriterChipID, icons.Typewriter, local("打字机", "Typewriter"), state.preferences.TypewriterMode, canShowOptionalModes && size.Width >= 1060, func() {
			state.toggleWritingMode(true)
		})
		if state.preferences.HideFormatBar && (state.canFormatMarkdown() || state.htmlFormatBarVisible()) {
			restoreLabel := local("格式栏", "Toolbar")
			rw := textWidth(restoreLabel) + 10
			if right-rw-8 > left+186 {
				right -= rw + 4
				rect := ui.Rect{X: right, Y: bar.Y + 3, Width: rw, Height: height - 6}
				rInk := palette.muted
				if canvas.Hovered() == statusFormatRestoreID {
					canvas.Rounded(rect, radiusSM, palette.hover)
					rInk = palette.ink
				}
				if canvas.FocusVisible() == statusFormatRestoreID {
					canvas.RoundedBorder(rect, radiusSM, 1.5, palette.accent, ui.Color{})
				}
				canvas.LabelCenter(restoreLabel, rect, gfx.TextStyle{Size: fontSize, Color: rInk})
				canvas.HitWithOptions(statusFormatRestoreID, rect, local("显示格式工具栏", "Show formatting toolbar"), gfx.HitOptions{Role: gfx.RoleButton})
				if canvas.Clicked(statusFormatRestoreID) {
					state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.HideFormatBar = false })
				}
			}
		}
	}

	// Left side: Quiet [目录] toggle + Whisper-quiet Save / Auto-save status + Transient message
	if !current.ReadOnly() && (current.Kind == workspace.MarkdownKind || current.Kind == workspace.RichHTMLKind) {
		headingCount := 0
		if current.Kind == workspace.MarkdownKind && state.outlinePanel.documentID == current.ID {
			headingCount = len(state.outlinePanel.entries)
		}
		sidebarW, outlineW := state.paneWidths(size.Width)
		edW := max(0, size.Width-sidebarW-outlineW)
		inlineEligible := canShowInlinePaperTOC(state, edW, headingCount)
		tocActive := inlineEligible || state.chrome.inPaperTOCPopover
		tocCaption := local("目录", "TOC")
		tocW := float32(22)
		showTOCLabel := size.Width >= 780
		if showTOCLabel {
			tocW = 16 + canvas.TextWidthWeight(tocCaption, fontSize, gfx.WeightMedium) + 10
		}
		tocRect := ui.Rect{X: left, Y: bar.Y + 3, Width: tocW, Height: height - 6}
		tocFg := palette.muted
		if tocActive {
			canvas.RoundedBorder(tocRect, radiusSM, 1, palette.accent.WithAlpha(.25), palette.selected)
			tocFg = palette.accent
		} else if canvas.Hovered() == statusTOCToggleID {
			canvas.Rounded(tocRect, radiusSM, palette.hover)
			tocFg = palette.ink
		}
		if canvas.FocusVisible() == statusTOCToggleID {
			canvas.RoundedBorder(tocRect, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		if showTOCLabel {
			canvas.DrawIcon(icons.OutlineList, ui.Rect{X: tocRect.X + 5, Y: tocRect.Y + (tocRect.Height-12)/2, Width: 12, Height: 12}, tocFg)
			canvas.Label(tocCaption, ui.Rect{X: tocRect.X + 20, Y: tocRect.Y, Width: max(0, tocRect.Width-24), Height: tocRect.Height}, gfx.TextStyle{
				Size:   fontSize,
				Weight: gfx.WeightMedium,
				Color:  tocFg,
			})
		} else {
			canvas.DrawIcon(icons.OutlineList, ui.Rect{X: tocRect.X + (tocRect.Width-12.5)/2, Y: tocRect.Y + (tocRect.Height-12.5)/2, Width: 12.5, Height: 12.5}, tocFg)
		}
		canvas.HitWithOptions(statusTOCToggleID, tocRect, local("目录导航", "Table of Contents"), gfx.HitOptions{
			Role:     gfx.RoleButton,
			Hint:     local("切换页内目录或打开目录浮层", "Toggle in-paper TOC or floating outline"),
			Selected: tocActive,
			Expanded: tocActive,
		})
		if canvas.Clicked(statusTOCToggleID) {
			wasPopOpen := state.chrome.inPaperTOCPopover
			dismissOtherPopoversForFileContext(state)
			dismissFileContextMenu(state)
			entries, _ := syncDocumentOutlines(state)
			canInlineNow := current.Kind == workspace.MarkdownKind && !state.outline &&
				state.mode != splitMode && !state.panels.refPane.open &&
				state.preferences.EditorWidth != "full" && edW >= 1040 && len(entries) >= 2
			if canInlineNow {
				state.chrome.view.InPaperTOCHidden = !state.chrome.view.InPaperTOCHidden
				state.chrome.inPaperTOCPopover = false
			} else {
				state.chrome.inPaperTOCPopover = !wasPopOpen
			}
			state.invalidator.Invalidate()
		}
		left += tocW + 6
		canvas.Fill(ui.Rect{X: left, Y: bar.Y + (height-10)/2, Width: 1, Height: 10}, palette.border)
		left += 7
	}

	if current.Dirty() {
		badge := local("未保存", "Unsaved")
		bw := canvas.TextWidthWeight(badge, fontSize, gfx.WeightMedium) + 18
		rect := ui.Rect{X: left, Y: bar.Y + 3, Width: bw, Height: height - 6}
		if canvas.Hovered() == statusSaveID {
			canvas.Rounded(rect, radiusSM, palette.hover)
		}
		if canvas.FocusVisible() == statusSaveID {
			canvas.RoundedBorder(rect, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.Rounded(ui.Rect{X: rect.X + 4, Y: rect.Y + (rect.Height-5.5)/2, Width: 5.5, Height: 5.5}, 2.75, palette.accent)
		saveInk := palette.inkSecondary
		if canvas.Hovered() == statusSaveID {
			saveInk = palette.ink
		}
		canvas.Label(badge, ui.Rect{X: rect.X + 13, Y: rect.Y, Width: rect.Width - 15, Height: rect.Height}, gfx.TextStyle{
			Size:   fontSize,
			Weight: gfx.WeightMedium,
			Color:  saveInk,
		})
		canvas.HitWithOptions(statusSaveID, rect, local("保存当前文档", "Save document"), gfx.HitOptions{
			Role: gfx.RoleButton,
			Hint: state.keybindingHint(local("立即保存", "Save now"), keybindings.FileSave),
		})
		if canvas.Clicked(statusSaveID) {
			state.saveFromFileMenu(false)
		}
		left += bw + 4
	}

	autoSaveWidth := state.autoSavePillWidth(canvas, palette)
	state.paintAutoSavePill(canvas, palette, left, bar.Y, autoSaveWidth)
	left += autoSaveWidth + 8
	state.panels.publication.updateStatus(state)
	left += state.panels.publication.statusButton(state, canvas, palette, row(left, max(0, right-left-32)))
	if state.ai.recovery.kind != "" && right-left >= 104 {
		width := min(float32(172), right-left-8)
		paintAIRecoveryAction(canvas, palette, state, state.ai.recovery, aiErrorRecoveryID, ui.Rect{X: left, Y: bar.Y + 2, Width: width, Height: height - 4})
		left += width + 8
	}

	if daemon := workspace.PeekVaultDaemon(state.session.Root); daemon != nil && daemon.Indexing() {
		indexed, total := daemon.Progress()
		if total > 0 {
			idxText := fmt.Sprintf(local("索引中 %d / %d", "Indexing %d / %d"), indexed, total)
			iw := textWidth(idxText) + 8
			if iw <= right-left-8 {
				canvas.Label(idxText, row(left, iw), style)
				left += iw + 4
			}
		}
	}

	if message != "" && right-left > 40 {
		canvas.Fill(ui.Rect{X: left - 4, Y: bar.Y + (height-10)/2, Width: 1, Height: 10}, palette.border)
		width := max(0, right-left-8)
		msgRect := row(left+4, width)
		shown := ellipsize(canvas, message, width, fontSize)
		canvas.Label(shown, msgRect, style)
		if shown != message {
			canvas.HitWithOptions(statusMessageID, msgRect, message, gfx.HitOptions{
				Role:      gfx.RoleStatus,
				ReadOnly:  true,
				SkipFocus: true,
				Hint:      message,
			})
		}
	}
}

func (state *model) paintConfirmation(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	confirmation := state.session.Pending()
	if _, clickPass := canvas.ClickTarget(); !clickPass {
		state.chrome.confirmationShown = confirmation
	}
	if confirmation == nil {
		return
	}
	compositionFocus := state.confirmationCompositionFocus()
	canvas.PushLayer(layerConfirmModal)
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
	canvas.Label(ellipsizeWeight(canvas, confirmation.Document.Title, width-48, state.uiSize(13), gfx.WeightMedium), ui.Rect{X: box.X + 24, Y: box.Y + 52, Width: width - 48, Height: 22}, gfx.TextStyle{Size: state.uiSize(13), Weight: gfx.WeightMedium, Color: palette.inkSecondary})
	subtitle := confirmation.Document.Path
	if subtitle == "" {
		subtitle = state.local("未保存到磁盘的草稿", "Unsaved draft (not yet on disk)")
	}
	canvas.Label(ellipsize(canvas, subtitle, width-48, state.uiSize(11.5)), ui.Rect{X: box.X + 24, Y: box.Y + 75, Width: width - 48, Height: 18}, gfx.TextStyle{Size: state.uiSize(11.5), Color: palette.muted})
	resolve := func(id gfx.ID, decision session.Decision) func() {
		return func() {
			press := state.chrome.confirmationPress
			state.chrome.confirmationPress = nil
			byKey := canvas.ClickedByKey(id)
			if byKey {
				press = state.chrome.confirmationShown
			}
			if press != nil && *press == *confirmation && (byKey || state.chrome.confirmationButton == id) {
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
