package markdownedit

import (
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
)

func (grid *CSVGrid) Cell(row, column int) Cell {
	cells := grid.Rows[row]
	if column < len(cells) {
		return cells[column]
	}
	end := cells[len(cells)-1].End
	return Cell{Start: end, End: end, Editable: true, Row: row, Column: column}
}

func encodeCSVField(value string, comma byte, quoted bool) string {
	if quoted || strings.ContainsAny(value, string(comma)+"\"\r\n") {
		return "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
	}
	return value
}

func (grid *CSVGrid) FieldText(cell Cell, value, newline string) string {
	raw := grid.Source[cell.Start:cell.End]
	field := encodeCSVField(strings.ReplaceAll(value, "\n", newline), grid.Comma, strings.HasPrefix(raw, "\"") || value == "" && len(grid.Rows[cell.Row]) == 1)
	if pad := cell.Column - len(grid.Rows[cell.Row]) + 1; pad > 0 {
		field = strings.Repeat(string(grid.Comma), pad) + field
	}
	return field
}

// The grid stores byte ranges into the session document. Its parsed values are
// display-only; saving, recovery and Undo always operate on that document.
type CSVGrid struct {
	Source  string
	Comma   byte
	Columns int
	Rows    [][]Cell
	Align   []TableAction
	Summary string // Last summary generated in this view; a user record named "total" remains data.
}

func ParseCSVGrid(source string, comma byte) (*CSVGrid, error) {
	grid := &CSVGrid{Source: source, Comma: comma}
	if len(source) > 8<<20 {
		return nil, errors.New("CSV/TSV 超出网格显示范围 / File too large for grid view")
	}
	plainNewlines := strings.ReplaceAll(source, "\r\n", "")
	if strings.ContainsRune(plainNewlines, '\r') || len(plainNewlines) != len(source) && strings.ContainsRune(plainNewlines, '\n') {
		return nil, errors.New("换行符不一致，请在原文中编辑 / Use raw text to preserve mixed or standalone CR line endings")
	}
	lines := []int{0}
	for i := 0; i < len(source); i++ {
		if source[i] == '\n' {
			lines = append(lines, i+1)
		}
	}
	reader := csv.NewReader(strings.NewReader(source))
	reader.Comma = rune(comma)
	reader.FieldsPerRecord = -1
	pos := 0
	addRow := func(cells []Cell) error {
		grid.Columns = max(grid.Columns, len(cells))
		if grid.Columns > 100000/(len(grid.Rows)+1) {
			return errors.New("CSV/TSV 单元格过多，请使用原文 / Too many cells for grid view")
		}
		grid.Rows = append(grid.Rows, cells)
		return nil
	}
	for {
		values, err := reader.Read()
		if err != nil && err != io.EOF {
			return nil, err
		}
		start := len(source)
		if err != io.EOF {
			line, col := reader.FieldPos(0)
			start = lines[line-1] + col - 1
		}
		// encoding/csv skips physical empty records. Keep them and their byte ranges.
		for pos < start {
			end := strings.IndexByte(source[pos:start], '\n')
			if end < 0 {
				return nil, errors.New("CSV/TSV 无法映射原文 / Cannot map record to source")
			}
			if err := addRow([]Cell{{Start: pos, End: pos, Editable: true, Row: len(grid.Rows)}}); err != nil {
				return nil, err
			}
			pos += end + 1
		}
		if err == io.EOF {
			break
		}
		pos = int(reader.InputOffset())
		end := pos
		if strings.HasSuffix(source[:end], "\n") {
			end--
			if end > start && source[end-1] == '\r' {
				end--
			}
		}
		cells := make([]Cell, len(values))
		for i := len(values) - 1; i >= 0; i-- {
			line, col := reader.FieldPos(i)
			fieldStart := lines[line-1] + col - 1
			cells[i] = Cell{Start: fieldStart, End: end, Visible: values[i], Row: len(grid.Rows), Column: i, Editable: true}
			end = fieldStart - 1
		}
		if err := addRow(cells); err != nil {
			return nil, err
		}
	}
	if len(grid.Rows) == 0 {
		return nil, errors.New("CSV/TSV 没有记录 / No records for grid view")
	}
	return grid, nil
}

// CSVEdit describes a model-independent table edit. The caller applies the
// resulting source atomically and reactivates the nearest surviving cell.
type CSVEdit struct {
	Source      string
	Row, Column int
	Summary     string
}

