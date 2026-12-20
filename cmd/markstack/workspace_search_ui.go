package main

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/workspace"
)

var (
	workspaceReplaceToggleID  = controlTree.ID(page, "workspace-search-replace-toggle")
	workspaceQuerySwitchID    = controlTree.ID(page, "workspace-search-query-switch")
	workspaceReplaceInputID   = controlTree.ID(page, "workspace-search-replace-input")
	workspaceReplacePreviewID = controlTree.ID(page, "workspace-search-replace-preview")
)

func paintInactiveWorkspaceInput(canvas *gfx.Canvas, id gfx.ID, rect ui.Rect, label, value, placeholder string, palette colors) {
	fill := palette.elevated
	border := palette.border
	if canvas.Hovered() == id {
		border = palette.accent.WithAlpha(0.55)
	}
	canvas.RoundedBorder(rect, radiusSM, 1, border, fill)
	textStyle := gfx.TextStyle{Size: palette.textSize(12), Color: palette.ink}
	display := value
	if display == "" {
		display = placeholder
		textStyle.Color = palette.muted
	}
	canvas.Label(ellipsizeStyle(canvas, display, max(0, rect.Width-16), textStyle), ui.Rect{
		X: rect.X + 8, Y: rect.Y, Width: max(0, rect.Width-16), Height: rect.Height,
	}, textStyle)
	canvas.HitWithOptions(id, rect, label, gfx.HitOptions{Role: gfx.RoleButton})
}

func ellipsizeLeftStyle(canvas *gfx.Canvas, value string, width float32, style gfx.TextStyle) string {
	if width <= 0 || value == "" {
		return ""
	}
	if canvas.TextWidthStyle(value, style) <= width {
		return value
	}
	const ellipsis = "…"
	if canvas.TextWidthStyle(ellipsis, style) > width {
		return ""
	}
	start := 0
	for start < len(value) {
		_, size := utf8.DecodeRuneInString(value[start:])
		if size <= 0 {
			break
		}
		start += size
		candidate := ellipsis + value[start:]
		if canvas.TextWidthStyle(candidate, style) <= width {
			return candidate
		}
	}
	return ellipsis
}

