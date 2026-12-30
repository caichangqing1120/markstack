package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
)

const listDeleteHeader = "在设置中启用。\n\n"
const listDeleteTail = "\n\n## 语法高亮代码块\n\n~~~go\nimport \"fmt\"\n~~~\n"

func listDeleteDriver(t *testing.T, body string) (*model, *app.Driver) {
	t.Helper()
	s, d := testDriver(t)
	t.Cleanup(s.shutdownBackground)
	s.session.Current().Replace(listDeleteHeader + body + listDeleteTail)
	clickID(t, d, renderedModeID)
	return s, d
}

func listDeleteKey(t *testing.T, d *app.Driver, k gfx.Key) {
	t.Helper()
	if err := d.Key(k, 0); err != nil {
		t.Fatal(err)
	}
}

func TestListDeleteLastGlyphAndBackspace(t *testing.T) {
	for _, marker := range []string{"- ", "* ", "+ ", "1. ", "1) "} {
		for _, key := range []gfx.Key{gfx.KeyBackspace, gfx.KeyDelete} {
			t.Run(strings.TrimSpace(marker), func(t *testing.T) {
				parent := marker + "1\n" + strings.Repeat(" ", len(marker)) + marker + "2"
				child := strings.Repeat(" ", 2*len(marker)) + marker
				s, d := listDeleteDriver(t, parent+"\n"+child+"文")
				doc := s.session.Current()
				original := doc.Text()
				clickID(t, d, renderedRows.At(3))
				if key == gfx.KeyDelete {
					if err := d.SelectText(0, 0); err != nil {
						t.Fatal(err)
					}
				}
				listDeleteKey(t, d, key)
				empty := doc.Text()
				if !s.rich.active || s.rich.index != 3 || s.rich.input.String() != "" || s.rich.block.List == nil || s.rich.block.List.Depth != 2 || s.sourceLocation != nil || s.preview.mapping[2] < 0 || s.preview.mapping[3] < 0 {
					t.Fatalf("empty child lost focus or parent, row=%d active=%v map=%v source=%q", s.rich.index, s.rich.active, s.preview.mapping, empty)
				}
				m1Shortcut(t, d, primaryModifier(), 'z')
				if doc.Text() != original {
					t.Fatalf("did not undo last glyph: %q", doc.Text())
				}
				m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
				if doc.Text() != empty || !s.rich.active || s.rich.index != 3 {
					t.Fatalf("redo: %q", doc.Text())
				}
				listDeleteKey(t, d, gfx.KeyBackspace)
				if doc.Text() != listDeleteHeader+parent+listDeleteTail || !s.rich.active || s.rich.index != 2 || s.rich.input.Caret() != 1 || s.sourceLocation != nil {
					t.Fatalf("expected parent end, got row %d, %q, %q", s.rich.index, doc.Text(), s.message)
				}
				if err := d.Type("续"); err != nil {
					t.Fatal(err)
				}
				if doc.Text() != listDeleteHeader+parent+"续"+listDeleteTail {
					t.Fatalf("bad focus: %q", doc.Text())
				}
			})
		}
	}
}

