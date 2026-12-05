package markdownedit

import "testing"

func TestTableDuplicateAndMoveRowsLossless(t *testing.T) {
	src := []byte("| Name | Score |\n| --- | --- |\n| Alpha | 10 |\n| Beta | 20 |\n")
	blocks := Parse(src)
	if len(blocks) != 1 || blocks[0].Kind != Table {
		t.Fatalf("expected 1 table block, got %+v", blocks)
	}

	// Duplicate body row 1 (Alpha)
	patch, err := PatchTable(src, blocks[0], 1, 0, RowDuplicate)
	if err != nil {
		t.Fatalf("RowDuplicate failed: %v", err)
	}
	wantDup := "| Name | Score |\n| --- | --- |\n| Alpha | 10 |\n| Alpha | 10 |\n| Beta | 20 |\n"
	afterDup := patch.apply(src)
	if string(afterDup) != wantDup || patch.Cell.Row != 2 {
		t.Fatalf("after RowDuplicate (row=%d):\n%s\nwant:\n%s", patch.Cell.Row, afterDup, wantDup)
	}

	// Move Beta (row 3) up to row 2
	blocks2 := Parse(afterDup)
	patchUp, err := PatchTable(afterDup, blocks2[0], 3, 1, RowMoveUp)
	if err != nil {
		t.Fatalf("RowMoveUp failed: %v", err)
	}
	afterUp := patchUp.apply(afterDup)
	wantUp := "| Name | Score |\n| --- | --- |\n| Alpha | 10 |\n| Beta | 20 |\n| Alpha | 10 |\n"
	if string(afterUp) != wantUp || patchUp.Cell.Row != 2 || patchUp.Cell.Column != 1 {
		t.Fatalf("after RowMoveUp (row=%d col=%d):\n%s\nwant:\n%s", patchUp.Cell.Row, patchUp.Cell.Column, afterUp, wantUp)
	}

	// Move Alpha (row 1) down to row 2
	blocks3 := Parse(afterUp)
	patchDown, err := PatchTable(afterUp, blocks3[0], 1, 0, RowMoveDown)
	if err != nil {
		t.Fatalf("RowMoveDown failed: %v", err)
	}
	afterDown := patchDown.apply(afterUp)
	wantDown := "| Name | Score |\n| --- | --- |\n| Beta | 20 |\n| Alpha | 10 |\n| Alpha | 10 |\n"
	if string(afterDown) != wantDown || patchDown.Cell.Row != 2 {
		t.Fatalf("after RowMoveDown (row=%d):\n%s\nwant:\n%s", patchDown.Cell.Row, afterDown, wantDown)
	}
}

func TestTableColumnSortAndSummaryRows(t *testing.T) {
	src := []byte("| 模块 | 耗时 | 日期 |\n| --- | --- | --- |\n| 渲染 | 12.5 | 2026-03-10 |\n| 检索 | 3.0 | 2026-01-05 |\n| 导出 | 25.5 | 2026-02-20 |\n")
	blocks := Parse(src)
	pAsc, err := PatchTable(src, blocks[0], 0, 1, ColumnSortAsc)
	if err != nil {
		t.Fatalf("ColumnSortAsc failed: %v", err)
	}
	afterAsc := pAsc.apply(src)
	wantAsc := "| 模块 | 耗时 | 日期 |\n| --- | --- | --- |\n| 检索 | 3.0 | 2026-01-05 |\n| 渲染 | 12.5 | 2026-03-10 |\n| 导出 | 25.5 | 2026-02-20 |\n"
	if string(afterAsc) != wantAsc {
		t.Fatalf("afterAsc:\n%s\nwant:\n%s", afterAsc, wantAsc)
	}

	// Append SUM row
	b2 := Parse(afterAsc)
	pSum, err := PatchTable(afterAsc, b2[0], 1, 1, TableAppendSumRow)
	if err != nil {
		t.Fatalf("TableAppendSumRow failed: %v", err)
	}
	afterSum := pSum.apply(afterAsc)
	wantSum := wantAsc + "| **合计** | 41.00 | — |\n"
	if string(afterSum) != wantSum {
		t.Fatalf("afterSum:\n%s\nwant:\n%s", afterSum, wantSum)
	}

	// Replace existing summary row with AVG while keeping summary pinned on date sort desc
	b3 := Parse(afterSum)
	pAvg, err := PatchTable(afterSum, b3[0], 1, 1, TableAppendAvgRow)
	if err != nil {
		t.Fatalf("TableAppendAvgRow failed: %v", err)
	}
	afterAvg := pAvg.apply(afterSum)
	wantAvg := wantAsc + "| **平均** | 13.67 | — |\n"
	if string(afterAvg) != wantAvg {
		t.Fatalf("afterAvg:\n%s\nwant:\n%s", afterAvg, wantAvg)
	}

	b4 := Parse(afterAvg)
	pDateDesc, err := PatchTable(afterAvg, b4[0], 0, 2, ColumnSortDesc)
	if err != nil {
		t.Fatalf("ColumnSortDesc by date failed: %v", err)
	}
	afterDateDesc := pDateDesc.apply(afterAvg)
	wantDateDesc := "| 模块 | 耗时 | 日期 |\n| --- | --- | --- |\n| 渲染 | 12.5 | 2026-03-10 |\n| 导出 | 25.5 | 2026-02-20 |\n| 检索 | 3.0 | 2026-01-05 |\n| **平均** | 13.67 | — |\n"
	if string(afterDateDesc) != wantDateDesc {
		t.Fatalf("afterDateDesc:\n%s\nwant:\n%s", afterDateDesc, wantDateDesc)
	}
}
