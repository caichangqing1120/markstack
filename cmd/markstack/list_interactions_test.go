package main

import (
	"github.com/vivaui/viva/gfx"
	"testing"
)

func TestListTemplatePreviewAndUndo(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	doc.Replace("1. 有序\n\n说明\n\n- 随身清单")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	clickID(t, d, listMarkerButtons.At(0))
	r := hitBounds(t, d, listStyleCards.At(1))
	if err := d.Move(r.X+r.Width/2, r.Y+r.Height/2); err != nil {
		t.Fatal(err)
	}
	if got := s.preview.lists.Label(0); got != "一、" || s.preview.lists.Sheet.Style(0) != "ordered-dot" {
		t.Fatalf("hover %q", got)
	}
	clickID(t, d, listStyleCards.At(1))
	if got := s.preview.lists.Label(0); got != "一、" {
		t.Fatal(got)
	}
	s.runFormat(cmdUndo)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := s.preview.lists.Label(0); got != "1." {
		t.Fatalf("undo %q", got)
	}
	s.runFormat(cmdRedo)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := s.preview.lists.Label(0); got != "一、" {
		t.Fatalf("redo %q", got)
	}
	if doc.Text() != "1. 有序\n\n说明\n\n- 随身清单" {
		t.Fatalf("source %q", doc.Text())
	}
}

func TestListTemplateSoftBreakThenType(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	doc := s.session.Current()
	doc.Replace("1. 采访\n2. 完稿")
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(0))
	if err := d.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("补充"); err != nil {
		t.Fatal(err)
	}
	if got := doc.Text(); got != "1. 采访  \n   补充\n2. 完稿" || !s.rich.active || s.mode != renderedMode {
		t.Fatalf("after shift enter %q active=%v mode=%v error=%s", got, s.rich.active, s.mode, s.message)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("下一项"); err != nil {
		t.Fatal(err)
	}
	if got := doc.Text(); got != "1. 采访  \n   补充\n2. 下一项\n2. 完稿" {
		t.Fatalf("after next item %q", got)
	}
}

func TestListTemplateBlankLinePicker(t *testing.T) {
	for _, ordered := range []bool{false, true} {
		s, d := testDriver(t)
		defer s.shutdownBackground()
		s.preferences.HideFormatBar = false
		clickID(t, d, renderedModeID)
		id, want, mark := formatBulletPickerID, "- 文稿", "▸"
		if ordered {
			id, want, mark = formatOrderedPickerID, "1. 文稿", "一、"
		}
		clickID(t, d, id)
		clickID(t, d, listStyleCards.At(1))
		if err := d.Type("文稿"); err != nil {
			t.Fatal(err)
		}
		if got := s.session.Current().Text(); got != want || s.preview.lists.Label(0) != mark {
			t.Errorf("new line %q, %q instead of %q,%q, %s", got, s.preview.lists.Label(0), want, mark, s.message)
		}
	}
}

func TestListTemplateConvertNestedAndUndo(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.preferences.HideFormatBar = false
	doc := s.session.Current()
	const src = "- A\n  - B\n- C\n\nNext\n\n- other"
	doc.Replace(src)
	clickID(t, d, renderedModeID)
	clickID(t, d, renderedRows.At(1))
	clickID(t, d, formatOrderedPickerID)
	clickID(t, d, listStyleCards.At(1))
	if got := doc.Text(); got != "1. A\n   1. B\n2. C\n\nNext\n\n- other" || s.preview.lists.Label(1) != "（一）" {
		t.Fatalf("conversion: %q / %q: %s", got, s.preview.lists.Label(1), s.message)
	}
	s.runFormat(cmdUndo)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := doc.Text(); got != src || s.preview.lists.Label(1) != "◦" {
		t.Fatalf("undo conversion %q", got)
	}
}
