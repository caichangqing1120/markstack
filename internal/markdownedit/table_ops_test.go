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