func TestListDeleteReopenCompactEmpty(t *testing.T) {
	for _, body := range []string{"- 1\n  - 2\n    - ", "- 1\n  - 2\n    -", "1. 1\n   1. 2\n      1. ", "- 1\n  - 2\n\n    - "} {
		t.Run(body, func(t *testing.T) {
			s, d := listDeleteDriver(t, body)
			doc := s.session.Current()
			original := doc.Text()
			clickID(t, d, renderedRows.At(3))
			if s.sourceLocation != nil || !s.rich.active || s.rich.block.Kind != markdownedit.ListItem || s.rich.index != 3 || doc.Text() != original {
				t.Fatalf("cannot click empty item in %q: drawer=%v row=%d map=%v", body, s.sourceLocation != nil, s.rich.index, s.preview.mapping)
			}
			if err := d.Type("新"); err != nil {
				t.Fatal(err)
			}
			if doc.Text() != listDeleteHeader+strings.TrimRight(body, " ")+" 新"+listDeleteTail || s.rich.index != 3 || s.rich.input.String() != "新" {
				t.Fatalf("typing into empty item: %q", doc.Text())
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if doc.Text() != original {
				t.Fatalf("undo: %q", doc.Text())
			}
			listDeleteKey(t, d, gfx.KeyBackspace)
			if doc.Text() != listDeleteHeader+strings.TrimRight(body[:strings.LastIndexByte(body, '\n')], "\n")+listDeleteTail {
				t.Fatalf("deletion: %q", doc.Text())
			}
		})
	}
}

func listDragPoints(t *testing.T, d *app.Driver, first, last int, marker, reverse bool) (gfx.Point, gfx.Point) {
	t.Helper()
	a := hitBounds(t, d, listMarkerButtons.At(first))
	b := hitBounds(t, d, listMarkerButtons.At(last))
	start := gfx.Point{X: a.X + a.Width + 3, Y: a.Y + a.Height/2}
	end := gfx.Point{X: b.X + b.Width + 160, Y: b.Y + b.Height/2}
	if marker {
		start.X = a.X + a.Width/2
		end.X = b.X + b.Width/2
	}
	if reverse {
		return end, start
	}
	return start, end
}

func listDragMove(t *testing.T, d *app.Driver, start, end gfx.Point) {
	t.Helper()
	if err := d.Press(start.X, start.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := d.Move((start.X+end.X)/2, (start.Y+end.Y)/2); err != nil {
		t.Fatal(err)
	}
	if err := d.Move(end.X, end.Y); err != nil {
		t.Fatal(err)
	}
}
func listDragUp(t *testing.T, d *app.Driver, end gfx.Point) {
	t.Helper()
	if err := d.Release(end.X, end.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
}

func TestListDragDeleteHierarchy(t *testing.T) {
	for _, v := range []struct {
		name, body, visible     string
		active, marker, reverse bool
		key                     gfx.Key
	}{
		{"active", "- 1\n  - 2\n    - 3", "1\n2\n3", true, false, false, gfx.KeyBackspace},
		{"inactive", "- 1\n  - 2\n    - 3", "1\n2\n3", false, false, false, gfx.KeyDelete},
		{"backwards", "1. 甲\n   1. 乙\n      1. 丙", "甲\n乙\n丙", false, false, true, gfx.KeyBackspace},
		{"markers", "- 1\n  - 2\n    - 3", "1\n2\n3", false, true, false, gfx.KeyBackspace},
		{"markers-up", "1. 12\n   1. 2\n      1. 3", "12\n2\n3", false, true, true, gfx.KeyDelete},
		{"empty", "- 1\n  - 2\n\n    - ", "1\n2\n", false, false, true, gfx.KeyDelete},
		{"compact", "- 1\n  - 2\n    - ", "1\n2\n", false, false, false, gfx.KeyBackspace},
	} {
		t.Run(v.name, func(t *testing.T) {
			s, d := listDeleteDriver(t, v.body)
			doc := s.session.Current()
			original := doc.Text()
			if v.active {
				clickID(t, d, renderedRows.At(1))
			}
			a, b := listDragPoints(t, d, 1, 3, v.marker, v.reverse)
			listDragMove(t, d, a, b)
			if !s.selection.active || s.selection.visible != v.visible || doc.Text() != original {
				t.Errorf("no live selection: %q", s.selection.visible)
			}
			listDragUp(t, d, b)
			if !s.selection.active || !s.selection.editable || s.selection.visible != v.visible || s.sourceLocation != nil || s.chrome.formatMenu.list.Sheet != nil {
				t.Fatalf("released: %q edit=%t row=%d drawer=%t", s.selection.visible, s.selection.editable, s.rich.index, s.sourceLocation != nil)
			}
			listDeleteKey(t, d, v.key)
			deleted := doc.Text()
			if deleted != listDeleteHeader+listDeleteTail || s.selection.active || s.sourceLocation != nil || !s.rich.active {
				t.Fatalf("left a marker, lost focus or touched the tail %q, %q", deleted, s.message)
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if doc.Text() != original || s.sourceLocation != nil {
				t.Fatalf("undo: %q", doc.Text())
			}
			m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'z')
			if doc.Text() != deleted {
				t.Fatalf("redo: %q", doc.Text())
			}
			if err := d.Type("接着写"); err != nil {
				t.Fatal(err)
			}
			if doc.Text() != listDeleteHeader+"接着写"+listDeleteTail {
				t.Fatalf("wrong caret after delete: %q", doc.Text())
			}
		})
	}
}

func TestListDragDeleteSubtreeAndCut(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		s, d := listDeleteDriver(t, "- 甲\n  - 乙\n    - 丙\n- 丁")
		doc := s.session.Current()
		original := doc.Text()
		a, b := listDragPoints(t, d, 2, 3, false, reverse)
		listDragMove(t, d, a, b)
		listDragUp(t, d, b)
		if !s.selection.active || s.selection.visible != "乙\n丙" {
			t.Fatalf("subtree not selected: %q", s.selection.visible)
		}
		m1Shortcut(t, d, primaryModifier(), 'x')
		if doc.Text() != listDeleteHeader+"- 甲\n- 丁"+listDeleteTail || d.Clipboard() != "乙\n丙" || s.sourceLocation != nil {
			t.Fatalf("bad subtree cut %q, %q", doc.Text(), d.Clipboard())
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		if doc.Text() != original {
			t.Fatalf("undo cut: %q", doc.Text())
		}
	}
}

func TestListDragMarkerFeedbackAndBoundary(t *testing.T) {
	s, d := listDeleteDriver(t, "- 一\n  - 二\n    - ")
	a, b := listDragPoints(t, d, 1, 3, true, false)
	listDragMove(t, d, a, b)
	for i := 1; i <= 3; i++ {
		box := hitBounds(t, d, listMarkerButtons.At(i))
		found := false
		for _, p := range d.Snapshot().Primitives {
			if p.Color == s.preview.appearance.palette.accent.WithAlpha(.25) && contains(p.Bounds, gfx.Point{X: box.X + box.Width/2, Y: box.Y + box.Height/2}) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("selection missing on marker %d", i)
		}
	}
	tail := hitBounds(t, d, renderedRows.At(4))
	b.Y = tail.Y + tail.Height/2
	if err := d.Move(b.X, b.Y); err != nil {
		t.Fatal(err)
	}
	listDragUp(t, d, b)
	if s.selection.visible != "一\n二\n" {
		t.Fatalf("marker drag escaped the list: %q", s.selection.visible)
	}
	listDeleteKey(t, d, gfx.KeyBackspace)
	if s.session.Current().Text() != listDeleteHeader+listDeleteTail {
		t.Fatalf("changed the heading: %q", s.session.Current().Text())
	}
}

func TestListDragCancelAtOrigin(t *testing.T) {
	s, d := listDeleteDriver(t, "- 甲\n  - 乙\n    - 丙")
	a, b := listDragPoints(t, d, 1, 3, false, false)
	listDragMove(t, d, a, b)
	if err := d.Move(a.X, a.Y); err != nil {
		t.Fatal(err)
	}
	listDragUp(t, d, a)
	if s.selection.active || !s.rich.active || s.rich.index != 1 || s.rich.input.Caret() != 0 {
		t.Fatalf("expected collapsed caret, selection=%v, row=%d", s.selection.active, s.rich.index)
	}
	if err := d.Type("新"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.session.Current().Text(), "- 新甲\n  - 乙") {
		t.Fatal(s.session.Current().Text())
	}
}

func TestListDragPartialBothDirections(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		s, d := listDeleteDriver(t, "- 保甲\n  - 乙\n    - 丙留")
		first, ok := s.preview.blocks[1].view.CaretAt(len("保"))
		last, ok2 := s.preview.blocks[3].view.CaretAt(len("丙"))
		if !ok || !ok2 {
			t.Fatal("missing projected caret")
		}
		a, b := gfx.Point{X: first.X, Y: first.Y + 6}, gfx.Point{X: last.X, Y: last.Y + 6}
		if reverse {
			a, b = b, a
		}
		listDragMove(t, d, a, b)
		listDragUp(t, d, b)
		if s.selection.visible != "甲\n乙\n丙" {
			t.Fatalf("wrong partial selection %q", s.selection.visible)
		}
		for i := 1; i <= 3; i++ {
			x, y, ok := s.selection.projectedRange(i, len(s.preview.sourceBlocks[i].Visible))
			want := []int{0, 3, 0, 0}
			if !ok || x != want[i] || y != want[i]+3 {
				t.Fatalf("offset mismatch row %d: %d..%d", i, x, y)
			}
		}
		listDeleteKey(t, d, gfx.KeyDelete)
		if s.session.Current().Text() != listDeleteHeader+"- 保留"+listDeleteTail {
			t.Fatalf("partial deletion %q", s.session.Current().Text())
		}
	}
}

func TestListDragDeleteCRLFWithChildren(t *testing.T) {
	for _, dark := range []bool{false, true} {
		s, d, path, original := renderedSourceCollisionFixture(t, listDeleteHeader+"- 父\n  - 子\n    - 保留\n      - 深层\n  - 同级\n- 末尾"+listDeleteTail, dark, 740)
		t.Cleanup(s.shutdownBackground)
		a, b := listDragPoints(t, d, 1, 2, true, true)
		listDragMove(t, d, a, b)
		listDragUp(t, d, b)
		listDeleteKey(t, d, gfx.KeyBackspace)
		want := m1Saved(listDeleteHeader + "- 保留\n  - 深层\n- 同级\n- 末尾" + listDeleteTail)
		expectRenderedCollisionSave(t, s, d, path, want)
		m1Shortcut(t, d, primaryModifier(), 'z')
		expectRenderedCollisionSave(t, s, d, path, original)
	}
}

func TestListDeleteEmptyParentKeepsChild(t *testing.T) {
	s, d := listDeleteDriver(t, "- 甲\n  - 乙\n    - 丙\n- 丁")
	clickID(t, d, renderedRows.At(2))
	listDeleteKey(t, d, gfx.KeyBackspace)
	listDeleteKey(t, d, gfx.KeyBackspace)
	if s.session.Current().Text() != listDeleteHeader+"- 甲\n  - 丙\n- 丁"+listDeleteTail || !s.rich.active || s.sourceLocation != nil {
		t.Fatalf("empty parent %q", s.session.Current().Text())
	}
}

func TestListDeleteTypedChildSuccessiveBackspace(t *testing.T) {
	s, d := listDeleteDriver(t, "- 1")
	clickID(t, d, renderedRows.At(1))
	for _, v := range []string{"2", "3", "4", "5"} {
		listDeleteKey(t, d, gfx.KeyEnter)
		listDeleteKey(t, d, gfx.KeyTab)
		if err := d.Type(v); err != nil {
			t.Fatal(err)
		}
	}
	for i := 5; i > 1; i-- {
		listDeleteKey(t, d, gfx.KeyBackspace)
		listDeleteKey(t, d, gfx.KeyBackspace)
		if !s.rich.active || s.rich.index != i-1 || s.rich.input.Caret() != 1 || s.sourceLocation != nil {
			t.Fatalf("failed on %d %q", i, s.session.Current().Text())
		}
	}
	if s.session.Current().Text() != listDeleteHeader+"- 1"+listDeleteTail {
		t.Fatal(s.session.Current().Text())
	}
}
