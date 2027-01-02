package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var recentSearchID = controlTree.ID(page, "recent-search")

func (state *model) openRecentPanel() {
	state.chrome.fileMenuOpen = false
	state.persistence.stopRecentPreviews()
	state.persistence.recentOpen = true
	state.persistence.recentShowFiles = len(state.persistence.recents.Files) > 0 && (len(state.persistence.recents.Workspaces) == 0 || state.persistence.recents.LastKind == "file")
}

func (state *model) openRecentWorkspace(path string) {
	previousRoot := state.session.Root
	changed, err := state.session.RequestWorkspace(path)
	if err != nil {
		if session.IsMissingRecentError(path, err) {
			pruneMissingRecentEntry(state, path, false)
			return
		}
		state.message = err.Error()
		return
	}
	state.persistence.recentOpen = false
	if changed {
		finishWorkspaceSwitch(state, previousRoot, false)
	} else {
		state.message = ""
	}
}

func (state *model) openRecentFile(path string) {
	opened, err := state.openDocumentsFrom([]string{path}, openFromApplication)
	if opened {
		state.persistence.recentOpen = false
		return
	}
	if err != nil && session.IsMissingRecentError(path, err) {
		pruneMissingRecentEntry(state, path, true)
	}
}

func (state *model) clearRecents() {
	next := state.persistence.recents
	next.Clear()
	if state.persistence.recentStore != nil {
		if err := state.persistence.recentStore.Save(next); err != nil {
			state.message = state.local("最近记录未清空：", "Could not clear recent history: ") + err.Error()
			return
		}
	}
	state.persistence.recents = next
	state.navHistory.closed = nil
	state.scheduleSessionManifest()
}

