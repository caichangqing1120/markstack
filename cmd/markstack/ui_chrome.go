package main

import (
	"fmt"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"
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
	state.tree.cachedVisible = nil
	state.tree.cacheNodesPtr = nil
	state.tree.cacheValid = false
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

func treeFolderChildRange(nodes []workspace.Node, folderPath string) (idx, childEnd int, found bool) {
	for i := range nodes {
		if nodes[i].Dir && nodes[i].Path == folderPath {
			depth := nodes[i].Depth
			end := i + 1
			for end < len(nodes) && nodes[end].Depth > depth {
				end++
			}
			return i, end, true
		}
	}
	return -1, -1, false
}

func toggleOrExpandTreeFolder(state *model, node workspace.Node) {
	state.tree.selection = node.Path
	if state.tree.collapsed == nil {
		state.tree.collapsed = make(map[string]bool)
	}
	wasCollapsed := state.tree.collapsed[node.Path]
	idx, childEnd, found := treeFolderChildRange(state.session.Nodes, node.Path)
	hasChildren := found && childEnd > idx+1
	if wasCollapsed || !hasChildren {
		if !hasChildren && found {
			if subNodes, err := workspace.ScanSubtree(node.Path, node.Depth+1, lazySubtreeScanLimit); err == nil {
				state.session.Nodes[idx].ChildrenComplete = len(subNodes) < lazySubtreeScanLimit
				if len(subNodes) > lazySubtreeAutoCollapseLimit {
					for _, sub := range subNodes {
						if sub.Dir && sub.Depth > node.Depth {
							state.tree.collapsed[sub.Path] = true
						}
					}
				}
				spliced := make([]workspace.Node, 0, len(state.session.Nodes)+len(subNodes))
				spliced = append(spliced, state.session.Nodes[:idx+1]...)
				spliced = append(spliced, subNodes...)
				spliced = append(spliced, state.session.Nodes[idx+1:]...)
				state.session.Nodes = spliced
				if state.tree.lazyExpanded == nil {
					state.tree.lazyExpanded = make(map[string]bool)
				}
				state.tree.lazyExpanded[node.Path] = true
				state.tree.collapsed[node.Path] = false
				state.tree.cacheValid = false
				return
			}
		}
		if wasCollapsed {
			state.tree.collapsed[node.Path] = false
			state.tree.cacheValid = false
			return
		}
	}
	state.tree.collapsed[node.Path] = !wasCollapsed
	state.tree.cacheValid = false
}

func mergeLazyExpandedSubtrees(state *model, scanned []workspace.Node) []workspace.Node {
	if len(state.tree.lazyExpanded) == 0 {
		return scanned
	}
	paths := make([]string, 0, len(state.tree.lazyExpanded))
	for p := range state.tree.lazyExpanded {
		paths = append(paths, p)
	}
	slices.SortFunc(paths, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	nodes := scanned
	for _, path := range paths {
		idx, childEnd, found := treeFolderChildRange(nodes, path)
		if !found {
			delete(state.tree.lazyExpanded, path)
			continue
		}
		if state.tree.collapsed[path] || childEnd > idx+1 {
			continue
		}
		subNodes, err := workspace.ScanSubtree(path, nodes[idx].Depth+1, lazySubtreeScanLimit)
		if err != nil {
			continue
		}
		nodes[idx].ChildrenComplete = len(subNodes) < lazySubtreeScanLimit
		spliced := make([]workspace.Node, 0, len(nodes)+len(subNodes))
		spliced = append(spliced, nodes[:idx+1]...)
		spliced = append(spliced, subNodes...)
		spliced = append(spliced, nodes[idx+1:]...)
		nodes = spliced
	}
	return nodes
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
		state.paintEmptySidebar(canvas, palette, state.tree.rect)
		state.visible = nil
		state.paintSidebarFooter(canvas, palette, ui.Rect{X: 0, Y: footerTop, Width: bounds.Width - 1, Height: footerHeight})
		return
	}

	// Workspace header row: Folder switcher dropdown trigger + compact New File / New Folder / Refresh
	headerY := float32(topBarHeight + 6)
	paintSidebarWorkspaceHeader(state, canvas, palette, bounds, headerY)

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
			angle := state.motion.step(canvas, "tree-chev:"+node.Path, targetAngle, 140*time.Millisecond)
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
			count := state.tree.documentCounts[node.Path]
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
	state.paintSidebarFooter(canvas, palette, ui.Rect{X: 0, Y: footerTop, Width: bounds.Width - 1, Height: footerHeight})
}

func (state *model) paintSidebarFooter(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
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

var emptySidebarOpenID = controlTree.ID(page, "empty-sidebar-open-folder")

func (state *model) paintEmptySidebar(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	local := state.local
	center := bounds.X + bounds.Width/2
	recents := state.persistence.recents.Workspaces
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
		labels := sidebarRecentLabels(recents)
		for i, wsPath := range recents {
			row := ui.Rect{X: bounds.X + 6, Y: curY, Width: bounds.Width - 12, Height: 26}
			removeSize := float32(22)
			removeRect := ui.Rect{X: row.X + row.Width - removeSize - 2, Y: row.Y + (row.Height-removeSize)/2, Width: removeSize, Height: removeSize}
			openRect := ui.Rect{X: row.X, Y: row.Y, Width: max(0, removeRect.X-row.X), Height: row.Height}
			id := emptyRecentRows.At(i)
			removeID := emptyRecentRemoveIDs.At(i)
			rowHovered := canvas.Hovered() == id || canvas.Hovered() == removeID
			showRemove := rowHovered || canvas.FocusVisible() == id || canvas.FocusVisible() == removeID
			if rowHovered {
				canvas.Rounded(row, radiusSM, palette.hover)
			}
			canvas.DrawIcon(icons.Folder, ui.Rect{X: row.X + 8, Y: row.Y + 6, Width: 14, Height: 14}, palette.muted)
			labelW := max(0, row.Width-32)
			if showRemove {
				labelW = max(0, removeRect.X-(row.X+27)-4)
			}
			canvas.Label(ellipsize(canvas, labels[i], labelW, palette.textSize(12)), ui.Rect{X: row.X + 27, Y: row.Y, Width: labelW, Height: row.Height}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.inkSecondary})
			if canvas.FocusVisible() == id {
				canvas.RoundedBorder(openRect, radiusSM, 1.5, palette.accent, ui.Color{})
			}
			canvas.HitWithOptions(id, openRect, labels[i], gfx.HitOptions{Role: gfx.RoleButton, Hint: wsPath})
			if canvas.Clicked(id) {
				target := wsPath
				canvas.AfterPaint(func() { state.openRecentWorkspace(target) })
			}
			removeLabel := local("从最近列表移除 ", "Remove from recent ") + labels[i]
			removeHint := local("仅从最近列表移除，不删除本地文件夹", "Remove from recent list only; keeps folder on disk")
			if paintRecentRemoveButton(canvas, removeID, removeRect, 5, showRemove, removeLabel, removeHint, palette) {
				target := wsPath
				canvas.AfterPaint(func() { removeRecentWithFeedback(state, target, false) })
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
	nodes := state.session.Nodes
	var nodesPtr *workspace.Node
	firstPath, lastPath := "", ""
	if len(nodes) > 0 {
		nodesPtr = unsafe.SliceData(nodes)
		firstPath = nodes[0].Path
		lastPath = nodes[len(nodes)-1].Path
	}
	t := &state.tree
	if t.cacheValid && t.cacheRoot == state.session.Root && t.cacheQuery == query &&
		t.cachePruneEmpty == state.preferences.PruneEmptyFolders &&
		t.cacheNodesPtr == nodesPtr && t.cacheNodesLen == len(nodes) &&
		t.cacheFirstPath == firstPath && t.cacheLastPath == lastPath {
		return t.cachedVisible
	}
	t.documentCounts = countVisibleDocuments(nodes)
	var shown []workspace.Node
	if query != "" {
		ancestors := make(map[string]bool)
		matched := make([]bool, len(nodes))
		for i, node := range nodes {
			if node.Dir || !strings.Contains(strings.ToLower(node.Name), query) {
				continue
			}
			matched[i] = true
			for dir := filepath.Dir(node.Path); dir != state.session.Root && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
				ancestors[dir] = true
			}
		}
		for i, node := range nodes {
			if node.Dir && ancestors[node.Path] || matched[i] {
				shown = append(shown, node)
			}
		}
	} else {
		shown = make([]workspace.Node, 0, len(nodes))
		collapsedDepth := 0
		for _, node := range nodes {
			if node.Dir && state.preferences.PruneEmptyFolders {
				count := t.documentCounts[node.Path]
				if count.Complete && count.Count == 0 {
					continue
				}
			}
			if collapsedDepth != 0 {
				if node.Depth > collapsedDepth {
					continue
				}
				collapsedDepth = 0
			}
			shown = append(shown, node)
			if node.Dir && state.tree.collapsed[node.Path] {
				collapsedDepth = node.Depth
			}
		}
	}
	t.cachedVisible = shown
	t.cacheValid = true
	t.cachePruneEmpty = state.preferences.PruneEmptyFolders
	t.cacheRoot = state.session.Root
	t.cacheQuery = query
	t.cacheNodesPtr = nodesPtr
	t.cacheNodesLen = len(nodes)
	t.cacheFirstPath = firstPath
	t.cacheLastPath = lastPath
	return shown
}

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
		if state.session.Active != state.chrome.tabLastActive || capacity != state.chrome.tabVisibleCap {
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
	state.chrome.tabVisibleCap = capacity
	state.chrome.tabLastActive = state.session.Active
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
		committed := current.Editor.CommittedString()
		// Avoid O(N) full-document re-indexing on every keystroke for huge (>=256 KiB) documents
		// while actively typing in a non-heading block or quiet chrome; refresh once typing settles.
		if len(committed) >= largeDocumentStatsThreshold && state.outlinePanel.documentID == current.ID && len(state.outlinePanel.entries) > 0 && state.outlinePanel.source != committed {
			if state.chrome.quietChrome || (state.mode == renderedMode && state.rich.active && state.rich.block.Kind != markdownedit.Heading) {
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
		!state.outline && !state.chrome.inPaperTOCHidden &&
		state.mode != splitMode && !state.panels.refPane.open &&
		state.preferences.EditorWidth != "full" &&
		editorWidth >= 1040 && headingCount >= 2
}

func reserveInlinePaperTOC(state *model, editorBounds ui.Rect) (railBounds, docBounds ui.Rect, entries []outlineEntry, active int, showRail bool) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() ||
		state.outline || state.chrome.inPaperTOCHidden ||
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
		state.chrome.inPaperTOCHidden = true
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

func paintInPaperTOCPopover(state *model, canvas *gfx.Canvas, palette colors, viewport ui.Rect, statusHeight float32) {
	if !state.chrome.inPaperTOCPopover {
		return
	}
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		state.chrome.inPaperTOCPopover = false
		return
	}
	entries, active := syncDocumentOutlines(state)
	local := state.local
	const width = float32(248)
	const pad = float32(10)
	const rowH = float32(27)
	maxRows := min(max(len(entries), 1), 10)
	height := 38 + float32(maxRows)*rowH + 10
	footerTop := viewport.Height - statusHeight
	x := float32(12)
	if state.sidebar {
		sidebarW, _ := state.paneWidths(viewport.Width)
		x = max(12, min(sidebarW+12, viewport.Width-width-12))
	}
	x = min(x, max(8, viewport.Width-width-12))
	y := max(topBarHeight+6, footerTop-height-8)
	box := ui.Rect{X: x, Y: y, Width: width, Height: height}

	canvas.PushLayer(layerDropdownMenu)
	defer canvas.PopLayer()
	canvas.HitWithOptions(inPaperTOCBackdropID, viewport, local("关闭目录卡片", "Close TOC popover"), gfx.HitOptions{
		Role:          gfx.RoleButton,
		Backdrop:      true,
		PassSecondary: true,
		SkipFocus:     true,
	})
	if canvas.Clicked(inPaperTOCBackdropID) {
		state.chrome.inPaperTOCPopover = false
		state.focusRequest = statusTOCToggleID
		return
	}
	paintPopoverSurface(canvas, palette, box)

	// Header + Dock Right action
	dockLabel := local("固定侧栏", "Pin right")
	dockFont := palette.textSize(10.5)
	dockW := canvas.TextWidthWeight(dockLabel, dockFont, gfx.WeightMedium) + 12
	dockRect := ui.Rect{X: box.X + width - pad - dockW, Y: box.Y + 8, Width: dockW, Height: 20}
	dockInk := palette.muted
	if canvas.Hovered() == inPaperTOCDockRightID {
		canvas.Rounded(dockRect, radiusSM, palette.hover)
		dockInk = palette.ink
	}
	canvas.LabelCenter(dockLabel, dockRect, gfx.TextStyle{Size: dockFont, Weight: gfx.WeightMedium, Color: dockInk})
	canvas.HitWithOptions(inPaperTOCDockRightID, dockRect, dockLabel, gfx.HitOptions{Role: gfx.RoleButton})
	if canvas.Clicked(inPaperTOCDockRightID) {
		state.chrome.inPaperTOCPopover = false
		state.outline = true
		state.aiChat.selected = false
		state.invalidator.Invalidate()
		return
	}

	canvas.Label(local("文档目录", "Contents"), ui.Rect{X: box.X + pad + 2, Y: box.Y + 8, Width: max(40, dockRect.X-(box.X+pad)-6), Height: 20}, gfx.TextStyle{
		Size:   palette.textSize(11.5),
		Weight: gfx.WeightSemibold,
		Color:  palette.ink,
	})
	canvas.Fill(ui.Rect{X: box.X + pad, Y: box.Y + 33, Width: width - 2*pad, Height: 1}, palette.border)

	rowsTop := box.Y + 38
	if len(entries) == 0 {
		canvas.LabelCenter(local("输入 # 标题 自动生成目录", "Add # Heading to build TOC"), ui.Rect{
			X: box.X + pad, Y: rowsTop, Width: width - 2*pad, Height: rowH,
		}, gfx.TextStyle{Size: palette.textSize(11.5), Color: palette.muted})
		return
	}
	startIdx := 0
	if len(entries) > maxRows && active > maxRows/2 {
		startIdx = min(len(entries)-maxRows, active-maxRows/2)
	}
	fontSize := palette.textSize(12)
	for i := startIdx; i < len(entries) && i-startIdx < maxRows; i++ {
		entry := entries[i]
		id := inPaperTOCPopRows.At(i)
		row := ui.Rect{X: box.X + 6, Y: rowsTop + float32(i-startIdx)*rowH, Width: width - 12, Height: rowH - 1}
		isActive := i == active
		hovered := canvas.Hovered() == id
		if isActive {
			canvas.Rounded(row, radiusSM, palette.selected)
			canvas.Rounded(ui.Rect{X: row.X + 2, Y: row.Y + 5, Width: 2, Height: row.Height - 10}, 1, palette.accent)
		} else if hovered {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		indent := float32(min(max(entry.Level-1, 0), 4)) * 9
		tx := row.X + 10 + indent
		tw := max(0, row.X+row.Width-tx-6)
		ink, weight := palette.inkSecondary, float32(gfx.WeightRegular)
		if entry.Level <= 2 {
			ink, weight = palette.ink, gfx.WeightMedium
		}
		if isActive {
			ink, weight = palette.accent, gfx.WeightMedium
		}
		canvas.Label(ellipsizeWeight(canvas, entry.Title, tw, fontSize, weight), ui.Rect{X: tx, Y: row.Y, Width: tw, Height: row.Height}, gfx.TextStyle{
			Size: fontSize, Weight: weight, Color: ink,
		})
		canvas.HitWithOptions(id, row, entry.Title, gfx.HitOptions{Role: gfx.RoleButton, Selected: isActive})
		if canvas.Clicked(id) {
			state.navigateOutline(i)
			state.chrome.inPaperTOCPopover = false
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
		paintModePill(statusUTF8CopyID, gfx.Icon{}, local("另存 UTF-8 副本", "Save UTF-8 Copy"), false, state.chrome.encodingFailureID == current.ID, state.saveUTF8Copy)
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
				state.chrome.inPaperTOCHidden = !state.chrome.inPaperTOCHidden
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

func autoSaveStatusDisplay(state *model) (label string, showSavedDot bool) {
	current := state.session.Current()
	hasSavedFile := current != nil && !current.Dirty() && current.Path != "" && !current.ReadOnly() && !state.hasCardDraft()
	if state.preferences.AutoSave {
		if hasSavedFile {
			return state.local("已保存", "Saved"), true
		}
		return state.local("自动保存", "Auto-save"), false
	}
	if hasSavedFile {
		return state.local("已保存 · 自动保存已关", "Saved · Auto-save off"), true
	}
	return state.local("自动保存已关", "Auto-save off"), false
}

func (state *model) autoSavePillWidth(canvas *gfx.Canvas, palette colors) float32 {
	size := state.uiSize(11)
	label, showDot := autoSaveStatusDisplay(state)
	extra := float32(12)
	if showDot {
		extra = 21
	}
	return canvas.TextWidth(label, size) + extra
}

func (state *model) paintAutoSavePill(canvas *gfx.Canvas, palette colors, x, y, width float32) {
	label, showDot := autoSaveStatusDisplay(state)
	height := palette.scaled(statusBarHeight)
	bounds := ui.Rect{X: x, Y: y + 3, Width: width, Height: max(18, height-6)}
	ink := palette.muted
	if canvas.Hovered() == topAutoSaveID {
		canvas.Rounded(bounds, radiusSM, palette.hover)
		ink = palette.ink
	}
	if canvas.FocusVisible() == topAutoSaveID {
		canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
	}
	tx := bounds.X + 6
	if showDot {
		dotCol := palette.success.WithAlpha(0.75)
		canvas.Rounded(ui.Rect{X: tx, Y: bounds.Y + (bounds.Height-5.5)/2, Width: 5.5, Height: 5.5}, 2.75, dotCol)
		tx += 9.5
	}
	canvas.Label(label, ui.Rect{X: tx, Y: bounds.Y, Width: max(0, bounds.Right()-tx-4), Height: bounds.Height}, gfx.TextStyle{
		Size:  state.uiSize(11),
		Color: ink,
	})
	canvas.HitWithOptions(topAutoSaveID, bounds, label, gfx.HitOptions{
		Role:    gfx.RoleSwitch,
		Checked: state.preferences.AutoSave,
		Hint:    state.local("点击切换自动保存", "Click to toggle auto-save"),
	})
	if canvas.Clicked(topAutoSaveID) {
		state.runFileMenuEditingAction(func() {
			next := state.preferences
			next.AutoSave = !next.AutoSave
			state.changeSettings(next)
		})
	}
}

func (state *model) recoveryStatusWarning() string {
	if state.persistence.recoveryLoadErr != nil {
		return state.local("恢复快照不可用：", "Recovery snapshot unavailable: ") + state.persistence.recoveryLoadErr.Error()
	}
	if state.persistence.recoveryWriteErr != nil {
		return state.local("恢复快照失败：", "Recovery snapshot failed: ") + state.persistence.recoveryWriteErr.Error()
	}
	return ""
}

func (state *model) paintRecoveryStatusWarning(canvas *gfx.Canvas, palette colors, size ui.Size, warning string) {
	canvas.PushLayer(layerStatusBar)
	defer canvas.PopLayer()
	statusH := palette.scaled(statusBarHeight)
	bounds := ui.Rect{Y: size.Height - statusH - 22, Width: size.Width, Height: 22}
	canvas.Clip(bounds)
	defer canvas.Unclip()
	canvas.Fill(bounds, palette.warningBg)
	canvas.Fill(ui.Rect{Y: bounds.Y, Width: bounds.Width, Height: 1}, palette.warning.WithAlpha(0.3))
	textSize := state.uiSize(11)
	textBounds := bounds.Inset(gfx.Insets{Left: 14, Right: 14})
	pending := state.persistence.recoveryWriter != nil && state.persistence.recoveryWriter.Pending()
	caption := state.local("重试备份", "Retry Backup")
	if pending {
		caption = state.local("备份中…", "Backing up…")
	}
	buttonWidth := canvas.TextWidth(caption, textSize) + 16
	button := ui.Rect{X: bounds.Right() - buttonWidth - 10, Y: bounds.Y + 1, Width: buttonWidth, Height: bounds.Height - 2}
	textBounds.Width = max(0, button.X-textBounds.X-8)
	paintStyledButton(canvas, controlTree.ID(page, "recovery-retry"), caption, caption, gfx.Icon{}, button, btnGhost, false, state.persistence.recoveryWriter == nil || pending, palette, state.retryBackupFromUI)
	canvas.Label(ellipsize(canvas, warning, textBounds.Width, textSize), textBounds, gfx.TextStyle{Size: textSize, Weight: gfx.WeightMedium, Color: palette.warning})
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
