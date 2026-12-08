package main

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/workspace"
)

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
	canvas.Label(local("工作区全文搜索", "Search Workspace"), ui.Rect{X: 38, Y: headerY, Width: bounds.Width - 48, Height: 26}, gfx.TextStyle{Size: palette.textSize(12.5), Weight: gfx.WeightSemibold, Color: palette.ink})

	inputRect := ui.Rect{X: 10, Y: headerY + 32, Width: bounds.Width - 20, Height: 28}
	search.rect = inputRect
	inputTheme := theme
	inputTheme.Metrics.FontSizeM = palette.textSize(12)
	value := search.queryEditor.String()
	focused := canvas.Focused() == workspaceQueryID
	components.PaintInput(canvas, inputTheme, inputRect, components.InputSnapshot{
		ID: workspaceQueryID, Label: local("搜索工作区内容", "Search workspace content"), Value: value, Placeholder: local("搜索文件内容…", "Search in files…"), Focused: focused,
		PlatformEditing: focused && value != "", ShowCaret: false,
	})

	y := headerY + 66
	chip := func(id gfx.ID, caption, label string, x, w float32, active bool, toggle func()) {
		paintStyledButton(canvas, id, caption, label, gfx.Icon{}, ui.Rect{X: x, Y: y, Width: w, Height: 24}, btnGhost, active, false, palette, toggle)
	}
	chip(workspaceCaseID, "Aa", local("区分大小写", "Match case"), 10, 30, search.query.CaseSensitive, func() {
		search.query.CaseSensitive = !search.query.CaseSensitive
		if value != "" {
			state.runWorkspaceSearch()
		}
	})
	chip(workspaceRegexID, ".*", local("正则表达式", "Regular expression"), 42, 30, search.query.Regex, func() {
		search.query.Regex = !search.query.Regex
		if value != "" {
			state.runWorkspaceSearch()
		}
	})
	chip(workspaceOnlyID, "MD", local("仅 Markdown", "Markdown only"), 74, 34, search.query.MarkdownOnly, func() {
		search.query.MarkdownOnly = !search.query.MarkdownOnly
		if value != "" {
			state.runWorkspaceSearch()
		}
	})
	iconButton(canvas, workspaceRunID, icons.Search, "", local("运行工作区搜索", "Run search"), ui.Rect{X: bounds.Width - 64, Y: y, Width: 26, Height: 24}, false, false, palette, state.runWorkspaceSearch)
	iconButton(canvas, workspaceStopID, icons.X, "", local("取消搜索", "Cancel search"), ui.Rect{X: bounds.Width - 36, Y: y, Width: 26, Height: 24}, false, false, palette, func() {
		state.workspaceSearch.cancelWorkspaceSearch()
		search.error = local("搜索已取消", "Search canceled")
	})

	divY := y + 30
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
				canvas.Label(ellipsize(canvas, hit.Relative, search.resultsRect.Width-16, palette.textSize(11)), ui.Rect{X: 12, Y: rowY, Width: search.resultsRect.Width - 14, Height: 24}, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.inkSecondary})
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
			canvas.Label(ellipsize(canvas, caption, rowRect.Width-16, palette.textSize(11.5)), ui.Rect{X: rowRect.X + 8, Y: rowRect.Y + 4, Width: rowRect.Width - 16, Height: 30}, gfx.TextStyle{Size: palette.textSize(11.5), Color: color})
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
	case strings.TrimSpace(value) != "":
		status = local("无匹配结果", "No matches")
	}
	canvas.Label(ellipsize(canvas, status, bounds.Width-24, palette.textSize(11)), ui.Rect{X: 12, Y: bounds.Y + bounds.Height - 24, Width: bounds.Width - 24, Height: 20}, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
}