func (state *model) paintRecentPanel(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state.persistence.pruneRecentPreviews()
	canvas.PushLayer(layerOverlayPanel)
	canvas.PushFocusScope(recentScope)
	local := state.local
	width := min(float32(540), viewport.Width-32)
	rows := max(len(state.persistence.recents.Workspaces), len(state.persistence.recents.Files))
	rowHeight := float32(40)
	if state.persistence.recentShowFiles {
		rowHeight = 60
	}
	height := min(float32(456), max(float32(232), float32(rows)*rowHeight+176))
	box, dismissed := paintModalSurface(canvas, palette, viewport, recentBackdropID, local("关闭最近打开", "Close recent"), true, width, height, palette.elevated)
	if dismissed {
		state.persistence.recentOpen = false
	}
	canvas.Label(local("最近打开", "Open Recent"), ui.Rect{X: box.X + 22, Y: box.Y + 14, Width: width - 72, Height: 26}, gfx.TextStyle{Size: state.preferences.UISize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
	iconButton(canvas, recentCloseID, icons.X, "", local("关闭最近打开", "Close recent"), ui.Rect{X: box.X + width - 44, Y: box.Y + 13, Width: 28, Height: 28}, false, false, palette, func() { state.persistence.recentOpen = false })
	activeTab := "workspaces"
	if state.persistence.recentShowFiles {
		activeTab = "files"
	}
	paintSegmentedControl(canvas, ui.Rect{X: box.X + 22, Y: box.Y + 48, Width: 184, Height: 28}, activeTab, []settingOption{
		{recentWorkspacesID, "workspaces", local("工作区", "Workspaces"), local("最近工作区", "Recent workspaces")},
		{recentFilesID, "files", local("文件", "Files"), local("最近文件", "Recent files")},
	}, true, palette, func(value string) {
		state.persistence.recentShowFiles = value == "files"
		state.persistence.recentScroll = 0
	})
	filter := state.persistence.ensureRecentFilter()
	query := strings.ToLower(strings.TrimSpace(filter.CommittedString()))
	if query != state.persistence.recentLastFilter {
		state.persistence.recentLastFilter = query
		state.persistence.recentScroll = 0
	}
	searchRect := ui.Rect{X: box.X + 22, Y: box.Y + 83, Width: width - 44, Height: 28}
	theme, _ := state.look()
	focused := canvas.Focused() == recentSearchID
	components.PaintInput(canvas, theme, searchRect, components.InputSnapshot{ID: recentSearchID, Label: local("筛选最近记录", "Filter recent items"), Placeholder: local("搜索名称或路径…", "Search names or paths…"), Value: filter.String(), Focused: focused, PlatformEditing: focused, ShowCaret: focused})
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + 122, Width: width - 2, Height: 1}, palette.border)
	paths := state.persistence.recents.Workspaces
	if state.persistence.recentShowFiles {
		paths = state.persistence.recents.Files
	}
	list := ui.Rect{X: box.X + 14, Y: box.Y + 128, Width: width - 28, Height: max(0, height-174)}
	state.persistence.recentList = list
	var matches []int
	for i, path := range paths {
		if query == "" || strings.Contains(strings.ToLower(path), query) || matchPinyin(path, query) {
			matches = append(matches, i)
		}
	}
	state.persistence.recentScroll = max(0, min(state.persistence.recentScroll, max(0, float32(len(matches))*rowHeight-list.Height)))
	canvas.Clip(list)
	for visibleIndex, index := range matches {
		path := paths[index]
		row := ui.Rect{X: list.X + 4, Y: list.Y + float32(visibleIndex)*rowHeight - state.persistence.recentScroll, Width: list.Width - 8, Height: rowHeight - 4}
		if row.Bottom() <= list.Y || row.Y >= list.Bottom() {
			continue
		}
		removeSize := float32(26)
		removeRect := ui.Rect{X: row.X + row.Width - removeSize - 6, Y: row.Y + (row.Height-removeSize)/2, Width: removeSize, Height: removeSize}
		openRect := ui.Rect{X: row.X, Y: row.Y, Width: max(0, removeRect.X-row.X), Height: row.Height}
		id := recentRows.At(index)
		removeID := recentRowRemoveIDs.At(index)
		if canvas.Hovered() == id || canvas.Hovered() == removeID {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		isFile := state.persistence.recentShowFiles
		rowIcon := icons.Folder
		if isFile {
			rowIcon = icons.FileText
		}
		base := session.RecentPathBase(path)
		if isFile {
			base = state.preferences.NavigationDocumentTitle(base)
		}
		textW := max(0, removeRect.X-(row.X+34)-8)
		canvas.DrawIcon(rowIcon, ui.Rect{X: row.X + 10, Y: row.Y + (row.Height-15)/2, Width: 15, Height: 15}, palette.muted)
		titleWidth := textW
		if isFile {
			item := state.persistence.recentDetailsFor(path, state.invalidator.Invalidate)
			if item.modified != "" {
				size := palette.textSize(10.5)
				timeWidth := canvas.TextWidth(item.modified, size) + 2
				titleWidth = max(0, textW-timeWidth-10)
				canvas.Label(item.modified, ui.Rect{X: row.X + 34 + textW - timeWidth, Y: row.Y + 3, Width: timeWidth, Height: 17}, gfx.TextStyle{Size: size, Color: palette.muted})
			}
			if item.preview != "" {
				size := palette.textSize(11)
				canvas.Label(ellipsize(canvas, item.preview, textW, size), ui.Rect{X: row.X + 34, Y: row.Y + 36, Width: textW, Height: 17}, gfx.TextStyle{Size: size, Color: palette.inkSecondary})
			}
		}
		canvas.Label(ellipsizeWeight(canvas, base, titleWidth, palette.textSize(12.5), gfx.WeightMedium), ui.Rect{X: row.X + 34, Y: row.Y + 3, Width: titleWidth, Height: 17}, gfx.TextStyle{Size: palette.textSize(12.5), Weight: gfx.WeightMedium, Color: palette.ink})
		canvas.Label(ellipsize(canvas, filepath.Dir(path), textW, palette.textSize(10.5)), ui.Rect{X: row.X + 34, Y: row.Y + 20, Width: textW, Height: 15}, gfx.TextStyle{Size: palette.textSize(10.5), Color: palette.muted})
		label := fmt.Sprintf(local("打开最近工作区 %s", "Open recent workspace %s"), path)
		if isFile {
			label = fmt.Sprintf(local("打开最近文件 %s", "Open recent file %s"), path)
		}
		if canvas.FocusVisible() == id {
			canvas.RoundedBorder(openRect, radiusSM, 1.5, palette.accent, ui.Color{})
		}
		canvas.HitWithOptions(id, openRect, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: path})
		if canvas.Clicked(id) {
			target := path
			if isFile {
				state.openRecentFile(target)
			} else {
				state.openRecentWorkspace(target)
			}
		}
		removeLabel := local("从最近列表移除 ", "Remove from recent ") + base
		removeHint := local("仅从最近列表移除，不删除本地文件夹", "Remove from recent list only; keeps folder on disk")
		if isFile {
			removeHint = local("仅从最近列表移除，不删除本地文件", "Remove from recent list only; keeps file on disk")
		}
		if paintRecentRemoveButton(canvas, removeID, removeRect, 6, true, removeLabel, removeHint, palette) {
			target := path
			removeRecentWithFeedback(state, target, isFile)
		}
	}
	canvas.Unclip()
	if len(matches) == 0 {
		caption := local("暂无最近记录", "No recent items")
		if query != "" {
			caption = local("没有匹配的最近记录", "No matching recent items")
		}
		canvas.LabelCenter(caption, list, gfx.TextStyle{Size: palette.textSize(12.5), Color: palette.muted})
	}
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + height - 42, Width: width - 2, Height: 1}, palette.border)
	noRecents := len(state.persistence.recents.Workspaces) == 0 && len(state.persistence.recents.Files) == 0
	paintStyledButton(canvas, recentClearID, local("清空记录", "Clear History"), "", gfx.Icon{}, ui.Rect{X: box.X + 20, Y: box.Y + height - 35, Width: 96, Height: 28}, btnDangerSubtle, false, noRecents, palette, state.clearRecents)
	paintStyledButton(canvas, recentPruneID, local("清理失效项", "Prune Missing"), local("移除本地已不存在的最近工作区与文件记录", "Remove recent entries whose paths no longer exist on disk"), gfx.Icon{}, ui.Rect{X: box.X + 124, Y: box.Y + height - 35, Width: 118, Height: 28}, btnGhost, false, noRecents, palette, func() {
		pruneAllMissingRecents(state)
	})
	canvas.SetInitialFocus(recentCloseID)
	canvas.SetEscapeTarget(recentCloseID)
	canvas.TrapFocus(recentScope)
	canvas.PopFocusScope()
	canvas.PopLayer()
}

