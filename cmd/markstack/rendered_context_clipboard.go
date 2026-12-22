package main

import (
	"bytes"
	"strings"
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
		blocks := markdownedit.Parse(source)
		mapping := markdownview.Mapping(&state.parsed, blocks)
		for row := selection.first; row <= selection.last; row++ {
			index := mapping[row]
			if index < 0 || index != mapping[selection.first]+row-selection.first ||
				!blocks[index].Editable || blocks[index].IsCard() || markdownview.Plain(&state.parsed, row) != blocks[index].Visible {
				return "", false
			}
		}
		first := blocks[mapping[selection.first]]
		last := blocks[mapping[selection.last]]
		if selection.first == selection.last {
			fragment, err := markdownedit.CopyMarkdownRange(source, first, selection.firstOffset, selection.lastOffset)
			return fragment, err == nil
		}
		if first.List != nil && selection.firstOffset != 0 {
			return "", false
		}
		start, startErr := markdownedit.CrossBlockEdgeAt(source, first, selection.firstOffset, false)
		end, endErr := markdownedit.CrossBlockEdgeAt(source, last, selection.lastOffset, true)
		if startErr != nil || endErr != nil || start.Retain != "" || end.Retain != "" ||
			selection.start != start.Offset || selection.end != end.Offset || selection.prefix != "" || selection.suffix != "" ||
			start.Offset < 0 || end.Offset > len(source) || start.Offset >= end.Offset {
			return "", false
		}
		markdownStart := start.Offset
		if selection.firstOffset == 0 {
			line := bytes.LastIndexByte(source[:first.Start], '\n') + 1
			if first.List != nil {
				line = first.List.Line
			}
			if line < first.Start && !(line == 0 && bytes.Equal(source[:first.Start], []byte("\xef\xbb\xbf"))) {
				whole, err := markdownedit.CopyMarkdownRange(source, first, 0, len(first.Visible))
				if err != nil || !strings.HasSuffix(whole, string(source[first.Start:first.End])) ||
					first.End-len(whole) < line {
					return "", false
				}
				markdownStart = first.End - len(whole)
			}
		}
		if selection.lastOffset == 0 {
			line := bytes.LastIndexByte(source[:last.Start], '\n') + 1
			if last.List != nil {
				line = last.List.Line
			}
			if line < last.Start {
				return "", false
			}
		}
		if markdownStart >= end.Offset {
			return "", false
		}
		if first.List != nil && first.List.Start > first.List.Line && selection.firstOffset == 0 {
			return nestedListMarkdownSelection(source, blocks, mapping, selection, markdownStart, end.Offset)
		}
		return string(source[markdownStart:end.Offset]), true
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

func nestedListMarkdownSelection(source []byte, blocks []markdownedit.Block, mapping []int, selection renderedSelection, start, end int) (string, bool) {
	first := blocks[mapping[selection.first]]
	indent := first.List.Start - first.List.Line
	if indent <= 0 || start != first.List.Start {
		return "", false
	}
	var result bytes.Buffer
	cursor := start
	for row := selection.first + 1; row <= selection.last; row++ {
		block := blocks[mapping[row]]
		if block.List == nil || block.List.Line >= end {
			continue
		}
		lineIndent := block.List.Start - block.List.Line
		if lineIndent < indent || block.List.Line < cursor || block.List.Line+indent > end ||
			len(bytes.Trim(source[block.List.Line:block.List.Line+indent], " ")) != 0 {
			return "", false
		}
		result.Write(source[cursor:block.List.Line])
		cursor = block.List.Line + indent
	}
	result.Write(source[cursor:end])
	fragment := result.String()
	copied := markdownedit.Parse([]byte(fragment))
	count := selection.last - selection.first + 1
	if selection.lastOffset == 0 {
		count--
	}
	if len(copied) != count {
		return "", false
	}
	for index, block := range copied {
		original := blocks[mapping[selection.first+index]]
		visible := original.Visible
		if selection.first+index == selection.last {
			visible = visible[:selection.lastOffset]
		}
		if block.Kind != original.Kind || block.Visible != visible || block.Task != original.Task || block.Checked != original.Checked {
			return "", false
		}
		if original.List != nil && (block.List == nil || block.List.Depth != original.List.Depth-first.List.Depth) {
			return "", false
		}
	}
	return fragment, true
}
