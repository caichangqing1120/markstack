package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

const dragTableSource = "| 名 | 价 | 库存 |\r\n| :--- | ---: | :---: |\r\n| 甲 | 1 | A |\r\n| 乙 | 2 | B |\r\n| 丙 | 3 | C |\r\n"

func TestTableDragThroughPointerAndUndo(t *testing.T) {
	for _, tt := range []struct {
		name   string
		column bool
		dest   int
		want   string
	}{
		{"row", false, 10, "| 名 | 价 | 库存 |\r\n| :--- | ---: | :---: |\r\n| 乙 | 2 | B |\r\n| 丙 | 3 | C |\r\n| 甲 | 1 | A |\r\n"},
		{"column", true, 5, "| 名 | 库存 | 价 |\r\n| :--- | :---: | ---: |\r\n| 甲 | A | 1 |\r\n| 乙 | B | 2 |\r\n| 丙 | C | 3 |\r\n"},
		{"outside", false, -1, dragTableSource}, {"header", false, 0, dragTableSource}, {"escape", true, 5, dragTableSource}, {"same", false, 3, dragTableSource},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, d := testDriver(t)
			defer s.shutdownBackground()
			file := filepath.Join(t.TempDir(), "table.md")
			if err := os.WriteFile(file, []byte("\ufeff"+dragTableSource), 0600); err != nil {
				t.Fatal(err)
			}
			if !s.openFile(file) {
				t.Fatal(s.message)
			}
			doc := s.session.Current()
			clickID(t, d, renderedModeID)
			clickID(t, d, renderedTableCells.At(4))
			hits := d.Snapshot().Hits
			grip := tableRowGripID
			if tt.column {
				grip = tableColumnGripID
			}
			handle := tableControlHit(t, hits, grip)
			if handle.Hint == "" || handle.Label == "" || rectanglesOverlap(handle.Bounds, s.table.textBounds) {
				t.Fatal("grip inaccessible or covering text")
			}
			x, y := float32(2), float32(2)
			if tt.dest >= 0 {
				to := tableControlHit(t, hits, renderedTableCells.At(tt.dest)).Bounds
				x, y = to.X+to.Width/2, to.Y+to.Height/2
			}
			b := handle.Bounds
			if err := d.Press(b.X+b.Width/2, b.Y+b.Height/2, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := d.Move(x, y); err != nil {
				t.Fatal(err)
			}
			if doc.Text() != dragTableSource {
				t.Fatal("changed before release")
			}
			if tt.name == "escape" {
				if err := d.Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.Release(x, y, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if doc.Text() != tt.want {
				t.Fatalf("wrong drop: %q %s", doc.Text(), s.message)
			}
			if tt.want != dragTableSource {
				if raw, err := doc.EncodeCurrent(); err != nil || string(raw) != "\ufeff"+tt.want {
					t.Fatal("encoding changed", err)
				}
				if !s.table.active || s.table.cell.Visible != "1" {
					t.Fatal("selection not restored to moved cell")
				}
				if _, err := d.ShortcutChord(primaryModifier(), 'z'); err != nil || doc.Text() != dragTableSource {
					t.Fatal("single undo failed", err, doc.Text())
				}
			}
		})
	}
}

func TestTableDragCancelsWhenContextChanges(t *testing.T) {
	for _, tc := range []string{"blur", "resize", "scroll", "overlay", "read", "stale", "ime", "primary-only", "header"} {
		t.Run(tc, func(t *testing.T) {
			s, d := testDriver(t)
			defer s.shutdownBackground()
			doc := s.session.Current()
			src := strings.ReplaceAll(dragTableSource, "\r\n", "\n")
			doc.Replace(src)
			clickID(t, d, renderedModeID)
			if tc == "header" {
				clickID(t, d, renderedTableCells.At(1))
				if m3HasHit(d, tableRowGripID) || !m3HasHit(d, tableColumnGripID) {
					t.Fatal("header must allow columns only")
				}
				return
			}
			clickID(t, d, renderedTableCells.At(4))
			b := tableControlHit(t, d.Snapshot().Hits, tableRowGripID).Bounds
			to := tableControlHit(t, d.Snapshot().Hits, renderedTableCells.At(10)).Bounds
			x, y := to.X+to.Width/2, to.Y+to.Height/2
			if tc == "primary-only" {
				s.onPointer(gfx.PointerEvent{Kind: gfx.PointerDown, Target: tableRowGripID, Button: gfx.PointerButtonSecondary})
				if s.table.reorder != nil {
					t.Fatal("secondary drag")
				}
				return
			}
			if err := d.Press(b.X+b.Width/2, b.Y+b.Height/2, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := d.Move(x, y); err != nil {
				t.Fatal(err)
			}
			if s.table.reorder == nil || s.table.reorder.target != 3 || s.table.reorder.line.Height <= 0 {
				t.Fatal("missing insertion line")
			}
			switch tc {
			case "blur":
				if err := d.LoseFocus(); err != nil {
					t.Fatal(err)
				}
			case "resize":
				if err := d.Resize(735, 520); err != nil {
					t.Fatal(err)
				}
			case "overlay":
				s.settingsOpen = true
			case "read":
				s.mode = readMode
			case "scroll":
				s.onScroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: 2})
			case "stale":
				src += "edited"
				doc.Replace(src)
			case "ime":
				if err := d.Compose("pin"); err != nil {
					t.Fatal(err)
				}
				if m3HasHit(d, tableRowGripID) {
					t.Fatal("grips during composition")
				}
			}
			if err := d.Release(x, y, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if doc.Text() != src || s.table.reorder != nil {
				t.Fatal("drag escaped its editor", doc.Text())
			}
		})
	}
}

func TestTableDragFocusedGripKeyboard(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	src := strings.ReplaceAll(dragTableSource, "\r\n", "\n")
	doc.Replace(src)
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedTableCells.At(4))
	if res := s.onKey(gfx.KeyEvent{Target: tableRowGripID, Key: gfx.KeyDown}); !res.Handled || res.Focus != tableRowGripID || !strings.Contains(doc.Text(), "| 乙 | 2 | B |\n| 甲 | 1 | A |") {
		t.Fatal(doc.Text())
	}
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	if res := s.onKey(gfx.KeyEvent{Target: tableColumnGripID, Key: gfx.KeyLeft}); !res.Handled || res.Focus != tableColumnGripID || !strings.HasPrefix(doc.Text(), "| 价 | 名 | 库存 |") {
		t.Fatal(doc.Text())
	}
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	if res := s.onKey(gfx.KeyEvent{Target: tableColumnGripID, Key: gfx.KeyRight}); res.Focus != tableColumnGripID || !strings.HasPrefix(doc.Text(), "| 名 | 价 | 库存 |") {
		t.Fatal("second move failed", doc.Text())
	}
	if res := s.onKey(gfx.KeyEvent{Target: tableColumnGripID, Key: gfx.KeyEscape}); res.Focus != tableInputID {
		t.Fatal("failed to return to editing")
	}
}