func (state *persistenceState) enableRecents(store session.RecentStore) error {
	recents, err := store.Load()
	if err != nil {
		return err
	}
	state.recents = recents
	state.recentStore = &store
	return nil
}

func (state *model) recordRecentFiles(paths []string) {
	normalized := make([]string, len(paths))
	for index, path := range paths {
		if location, err := workspace.CanonicalLocation(path); err == nil {
			path = location
		}
		normalized[index] = path
	}
	state.recordOSRecentDocuments(normalized)
	if state.persistence.recentStore == nil {
		return
	}
	for _, path := range normalized {
		state.persistence.recents.AddFile(path)
	}
	if len(state.persistence.recents.Files) > 0 {
		state.persistence.recents.LastKind = "file"
	}
	state.saveRecents()
}

func (state *model) recordRecentWorkspace(path string) {
	if state.persistence.recentStore == nil {
		return
	}
	state.persistence.recents.AddWorkspace(path)
	if len(state.persistence.recents.Workspaces) > 0 {
		state.persistence.recents.LastKind = "workspace"
	}
	state.saveRecents()
}

func (state *model) saveRecents() {
	if state.persistence.recentStore != nil {
		if err := state.persistence.recentStore.Save(state.persistence.recents); err != nil {
			state.message = state.local("最近记录未保存：", "Could not save recent history: ") + err.Error()
		}
	}
}

