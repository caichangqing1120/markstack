package main

import (
	"markstack/internal/session"
)

func indentSource(state *model, outdent bool) {
	if !sourceIndentAvailable(state.mode, state.session.Current()) {
		return
	}
	current := state.session.Current()
	if _, composing := current.Editor.Composition(); composing {
		return
	}
	selection := current.Editor.Selection()
	if !outdent && selection.Start == selection.End {
		current.Editor.Paste("\t")
		return
	}
	source := current.Text()
	edits, after := session.IndentReplacements(source, selection, current.Editor.Caret(), outdent, state.preferences.TabWidth())
	if len(edits) == 0 {
		return
	}
	replacement := session.CompactSourceIndent(source, edits)
	if err := current.Editor.ReplaceRangesWith([]session.Replacement{replacement}, session.ReplaceRangesOptions{AfterSelection: &after}); err != nil {
		state.message = err.Error()
	}
}
