package markdownedit

import "slices"

// applyTableRowOp executes extended body-row operations (duplicate, move up/down)
// while keeping header row 0 fixed above the Markdown separator line.
func applyTableRowOp(action TableAction, rows []tableLine, row int) ([]tableLine, int, bool) {
	switch action {
	case RowDuplicate:
		if row < 0 || row >= len(rows) {
			return rows, row, false
		}
		clone := tableLine{
			prefix: rows[row].prefix,
			suffix: rows[row].suffix,
			cells:  slices.Clone(rows[row].cells),
		}
		target := row + 1
		rows = slices.Insert(rows, target, clone)
		return rows, target, true
	case RowMoveUp:
		if row <= 1 || row >= len(rows) {
			return rows, row, true
		}
		rows[row-1], rows[row] = rows[row], rows[row-1]
		return rows, row - 1, true
	case RowMoveDown:
		if row < 1 || row+1 >= len(rows) {
			return rows, row, true
		}
		rows[row], rows[row+1] = rows[row+1], rows[row]
		return rows, row + 1, true
	default:
		return rows, row, false
	}
}
