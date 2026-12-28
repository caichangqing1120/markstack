package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

func (state *model) onFileDrop(event gfx.FileDropEvent) (res gfx.EventResult) {
	rp := &state.panels.refPane
	previous, reference := state.tree.dropActive, rp.dropActive
	state.tree.dropActive, rp.dropActive = false, false
	defer func() { res.Repaint = res.Repaint || previous != state.tree.dropActive || reference != rp.dropActive }()
	if hasBlockingOverlay(state) {
		return gfx.EventResult{}
	}
	if event.Phase == gfx.FileDropLeave || event.X < 0 || event.X >= state.chrome.viewport.Width || event.Y < 32 || event.Y >= state.chrome.viewport.Height || state.tree.fileAction != fileActionNone {
		return gfx.EventResult{}
	}
	if state.pendingCompositionFocus() != (gfx.ID{}) {
		return gfx.EventResult{}
	}
	inReference := rp.open && contains(rp.rect, ui.Point{X: event.X, Y: event.Y})
	if event.Phase == gfx.FileDropOver {
		rp.dropActive = inReference
		state.tree.dropActive = state.panes.Sidebar && !state.workspaceSearch.open && contains(state.tree.rect, ui.Point{X: event.X, Y: event.Y})
		return gfx.EventResult{Handled: true}
	}
	if event.Phase != gfx.FileDropDrop {
		return gfx.EventResult{}
	}
	if err := state.handleDroppedPaths(event.Paths, event.X, event.Y); err != nil {
		state.message = err.Error()
		if inReference {
			state.showToast(state.message, state.message)
		}
		return gfx.EventResult{Repaint: true}
	}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
}

func (state *model) handleDroppedPaths(paths []string, x, y float32) error {
	if len(paths) == 0 {
		return errors.New("没有可打开的文件")
	}
	directory := false
	hasDocument := false
	hasImage := false
	for index, path := range paths {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("不是绝对路径：%s", path)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return workspace.ErrOutsideWorkspace
		}
		if info.IsDir() {
			if index != 0 || len(paths) != 1 {
				return errors.New("一次只能打开一个工作区")
			}
			directory = true
			continue
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("不是受支持的文档：%s", path)
		}
		if markdownmedia.IsSupportedDropImage(path) {
			hasImage = true
			continue
		}
		if workspace.KindOf(path) == workspace.UnsupportedKind {
			return fmt.Errorf("不是受支持的文档：%s", path)
		}
		hasDocument = true
	}
	// Never let a drop on a read-only surface insert assets into the writer,
	// switch workspaces, or replace the active draft.
	if rp := &state.panels.refPane; rp.open && contains(rp.rect, ui.Point{X: x, Y: y}) {
		if len(paths) != 1 || !hasDocument || !workspace.IsMarkdown(paths[0]) {
			return errors.New(state.local("参考栏仅支持拖入一份 Markdown 文件", "Drop a single Markdown file in the reference pane"))
		}
		if !state.openPathInReferencePane(paths[0]) {
			return errors.New(state.local("无法在旁边打开该文档或章节", "Cannot open that document or heading alongside"))
		}
		return nil
	}
	if hasImage && hasDocument {
		return errors.New("不能同时拖入文档和图片")
	}
	if hasImage {
		return state.insertDroppedMarkdownImages(paths, x, y)
	}
	if directory {
		if !state.prepareDocumentNavigation() {
			return errors.New(state.local("请先完成当前输入", "Finish editing first"))
		}
		previousRoot := state.session.Root
		changed, err := state.session.RequestWorkspace(paths[0])
		if err != nil {
			return err
		}
		if changed {
			finishWorkspaceSwitch(state, previousRoot, true)
		} else {
			state.message = ""
		}
		return nil
	}
	_, err := state.openDocumentsFrom(paths, openFromExternal)
	return err
}
