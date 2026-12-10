package markdownedit

import (
	"strings"
	"testing"
)

func TestTableAtomicInlineProjectionHasOnlyObjectBoundaries(t *testing.T) {
	for _, raw := range []string{"$x^2$", "![示意图](a(b).png \"a ) title\")", "![](p.png)", "![引用][pic]"} {
		t.Run(raw, func(t *testing.T) {
			source := []byte("| A | B |\r\n| --- | --- |\r\n| 前" + raw + "后 | keep |\r\n\r\n[pic]: p.png\r\n")
			table := findBlock(t, Parse(source), Table)
			cell := table.Cells[2]
			if !cell.Editable || !CellHasInline(cell) {
				t.Fatalf("parser-proven atomic cell remains opaque: %+v", cell)
			}
			if !strings.HasPrefix(cell.Visible, "前") || !strings.HasSuffix(cell.Visible, "后") {
				t.Fatalf("atomic projection lost surrounding text: %q", cell.Visible)
			}
			start, end := len("前"), len(cell.Visible)-len("后")
			from, to, _ := CellEditRange(string(source), cell, start, end)
			if string(source[from:to]) != raw {
				t.Fatalf("object range=%q want %q", source[from:to], raw)
			}
		})
	}
}
