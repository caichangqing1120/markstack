package markdownedit

import "testing"

func TestCSVProjectionPreservesMultilineQuotingAndRaggedCells(t *testing.T) {
	const source = "key,value\r\n\"多\r\n行\",1\r\n空"
	grid, err := ParseCSVGrid(source, ',')
	if err != nil || len(grid.Rows) != 3 || grid.Columns != 2 {
		t.Fatal(err)
	}
	c := grid.Cell(1, 0)
	if source[c.Start:c.End] != "\"多\r\n行\"" || grid.FieldText(c, "中\n文", "\r\n") != "\"中\r\n文\"" {
		t.Fatal(c)
	}
	missing := grid.Cell(2, 1)
	if got := grid.FieldText(missing, "a,b", "\r\n"); got != ",\"a,b\"" {
		t.Fatal(got)
	}
	e, ok := grid.Edit(RowDuplicate, 1, 0, "\r\n")
	if !ok || e.Source != "key,value\r\n\"多\r\n行\",1\r\n\"多\r\n行\",1\r\n空" || e.Row != 2 || grid.Source != source {
		t.Fatal(e)
	}
	if _, ok := grid.Edit(RowDelete, -1, 0, "\r\n"); ok {
		t.Fatal("accepted negative row")
	}
	if _, ok := grid.Edit(ColumnDelete, 1, 2, "\r\n"); ok {
		t.Fatal("accepted invalid column")
	}
	if _, err := ParseCSVGrid("a,b\r\nx,y\n", ','); err == nil {
		t.Fatal("mixed newlines")
	}
}

func TestCSVEmptyRecordAndEscapedQuote(t *testing.T) {
	grid, err := ParseCSVGrid("a\tb\n\n\"c\"\"d\"\t值\n", '\t')
	if err != nil || len(grid.Rows) != 3 || grid.Cell(2, 0).Visible != "c\"d" {
		t.Fatal(grid, err)
	}
	if grid.FieldText(grid.Cell(1, 0), "", "\n") != "\"\"" {
		t.Fatal("empty record lost")
	}
	if _, ok := grid.Edit(ColumnSortAsc, 0, -1, "\n"); ok {
		t.Fatal("column underflow")
	}
}
