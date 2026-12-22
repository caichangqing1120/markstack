package editproposal

import "testing"

func TestDisplayRowsPreserveHunkOrderAndRejection(t *testing.T) {
	lines := []DiffLine{{Kind: DiffRemoved, Text: "旧字"}, {Kind: DiffAdded, Text: "新字"}}
	hunks := []Hunk{{Lines: lines}, {Lines: lines, Decision: HunkRejected}}
	rows := DisplayRows(hunks, StatusPending, nil)
	if len(rows) != 6 || !rows[0].IsHeader || rows[2].HunkIndex != 0 || !rows[3].Dimmed || !rows[5].Dimmed || len(rows[1].Spans) == 0 {
		t.Fatal(rows)
	}
	flat := DisplayRows(nil, StatusPending, lines)
	if len(flat) != 2 || flat[0].IsHeader || flat[0].HunkIndex != -1 {
		t.Fatal(flat)
	}
	tail, truncated := StreamingPreview("a\r\nb\r\n末", 2)
	if !truncated || len(tail) != 2 || tail[0].Text != "b" || tail[1].Text != "末" {
		t.Fatal(tail, truncated)
	}
}
