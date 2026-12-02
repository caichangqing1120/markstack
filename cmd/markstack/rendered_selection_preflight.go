package main

import "markstack/internal/markdownedit/command"

func (state *model) renderedSelectionEditSafe(selection renderedSelection, inserted string) bool {
	current := state.session.Current()
	if !selection.editable || current == nil || current.ReadOnly() || current.ID != selection.documentID || current.Text() != selection.source {
		return false
	}
	sel := selection.sourceSelection
	if selection.editable {
		sel = command.Selection{Anchor: selection.start, Head: selection.end, Card: -1}
	}
	if sel.Validate(selection.source) != nil {
		return false
	}
	var r command.Result
	if inserted == "" {
		r = command.DeleteRange([]byte(selection.source), sel, current.Newline())
	} else {
		r = command.InsertMarkdown([]byte(selection.source), sel, inserted, current.Newline())
	}
	return r.Err == nil
}