func (grid *CSVGrid) Edit(action TableAction, row, column int, newline string) (CSVEdit, bool) {
	if grid == nil || row < 0 || row >= len(grid.Rows) || column < 0 || column >= grid.Columns {
		return CSVEdit{}, false
	}
	rows := slices.Clone(grid.Rows)
	dataEnd := len(rows)
	last := rows[dataEnd-1]
	if grid.Summary != "" && grid.Source[last[0].Start:last[len(last)-1].End] == grid.Summary {
		dataEnd--
	}
	newCell := func(value string) Cell { return Cell{Visible: value, Start: -1} }
	switch action {
	case RowAbove, RowBelow:
		if action == RowBelow {
			row++
		}
		cells := make([]Cell, grid.Columns)
		for i := range cells {
			cells[i] = newCell("")
		}
		rows = slices.Insert(rows, row, cells)
	case RowDelete:
		rows = slices.Delete(rows, row, row+1)
	case RowDuplicate:
		rows = slices.Insert(rows, row+1, rows[row])
		row++
	case RowMoveUp:
		if row <= 1 {
			return CSVEdit{}, false
		}
		rows[row-1], rows[row] = rows[row], rows[row-1]
		row--
	case RowMoveDown:
		if row < 1 || row+1 >= len(rows) {
			return CSVEdit{}, false
		}
		rows[row], rows[row+1] = rows[row+1], rows[row]
		row++
	case ColumnLeft, ColumnRight:
		if action == ColumnRight {
			column++
		}
		for i, cells := range rows {
			if column <= len(cells) {
				rows[i] = slices.Insert(slices.Clone(cells), column, newCell(""))
			}
		}
	case ColumnDelete:
		if grid.Columns == 1 {
			rows = nil
			break
		}
		for i, cells := range rows {
			if column < len(cells) {
				rows[i] = slices.Delete(slices.Clone(cells), column, column+1)
			}
		}
	case TableDelete:
		rows = nil
	case ColumnSortAsc, ColumnSortDesc:
		value := func(row []Cell) string {
			if column >= len(row) {
				return ""
			}
			return row[column].Visible
		}
		if dataEnd < 2 {
			return CSVEdit{}, false
		}
		slices.SortStableFunc(rows[1:dataEnd], func(a, b []Cell) int {
			v := CompareTableCellValues(value(a), value(b))
			if action == ColumnSortDesc {
				return -v
			}
			return v
		})
	case TableAppendSumRow, TableAppendAvgRow:
		if dataEnd < 2 {
			return CSVEdit{}, false
		}
		rows = rows[:dataEnd]
		values := make([][]string, len(rows)-1)
		for i, record := range rows[1:] {
			for _, cell := range record {
				values[i] = append(values[i], cell.Visible)
			}
		}
		var summary []Cell
		for _, v := range SummarizeTableColumns(values, grid.Columns, action) {
			summary = append(summary, newCell(v))
		}
		row = len(rows)
		rows = append(rows, summary)
	default:
		return CSVEdit{}, false
	}
	var body strings.Builder
	lastStart := 0
	for i, record := range rows {
		lastStart = body.Len()
		for col, cell := range record {
			if col > 0 {
				body.WriteByte(grid.Comma)
			}
			if cell.Start >= 0 {
				body.WriteString(grid.Source[cell.Start:cell.End])
			} else {
				body.WriteString(encodeCSVField(cell.Visible, grid.Comma, cell.Visible == "" && len(record) == 1))
			}
		}
		// An empty final record needs quotes when the source has no final line break.
		if body.Len() == lastStart && i == len(rows)-1 && !strings.HasSuffix(grid.Source, "\n") {
			body.WriteString("\"\"")
		}
		if i+1 < len(rows) || strings.HasSuffix(grid.Source, "\n") {
			body.WriteString(newline)
		}
	}
	next := body.String()
	if next == grid.Source {
		return CSVEdit{}, false
	}

	edit := CSVEdit{Source: next, Row: min(row, len(rows)-1), Column: column}
	if action == TableAppendSumRow || action == TableAppendAvgRow {
		edit.Summary = strings.TrimSuffix(next[lastStart:], newline)
	}
	return edit, true
}

func (grid *CSVGrid) Reparse(source string) (*CSVGrid, error) {
	next, err := ParseCSVGrid(source, grid.Comma)
	if err != nil {
		return nil, err
	}
	next.Align = grid.Align
	next.Summary = grid.Summary
	return next, nil
}
