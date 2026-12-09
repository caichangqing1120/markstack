package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
)

func (state *model) bindRenderedCutPreflight(target gfx.ID) {
	switch target {
	case richInputID:
		state.rich.textInput.CanCut = state.canCutRenderedSelection
	case codeInputID:
		state.codeBlock.textInput.CanCut = state.canCutCodeSelection
	case tableInputID:
		state.table.textInput.CanCut = state.canCutTableSelection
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
			_, ok := removableRenderedParagraph(current.Text(), block, state.rich.sourceIndex)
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
	replacement := value[:start] + value[end:]
	next, err := markdownedit.ReplaceCell([]byte(cell.source), cell.block, cell.row, cell.column, replacement)
	if err != nil {
		return false
	}
	maxStart := cell.cell.Start
	if replacement == "" {
		for offset := cell.cell.End; offset < len(cell.source) && (cell.source[offset] == ' ' || cell.source[offset] == '\t'); offset++ {
			maxStart++
		}
	}
	found := false
	for _, block := range markdownedit.Parse(next) {
		if block.Kind != markdownedit.Table {
			continue
		}
		for _, updated := range block.Cells {
			if updated.Row == cell.row && updated.Column == cell.column &&
				updated.Start >= cell.cell.Start && updated.Start <= maxStart && updated.Visible == replacement {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return false
	}
	patchStart, patchEnd, inserted := renderedInputSourceEdit(cell.cell.Visible, replacement, start)
	return cell.source[:cell.cell.Start+patchStart]+inserted+cell.source[cell.cell.Start+patchEnd:] == string(next)
}
