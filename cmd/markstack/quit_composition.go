package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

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