func paintWorkspaceResultPreview(canvas *gfx.Canvas, palette colors, rowRect ui.Rect, hit workspace.SearchHit, caption string, color ui.Color) {
	fontSize := palette.textSize(11.5)
	bodyStyle := gfx.TextStyle{Size: fontSize, Color: color}
	if hit.FileName {
		canvas.Label(ellipsizeStyle(canvas, caption, rowRect.Width-16, bodyStyle), ui.Rect{
			X: rowRect.X + 8, Y: rowRect.Y + 4, Width: rowRect.Width - 16, Height: 30,
		}, bodyStyle)
		return
	}
	preview := hit.Preview
	pStart, pEnd := hit.PreviewStart, hit.PreviewEnd
	trimmedLeft := strings.TrimLeftFunc(preview, unicode.IsSpace)
	leadCut := len(preview) - len(trimmedLeft)
	if leadCut > 0 && pStart >= leadCut && pEnd >= pStart && pEnd <= len(preview) {
		preview = trimmedLeft
		pStart -= leadCut
		pEnd -= leadCut
	}
	preview = strings.TrimRightFunc(preview, unicode.IsSpace)
	if pEnd > len(preview) {
		pEnd = len(preview)
	}
	hasHighlight := pStart >= 0 && pEnd > pStart && pEnd <= len(preview) &&
		utf8.ValidString(preview[:pStart]) && utf8.ValidString(preview[pStart:pEnd])
	if !hasHighlight {
		canvas.Label(ellipsizeStyle(canvas, caption, rowRect.Width-16, bodyStyle), ui.Rect{
			X: rowRect.X + 8, Y: rowRect.Y + 4, Width: rowRect.Width - 16, Height: 30,
		}, bodyStyle)
		return
	}

	locPrefix := strconv.Itoa(hit.Line) + ":" + strconv.Itoa(hit.Column) + "  "
	locStyle := gfx.TextStyle{Size: fontSize, Color: palette.muted}
	if color == palette.muted {
		locStyle.Color = palette.muted
	}
	matchStyle := gfx.TextStyle{Size: fontSize, Weight: gfx.WeightSemibold, Color: color}

	curX := rowRect.X + 8
	maxX := rowRect.X + rowRect.Width - 8
	labelY := rowRect.Y + 4
	const labelH = float32(30)

	locW := canvas.TextWidthStyle(locPrefix, locStyle)
	if curX+locW > maxX {
		locText := ellipsizeStyle(canvas, locPrefix, max(0, maxX-curX), locStyle)
		canvas.Label(locText, ui.Rect{X: curX, Y: labelY, Width: max(0, maxX-curX), Height: labelH}, locStyle)
		return
	}
	canvas.Label(locPrefix, ui.Rect{X: curX, Y: labelY, Width: locW + 2, Height: labelH}, locStyle)
	curX += locW

	prefix := preview[:pStart]
	matchText := preview[pStart:pEnd]
	suffix := preview[pEnd:]
	remW := max(0, maxX-curX)
	if remW <= 0 {
		return
	}

	matchW := canvas.TextWidthStyle(matchText, matchStyle)
	if prefix != "" {
		prefixW := canvas.TextWidthStyle(prefix, bodyStyle)
		maxPrefixW := remW
		if matchW > 0 {
			reservedMatch := min(matchW+6, remW*0.65)
			maxPrefixW = max(0, remW-reservedMatch)
		}
		drawPrefix := prefix
		if prefixW > maxPrefixW {
			drawPrefix = ellipsizeLeftStyle(canvas, prefix, maxPrefixW, bodyStyle)
			prefixW = canvas.TextWidthStyle(drawPrefix, bodyStyle)
		}
		if drawPrefix != "" && prefixW > 0 {
			canvas.Label(drawPrefix, ui.Rect{X: curX, Y: labelY, Width: prefixW + 2, Height: labelH}, bodyStyle)
			curX += prefixW
		}
	}

	remW = max(0, maxX-curX)
	if remW <= 0 {
		return
	}
	drawMatch := matchText
	drawMatchW := matchW
	if drawMatchW > remW {
		drawMatch = ellipsizeStyle(canvas, matchText, remW, matchStyle)
		drawMatchW = canvas.TextWidthStyle(drawMatch, matchStyle)
	}
	if drawMatch != "" && drawMatchW > 0 {
		pillX := max(rowRect.X+4, curX-2)
		pillW := min(maxX-pillX+2, drawMatchW+4)
		canvas.Rounded(ui.Rect{X: pillX, Y: rowRect.Y + 9, Width: max(0, pillW), Height: 20}, radiusSM, palette.accent.WithAlpha(0.20))
		canvas.Label(drawMatch, ui.Rect{X: curX, Y: labelY, Width: drawMatchW + 2, Height: labelH}, matchStyle)
		curX += drawMatchW
	}

	remW = max(0, maxX-curX)
	if suffix != "" && remW > 4 {
		drawSuffix := ellipsizeStyle(canvas, suffix, remW, bodyStyle)
		if drawSuffix != "" {
			canvas.Label(drawSuffix, ui.Rect{X: curX, Y: labelY, Width: remW, Height: labelH}, bodyStyle)
		}
	}
}

