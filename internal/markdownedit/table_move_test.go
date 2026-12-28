package markdownedit

import (
	"errors"
	"testing"
)

func TestTableMoveReordersRawRowsAndColumns(t *testing.T) {
	const prefix = "\ufeff开头\r\n\r\n"
	const suffix = "\r\n\r\n结尾\r\n"
	const title = "| 名称 | 数量 | 说明 |\r\n| :--- | ---: | :---: |\r\n"
	const row1 = "| A\\|B |  02 | **好** |"
	const row2 = "| 李 | 3 | _test_ |"
	const row3 = "| 🍀 | 44 | X |"
	src := []byte(prefix + title + row1 + "\r\n" + row2 + "\r\n" + row3 + suffix)
	block := Parse(src)[1]
	for _, tc := range []struct {
		fromRow, fromCol, toRow, toCol int
		want                           string
	}{
		{1, 1, 3, 1, title + row2 + "\r\n" + row3 + "\r\n" + row1},
		{3, 0, 1, 0, title + row3 + "\r\n" + row1 + "\r\n" + row2},
		{0, 0, 0, 2, "| 数量 | 说明 | 名称 |\r\n| ---: | :---: | :--- |\r\n|  02 | **好** | A\\|B |\r\n| 3 | _test_ | 李 |\r\n| 44 | X | 🍀 |"},
		{2, 2, 2, 0, "| 说明 | 名称 | 数量 |\r\n| :---: | :--- | ---: |\r\n| **好** | A\\|B |  02 |\r\n| _test_ | 李 | 3 |\r\n| X | 🍀 | 44 |"},
	} {
		patch, err := MoveTable(src, block, tc.fromRow, tc.fromCol, tc.toRow, tc.toCol)
		if err != nil {
			t.Fatal(err)
		}
		moved := patch.apply(src)
		if string(moved) != prefix+tc.want+suffix || patch.Cell.Row != tc.toRow || patch.Cell.Column != tc.toCol {
			t.Errorf("bad order or selection: %q %+v", moved, patch.Cell)
		}
		undo, err := MoveTable(moved, Parse(moved)[1], tc.toRow, tc.toCol, tc.fromRow, tc.fromCol)
		if err != nil || string(undo.apply(moved)) != string(src) {
			t.Fatal("move back lost source", err)
		}
	}
	for _, v := range [][4]int{{0, 1, 1, 1}, {1, 0, 0, 0}, {1, 1, 1, 1}, {1, 1, 2, 2}, {1, 1, -1, 1}, {1, 1, 1, 3}, {4, 1, 2, 1}} {
		if _, err := MoveTable(src, block, v[0], v[1], v[2], v[3]); !errors.Is(err, ErrReadOnlyBlock) {
			t.Fatal("accepted invalid drop", v, err)
		}
	}
	if _, err := MoveTable(append(src, 'x'), block, 1, 1, 2, 1); !errors.Is(err, ErrStaleBlock) {
		t.Fatal(err)
	}
}

func TestTableMoveRejectsRaggedAndPreservesFinalEscapedPipe(t *testing.T) {
	ragged := []byte("| h | v |\n|---|---|\n| one |\n| two | three |\n")
	if _, err := MoveTable(ragged, Parse(ragged)[0], 1, 0, 2, 0); err == nil {
		t.Fatal("changed a padded cell")
	}
	src := []byte("A|B\n---|---:\nx|y\\|\n")
	patch, err := MoveTable(src, Parse(src)[0], 0, 1, 0, 0)
	if err != nil || string(patch.apply(src)) != "B|A\n---:|---\ny\\||x\n" {
		t.Fatal("lost escaped pipe", patch, err)
	}
}

func TestTableMultiMoveRowsAndColumnsKeepsHeaderAndEscapes(t *testing.T) {
	const source = "| 名 | 价 | 库存 |\r\n| :--- | ---: | :---: |\r\n| 甲\\|一 | 1 | A |\r\n| 乙 | 2 | B |\r\n| 丙 | 3 | C |\r\n| 丁 | 4 | D |"
	src := []byte(source)
	block := Parse(src)[0]
	rows, err := MoveTableRows(src, block, 1, 2, 0, 0)
	if err != nil || string(rows.apply(src)) != source {
		t.Fatalf("same row range changed source: %v %q", err, rows.apply(src))
	}
	rows, err = MoveTableRows(src, block, 1, 2, 1, 0)
	if err != nil || string(rows.apply(src)) != "| 名 | 价 | 库存 |\r\n| :--- | ---: | :---: |\r\n| 丙 | 3 | C |\r\n| 甲\\|一 | 1 | A |\r\n| 乙 | 2 | B |\r\n| 丁 | 4 | D |" {
		t.Fatalf("rows moved incorrectly: %v %q", err, rows.apply(src))
	}
	cols, err := MoveTableColumns(src, block, 0, 1, 1, 2)
	if err != nil || string(cols.apply(src)) != "| 库存 | 名 | 价 |\r\n| :---: | :--- | ---: |\r\n| A | 甲\\|一 | 1 |\r\n| B | 乙 | 2 |\r\n| C | 丙 | 3 |\r\n| D | 丁 | 4 |" {
		t.Fatalf("columns moved incorrectly: %v %q", err, cols.apply(src))
	}
}
