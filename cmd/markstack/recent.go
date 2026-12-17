package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

func (state *model) ensureRecentFilter() *text.Editor {
	if state.persistence.recentFilter == nil {
		state.persistence.recentFilter = text.NewEditor("")
	}
	return state.persistence.recentFilter
}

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
		if isMissingRecentError(path, err) {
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
	opened, err := openFileResult(state, path)
	if opened {
		state.persistence.recentOpen = false
		return
	}
	if err != nil && isMissingRecentError(path, err) {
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
	canvas.Label(local("最近打开", "Open Recent"), ui.Rect{X: box.X + 22, Y: box.Y + 14, Width: width - 72, Height: 26}, gfx.TextStyle{Size: state.uiSize(16), Weight: gfx.WeightSemibold, Color: palette.ink})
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
	filter := state.ensureRecentFilter()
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
	matches := 0
	for _, path := range paths {
		if strings.Contains(strings.ToLower(path), query) {
			matches++
		}
	}
	state.persistence.recentScroll = max(0, min(state.persistence.recentScroll, max(0, float32(matches)*rowHeight-list.Height)))
	canvas.Clip(list)
	visibleIndex := 0
	for index, path := range paths {
		if !strings.Contains(strings.ToLower(path), query) {
			continue
		}
		row := ui.Rect{X: list.X + 4, Y: list.Y + float32(visibleIndex)*rowHeight - state.persistence.recentScroll, Width: list.Width - 8, Height: rowHeight - 4}
		visibleIndex++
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
		base := recentPathBase(path)
		if isFile {
			base = state.navigationDocumentTitle(base)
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
	if matches == 0 {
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

func (state *model) recordRecentFile(path string) {
	state.recordRecentFiles([]string{path})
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

func (state *persistenceState) rebaseRecents(oldPath, newPath string) error {
	return state.rewriteRecents(oldPath, newPath)
}

func (state *persistenceState) removeRecentPaths(path string) error {
	return state.rewriteRecents(path, "")
}

func (state *persistenceState) rewriteRecents(oldPath, newPath string) error {
	if state.recentStore == nil {
		return nil
	}
	if location, err := workspace.CanonicalLocation(oldPath); err == nil {
		oldPath = location
	}
	if newPath != "" {
		if location, err := workspace.CanonicalLocation(newPath); err == nil {
			newPath = location
		}
	}
	changed := false
	rebase := func(paths []string) []string {
		next := make([]string, 0, len(paths))
		seen := make(map[string]bool, len(paths))
		for _, path := range paths {
			if hasPathPrefix(path, oldPath) {
				changed = true
				if newPath == "" {
					continue
				}
				path = rebasePrefixedPath(path, oldPath, newPath)
			}
			if !seen[path] {
				seen[path] = true
				next = append(next, path)
			}
		}
		return next
	}
	next := state.recents
	next.Workspaces = rebase(next.Workspaces)
	next.Files = rebase(next.Files)
	if !changed {
		return nil
	}
	state.recents = next
	return state.recentStore.Save(next)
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

func (state *persistenceState) removeRecentEntry(path string, isFile bool) (bool, error) {
	next := state.recents
	var removed bool
	if isFile {
		removed = next.RemoveFile(path)
	} else {
		removed = next.RemoveWorkspace(path)
	}
	if !removed {
		return false, nil
	}
	if state.recentStore != nil {
		if err := state.recentStore.Save(next); err != nil {
			return false, err
		}
	}
	state.recents = next
	return true, nil
}

func (state *persistenceState) pruneMissingEntries() (int, error) {
	next := state.recents
	removed := 0
	for _, ws := range state.recents.Workspaces {
		if isMissingRecentPath(ws) && next.RemoveWorkspace(ws) {
			removed++
		}
	}
	for _, file := range state.recents.Files {
		if isMissingRecentPath(file) && next.RemoveFile(file) {
			removed++
		}
	}
	if removed == 0 {
		return 0, nil
	}
	if state.recentStore != nil {
		if err := state.recentStore.Save(next); err != nil {
			return 0, err
		}
	}
	state.recents = next
	return removed, nil
}

func isMissingRecentPath(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}

func isMissingRecentError(path string, err error) bool {
	return errors.Is(err, os.ErrNotExist) && isMissingRecentPath(path)
}

func removeRecentWithFeedback(state *model, path string, isFile bool) {
	removed, err := state.persistence.removeRecentEntry(path, isFile)
	if err != nil {
		state.message = state.local("最近记录未更新：", "Could not update recent history: ") + err.Error()
		return
	}
	if removed {
		state.message = state.local("已从最近列表移除：", "Removed from recent: ") + recentPathBase(path)
	}
}

func pruneMissingRecentEntry(state *model, path string, isFile bool) {
	base := recentPathBase(path)
	removed, err := state.persistence.removeRecentEntry(path, isFile)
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
	removed, err := state.persistence.pruneMissingEntries()
	if err != nil {
		state.message = state.local("失效记录未清理：", "Could not prune missing recents: ") + err.Error()
		return
	}
	if removed == 0 {
		state.message = state.local("没有发现失效的最近记录", "No missing recent items found")
		return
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

func recentPathBase(path string) string {
	cleaned := filepath.Clean(path)
	base := filepath.Base(cleaned)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return cleaned
	}
	return base
}

func sidebarRecentLabels(paths []string) []string {
	labels := make([]string, len(paths))
	if len(paths) == 0 {
		return labels
	}
	cleaned := make([]string, len(paths))
	depths := make([]int, len(paths))
	for i, path := range paths {
		cleaned[i] = filepath.Clean(path)
		depths[i] = 1
		labels[i] = recentPathSuffix(cleaned[i], 1)
	}
	for {
		counts := make(map[string]int, len(paths))
		for _, label := range labels {
			counts[label]++
		}
		expanded := false
		for i, label := range labels {
			if counts[label] <= 1 {
				continue
			}
			next := recentPathSuffix(cleaned[i], depths[i]+1)
			if next != label {
				depths[i]++
				labels[i] = next
				expanded = true
			}
		}
		if !expanded {
			break
		}
	}
	return labels
}

func recentPathSuffix(cleaned string, depth int) string {
	if depth <= 1 {
		return recentPathBase(cleaned)
	}
	parts := make([]string, 0, depth)
	cur := cleaned
	for len(parts) < depth {
		base := filepath.Base(cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			if len(parts) == 0 {
				return cur
			}
			if vol := filepath.VolumeName(cur); vol != "" {
				parts = append(parts, vol)
			}
			break
		}
		if base != "" && base != "." && base != string(filepath.Separator) {
			parts = append(parts, base)
		}
		cur = parent
	}
	if len(parts) == 0 {
		return cleaned
	}
	for left, right := 0, len(parts)-1; left < right; left, right = left+1, right-1 {
		parts[left], parts[right] = parts[right], parts[left]
	}
	return strings.Join(parts, "/")
}

func recentHistoryEnabled() bool {
	return os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_RECENT_PATH") != ""
}

func hasPathPrefix(path, prefix string) bool {
	if prefix == "" {
		return false
	}
	if path == prefix {
		return true
	}
	sep := string(filepath.Separator)
	if strings.HasSuffix(prefix, sep) {
		return strings.HasPrefix(path, prefix)
	}
	return strings.HasPrefix(path, prefix+sep)
}

func rebasePrefixedPath(path, oldPrefix, newPrefix string) string {
	if path == oldPrefix {
		return newPrefix
	}
	sep := string(filepath.Separator)
	rest := strings.TrimPrefix(path, oldPrefix)
	if strings.HasSuffix(oldPrefix, sep) {
		if strings.HasSuffix(newPrefix, sep) {
			return newPrefix + rest
		}
		return newPrefix + sep + rest
	}
	if strings.HasSuffix(newPrefix, sep) {
		return newPrefix + strings.TrimPrefix(rest, sep)
	}
	return newPrefix + rest
}
