package markdownedit

import (
	"encoding/csv"
	"strings"
)

// CopyTableAxis exports the displayed cells in document order. Quoting is
// needed for tabs, line breaks and quotes inside a single spreadsheet cell.
func CopyTableAxis(block Block, columns bool, first, last int) string {
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	w.Comma = '\t'
	row := -1
	var fields []string
	for _, c := range block.Cells {
		key := c.Row
		if columns {
			key = c.Column
		}
		if key < first || key > last {
			continue
		}
		if row != c.Row {
			if len(fields) > 0 {
				_ = w.Write(fields)
			}
			row = c.Row
			fields = fields[:0]
		}
		fields = append(fields, c.Visible)
	}
	if len(fields) > 0 {
		_ = w.Write(fields)
	}
	w.Flush()
	return strings.TrimSuffix(buf.String(), "\n")
}
