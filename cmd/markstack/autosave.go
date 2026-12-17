package main

import (
	"time"

	"markstack/internal/session"
)

type autoSaveEntry struct {
	source string
	path   string
	due    time.Time
}

type autoSaveState struct {
	pending   map[int]autoSaveEntry
	blocked   map[int]string
	recovered map[int]string
	timer     *time.Timer
	armedDue  time.Time
	clock     func() time.Time
	delay     time.Duration
}

func (state *persistenceState) autoSaveNow() time.Time {
	if state.autoSave.clock != nil {
		return state.autoSave.clock()
	}
	return time.Now()
}

func (state *persistenceState) autoSaveDelay() time.Duration {
	if state.autoSave.delay > 0 {
		return state.autoSave.delay
	}
	return time.Second
}

func (state *model) documentComposing(document *session.Document) bool {
	if document.Composing() {
		return true
	}
	if document != state.session.Current() {
		return false
	}
	if document.Kind == 0 {
		return false
	}
	if part := state.selection.tableText; state.selection.active && state.selection.documentID == document.ID && part != nil && part.input != nil && part.input.CompositionActive() {
		return true
	}
	if state.rich.active && state.rich.input != nil && state.rich.richComposing() {
		return true
	}
	if state.codeBlock.active && state.codeBlock.codeBlockComposing() {
		return true
	}
	if state.codeBlock.active && state.codeBlock.languageInput != nil {
		if _, composing := state.codeBlock.languageInput.Composition(); composing {
			return true
		}
	}
	if state.table.active && state.table.input != nil && state.table.tableComposing() {
		return true
	}
	return state.html.active && state.html.input != nil && state.html.htmlComposing()
}

func (state *model) scheduleAutoSave() {
	if !state.preferences.AutoSave {
		state.persistence.stopAutoSave()
		return
	}
	if state.session.Pending() != nil {
		state.persistence.cancelAutoSavePending()
		return
	}
	writer := &state.persistence.autoSave
	if writer.pending == nil {
		writer.pending = make(map[int]autoSaveEntry)
	}
	if writer.blocked == nil {
		writer.blocked = make(map[int]string)
	}
	now := state.persistence.autoSaveNow()
	open := make(map[int]bool, len(state.session.Tabs))
	for _, document := range state.session.Tabs {
		open[document.ID] = true
		if document.Path == "" || !document.Dirty() || state.documentComposing(document) {
			delete(writer.pending, document.ID)
			if !document.Dirty() {
				delete(writer.blocked, document.ID)
				delete(writer.recovered, document.ID)
			}
			continue
		}
		source := document.Editor.CommittedString()
		if recovered, ok := writer.recovered[document.ID]; ok {
			if recovered == source {
				delete(writer.pending, document.ID)
				continue
			}
			delete(writer.recovered, document.ID)
		}
		if blocked, ok := writer.blocked[document.ID]; ok && blocked == source {
			delete(writer.pending, document.ID)
			continue
		}
		delete(writer.blocked, document.ID)
		if pending, ok := writer.pending[document.ID]; ok && pending.source == source && pending.path == document.Path {
			continue
		}
		writer.pending[document.ID] = autoSaveEntry{source: source, path: document.Path, due: now.Add(state.persistence.autoSaveDelay())}
	}
	for id := range writer.pending {
		if !open[id] {
			delete(writer.pending, id)
		}
	}
	for id := range writer.blocked {
		if !open[id] {
			delete(writer.blocked, id)
		}
	}
	for id := range writer.recovered {
		if !open[id] {
			delete(writer.recovered, id)
		}
	}
	state.armAutoSave(now)
}

func (state *model) armAutoSave(now time.Time) {
	writer := &state.persistence.autoSave
	var earliest time.Time
	for _, pending := range writer.pending {
		if earliest.IsZero() || pending.due.Before(earliest) {
			earliest = pending.due
		}
	}
	if earliest.IsZero() {
		if writer.timer != nil {
			writer.timer.Stop()
			writer.timer = nil
		}
		writer.armedDue = time.Time{}
		return
	}
	if writer.timer != nil && writer.armedDue.Equal(earliest) {
		return
	}
	if writer.timer != nil {
		writer.timer.Stop()
	}
	wait := earliest.Sub(now)
	if wait < 0 {
		wait = 0
	}
	writer.armedDue = earliest
	writer.timer = time.AfterFunc(wait, func() { state.invalidator.Invalidate() })
}