func defaultRecentStore() (session.RecentStore, error) {
	if path := os.Getenv("MARKSTACK_RECENT_PATH"); path != "" {
		return session.RecentStore{Path: path}, nil
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return session.RecentStore{}, err
	}
	return session.RecentStore{Path: filepath.Join(root, "MarkStack", "recent.json")}, nil
}

func removeRecentWithFeedback(state *model, path string, isFile bool) {
	removed, err := state.persistence.recents.RemoveEntry(state.persistence.recentStore, path, isFile)
	if err != nil {
		state.message = state.local("最近记录未更新：", "Could not update recent history: ") + err.Error()
		return
	}
	if removed {
		state.message = state.local("已从最近列表移除：", "Removed from recent: ") + session.RecentPathBase(path)
	}
}

func pruneMissingRecentEntry(state *model, path string, isFile bool) {
	base := session.RecentPathBase(path)
	removed, err := state.persistence.recents.RemoveEntry(state.persistence.recentStore, path, isFile)
	if err != nil {
		if isFile {
			state.message = state.local("文件已不存在（移除记录失败：", "File not found (could not update history: ") + err.Error() + state.local("）", ")")
		} else {
			state.message = state.local("文件夹已不存在（移除记录失败：", "Folder not found (could not update history: ") + err.Error() + state.local("）", ")")
		}
		return
	}
	if removed {
		if isFile {
			state.message = state.local("文件已不存在，已从最近列表移除：", "File not found; removed from recent: ") + base
		} else {
			state.tree.history.Remember(path, nil)
			state.message = state.local("文件夹已不存在，已从最近列表移除：", "Folder not found; removed from recent: ") + base
		}
		return
	}
	if isFile {
		state.message = state.local("文件已不存在：", "File not found: ") + base
	} else {
		state.message = state.local("文件夹已不存在：", "Folder not found: ") + base
	}
}

func pruneAllMissingRecents(state *model) {
	previous := state.persistence.recents.Workspaces
	removed, err := state.persistence.recents.PruneMissing(state.persistence.recentStore)
	if err != nil {
		state.message = state.local("失效记录未清理：", "Could not prune missing recents: ") + err.Error()
		return
	}
	if removed == 0 {
		state.message = state.local("没有发现失效的最近记录", "No missing recent items found")
		return
	}
	for _, path := range previous {
		if !slices.Contains(state.persistence.recents.Workspaces, path) {
			state.tree.history.Remember(path, nil)
		}
	}
	state.message = fmt.Sprintf(state.local("已清理 %d 条失效的最近记录", "Removed %d missing recent item(s)"), removed)
}

func paintRecentRemoveButton(canvas *gfx.Canvas, id gfx.ID, bounds ui.Rect, inset float32, visible bool, label, hint string, palette colors) bool {
	if visible {
		ink := palette.muted
		if canvas.Pressed() == id || canvas.Hovered() == id {
			canvas.Rounded(bounds, radiusSM, palette.dangerBg)
			ink = palette.danger
		}
		canvas.DrawIcon(icons.X, bounds.Inset(gfx.All(inset)), ink)
		if canvas.FocusVisible() == id {
			canvas.RoundedBorder(bounds, radiusSM, 1.5, palette.accent, ui.Color{})
		}
	}
	canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: hint})
	return canvas.Clicked(id)
}

func recentHistoryEnabled() bool {
	return os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_RECENT_PATH") != ""
}

func (state *persistenceState) ensureRecentFilter() *text.Editor {
	if state.recentFilterInput.Editor == nil {
		state.recentFilterInput.Editor = text.NewEditor("")
	}
	return state.recentFilterInput.Editor
}
