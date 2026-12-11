package command

import (
	"errors"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"strings"
	"unicode/utf8"
)

var ErrCellStructure = errors.New("单元格输入改变了表格结构，原文未改")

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
	if _, err := markdownedit.TableTextRanges(src, table, markdownedit.TablePoint{Row: row, Column: column}, markdownedit.TablePoint{Row: row, Column: column, Offset: len(cell.Visible)}); err != nil {
		return failure(editing.TextSelection(cell.Start, cell.Start), err)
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
	return replaceTableCellRange(src, table, cell, p.Start, p.End, p.Text, newline)
}

func replaceTableCellRange(src []byte, table markdownedit.Block, cell markdownedit.Cell, start, end int, value, newline string) Result {
	if !markdownedit.CellTextBoundary(cell, start) || !markdownedit.CellTextBoundary(cell, end) {
		return failure(editing.TextSelection(cell.Start, cell.Start), markdownedit.ErrReadOnlyBlock)
	}
	if !markdownedit.CellHasInline(cell) {
		next, err := markdownedit.ReplaceCell(src, table, cell.Row, cell.Column, cell.Visible[:start]+value+cell.Visible[end:])
		if err != nil {
			return failure(editing.TextSelection(cell.Start, cell.Start), err)
		}
		return Result{Patches: Diff(src, next)}
	}
	a, b, code := markdownedit.CellEditRange(string(src), cell, start, end)
	inserted := markdownedit.CellText(value)
	if code && !strings.ContainsAny(value, "\r\n") {
		inserted = strings.ReplaceAll(value, "|", "\\|")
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
			if c.Row == cell.Row && c.Column == cell.Column && c.Editable && c.Visible == cell.Visible[:start]+value+cell.Visible[end:] {
				return r
			}
		}
	}
	return failure(editing.TextSelection(a, b), ErrCellStructure)
}

// ReplaceTableTextRange returns disjoint per-cell patches. It never removes a
// raw source interval across the row's pipes or header separator, and only the
// first selected cell receives inserted text. This is one document transaction.
func ReplaceTableTextRange(src []byte, table markdownedit.Block, anchor, head markdownedit.TablePoint, inserted, newline string) Result {
	if !utf8.ValidString(inserted) || strings.ContainsRune(inserted, 0) {
		return failure(editing.TextSelection(0, 0), markdownedit.ErrReadOnlyBlock)
	}
	ranges, err := markdownedit.TableTextRanges(src, table, anchor, head)
	if err != nil {
		return failure(editing.TextSelection(0, 0), err)
	}
	first := ranges[0]
	before := editing.TextSelection(markdownedit.CellSourceOffset(string(src), first.Cell, first.Start), markdownedit.CellSourceOffset(string(src), ranges[len(ranges)-1].Cell, ranges[len(ranges)-1].End))
	if err := valid(src, before, newline); err != nil {
		return failure(before, err)
	}
	inserted = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(inserted)
	var patches []Patch
	for i, part := range ranges {
		value := ""
		if i == 0 {
			value = inserted
		}
		r := replaceTableCellRange(src, table, part.Cell, part.Start, part.End, value, newline)
		if r.Err != nil {
			return failure(before, r.Err)
		}
		for _, patch := range r.Patches {
			if patch.Start < part.Cell.Start || patch.End > part.Cell.End {
				return failure(before, markdownedit.ErrReadOnlyBlock)
			}
			patches = append(patches, patch)
		}
	}
	next := Apply(src, patches)
	for _, block := range markdownedit.Parse(next) {
		if block.Kind != markdownedit.Table || block.Start != table.Start || len(block.Cells) != len(table.Cells) {
			continue
		}
		for _, cell := range block.Cells {
			if cell.Row == first.Cell.Row && cell.Column == first.Cell.Column && cell.Editable {
				at := markdownedit.CellSourceOffset(string(next), cell, first.Start+len(inserted))
				return Result{Patches: patches, Sel: editing.TextSelection(at, at)}
			}
		}
	}
	return failure(before, markdownedit.ErrReadOnlyBlock)
}
