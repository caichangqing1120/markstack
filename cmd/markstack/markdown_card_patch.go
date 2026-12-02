package main

import (
	"github.com/vivaui/viva/text"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
)

func tableSourceSelection(source string, cell markdownedit.Cell, s text.Range) editing.Selection {
	return editing.TextSelection(markdownedit.CellSourceOffset(source, cell, byteOffsetOfRune(cell.Visible, s.Start)), markdownedit.CellSourceOffset(source, cell, byteOffsetOfRune(cell.Visible, s.End)))
}