func TestTableDragLeavesModifiedArrowsToEditor(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	src := strings.ReplaceAll(dragTableSource, "\r\n", "\n")
	doc.Replace(src)
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedTableCells.At(4))
	for _, target := range []gfx.ID{tableInputID, tableRowGripID, tableColumnGripID} {
		for _, mod := range []gfx.Modifiers{gfx.ModifierAlt, gfx.ModifierShift} {
			for _, key := range []gfx.Key{gfx.KeyDown, gfx.KeyLeft} {
				if res := onTableControlKey(s, gfx.KeyEvent{Target: target, Modifiers: mod, Key: key}); res.Handled && mod != gfx.ModifierShift && target != tableInputID {
					t.Fatal("claimed modified arrow")
				}
				if s.table.moreOpen {
					s.table.moreOpen = false
				}
				if doc.Text() != src {
					t.Fatal("modified arrow moved cell")
				}
			}
		}
	}
}

func TestTableMultiSelectionDragMovesContiguousRowsSafely(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	doc.Replace(strings.ReplaceAll(dragTableSource, "\r\n", "\n"))
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedTableCells.At(4))
	if res := s.onKey(gfx.KeyEvent{Target: tableRowGripID, Key: gfx.KeyDown, Modifiers: gfx.ModifierShift}); !res.Handled {
		t.Fatal("shift-down did not extend row selection")
	}
	first, last := tableSelectionRange(&s.table, tableSelectionRows)
	if first != 1 || last != 2 {
		t.Fatalf("unexpected row range %d..%d", first, last)
	}
	handle := tableControlHit(t, d.Snapshot().Hits, tableRowGripID).Bounds
	target := tableControlHit(t, d.Snapshot().Hits, renderedTableCells.At(10)).Bounds
	pointer := int32(41)
	if result := s.onPointer(gfx.PointerEvent{Kind: gfx.PointerDown, Target: tableRowGripID, PointerID: pointer, Button: gfx.PointerButtonPrimary, X: handle.X + handle.Width/2, Y: handle.Y + handle.Height/2}); !result.Handled {
		t.Fatal("multi-row drag did not start")
	}
	if result := s.onPointer(gfx.PointerEvent{Kind: gfx.PointerMove, PointerID: pointer, X: target.X + target.Width/2, Y: target.Y + target.Height/2}); !result.Handled || s.table.reorder == nil || s.table.reorder.target != 3 {
		t.Fatalf("multi-row drag target missing: handled=%v reorder=%+v", result.Handled, s.table.reorder)
	}
	if result := s.onPointer(gfx.PointerEvent{Kind: gfx.PointerUp, PointerID: pointer, Button: gfx.PointerButtonPrimary, X: target.X + target.Width/2, Y: target.Y + target.Height/2}); !result.Handled {
		t.Fatal("multi-row drag did not finish")
	}
	want := "| 名 | 价 | 库存 |\n| :--- | ---: | :---: |\n| 丙 | 3 | C |\n| 甲 | 1 | A |\n| 乙 | 2 | B |\n"
	if doc.Text() != want {
		t.Fatalf("multi-row drag changed wrong rows: %q", doc.Text())
	}
}

func TestTableMultiSelectionExtendsColumnsWithShift(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	doc.Replace(strings.ReplaceAll(dragTableSource, "\r\n", "\n"))
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedTableCells.At(4))
	if res := s.onKey(gfx.KeyEvent{Target: tableColumnGripID, Key: gfx.KeyRight, Modifiers: gfx.ModifierShift}); !res.Handled {
		t.Fatal("shift-right did not extend column selection")
	}
	first, last := tableSelectionRange(&s.table, tableSelectionColumns)
	if first != 1 || last != 2 || doc.Text() != strings.ReplaceAll(dragTableSource, "\r\n", "\n") {
		t.Fatalf("unexpected column selection %d..%d or source changed: %q", first, last, doc.Text())
	}
}
