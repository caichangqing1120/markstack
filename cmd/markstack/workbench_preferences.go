package main

import (
	"errors"
	"slices"

	"markstack/internal/markdownview"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type documentOpenOrigin uint8

const (
	openFromApplication documentOpenOrigin = iota
	openFromExternal
)

func (state *model) openDocumentsFrom(paths []string, origin documentOpenOrigin) (bool, error) {
	if !state.prepareDocumentNavigation() {
		return false, nil
	}
	previous := state.session.Tabs
	if err := state.session.OpenMany(paths); err != nil {
		state.message = err.Error()
		return false, err
	}
	current := state.session.Current()
	newlyOpened := !slices.Contains(previous, current)
	state.retainSingleDocumentTabs()
	state.resetDocumentView()
	if current.Kind == workspace.RichHTMLKind {
		state.mode = renderedMode
	}
	if newlyOpened && state.preferences.OpenExternalInReadMode && !current.ReadOnly() && state.cmdReg().canUseViewMode(readMode) {
		if origin == openFromExternal {
			state.chrome.view.ModeBeforeLock, state.chrome.view.HasModeBeforeLock = renderedMode, true
			state.mode = readMode
		} else if state.mode == readMode {
			state.mode = renderedMode
		}
	}
	if state.preferences.OutlineAutoOpen && current.Kind == workspace.MarkdownKind && len(markdownview.OutlineOf(current.Text())) > 0 {
		state.panes.Outline = true
		state.panes.RightPane = "outline"
		if state.preferences.OutlineInSidebar {
			state.sidebarTab = "outline"
		}
		state.aiCtrl().selectRightPane("outline")
	}
	state.recordRecentFiles(paths)
	return true, nil
}

func (state *model) retainSingleDocumentTabs() {
	if !state.preferences.SingleDocumentMode || state.session.Pending() != nil {
		return
	}
	current := state.session.Current()
	for index := len(state.session.Tabs) - 1; index >= 0; index-- {
		doc := state.session.Tabs[index]
		if doc != current && !doc.Dirty() && !state.documentComposing(doc) {
			state.session.RequestClose(index)
		}
	}
}

func (state *model) canEnableSingleDocumentMode() error {
	if state.session.Pending() != nil {
		return errors.New(state.local("请先完成当前文档确认", "Finish the current document confirmation first"))
	}
	for _, doc := range state.session.Tabs {
		if state.documentComposing(doc) {
			return session.ErrCompositionPending
		}
	}
	return nil
}

func (state *model) saveSidebarWidth() {
	width := int(state.panes.SidebarWidth + 0.5)
	if width != state.preferences.SidebarWidth {
		next := state.preferences
		next.SidebarWidth = width
		state.changeSettings(next)
	}
}
