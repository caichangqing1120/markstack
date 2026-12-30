package main

import (
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func renderedContextMarkdown(state *model, menu renderedContextMenu) (string, bool) {
	if !state.renderedContextMatches(menu) || !state.pendingCompositionFocus().IsZero() {
		return "", false
	}
	source := []byte(menu.source)
	if index, cellTarget := menu.target.In(renderedTableCells); cellTarget {
		blockIndex, cellIndex, visible, ok := state.renderedContextCell(index)
		if !ok || visible != menu.value {
			return "", false
		}
		blocks := markdownedit.Parse(source)
		sourceIndex := markdownview.SpecialSourceIndex(menu.source, &state.parsed, blockIndex, blocks)
		if sourceIndex < 0 || blocks[sourceIndex].Kind != markdownedit.Table || cellIndex >= len(blocks[sourceIndex].Cells) {
			return "", false
		}
		cell := blocks[sourceIndex].Cells[cellIndex]
		if cell.Start < 0 || cell.End > len(source) || cell.Start >= cell.End {
			return "", false
		}
		fragment := string(source[cell.Start:cell.End])
		parsed := markdownedit.Parse([]byte(fragment + "\n"))
		if len(parsed) != 1 || parsed[0].Kind != markdownedit.Paragraph || parsed[0].Visible != visible {
			return "", false
		}
		return fragment, true
	}
	switch menu.target {
	case codeInputID, tableInputID:
		return specialEditorSelectionMarkdown(state, menu.target, source, menu.value, menu.selection)
	case richInputID:
		if menu.owner == nil || menu.selection.Start >= menu.selection.End ||
			menu.value != state.rich.block.Visible || menu.selection.Start < 0 ||
			menu.selection.End > utf8.RuneCountInString(menu.value) {
			return "", false
		}
		if _, composing := menu.owner.Composition(); composing {
			return "", false
		}
		start := byteOffsetOfRune(menu.value, menu.selection.Start)
		end := byteOffsetOfRune(menu.value, menu.selection.End)
		fragment, err := markdownedit.CopyMarkdownRange(source, state.rich.block, start, end)
		return fragment, err == nil
	case renderedSelectionID:
		selection := state.selection
		if !selection.active || selection.source != menu.source || selection.visible != menu.value ||
			selection.first < 0 || selection.last < selection.first || selection.last >= len(state.parsed.Blocks) {
			return "", false
		}
		r := markdownview.SelectionRange{First: selection.first, Last: selection.last, From: selection.firstOffset, To: selection.lastOffset}
		return r.CopyMarkdown(&state.parsed, source, selection.start, selection.end, selection.prefix, selection.suffix)
	}
	return "", false
}

func specialEditorSelectionMarkdown(state *model, target gfx.ID, source []byte, value string, selection text.Range) (string, bool) {
	if selection.Start < 0 || selection.Start >= selection.End || selection.End > utf8.RuneCountInString(value) {
		return "", false
	}
	start, end := byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	if target == codeInputID {
		code := state.codeBlock.block.Code
		if !code.Editable || code.Math || value != code.Visible || code.Start < 2 || code.End > len(source) {
			return "", false
		}
		return markdownedit.CopyFencedCode(source, code, value[start:end])
	}
	cell := state.table.cell
	if !cell.Editable || value != cell.Visible {
		return "", false
	}
	raw := string(source[cell.Start:cell.End])
	local := []byte(raw + "\n")
	blocks := markdownedit.Parse(local)
	if start == 0 && end == len(value) {
		if len(blocks) == 1 && blocks[0].Kind == markdownedit.Paragraph && blocks[0].Editable && blocks[0].Visible == value {
			return raw, true
		}
		return "", false
	}
	if len(blocks) == 1 && blocks[0].Editable && blocks[0].Visible == value {
		fragment, err := markdownedit.CopyMarkdownRange(local, blocks[0], start, end)
		if err == nil {
			return fragment, true
		}
	}
	return markdownedit.CellText(value[start:end]), true
}
