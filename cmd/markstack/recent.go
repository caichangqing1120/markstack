package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (state *model) openRecentPanel() {
	state.chrome.fileMenuOpen = false
	state.persistence.recentOpen = true
	state.persistence.recentShowFiles = len(state.persistence.recents.Files) > 0 && (len(state.persistence.recents.Workspaces) == 0 || state.persistence.recents.LastKind == "file")
}

func (state *model) openRecentWorkspace(path string) {
	changed, err := state.session.RequestWorkspace(path)
	if err != nil {
		state.message = err.Error()
		return
	}
	state.persistence.recentOpen = false
	if changed {
		state.cancelWorkspaceSearch()
		state.tree.collapsed = make(map[string]bool)
		state.resetDocumentView()
		state.recordRecentWorkspace(state.session.Root)
	} else {
		state.message = ""
	}
}

func (state *model) openRecentFile(path string) {
	if state.openFile(path) {
		state.persistence.recentOpen = false
	}
}

func (state *model) clearRecents() {
	next := state.persistence.recents
	next.Clear()
	if state.persistence.recentStore != nil {
		if err := state.persistence.recentStore.Save(next); err != nil {
			state.message = "最近记录未清空：" + err.Error()
			return
		}
	}
	state.persistence.recents = next
}

func (state *model) paintRecentPanel(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	canvas.PushLayer(10)
	canvas.PushFocusScope(recentScope)
	local := state.local
	width := min(float32(540), viewport.Width-32)
	rows := max(len(state.persistence.recents.Workspaces), len(state.persistence.recents.Files))
	height := min(float32(456), max(float32(194), float32(rows)*40+138))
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
	}, true, palette, func(value string) { state.persistence.recentShowFiles = value == "files" })
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + 84, Width: width - 2, Height: 1}, palette.border)
	paths := state.persistence.recents.Workspaces
	if state.persistence.recentShowFiles {
		paths = state.persistence.recents.Files
	}
	list := ui.Rect{X: box.X + 14, Y: box.Y + 90, Width: width - 28, Height: max(0, height-136)}
	canvas.Clip(list)
	for index, path := range paths {
		row := ui.Rect{X: list.X + 4, Y: list.Y + float32(index)*40, Width: list.Width - 8, Height: 36}
		id := recentRows.At(index)
		if canvas.Hovered() == id {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		rowIcon := icons.Folder
		if state.persistence.recentShowFiles {
			rowIcon = icons.FileText
		}
		canvas.DrawIcon(rowIcon, ui.Rect{X: row.X + 10, Y: row.Y + (row.Height-15)/2, Width: 15, Height: 15}, palette.muted)
		canvas.Label(ellipsizeWeight(canvas, filepath.Base(path), row.Width-44, palette.textSize(12.5), gfx.WeightMedium), ui.Rect{X: row.X + 34, Y: row.Y + 3, Width: row.Width - 44, Height: 17}, gfx.TextStyle{Size: palette.textSize(12.5), Weight: gfx.WeightMedium, Color: palette.ink})
		canvas.Label(ellipsize(canvas, filepath.Dir(path), row.Width-44, palette.textSize(10.5)), ui.Rect{X: row.X + 34, Y: row.Y + 20, Width: row.Width - 44, Height: 15}, gfx.TextStyle{Size: palette.textSize(10.5), Color: palette.muted})
		label := "打开最近工作区 " + path
		if state.persistence.recentShowFiles {
			label = "打开最近文件 " + path
		}
		canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: path})
		if canvas.Clicked(id) {
			target := path
			if state.persistence.recentShowFiles {
				state.openRecentFile(target)
			} else {
				state.openRecentWorkspace(target)
			}
		}
	}
	canvas.Unclip()
	if len(paths) == 0 {
		canvas.LabelCenter(local("暂无最近记录", "No recent items"), list, gfx.TextStyle{Size: palette.textSize(12.5), Color: palette.muted})
	}
	canvas.Fill(ui.Rect{X: box.X + 1, Y: box.Y + height - 42, Width: width - 2, Height: 1}, palette.border)
	paintStyledButton(canvas, recentClearID, local("清空记录", "Clear History"), "", gfx.Icon{}, ui.Rect{X: box.X + 20, Y: box.Y + height - 35, Width: 96, Height: 28}, btnDangerSubtle, false, len(state.persistence.recents.Workspaces) == 0 && len(state.persistence.recents.Files) == 0, palette, state.clearRecents)
	canvas.SetInitialFocus(recentCloseID)
	canvas.SetEscapeTarget(recentCloseID)
	canvas.TrapFocus(recentScope)
	canvas.PopFocusScope()
	canvas.PopLayer()
}

func (state *model) enableRecents(store session.RecentStore) error {
	recents, err := store.Load()
	if err != nil {
		return err
	}
	state.persistence.recents = recents
	state.persistence.recentStore = &store
	return nil
}

func (state *model) recordRecentFile(path string) {
	state.recordRecentFiles([]string{path})
}

func (state *model) recordRecentFiles(paths []string) {
	if state.persistence.recentStore == nil {
		return
	}
	for _, path := range paths {
		if location, err := workspace.CanonicalLocation(path); err == nil {
			path = location
		}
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
			state.message = "最近记录未保存：" + err.Error()
		}
	}
}

func (state *model) rebaseRecents(oldPath, newPath string) error {
	return state.rewriteRecents(oldPath, newPath)
}

func (state *model) removeRecentPaths(path string) error {
	return state.rewriteRecents(path, "")
}

func (state *model) rewriteRecents(oldPath, newPath string) error {
	if state.persistence.recentStore == nil {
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
			if path == oldPath || strings.HasPrefix(path, oldPath+string(filepath.Separator)) {
				changed = true
				if newPath == "" {
					continue
				}
				path = newPath + strings.TrimPrefix(path, oldPath)
			}
			if !seen[path] {
				seen[path] = true
				next = append(next, path)
			}
		}
		return next
	}
	next := state.persistence.recents
	next.Workspaces = rebase(next.Workspaces)
	next.Files = rebase(next.Files)
	if !changed {
		return nil
	}
	state.persistence.recents = next
	return state.persistence.recentStore.Save(next)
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

func recentHistoryEnabled() bool {
	return os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_RECENT_PATH") != ""
}
