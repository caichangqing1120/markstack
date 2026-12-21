package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"markstack/internal/workspace/treeindex"
)

func paintSidebarBrand(canvas *gfx.Canvas, palette colors, bounds ui.Rect, local func(string, string) string, reserveRight float32) {
	leading, _ := canvas.TitlebarInsets()
	if leading != 0 {
		return
	}
	brandRight := bounds.Width - reserveRight
	if brandRight < 36 {
		return
	}
	canvas.DrawIcon(icons.MarkstackMark, ui.Rect{X: 12, Y: (topBarHeight - 16) / 2, Width: 16, Height: 16}, palette.accent)
	if labelW := brandRight - 34; labelW >= 24 {
		brand := local("墨栈 MarkStack", "MarkStack")
		canvas.Label(ellipsizeWeight(canvas, brand, labelW, palette.textSize(12.5), gfx.WeightSemibold), ui.Rect{X: 34, Y: 0, Width: labelW, Height: topBarHeight}, gfx.TextStyle{Size: palette.textSize(12.5), Weight: gfx.WeightSemibold, Color: palette.ink})
	}
}
func tabDisplayLabels(tabs []*session.Document, local func(string, string) string) []string {
	labels := make([]string, len(tabs))
	if len(tabs) == 0 {
		return labels
	}
	diskGroups := make(map[string][]int)
	diskBases := make(map[string]bool)
	for i, doc := range tabs {
		if doc == nil {
			continue
		}
		labels[i] = doc.Title
		if doc.Path != "" {
			base := strings.ToLower(recentPathBase(filepath.Clean(doc.Path)))
			diskGroups[base] = append(diskGroups[base], i)
			diskBases[base] = true
			if doc.Title != "" {
				diskBases[strings.ToLower(doc.Title)] = true
			}
		}
	}
	for _, indices := range diskGroups {
		if len(indices) <= 1 {
			continue
		}
		paths := make([]string, len(indices))
		for k, idx := range indices {
			paths[k] = tabs[idx].Path
		}
		disambiguated := sidebarRecentLabels(paths)
		for k, idx := range indices {
			if disambiguated[k] != "" {
				labels[idx] = disambiguated[k]
			}
		}
	}
	unsavedSuffix := local(" (未保存)", " (unsaved)")
	for i, doc := range tabs {
		if doc != nil && doc.Path == "" && diskBases[strings.ToLower(doc.Title)] {
			labels[i] = doc.Title + unsavedSuffix
		}
	}
	return labels
}
func tabTooltipHint(doc *session.Document, local func(string, string) string) string {
	if doc == nil {
		return ""
	}
	if doc.Path != "" {
		return doc.Path
	}
	return doc.Title + local("（未保存）", " (unsaved)")
}

const (
	autoCollapseWorkspaceThreshold = 200
	lazySubtreeScanLimit           = 2000
	lazySubtreeAutoCollapseLimit   = 60
)

