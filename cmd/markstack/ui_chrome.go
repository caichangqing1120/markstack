package main

import (
	"fmt"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/icons"
	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/workspace"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unsafe"
)

var statusMessageID = controlTree.ID(page, "status-message")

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
		state.message = state.local(
			fmt.Sprintf("工作区文件较多，已跳过依赖/构建目录并仅加载前 %d 项（建议打开具体子目录）", workspace.MaxScanNodes),
			fmt.Sprintf("Large workspace: skipped dependency/build folders and loaded first %d items (consider opening a subfolder)", workspace.MaxScanNodes),
		)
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
			if subNodes, err := workspace.ScanSubtree(node.Path, node.Depth+1, lazySubtreeScanLimit); err == nil && len(subNodes) > 0 {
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
		if err != nil || len(subNodes) == 0 {
			continue
		}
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
		state.tree.rect = ui.Rect{X: 8, Y: emptyTop, Width: bounds.Width - 16, Height: max(0, footerTop-emptyTop-8)}
		state.paintEmptySidebar(canvas, palette, state.tree.rect)
		state.visible = nil
		state.paintSidebarFooter(canvas, palette, ui.Rect{X: 0, Y: footerTop, Width: bounds.Width - 1, Height: footerHeight})
		return
	}

	// Workspace header row: Folder switcher dropdown trigger + compact New File / New Folder / Refresh
	headerY := float32(topBarHeight + 6)
	paintSidebarWorkspaceHeader(state, canvas, palette, bounds, headerY)

	// Unified search bar: Filename filter input + optional clear button + trailing [全文] switch
	searchY := headerY + 32
	const fullSearchW = float32(38)
	query := state.search.String()
	clearReserve := float32(0)
	if query != "" {
		clearReserve = 26
	}
	searchBounds := ui.Rect{X: 10, Y: searchY, Width: max(40, bounds.Width-20-fullSearchW-4-clearReserve), Height: 28}
	searchTheme := theme
	searchTheme.Metrics.FontSizeM = palette.textSize(12)
	focusedSearch := canvas.Focused() == searchID
	components.PaintInput(canvas, searchTheme, searchBounds, components.InputSnapshot{
		ID: searchID, Label: local("筛选文件名", "Filter files"), Hint: searchHint, Value: query, Placeholder: local("筛选文件…", "Filter files…"), Focused: focusedSearch,
		PlatformEditing: focusedSearch && query != "", ShowCaret: false,
	})
	fullBtnX := searchBounds.X + searchBounds.Width + 4
	if query != "" {
		iconButton(canvas, clearSearchID, icons.X, "", local("清空文件筛选", "Clear file filter"), ui.Rect{X: searchBounds.X + searchBounds.Width + 2, Y: searchY, Width: 24, Height: 28}, false, false, palette, func() {
			state.search = text.NewEditor("")
			state.searchInput.Editor = state.search
			state.focusRequest = searchID
		})
		fullBtnX = searchBounds.X + searchBounds.Width + clearReserve + 4
	}
	paintStyledButton(canvas, workspaceOpenID, local("全文", "All"), local("工作区全文搜索", "Search workspace content"), gfx.Icon{}, ui.Rect{X: fullBtnX, Y: searchY, Width: fullSearchW, Height: 28}, btnSecondary, false, false, palette, state.openWorkspaceSearch)

	treeTop := state.paintTreeInlineInput(canvas, theme, palette, bounds.Width, searchY+34)
	state.tree.rect = ui.Rect{X: 6, Y: treeTop, Width: bounds.Width - 12, Height: max(0, footerTop-treeTop-6)}
	state.visible = state.visibleNodes(query)
	rowH := palette.scaled(29)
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
	tree := components.BeginTree(canvas, theme, ui.Rect{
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
	paintStyledButton(canvas, sidebarRecentID, local("最近", "Recent"), local("最近打开", "Open recent"), icons.History, ui.Rect{X: bounds.X + 8, Y: btnY, Width: half - 2, Height: 26}, btnGhost, state.persistence.recentOpen, false, palette, state.openRecentPanel)
	paintStyledButton(canvas, sidebarMediaID, local("图片", "Media"), local("图片资源管理", "Manage workspace images"), icons.Image, ui.Rect{X: bounds.X + 12 + half, Y: btnY, Width: half - 2, Height: 26}, btnGhost, state.media.manager.open, false, palette, state.openMediaManager)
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
		t.cacheNodesPtr == nodesPtr && t.cacheNodesLen == len(nodes) &&
		t.cacheFirstPath == firstPath && t.cacheLastPath == lastPath {
		return t.cachedVisible
	}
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
		tab := ui.Rect{X: x, Y: bar.Y + 4, Width: max(0, width-4), Height: bar.Height - 4}
		closeID := tabClose.At(index)
		tabHovered := canvas.Hovered() == tabRows.At(index) || canvas.Hovered() == closeID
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
		caption := displayLabels[index]
		if state.preferences.ShowTabNumbers && index < 9 {
			caption = strconv.Itoa(index+1) + ". " + caption
		}
		textSize := state.uiSize(12)
		textColor, textWeight := palette.inkSecondary, float32(gfx.WeightRegular)
		if isActive {
			textColor, textWeight = palette.ink, gfx.WeightMedium
		}
		showCloseHit := isActive || tabHovered || document.Dirty() || canvas.Focused() == closeID
		labelRightPad := float32(36)
		rowHitW := max(0, tab.Width-24)
		if !showCloseHit {
			labelRightPad = 14
			rowHitW = tab.Width
		}
		canvas.Label(ellipsizeWeight(canvas, caption, max(0, tab.Width-labelRightPad-2), textSize, textWeight), ui.Rect{X: tab.X + 11, Y: tab.Y, Width: max(0, tab.Width-labelRightPad), Height: tab.Height - 1}, gfx.TextStyle{Size: textSize, Weight: textWeight, Color: textColor})
		canvas.HitWithOptions(tabRows.At(index), ui.Rect{X: tab.X, Y: tab.Y, Width: rowHitW, Height: tab.Height}, caption, gfx.HitOptions{
			Role:     gfx.RoleTab,
			Selected: isActive,
			Hint:     tabTooltipHint(document, state.local),
		})
		if canvas.Clicked(tabRows.At(index)) {
			changeDocument(func() { state.session.Active = index })
		}
		if showCloseHit {
			closeRect := ui.Rect{X: tab.X + tab.Width - 23, Y: tab.Y + (tab.Height-20)/2 - 1, Width: 19, Height: 19}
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
	}
	newTab := ui.Rect{X: bar.X + 10 + float32(visibleEnd-state.tabStart)*width, Y: bar.Y + 4, Width: 26, Height: 26}
	iconButton(canvas, newFileID, icons.Plus, "", state.keybindingHint(state.local("新建文档", "New document"), keybindings.FileNew), newTab, false, false, palette, state.newDocumentFromControl)
	canvas.Unclip()
}

func (state *model) paintStatus(canvas *gfx.Canvas, palette colors, size ui.Size, height float32) {
	canvas.PushLayer(layerStatusBar)
	defer canvas.PopLayer()
	bar := ui.Rect{Y: size.Height - height, Width: size.Width, Height: height}
	canvas.Clip(bar)
	defer canvas.Unclip()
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
	encoding := "UTF-8"
	if current.HasBOM() {
		encoding = "UTF-8 BOM"
	}
	if current.ReadOnly() {
		labelRight(local("局部预览 · ", "Partial preview · ") + encoding)
		if message == "" {
			message = largePreviewText
		}
	} else {
		eol := "LF"
		if current.Newline() == "\r\n" {
			eol = "CRLF"
		}
		labelRight(eol + " · " + encoding)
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
		state.chrome.statsAnchor = statsRect
		statsColor := palette.muted
		if state.chrome.statsOpen {
			canvas.Rounded(statsRect, radiusSM, palette.selected)
			statsColor = palette.accent
		} else if canvas.Hovered() == statusStatsID {
			canvas.Rounded(statsRect, radiusSM, palette.hover)
			statsColor = palette.ink
		}
		canvas.LabelCenter(ellipsize(canvas, statsText, statsRect.Width-8, fontSize), statsRect, gfx.TextStyle{Size: fontSize, Color: statsColor})
		canvas.HitWithOptions(statusStatsID, statsRect, local("查看文档统计详情", "View document statistics"), gfx.HitOptions{Role: gfx.RoleButton, Hint: local("点击查看详细字数与阅读时长", "Click for detailed word count and reading time"), Selected: state.chrome.statsOpen})
		if canvas.Clicked(statusStatsID) {
			state.chrome.appearanceOpen = false
			state.chrome.fileMenuOpen = false
			state.chrome.statsOpen = !state.chrome.statsOpen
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
					state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.HideFormatBar = false })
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
		canvas.Fill(ui.Rect{X: left - 4, Y: bar.Y + (height-11)/2, Width: 1, Height: 11}, palette.border)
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
