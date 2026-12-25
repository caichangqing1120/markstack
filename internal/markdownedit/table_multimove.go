package markdownedit

import "slices"

// MoveTableRows moves a contiguous range of body rows. insertAt is the row
// index in the body after the selected rows have been removed. The header and
// alignment rows remain fixed and every byte inside an untouched row is kept.
func MoveTableRows(source []byte, block Block, first, last, insertAt, column int) (TablePatch, error) {
	if sourceFingerprint(source) != block.source {
		return TablePatch{}, ErrStaleBlock
	}
	lines, newline, columns, ok := tableLines(source, block)
	if !ok || first < 1 || last < first || last >= len(lines)-1 || insertAt < 0 || insertAt > len(lines)-2-(last-first+1) || column < 0 || column >= columns {
		return TablePatch{}, ErrReadOnlyBlock
	}
	body := slices.Clone(lines[2:])
	selected := slices.Clone(body[first-1 : last])
	body = slices.Delete(body, first-1, last)
	body = slices.Insert(body, insertAt, selected...)
	rows := append(slices.Clone(lines[:1]), body...)
	return tableReplacement(source, block, rows, lines[1], newline, columns, insertAt+1, column)
}

// MoveTableColumns moves a contiguous range of columns and keeps the header's
// alignment markers attached to their columns.
func MoveTableColumns(source []byte, block Block, first, last, insertAt, row int) (TablePatch, error) {
	if sourceFingerprint(source) != block.source {
		return TablePatch{}, ErrStaleBlock
	}
	lines, newline, columns, ok := tableLines(source, block)
	if !ok || first < 0 || last < first || last >= columns || insertAt < 0 || insertAt > columns-(last-first+1) || row < 0 || row >= len(lines)-1 {
		return TablePatch{}, ErrReadOnlyBlock
	}
	separator := lines[1]
	rows := slices.Delete(slices.Clone(lines), 1, 2)
	for index := range rows {
		values := slices.Clone(rows[index].cells[first : last+1])
		rows[index].cells = slices.Delete(rows[index].cells, first, last+1)
		rows[index].cells = slices.Insert(rows[index].cells, insertAt, values...)
	}
	values := slices.Clone(separator.cells[first : last+1])
	separator.cells = slices.Delete(separator.cells, first, last+1)
	separator.cells = slices.Insert(separator.cells, insertAt, values...)
	return tableReplacement(source, block, rows, separator, newline, columns, row, insertAt)
}