func resetTreeForWorkspace(state *model) {
	state.tree.collapsed = make(map[string]bool)
	state.tree.lazyExpanded = nil
	state.tree.scroll = 0
	state.tree.resetTreeCache()
	if len(state.session.Nodes) > autoCollapseWorkspaceThreshold {
		for _, node := range state.session.Nodes {
			if node.Dir {
				state.tree.collapsed[node.Path] = true
			}
		}
	}
	if len(state.session.Nodes) >= workspace.MaxScanNodes {
		state.message = fmt.Sprintf(state.local("工作区文件较多，已跳过依赖/构建目录并仅加载前 %d 项（建议打开具体子目录）", "Large workspace: skipped dependency/build folders and loaded first %d items (consider opening a subfolder)"), workspace.MaxScanNodes)
	}
}
func toggleOrExpandTreeFolder(state *model, node workspace.Node) {
	state.tree.selection = node.Path
	if state.tree.collapsed == nil {
		state.tree.collapsed = make(map[string]bool)
	}
	wasCollapsed := state.tree.collapsed[node.Path]
	idx, childEnd, found := treeindex.FolderChildRange(state.session.Nodes, node.Path)
	hasChildren := found && childEnd > idx+1
	if wasCollapsed || !hasChildren {
		if !hasChildren && found {
			if subNodes, err := workspace.ScanSubtree(node.Path, node.Depth+1, lazySubtreeScanLimit); err == nil {
				if len(subNodes) > lazySubtreeAutoCollapseLimit {
					for _, sub := range subNodes {
						if sub.Dir && sub.Depth > node.Depth {
							state.tree.collapsed[sub.Path] = true
						}
					}
				}
				state.session.Nodes = treeindex.SpliceSubtree(state.session.Nodes, idx, subNodes, len(subNodes) < lazySubtreeScanLimit)
				if state.tree.lazyExpanded == nil {
					state.tree.lazyExpanded = make(map[string]bool)
				}
				state.tree.lazyExpanded[node.Path] = true
				state.tree.collapsed[node.Path] = false
				state.tree.invalidateTreeCache()
				return
			}
		}
		if wasCollapsed {
			state.tree.collapsed[node.Path] = false
			state.tree.invalidateTreeCache()
			return
		}
	}
	state.tree.collapsed[node.Path] = !wasCollapsed
	state.tree.invalidateTreeCache()
}
func mergeLazyExpandedSubtrees(state *model, scanned []workspace.Node) []workspace.Node {
	return treeindex.MergeLazyExpanded(scanned, state.tree.collapsed, state.tree.lazyExpanded, lazySubtreeScanLimit, workspace.ScanSubtree)
}
func visibleTreeRowRange(count int, scroll, viewportH, rowH float32) (int, int) {
	if count <= 0 || viewportH <= 0 || rowH <= 0 {
		return 0, 0
	}
	first := int(math.Floor(float64(scroll/rowH))) - 1
	if first < 0 {
		first = 0
	}
	if first >= count {
		return count, count
	}
	last := int(math.Ceil(float64((scroll+viewportH)/rowH))) + 1
	if last > count {
		last = count
	}
	if last < first {
		last = first
	}
	return first, last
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

	// Full-height sidebar topbar: macOS traffic lights occupy leading area; on Windows/Linux show draggable brand mark.
	reserveRight := float32(42)
	if state.session.Root == "" {
		reserveRight = 72
	}
	paintSidebarBrand(canvas, palette, bounds, local, reserveRight)
	iconButton(canvas, sidebarToggleID, icons.PanelLeft, "", state.keybindingHint(local("收起侧边栏", "Hide sidebar"), keybindings.ViewSidebar), ui.Rect{X: bounds.Width - 36, Y: (topBarHeight - 26) / 2, Width: 26, Height: 26}, true, false, palette, func() { state.sidebar = false })

	const footerHeight = float32(40)
	footerTop := bounds.Y + bounds.Height - footerHeight
	searchHint := state.keybindingHint(local("筛选文件名", "Filter files"), keybindings.SearchFilename)

	if state.session.Root == "" {
		iconButton(canvas, workspaceOpenID, icons.Search, "", local("工作区全文搜索", "Search workspace content"), ui.Rect{X: bounds.Width - 66, Y: (topBarHeight - 26) / 2, Width: 26, Height: 26}, false, false, palette, state.openWorkspaceSearch)
		state.tree.nameRect = ui.Rect{}
		emptyTop := float32(topBarHeight + 8)
		query := state.search.String()
		if canvas.Focused() == searchID || state.focusRequest == searchID || query != "" {
			searchW := max(40, bounds.Width-20)
			if query != "" {
				searchW = max(40, bounds.Width-46)
			}
			searchBounds := ui.Rect{X: 10, Y: topBarHeight + 6, Width: searchW, Height: 28}
			searchTheme := theme
			searchTheme.Metrics.FontSizeM = palette.textSize(12)
			focused := canvas.Focused() == searchID
			components.PaintInput(canvas, searchTheme, searchBounds, components.InputSnapshot{
				ID: searchID, Label: local("筛选文件名", "Filter files"), Hint: searchHint, Value: query, Placeholder: local("筛选文件…", "Filter files…"), Focused: focused,
				PlatformEditing: focused && query != "", ShowCaret: false,
			})
			if query != "" {
				iconButton(canvas, clearSearchID, icons.X, "", local("清空文件筛选", "Clear file filter"), ui.Rect{X: searchBounds.X + searchBounds.Width + 2, Y: searchBounds.Y, Width: 24, Height: 28}, false, false, palette, func() {
					state.search = text.NewEditor("")
					state.searchInput.Editor = state.search
					state.focusRequest = searchID
				})
			}
			emptyTop = searchBounds.Y + searchBounds.Height + 8
		}
		if len(state.session.Tabs) > 1 || state.session.Current() != nil && state.session.Current().Path != "" {
			emptyTop = state.paintStandaloneDocuments(canvas, palette, ui.Rect{X: 8, Y: emptyTop, Width: bounds.Width - 16})
		}
		state.tree.rect = ui.Rect{X: 8, Y: emptyTop, Width: bounds.Width - 16, Height: max(0, footerTop-emptyTop-8)}
		state.tree.paintEmpty(state, canvas, palette, state.tree.rect)
		state.visible = nil
		state.tree.paintFooter(state, canvas, palette, ui.Rect{X: 0, Y: footerTop, Width: bounds.Width - 1, Height: footerHeight})
		return
	}

	// Workspace header row: Folder switcher dropdown trigger + compact New File / New Folder / Refresh
	headerY := float32(topBarHeight + 6)
	state.tree.paintWorkspaceHeader(state, canvas, palette, bounds, headerY)

	// Unified search bar: single rounded filter container with leading search icon, optional clear button, and embedded [全文] pill
	searchY := headerY + 32
	query := state.search.String()
	focusedSearch := canvas.Focused() == searchID
	filterShell := ui.Rect{X: 10, Y: searchY, Width: max(76, bounds.Width-20), Height: 28}
	shellFill := palette.elevated.Mix(palette.sidebar, 0.25)
	shellBorder, shellStroke := palette.borderControl, float32(1)
	if focusedSearch {
		shellBorder, shellStroke = palette.accent, 1.5
		shellFill = palette.elevated
	}
	canvas.RoundedBorder(filterShell, radiusMD, shellStroke, shellBorder, shellFill)
	canvas.DrawIcon(icons.Search, ui.Rect{X: filterShell.X + 8, Y: searchY + 7.5, Width: 13, Height: 13}, palette.muted)

	fullLabel := local("全文", "All")
	fullFont := palette.textSize(11)
	fullPillW := max(32, canvas.TextWidthWeight(fullLabel, fullFont, gfx.WeightMedium)+12)
	fullPillRect := ui.Rect{X: filterShell.X + filterShell.Width - fullPillW - 4, Y: searchY + 4, Width: fullPillW, Height: 20}

	clearReserve := float32(0)
	if query != "" {
		clearReserve = 22
	}
	inputX := filterShell.X + 24
	inputW := max(28, fullPillRect.X-inputX-clearReserve-4)
	searchBounds := ui.Rect{X: inputX, Y: searchY + 1, Width: inputW, Height: 26}
	searchTheme := theme
	searchTheme.Metrics.FontSizeM = palette.textSize(12)
	searchTheme.Background = ui.Color{}
	searchTheme.Card = ui.Color{}
	searchTheme.Border = ui.Color{}
	searchTheme.Input = ui.Color{}
	searchTheme.Ring = ui.Color{}
	components.PaintInput(canvas, searchTheme, searchBounds, components.InputSnapshot{
		ID: searchID, Label: local("筛选文件名", "Filter files"), Hint: searchHint, Value: query, Placeholder: local("筛选文件…", "Filter files…"), Focused: focusedSearch,
		PlatformEditing: focusedSearch && query != "", ShowCaret: false,
	})
	if query != "" {
		iconButton(canvas, clearSearchID, icons.X, "", local("清空文件筛选", "Clear file filter"), ui.Rect{X: fullPillRect.X - 23, Y: searchY + 3, Width: 21, Height: 22}, false, false, palette, func() {
			state.search = text.NewEditor("")
			state.searchInput.Editor = state.search
			state.focusRequest = searchID
		})
	}
	pillFill := palette.well
	pillInk := palette.inkSecondary
	if canvas.Pressed() == workspaceOpenID {
		pillFill, pillInk = palette.pressed, palette.ink
	} else if canvas.Hovered() == workspaceOpenID {
		pillFill, pillInk = palette.hover, palette.ink
	}
	canvas.Rounded(fullPillRect, 5, pillFill)
	canvas.LabelCenter(fullLabel, fullPillRect, gfx.TextStyle{Size: fullFont, Weight: gfx.WeightMedium, Color: pillInk})
	if canvas.FocusVisible() == workspaceOpenID {
		canvas.RoundedBorder(fullPillRect, 5, 1.5, palette.accent, ui.Color{})
	}
	canvas.HitWithOptions(workspaceOpenID, fullPillRect, local("工作区全文搜索", "Search workspace content"), gfx.HitOptions{
		Role: gfx.RoleButton,
		Hint: local("工作区全文搜索", "Search workspace content"),
	})
	if canvas.Clicked(workspaceOpenID) {
		state.openWorkspaceSearch()
	}

	treeTop := state.paintTreeInlineInput(canvas, theme, palette, bounds.Width, searchY+34)
	treeTop = state.paintStandaloneDocuments(canvas, palette, ui.Rect{X: 6, Y: treeTop, Width: bounds.Width - 12})
	state.tree.rect = ui.Rect{X: 6, Y: treeTop, Width: bounds.Width - 12, Height: max(0, footerTop-treeTop-6)}
	state.visible = state.visibleNodes(query)
	rowH := palette.scaled(sidebarRowHeight)
	state.tree.scroll = max(0, min(state.tree.scroll, max(0, float32(len(state.visible))*rowH-state.tree.rect.Height)))

	// Determine which single row (if any) displays inline rename/trash actions on hover or keyboard focus (without permanently shrinking selected rows).
	hovered := canvas.Hovered()
	hoveredPath := ""
	if node, ok := resolveVisibleTreeNode(state.visible, hovered); ok {
		hoveredPath = node.Path
	} else if hovered == treeOpenRootID || hovered == treeRenameID || hovered == treeTrashID {
		hoveredPath = state.tree.actionNode
	}
	actionPath := hoveredPath
	if actionPath == "" {
		focused := canvas.Focused()
		if node, ok := resolveVisibleTreeNode(state.visible, focused); ok {
			actionPath = node.Path
		} else if focused == treeOpenRootID || focused == treeRenameID || focused == treeTrashID {
			actionPath = state.tree.actionNode
		}
	}
	state.tree.actionNode = actionPath

	canvas.Clip(state.tree.rect)
	firstRow, lastRow := visibleTreeRowRange(len(state.visible), state.tree.scroll, state.tree.rect.Height, rowH)
	fileIndex, folderIndex := 0, 0
	for i := 0; i < firstRow; i++ {
		if state.visible[i].Dir {
			folderIndex++
		} else {
			fileIndex++
		}
	}
	treeTheme := theme
	treeTheme.MutedForeground = ui.Color{}
	treeTheme.Accent = palette.navSelected
	tree := components.BeginTree(canvas, treeTheme, ui.Rect{
		X: state.tree.rect.X, Y: state.tree.rect.Y - state.tree.scroll + float32(firstRow)*rowH,
		Width: state.tree.rect.Width, Height: max(0, float32(lastRow-firstRow)*rowH),
	}).RowHeight(rowH).Indent(13)
	textSize := palette.textSize(12.5)
	for i := firstRow; i < lastRow; i++ {
		node := state.visible[i]
		showActions := node.Path != "" && node.Path == actionPath
		rightReserve := float32(8)
		if showActions {
			if node.Dir {
				rightReserve = 76
			} else {
				rightReserve = 52
			}
		}
		if node.Dir {
			index := folderIndex
			folderIndex++
			selected := state.tree.selection == node.Path
			expanded := !state.tree.collapsed[node.Path]
			mark := canvas.Mark()
			row := tree.Item(components.TreeItem{
				ID: folderRows.At(index), DisclosureID: folderRows.At(index + 100000), Label: node.Name,
				Depth: uint8(max(node.Depth-1, 0)), Branch: true, Expanded: expanded, Selected: selected,
			})
			canvas.HintSince(mark, folderRows.At(index), node.Path)
			targetAngle := float32(0)
			if expanded {
				targetAngle = float32(math.Pi / 2)
			}
			angle := state.viewport.Motion.Step(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "tree-chev:"+node.Path, targetAngle, 140*time.Millisecond)
			chevColor := palette.muted
			if selected {
				chevColor = palette.accent
			}
			chevBox := ui.Rect{
				X:      row.Disclosure.X + (row.Disclosure.Width-13)/2,
				Y:      row.Disclosure.Y + (row.Disclosure.Height-13)/2,
				Width:  13,
				Height: 13,
			}
			canvas.DrawIconTransformed(icons.ChevronRight, chevBox, chevColor, gfx.IconTransform{Rotate: angle})
			icon := icons.Folder
			if expanded {
				icon = icons.FolderOpen
			}
			iconColor := palette.muted
			textColor := palette.ink
			if selected {
				iconColor = palette.accent
			}
			canvas.DrawIcon(icon, ui.Rect{X: row.Content.X + 2, Y: row.Content.Y + (row.Content.Height-iconSizeMD)/2, Width: iconSizeMD, Height: iconSizeMD}, iconColor)
			count := state.tree.folderDocumentCount(node.Path)
			countLabel := strconv.Itoa(count.Count)
			if !count.Complete {
				countLabel += "+"
			}
			countWidth := canvas.TextWidth(countLabel, palette.textSize(10)) + 10
			labelRect := ui.Rect{X: row.Content.X + 27, Y: row.Content.Y, Width: max(0, row.Content.Width-27-rightReserve-countWidth), Height: row.Content.Height}
			canvas.Label(ellipsizeWeight(canvas, node.Name, labelRect.Width, textSize, gfx.WeightMedium), labelRect, gfx.TextStyle{Size: textSize, Weight: gfx.WeightMedium, Color: textColor})
			canvas.LabelCenter(countLabel, ui.Rect{X: row.Content.Right() - rightReserve - countWidth, Y: row.Content.Y, Width: countWidth, Height: row.Content.Height}, gfx.TextStyle{Size: palette.textSize(10), Color: palette.muted})
			if showActions {
				paintTreeRowActions(state, canvas, palette, ui.Rect{X: state.tree.rect.X, Y: row.Content.Y, Width: state.tree.rect.Width, Height: row.Content.Height}, node.Path, true)
			}
			if canvas.Clicked(folderRows.At(index)) || canvas.Clicked(folderRows.At(index+100000)) {
				toggleOrExpandTreeFolder(state, node)
			}
			continue
		}
		index := fileIndex
		fileIndex++
		isCurrent := state.session.Current() != nil && state.session.Current().Path == node.Path
		selected := isCurrent || state.tree.selection == node.Path
		mark := canvas.Mark()
		row := tree.Item(components.TreeItem{ID: fileRows.At(index), Label: node.Name, Depth: uint8(node.Depth), Selected: selected})
		canvas.HintSince(mark, fileRows.At(index), node.Path)
		icon := icons.FileText
		if workspace.KindOf(node.Path) == workspace.CodeKind {
			icon = icons.FileCode2
		}
		iconColor, textColor, weight := palette.muted, palette.ink, float32(gfx.WeightRegular)
		if isCurrent {
			iconColor, textColor, weight = palette.accent, palette.ink, gfx.WeightMedium
		}
		canvas.DrawIcon(icon, ui.Rect{X: row.Content.X + 4, Y: row.Content.Y + (row.Content.Height-iconSizeMD)/2, Width: iconSizeMD, Height: iconSizeMD}, iconColor)
		labelRect := ui.Rect{X: row.Content.X + 29, Y: row.Content.Y, Width: max(0, row.Content.Width-29-rightReserve), Height: row.Content.Height}
		canvas.Label(ellipsizeWeight(canvas, state.navigationDocumentTitle(node.Name), labelRect.Width, textSize, weight), labelRect, gfx.TextStyle{Size: textSize, Weight: weight, Color: textColor})
		if showActions {
			paintTreeRowActions(state, canvas, palette, ui.Rect{X: state.tree.rect.X, Y: row.Content.Y, Width: state.tree.rect.Width, Height: row.Content.Height}, node.Path, false)
		}
		if canvas.Clicked(fileRows.At(index)) {
			state.tree.selection = node.Path
			state.openFile(node.Path)
		}
	}
	canvas.Unclip()
	state.tree.paintFooter(state, canvas, palette, ui.Rect{X: 0, Y: footerTop, Width: bounds.Width - 1, Height: footerHeight})
}
func (t *fileTreeController) paintFooter(state *model, canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	local := state.local
	canvas.Fill(ui.Rect{X: bounds.X + 10, Y: bounds.Y, Width: max(0, bounds.Width-20), Height: 1}, palette.border)
	half := (bounds.Width - 20) / 2
	btnY := bounds.Y + (bounds.Height-26)/2
	paintStyledButton(canvas, sidebarRecentID, local("最近", "Recent"), local("最近打开", "Open recent"), icons.History, ui.Rect{X: bounds.X + 8, Y: btnY, Width: half - 2, Height: 26}, btnGhost, state.persistence.recentOpen, false, palette, func() {
		if state.persistence.recentOpen {
			state.persistence.recentOpen = false
		} else {
			state.openRecentPanel()
		}
	})
	paintStyledButton(canvas, sidebarMediaID, local("图片", "Media"), local("图片资源管理", "Manage workspace images"), icons.Image, ui.Rect{X: bounds.X + 12 + half, Y: btnY, Width: half - 2, Height: 26}, btnGhost, state.media.manager.open, false, palette, func() {
		if state.media.manager.open {
			state.media.manager.open = false
		} else {
			state.openMediaManager()
		}
	})
}
