package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

func (state *model) bindRenderedCutPreflight(target gfx.ID) {
	switch target {
	case richInputID:
		state.rich.textInput.CanCut = state.canCutRenderedSelection
	case codeInputID:
		state.codeBlock.textInput.CanCut = state.canCutCodeSelection
	case tableInputID:
		state.table.textInput.CanCut = state.canCutTableSelection
		_, csv := state.csvBinding(state.session.Current())
		state.table.textInput.CopyOverride = !csv
		state.table.textInput.CopyText = func() string {
			cell := &state.table
			if cell.input == nil || cell.input.String() != cell.cell.Visible || !state.pendingCompositionFocus().IsZero() {
				return ""
			}
			selection := cell.input.Selection()
			value, _ := markdownedit.CopyTableTextRange([]byte(cell.source), cell.block, markdownedit.TablePoint{Row: cell.row, Column: cell.column, Offset: byteOffsetOfRune(cell.cell.Visible, selection.Start)}, markdownedit.TablePoint{Row: cell.row, Column: cell.column, Offset: byteOffsetOfRune(cell.cell.Visible, selection.End)})
			return value
		}
	}
}

func (state *model) canCutRenderedSelection() bool {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || state.mode != renderedMode || !state.rich.active ||
		state.rich.documentID != current.ID || state.rich.source != current.Text() ||
		!state.rich.block.Editable || state.rich.input == nil || state.rich.input.String() != state.rich.block.Visible ||
		!state.pendingCompositionFocus().IsZero() {
		return false
	}
	input := state.rich.input
	if _, composing := input.Composition(); composing {
		return false
	}
	selection := input.Selection()
	if selection.Start >= selection.End {
		return false
	}
	block := state.rich.block
	value := input.String()
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	if markdownedit.EditableRange(block, start, end) {
		visible := value[:start] + value[end:]
		if visible == "" {
			_, ok := markdownedit.RemovableRenderedParagraph(current.Text(), block, state.rich.sourceIndex)
			return ok
		}
		_, err := markdownedit.Replace([]byte(current.Text()), block, visible)
		return err == nil
	}
	_, err := markdownedit.ReplaceSelection([]byte(current.Text()), block, start, end, "")
	return err == nil
}

func (state *model) canCutCodeSelection() bool {
	current, code := state.session.Current(), &state.codeBlock
	if current == nil || current.ReadOnly() || state.mode != renderedMode || !code.active ||
		code.documentID != current.ID || code.source != current.Text() || code.input == nil ||
		code.input.String() != code.block.Code.Visible || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if _, composing := code.input.Composition(); composing {
		return false
	}
	selection := code.input.Selection()
	if selection.Start >= selection.End {
		return false
	}
	value := code.input.String()
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	_, err := markdownedit.ReplaceCode([]byte(code.source), code.block, value[:start]+value[end:])
	return err == nil
}

func (state *model) canCutTableSelection() bool {
	current, cell := state.session.Current(), &state.table
	if current == nil || current.ReadOnly() || state.mode != renderedMode || !cell.active ||
		cell.documentID != current.ID || cell.source != current.Text() || cell.input == nil ||
		cell.input.String() != cell.cell.Visible || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if _, composing := cell.input.Composition(); composing {
		return false
	}
	selection := cell.input.Selection()
	if selection.Start >= selection.End {
		return false
	}
	if _, grid := state.csvBinding(current); grid {
		return true
	}
	value := cell.input.String()
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	r := command.ReplaceTableTextRange([]byte(cell.source), cell.block, markdownedit.TablePoint{Row: cell.row, Column: cell.column, Offset: start}, markdownedit.TablePoint{Row: cell.row, Column: cell.column, Offset: end}, "", current.Newline())
	return r.Err == nil && len(r.Patches) > 0
}
