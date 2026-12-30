package main

import (
	"github.com/vivaui/viva/gfx"
	"strings"
	"testing"
)

func TestWritingReversedTableColumns(t *testing.T) {
	for _, width := range []int{765, 1260} {
		s, d := testDriver(t)
		t.Cleanup(s.shutdownBackground)
		doc := s.session.Current()
		src := strings.ReplaceAll(dragTableSource, "\r\n", "\n")
		doc.Replace(src)
		clickID(t, d, renderedModeID)
		if width > 1000 {
			s.pinCurrentToReferencePane()
		}
		referenceFrame(t, d, width, 710)
		clickID(t, d, renderedTableCells.At(5))
		response := s.onKey(gfx.KeyEvent{Target: tableColumnGripID, Key: gfx.KeyLeft, Modifiers: gfx.ModifierShift})
		if !response.Handled {
			t.Fatal("shift left")
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		if value := s.table.copyRange(); value != "价\t库存\n1\tA\n2\tB\n3\tC" {
			t.Errorf("selected columns in document order: %q", value)
		}
		button := hitBounds(t, d, tableCopyID)
		a := hitBounds(t, d, renderedTableCells.At(1))
		b := hitBounds(t, d, renderedTableCells.At(2))
		bottom := hitBounds(t, d, renderedTableCells.At(11)).Bottom()
		if button.X < a.X || button.Right() > b.Right() || button.Bottom() > a.Y && button.Y < bottom {
			t.Errorf("copy toolbar outside selected columns or blocking selection: %v, columns %v %v", button, a, b)
		}
		for _, id := range []gfx.ID{tableColumnGripID, tableRowGripID, tableMoreID} {
			if !upgradeHasHit(d, id) {
				t.Errorf("width %d missing %v col=%v row=%v menu=%v clip=%+v", width, id, tableColumnGripID, tableRowGripID, tableMoreID, s.previewRect)
				continue
			}
			r := hitBounds(t, d, id)
			if r.X < button.Right() && button.X < r.Right() && r.Y < button.Bottom() && button.Y < r.Bottom() {
				t.Errorf("blocked a grip or menu: %v %v", r, button)
			}
		}
		d.SetClipboard("before")
		clickID(t, d, tableCopyID)
		if got := strings.ReplaceAll(d.Clipboard(), "\r\n", "\n"); got != "价\t库存\n1\tA\n2\tB\n3\tC" {
			t.Errorf("copied wrong columns %q", got)
		}
		if err := d.Click(a.X+12, a.Y+a.Height/2); err != nil {
			t.Fatal(err)
		}
		if s.table.selectionAxis != tableSelectionNone || doc.Text() != src {
			t.Fatal("selection left behind or source changed")
		}
	}
}