func (state *model) drainAutoSave() {
	writer := &state.persistence.autoSave
	if writer.timer != nil {
		writer.timer.Stop()
		writer.timer = nil
		writer.armedDue = time.Time{}
	}
	if !state.preferences.AutoSave {
		state.persistence.stopAutoSave()
		return
	}
	if state.session.Pending() != nil {
		state.persistence.cancelAutoSavePending()
		return
	}
	now := state.persistence.autoSaveNow()
	for id, pending := range writer.pending {
		if pending.due.After(now) {
			continue
		}
		delete(writer.pending, id)
		for index, document := range state.session.Tabs {
			if document.ID != id {
				continue
			}
			if document.Path != pending.path || !document.Dirty() || state.documentComposing(document) || document.Editor.CommittedString() != pending.source {
				break
			}
			state.saveAutoDocument(index, document)
			break
		}
	}
	state.scheduleAutoSave()
}

func (state *model) autosaveOnBlur() {
	if !state.preferences.AutoSaveOnBlur || state.session.Pending() != nil {
		return
	}
	for index, document := range state.session.Tabs {
		if document.Path == "" || document.ReadOnly() || state.documentComposing(document) {
			continue
		}
		if document == state.session.Current() {
			state.syncRendered(document)
			state.syncCodeBlock(document)
			syncTableCell(state, document)
			if state.hasCommittedProjectionFor(document) {
				state.message = state.local("编辑内容尚未写回原文，本次未保存", "The current edit could not be applied to source; it was not saved")
				state.invalidator.Invalidate()
				continue
			}
		}
		if !document.Dirty() {
			continue
		}
		source := document.Editor.CommittedString()
		if recovered, ok := state.persistence.autoSave.recovered[document.ID]; ok && recovered == source {
			continue
		}
		state.saveAutoDocument(index, document)
	}
}

func (state *model) saveAutoDocument(index int, document *session.Document) {
	writer := &state.persistence.autoSave
	previous := document.SavedRevision()
	if err := state.session.Save(index, ""); err != nil {
		if writer.blocked == nil {
			writer.blocked = make(map[int]string)
		}
		writer.blocked[document.ID] = document.Editor.CommittedString()
		state.message = state.local("自动保存失败：", "Auto-save failed: ") + err.Error()
		state.noteEncodingSaveFailure(document, err)
	} else {
		// Only our own successful save may advance the baseline of a panel.
		// Both panels still verify the current disk contents before acting.
		if p := &state.panels.publication; p.open && p.request.identity.document == document &&
			p.request.identity.editor == document.Editor && p.request.identity.path == document.Path &&
			p.request.revision.Same(previous) && p.request.original == document.SavedText() {
			p.request.revision = document.SavedRevision()
		}
		if a := state.media.manager.documentAssets; a != nil && a.document == document &&
			a.editor == document.Editor && a.path == document.Path &&
			a.revision.Same(previous) && a.source == document.SavedText() {
			a.revision = document.SavedRevision()
		}
		delete(writer.pending, document.ID)
		delete(writer.blocked, document.ID)
		state.media.commitPendingImageRenames(document.ID)
		state.persistence.recordLocalSnapshotWithReason(document, session.SnapshotReasonAutoSave)
		state.syncCoord().scheduleAutoSync()
		if document == state.session.Current() {
			state.message = state.local("已自动保存 ", "Auto-saved ") + document.Title
		}
	}
	state.invalidator.Invalidate()
}

func (state *persistenceState) cancelAutoSavePending() {
	writer := &state.autoSave
	if writer.timer != nil {
		writer.timer.Stop()
		writer.timer = nil
	}
	writer.armedDue = time.Time{}
	clear(writer.pending)
}

func (state *persistenceState) stopAutoSave() {
	state.cancelAutoSavePending()
	clear(state.autoSave.blocked)
}
