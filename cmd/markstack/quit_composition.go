package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/session"
)

func (state *model) requestSessionQuit() bool {
	projected := make(map[*session.Document][]*text.Editor)
	for _, owner := range []struct {
		active     bool
		documentID int
		input      *text.Editor
	}{
		{state.rich.active, state.rich.documentID, state.rich.input},
		{state.codeBlock.active, state.codeBlock.documentID, state.codeBlock.input},
		{state.codeBlock.active, state.codeBlock.documentID, state.codeBlock.languageInput},
		{state.table.active, state.table.documentID, state.table.input},
		{state.html.active, state.html.documentID, state.html.input},
	} {
		if !owner.active || owner.input == nil {
			continue
		}
		if _, composing := owner.input.Composition(); !composing {
			continue
		}
		for _, document := range state.session.Tabs {
			if document.ID == owner.documentID {
				projected[document] = append(projected[document], owner.input)
				break
			}
		}
	}
	hasSourceComposition := false
	for _, document := range state.session.Tabs {
		if document.Composing() {
			hasSourceComposition = true
			break
		}
	}
	if len(projected) == 0 && !hasSourceComposition && !state.hasCommittedProjectionFor(state.session.Current()) {
		return state.session.RequestQuit()
	}
	return state.session.RequestQuitWithPending(func(document *session.Document) bool {
		if document.Composing() || state.hasCommittedProjectionFor(document) {
			return true
		}
		for _, input := range projected[document] {
			if _, composing := input.Composition(); composing {
				return true
			}
		}
		return false
	})
}

func (state *model) confirmationCompositionFocus() gfx.ID {
	confirmation := state.session.Pending()
	if confirmation == nil || confirmation.Action != session.Quit || !state.session.NeedsConfirmation(state.session.Current()) {
		return gfx.ID{}
	}
	if state.mode == renderedMode && state.codeBlock.active && state.codeBlock.documentID == state.session.Current().ID && state.codeBlock.languageInput != nil {
		if _, composing := state.codeBlock.languageInput.Composition(); composing {
			return codeLanguageInputID
		}
	}
	for _, target := range []gfx.ID{richInputID, codeInputID, tableInputID, htmlInputID, sourceID} {
		if input := state.fileMenuEditor(target); input != nil {
			if _, composing := input.Composition(); composing {
				return target
			}
		}
	}
	return gfx.ID{}
}

func (state *model) requestClose(allow func()) {
	defer state.runtime.enterUI()()
	if state.updates.installing {
		return
	}
	if loc := state.sourceLocation; loc != nil && !loc.dismissDrawer(state) {
		return
	}
	flushed := state.flushCardDraft()
	state.media.closeMediaManager()
	state.persistence.diskWatch.confirm = nil
	state.media.imageInspector = imageInspectorState{}
	state.imageHost.closeForm()
	state.sync.closeForm()
	state.closeFontPicker()
	state.settingsOpen = false
	state.chrome.fileMenuOpen = false
	state.persistence.recentOpen = false
	state.palette = commandPalette{}
	if state.panels.publication.open {
		state.panels.publication.close(state, false)
	}
	if state.panels.presentation.open {
		state.panels.presentation.open = false
		state.panels.presentation.slides = nil
	}
	if state.panels.vaultHealth.open {
		state.closeVaultHealthModal()
	}
	if state.panels.changeset.open {
		state.rejectAllChangeset()
	}
	if state.panels.vaultGraph.open {
		state.closeVaultGraphModal()
	}
	if state.panels.manuscriptBinder.open {
		state.closeManuscriptBinderModal()
	}
	if state.quickCapture.open {
		state.quickCapture.open = false
		state.quickCapture.rect = ui.Rect{}
	}
	if state.sync.conflictModal.open {
		state.syncCoord().closeConflicts()
	}
	if state.panels.localHistory.open {
		state.closeLocalHistory()
	}
	state.tree.tabRename = tabRenameModalState{}
	if state.tree.fileAction != fileActionNone {
		state.cancelFileAction()
	}
	dismissFileContextMenu(state)
	state.updates.dismissUpdatePrompt()
	state.aux.crashModalOpen = false
	if state.session.Pending() != nil {
		return
	}
	if dirtyChild := detachedWindowHasUnsaved(state.runtime.detachedWindows, map[*model]bool{state: true}); dirtyChild != nil {
		msg := state.local("独立窗口存在未保存更改，请先保存或关闭独立窗口", "Another window has unsaved changes; save or close it before quitting")
		state.message = msg
		state.showToast(msg, msg)
		dirtyChild.invalidator.Invalidate()
		state.invalidator.Invalidate()
		return
	}
	state.persistence.quitDiscarded = false
	state.persistence.sessionWriter.markDirty()
	if state.requestSessionQuit() {
		if !flushed || state.hasCardDraft() || state.hasCommittedProjectionFor(state.session.Current()) {
			state.invalidator.Invalidate()
			return
		}
		state.workspaceSearch.cancelWorkspaceSearch()
		allow()
		return
	}
	state.allowClose = allow
	state.invalidator.Invalidate()
}
