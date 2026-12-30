package main

import "markstack/internal/markdownedit/command"

func (state *model) renderedSelectionEditSafe(selection renderedSelection, inserted string) bool {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || current.ID != selection.documentID || current.Text() != selection.source {
		return false
	}
	if table := selection.tableText; table != nil {
		return command.ReplaceTableTextRange([]byte(selection.source), table.block, table.anchor, table.head, inserted, current.Newline()).Err == nil
	}
	sel, deletable := renderedDeletionSelection(state, selection)
	if !selection.editable && (inserted != "" || !deletable) {
		return false
	}
	if sel.Validate(selection.source) != nil {
		return false
	}
	var r command.Result
	if inserted == "" {
		r = command.DeleteRenderedRange([]byte(selection.source), sel, current.Newline())
	} else {
		r = command.InsertMarkdown([]byte(selection.source), sel, inserted, current.Newline())
	}
	return r.Err == nil
}
