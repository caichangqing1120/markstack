package markdownedit

import "strings"

// TablePoint is a visible UTF-8 byte boundary in a parser-proven cell. It never
// denotes the Markdown pipes or the header separator.
type TablePoint struct{ Row, Column, Offset int }

type TableCellTextRange struct {
	Cell       Cell
	Start, End int
}

// TableTextRanges validates every crossed cell before returning any edit work.
// The table's fingerprint binds these coordinates to this exact source revision.
func TableTextRanges(source []byte, table Block, anchor, head TablePoint) ([]TableCellTextRange, error) {
	if sourceFingerprint(source) != table.source {
		return nil, ErrStaleBlock
	}
	if table.Kind != Table || len(table.Cells) == 0 {
		return nil, ErrReadOnlyBlock
	}
	index := func(point TablePoint) int {
		for i, cell := range table.Cells {
			if cell.Row == point.Row && cell.Column == point.Column && CellTextBoundary(cell, point.Offset) {
				return i
			}
		}
		return -1
	}
	a, b := index(anchor), index(head)
	if a < 0 || b < 0 {
		return nil, ErrReadOnlyBlock
	}
	if a > b || a == b && anchor.Offset > head.Offset {
		a, b, anchor, head = b, a, head, anchor
	}
	ranges := make([]TableCellTextRange, 0, b-a+1)
	for i := a; i <= b; i++ {
		cell := table.Cells[i]
		if !cell.Editable || cell.Start < table.Start || cell.End < cell.Start || cell.End > table.End || cell.End > len(source) {
			return nil, ErrReadOnlyBlock
		}
		start, end := 0, len(cell.Visible)
		if i == a {
			start = anchor.Offset
		}
		if i == b {
			end = head.Offset
		}
		ranges = append(ranges, TableCellTextRange{Cell: cell, Start: start, End: end})
	}
	return ranges, nil
}

func CopyTableTextRange(source []byte, table Block, anchor, head TablePoint) (string, error) {
	ranges, err := TableTextRanges(source, table, anchor, head)
	if err != nil {
		return "", err
	}
	var value strings.Builder
	for i, part := range ranges {
		if i > 0 {
			if part.Cell.Row != ranges[i-1].Cell.Row {
				value.WriteByte('\n')
			} else {
				value.WriteByte('\t')
			}
		}
		cell, start := part.Cell, part.Start
		if cell.inline != nil {
			for _, unit := range cell.inline.units {
				if !unit.atomic || unit.visibleStart < part.Start || unit.visibleEnd > part.End {
					continue
				}
				value.WriteString(cell.Visible[start:unit.visibleStart])
				value.Write(source[unit.start:unit.end])
				start = unit.visibleEnd
			}
		}
		value.WriteString(cell.Visible[start:part.End])
	}
	return value.String(), nil
}

func TableTextOffset(table Block, point TablePoint) (int, bool) {
	offset := 0
	for i, cell := range table.Cells {
		if i > 0 {
			offset++
		}
		if cell.Row == point.Row && cell.Column == point.Column {
			return offset + point.Offset, CellTextBoundary(cell, point.Offset)
		}
		offset += len(cell.Visible)
	}
	return 0, false
}

func TablePointAtOffset(table Block, offset int, forward bool) (TablePoint, bool) {
	if offset < 0 {
		return TablePoint{}, false
	}
	for i, cell := range table.Cells {
		if offset <= len(cell.Visible) {
			return TablePoint{cell.Row, cell.Column, CellSnapTextOffset(cell, offset, forward)}, true
		}
		offset -= len(cell.Visible)
		if i+1 < len(table.Cells) {
			offset--
		}
	}
	return TablePoint{}, false
}
