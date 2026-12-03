package command

import (
	"errors"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"strings"
)

// ReplaceTableCell preserves inline syntax and delegates deletion/paired-marker
// repairs to the shared command layer. Literal cells keep the lossless codec.
func ReplaceTableCell(src []byte, table markdownedit.Block, row, column int, value, newline string) Result {
	var cell markdownedit.Cell
	found := false
	for _, c := range table.Cells {
		if c.Row == row && c.Column == column {
			cell = c
			found = true
			break
		}
	}
	if !found || !cell.Editable {
		return failure(editing.TextSelection(0, 0), markdownedit.ErrReadOnlyBlock)
	}
	if !markdownedit.CellHasInline(cell) {
		next, err := markdownedit.ReplaceCell(src, table, row, column, value)
		if err != nil {
			return failure(editing.TextSelection(cell.Start, cell.Start), err)
		}
		return Result{Patches: Diff(src, next)}
	}
	changes := Diff([]byte(cell.Visible), []byte(value))
	if len(changes) == 0 {
		return Result{}
	}
	p := changes[0]
	a, b := markdownedit.CellSourceOffset(string(src), cell, p.Start), markdownedit.CellSourceOffset(string(src), cell, p.End)
	inserted := markdownedit.CellText(p.Text)
	if markdownedit.CellCodeAt(cell, p.Start) && !strings.ContainsAny(p.Text, "\r\n") {
		inserted = strings.ReplaceAll(p.Text, "|", "\\|")
	}
	r := InsertText(src, editing.TextSelection(a, b), inserted, newline)
	if r.Err != nil {
		return r
	}
	next := Apply(src, r.Patches)
	for _, block := range markdownedit.Parse(next) {
		if block.Kind != markdownedit.Table || block.Start != table.Start || len(block.Cells) != len(table.Cells) {
			continue
		}
		for _, c := range block.Cells {
			if c.Row == row && c.Column == column && c.Editable && c.Visible == value {
				return r
			}
		}
	}
	return failure(editing.TextSelection(a, b), errors.New("单元格输入改变了表格结构，原文未改"))
}