func (state *model) paintWorkspaceSearch(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	search := &state.workspaceSearch
	local := state.local
	state.tree.rect = ui.Rect{}
	canvas.Fill(bounds, palette.sidebar)
	canvas.Fill(ui.Rect{X: bounds.Width - 1, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
	// Full-height sidebar topbar matching main window header
	paintSidebarBrand(canvas, palette, bounds, local, 42)
	iconButton(canvas, sidebarToggleID, icons.PanelLeft, "", state.keybindingHint(local("收起侧边栏", "Hide sidebar"), keybindings.ViewSidebar), ui.Rect{X: bounds.Width - 36, Y: (topBarHeight - 26) / 2, Width: 26, Height: 26}, true, false, palette, func() { state.sidebar = false })

	headerY := bounds.Y + topBarHeight + 6
	iconButton(canvas, workspaceBackID, icons.ArrowLeft, "", local("返回文件树", "Back to files"), ui.Rect{X: 8, Y: headerY, Width: 26, Height: 26}, false, false, palette, state.closeWorkspaceSearch)
	canvas.Label(local("工作区全文搜索", "Search Workspace"), ui.Rect{X: 38, Y: headerY, Width: max(0, bounds.Width-76), Height: 26}, gfx.TextStyle{Size: palette.textSize(12.5), Weight: gfx.WeightSemibold, Color: palette.ink})
	toggleIcon := icons.ChevronRight
	if search.replaceOpen {
		toggleIcon = icons.ChevronDown
	}
	iconButton(canvas, workspaceReplaceToggleID, toggleIcon, "", local("替换", "Replace"), ui.Rect{X: bounds.Width - 36, Y: headerY, Width: 26, Height: 26}, search.replaceOpen, false, palette, func() {
		search.replaceOpen = !search.replaceOpen
		if !search.replaceOpen && search.editingReplace {
			search.setEditingReplace(false)
			state.focusRequest, state.focusReset = workspaceQueryID, true
		}
		state.invalidator.Invalidate()
	})

	inputRect := ui.Rect{X: 10, Y: headerY + 32, Width: bounds.Width - 20, Height: 28}
	inputTheme := theme
	inputTheme.Metrics.FontSizeM = palette.textSize(12)
	queryValue := search.currentQueryText()
	replaceValue := search.currentReplaceText()
	if !search.editingReplace {
		search.rect = inputRect
		focused := canvas.Focused() == workspaceQueryID
		components.PaintInput(canvas, inputTheme, inputRect, components.InputSnapshot{
			ID: workspaceQueryID, Label: local("搜索工作区内容", "Search workspace content"), Value: queryValue, Placeholder: local("搜索文件内容…", "Search in files…"), Focused: focused,
			PlatformEditing: focused && queryValue != "", ShowCaret: false,
		})
	} else {
		paintInactiveWorkspaceInput(canvas, workspaceQuerySwitchID, inputRect, local("搜索工作区内容", "Search workspace content"), queryValue, local("搜索文件内容…", "Search in files…"), palette)
		if canvas.Clicked(workspaceQuerySwitchID) {
			search.setEditingReplace(false)
			state.focusRequest, state.focusReset = workspaceQueryID, true
			state.invalidator.Invalidate()
		}
	}

	y := headerY + 66
	if search.replaceOpen {
		replaceRect := ui.Rect{X: 10, Y: y, Width: bounds.Width - 20, Height: 28}
		if search.editingReplace {
			search.rect = replaceRect
			focused := canvas.Focused() == workspaceQueryID
			components.PaintInput(canvas, inputTheme, replaceRect, components.InputSnapshot{
				ID: workspaceQueryID, Label: local("替换文本", "Replacement text"), Value: replaceValue, Placeholder: local("替换为…", "Replace with…"), Focused: focused,
				PlatformEditing: focused && replaceValue != "", ShowCaret: false,
			})
		} else {
			paintInactiveWorkspaceInput(canvas, workspaceReplaceInputID, replaceRect, local("替换文本", "Replacement text"), replaceValue, local("替换为…", "Replace with…"), palette)
			if canvas.Clicked(workspaceReplaceInputID) {
				search.setEditingReplace(true)
				state.focusRequest, state.focusReset = workspaceQueryID, true
				state.invalidator.Invalidate()
			}
		}
		y += 34
	}

	rerunSearch := func() {
		options := search.query
		options.Query = search.currentQueryText()
		options.OpenBuffers = nil
		state.startWorkspaceSearch(state.session.Root, options)
		search.scroll = 0
		state.invalidator.Invalidate()
	}
	chip := func(id gfx.ID, caption, label string, x, w float32, active bool, toggle func()) {
		paintStyledButton(canvas, id, caption, label, gfx.Icon{}, ui.Rect{X: x, Y: y, Width: w, Height: 24}, btnGhost, active, false, palette, toggle)
	}
	chip(workspaceCaseID, "Aa", local("区分大小写", "Match case"), 10, 30, search.query.CaseSensitive, func() {
		search.query.CaseSensitive = !search.query.CaseSensitive
		if queryValue != "" {
			rerunSearch()
		}
	})
	chip(workspaceRegexID, ".*", local("正则表达式", "Regular expression"), 42, 30, search.query.Regex, func() {
		search.query.Regex = !search.query.Regex
		if queryValue != "" {
			rerunSearch()
		}
	})
	chip(workspaceOnlyID, "MD", local("仅 Markdown", "Markdown only"), 74, 34, search.query.MarkdownOnly, func() {
		search.query.MarkdownOnly = !search.query.MarkdownOnly
		if queryValue != "" {
			rerunSearch()
		}
	})
	iconButton(canvas, workspaceRunID, icons.Search, "", local("运行工作区搜索", "Run search"), ui.Rect{X: bounds.Width - 64, Y: y, Width: 26, Height: 24}, false, false, palette, rerunSearch)
	iconButton(canvas, workspaceStopID, icons.X, "", local("取消搜索", "Cancel search"), ui.Rect{X: bounds.Width - 36, Y: y, Width: 26, Height: 24}, false, false, palette, func() {
		state.workspaceSearch.cancelWorkspaceSearch()
		search.error = local("搜索已取消", "Search canceled")
	})

	divY := y + 30
	if search.replaceOpen {
		previewRect := ui.Rect{X: 10, Y: y + 30, Width: bounds.Width - 20, Height: 26}
		paintStyledButton(canvas, workspaceReplacePreviewID, local("对比替换", "Diff Replace"), local("替换所有匹配", "Replace all matches"), gfx.Icon{}, previewRect, btnPrimary, false, queryValue == "", palette, func() {
			id, title, items, notice, err := search.buildReplaceChangeset(
				state.session.Root, state.session.Tabs, state.documentComposing, state.local,
			)
			if err != nil {
				search.error = err.Error()
				state.message = err.Error()
				state.showToast(err.Error(), err.Error())
			} else if len(items) == 0 {
				search.error = notice
				state.message = notice
				state.showToast(notice, notice)
			} else {
				search.error = ""
				if eqErr := state.enqueueWorkspaceChangeset(id, title, items); eqErr != nil {
					search.error = eqErr.Error()
					state.message = eqErr.Error()
					state.showToast(eqErr.Error(), eqErr.Error())
				}
			}
			state.invalidator.Invalidate()
		})
		divY = y + 62
	}

	canvas.Fill(ui.Rect{X: 10, Y: divY, Width: bounds.Width - 20, Height: 1}, palette.border)
	search.resultsRect = ui.Rect{X: 6, Y: divY + 6, Width: bounds.Width - 12, Height: max(0, bounds.Y+bounds.Height-divY-34)}
	search.resultsHeight = 0
	previous := ""
	for _, hit := range search.results {
		if hit.Path != previous {
			search.resultsHeight += 24
			previous = hit.Path
		}
		search.resultsHeight += 42
	}
	search.scroll = min(search.scroll, max(0, search.resultsHeight-search.resultsRect.Height))
	canvas.Clip(search.resultsRect)
	rowY := search.resultsRect.Y - search.scroll
	previous = ""
	for index, hit := range search.results {
		if hit.Path != previous {
			if rowY+24 >= search.resultsRect.Y && rowY < search.resultsRect.Y+search.resultsRect.Height {
				headerW := search.resultsRect.Width - 16
				if hit.FromBuffer {
					badge := local("未保存", "Unsaved")
					badgeStyle := gfx.TextStyle{Size: palette.textSize(9.5), Weight: gfx.WeightMedium, Color: palette.accent}
					badgeW := canvas.TextWidthStyle(badge, badgeStyle) + 10
					badgeX := max(12, search.resultsRect.X+search.resultsRect.Width-badgeW-6)
					headerW = max(0, badgeX-18)
					pill := ui.Rect{X: badgeX, Y: rowY + 4, Width: badgeW, Height: 16}
					canvas.Rounded(pill, radiusSM, palette.accent.WithAlpha(0.14))
					canvas.Label(badge, ui.Rect{X: pill.X + 5, Y: pill.Y, Width: badgeW - 6, Height: 16}, badgeStyle)
				}
				canvas.Label(ellipsize(canvas, hit.Relative, headerW, palette.textSize(11)), ui.Rect{X: 12, Y: rowY, Width: headerW, Height: 24}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.inkSecondary})
			}
			rowY += 24
			previous = hit.Path
		}
		if rowY+42 >= search.resultsRect.Y && rowY < search.resultsRect.Y+search.resultsRect.Height {
			rowRect := ui.Rect{X: 8, Y: rowY, Width: bounds.Width - 16, Height: 38}
			if canvas.Hovered() == workspaceResultRows.At(index) {
				canvas.Rounded(rowRect, radiusSM, palette.hover)
			}
			caption := local("文件名匹配", "Filename match")
			if !hit.FileName {
				caption = strconv.Itoa(hit.Line) + ":" + strconv.Itoa(hit.Column) + "  " + strings.TrimSpace(hit.Preview)
			}
			color := palette.ink
			if workspace.KindOf(hit.Path) == workspace.UnsupportedKind {
				color = palette.muted
			}
			paintWorkspaceResultPreview(canvas, palette, rowRect, hit, caption, color)
			canvas.HitWithOptions(workspaceResultRows.At(index), rowRect, caption, gfx.HitOptions{
				Role: gfx.RoleButton, Disabled: workspace.KindOf(hit.Path) == workspace.UnsupportedKind, Hint: local("打开第 ", "Open line ") + strconv.Itoa(hit.Line),
			})
			if canvas.Clicked(workspaceResultRows.At(index)) {
				state.openWorkspaceResult(hit)
			}
		}
		rowY += 42
	}
	canvas.Unclip()
	status := local("输入关键词开始搜索", "Type to search workspace")
	switch {
	case search.searching:
		status = local("搜索中… ", "Searching… ") + strconv.Itoa(len(search.results))
	case search.error != "":
		status = search.error
	case len(search.results) > 0:
		status = strconv.Itoa(len(search.results)) + local(" 个结果", " matches")
		if search.truncated {
			status = local("前 ", "First ") + status
		}
	case strings.TrimSpace(queryValue) != "":
		status = local("无匹配结果", "No matches")
	}
	canvas.Label(ellipsize(canvas, status, bounds.Width-24, palette.textSize(11)), ui.Rect{X: 12, Y: bounds.Y + bounds.Height - 24, Width: bounds.Width - 24, Height: 20}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
}
