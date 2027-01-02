package markdownedit

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// applyTableRowOp executes extended body-row and column operations (duplicate, move,
// smart sort, and SUM/AVG summary rows) while keeping header row 0 fixed above the separator.
func applyTableRowOp(action TableAction, rows []tableLine, row, column int) ([]tableLine, int, bool) {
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
	case ColumnSortAsc, ColumnSortDesc:
		if column < 0 || len(rows) == 0 || column >= len(rows[0].cells) {
			return rows, row, false
		}
		if len(rows) <= 2 {
			return rows, row, true
		}
		endIdx := len(rows)
		if endIdx > 2 && isTableSummaryRow(rows[endIdx-1]) {
			endIdx--
		}
		if endIdx <= 2 {
			return rows, row, true
		}
		desc := action == ColumnSortDesc
		body := rows[1:endIdx]
		slices.SortStableFunc(body, func(a, b tableLine) int {
			cmp := CompareTableCellValues(a.cells[column], b.cells[column])
			if desc {
				return -cmp
			}
			return cmp
		})
		if row == 0 {
			row = 1
		}
		return rows, min(row, len(rows)-1), true
	case TableAppendSumRow, TableAppendAvgRow:
		if len(rows) < 2 {
			return rows, row, false
		}
		cols := len(rows[0].cells)
		dataEnd := len(rows)
		replacingSummary := false
		if dataEnd >= 2 && isTableSummaryRow(rows[dataEnd-1]) {
			dataEnd--
			replacingSummary = true
		}
		if dataEnd <= 1 {
			return rows, row, false
		}
		dataRows := rows[1:dataEnd]
		values := make([][]string, len(dataRows))
		for i, r := range dataRows {
			values[i] = r.cells
		}
		summaryCells := SummarizeTableColumns(values, cols, action)
		for i, value := range summaryCells {
			if i == 0 && (value == "平均" || value == "合计") {
				value = "**" + value + "**"
			}
			summaryCells[i] = " " + value + " "
		}
		summaryLine := tableLine{
			prefix: rows[0].prefix,
			suffix: rows[0].suffix,
			cells:  summaryCells,
		}
		summaryLine.ensureEdges()
		if replacingSummary {
			rows[len(rows)-1] = summaryLine
		} else {
			rows = append(rows, summaryLine)
		}
		return rows, len(rows) - 1, true
	default:
		return rows, row, false
	}
}

// SummarizeTableColumns returns literal cell values for Markdown and CSV displays.
func SummarizeTableColumns(dataRows [][]string, cols int, action TableAction) []string {
	summaryCells := make([]string, cols)
	for c := 0; c < cols; c++ {
		sum := 0.0
		count := 0
		nonEmpty := 0
		hasDecimal := false
		allPercent := true
		for _, cells := range dataRows {
			if c >= len(cells) {
				continue
			}
			raw := cleanTableCellMetricText(cells[c])
			if raw == "" || raw == "-" || raw == "—" {
				continue
			}
			nonEmpty++
			val, isPct, hasDec, ok := parseTableNumber(raw)
			if ok {
				sum += val
				count++
				if hasDec {
					hasDecimal = true
				}
				if !isPct {
					allPercent = false
				}
			} else {
				allPercent = false
			}
		}
		useNumeric := count > 0 && (c > 0 || count == nonEmpty)
		if useNumeric {
			result := sum
			if action == TableAppendAvgRow {
				result = sum / float64(count)
				if math.Abs(result-math.Round(result)) >= 1e-9 {
					hasDecimal = true
				}
			}
			formatted := formatTableStatNumber(result, hasDecimal)
			if allPercent && count > 0 {
				formatted += "%"
			}
			summaryCells[c] = formatted
		} else if c == 0 {
			if action == TableAppendAvgRow {
				summaryCells[c] = "平均"
			} else {
				summaryCells[c] = "合计"
			}
		} else {
			summaryCells[c] = "—"
		}
	}
	return summaryCells
}

func isTableSummaryRow(line tableLine) bool {
	if len(line.cells) == 0 {
		return false
	}
	first := strings.ToLower(cleanTableCellMetricText(line.cells[0]))
	switch first {
	case "合计", "总计", "平均", "均值", "sum", "total", "avg", "average":
		return true
	default:
		return false
	}
}

func cleanTableCellMetricText(raw string) string {
	s := strings.TrimSpace(raw)
	for {
		next := strings.TrimPrefix(strings.TrimSuffix(s, "**"), "**")
		next = strings.TrimPrefix(strings.TrimSuffix(next, "`"), "`")
		next = strings.TrimSpace(next)
		if next == s {
			return s
		}
		s = next
	}
}

// TabularCell selects single-line numbers, amounts, percentages and dates for
// equal-width digits without rewriting the displayed text.
func TabularCell(value string) bool {
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return false
	}
	first, _ := utf8.DecodeRuneInString(strings.TrimSpace(value))
	if !strings.ContainsRune("0123456789+-.$¥￥€£", first) {
		return false
	}
	if _, _, _, ok := parseTableNumber(value); ok {
		return true
	}
	_, ok := parseTableDate(strings.TrimSpace(value))
	return ok
}

func parseTableNumber(raw string) (val float64, isPercent, hasDecimal, ok bool) {
	s := cleanTableCellMetricText(raw)
	if s == "" {
		return 0, false, false, false
	}
	if strings.HasSuffix(s, "%") {
		isPercent = true
		s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	}
	for _, sym := range []string{"$", "¥", "￥", "€", "£"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, sym))
	}
	s = strings.ReplaceAll(s, ",", "")
	if s == "" {
		return 0, false, false, false
	}
	hasDecimal = strings.ContainsRune(s, '.')
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false, false, false
	}
	return v, isPercent, hasDecimal, true
}

func formatTableStatNumber(v float64, hasDecimal bool) string {
	if !hasDecimal && math.Abs(v-math.Round(v)) < 1e-9 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	s := fmt.Sprintf("%.2f", v)
	return s
}

func parseTableDate(raw string) (time.Time, bool) {
	s := cleanTableCellMetricText(raw)
	for _, layout := range []string{"2006-01-02", "2006/01/02", "2006.01.02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func CompareTableCellValues(a, b string) int {
	ca := cleanTableCellMetricText(a)
	cb := cleanTableCellMetricText(b)
	if na, _, _, okA := parseTableNumber(ca); okA {
		if nb, _, _, okB := parseTableNumber(cb); okB {
			switch {
			case na < nb:
				return -1
			case na > nb:
				return 1
			default:
				return 0
			}
		}
	}
	if da, okA := parseTableDate(ca); okA {
		if db, okB := parseTableDate(cb); okB {
			switch {
			case da.Before(db):
				return -1
			case da.After(db):
				return 1
			default:
				return 0
			}
		}
	}
	la, lb := strings.ToLower(ca), strings.ToLower(cb)
	if la != lb {
		return strings.Compare(la, lb)
	}
	return strings.Compare(ca, cb)
}
