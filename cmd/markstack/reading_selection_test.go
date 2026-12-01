package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestReadingModeSelectsAndCopiesVisibleText(t *testing.T) {
	state, driver := testDriver(t)
	source := "# 标题\n\nBody **bold** text\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, readModeID)
	start, startOK := state.preview.blocks[0].view.CaretAt(0)
	end, endOK := state.preview.blocks[1].view.CaretAt(len("Body bold"))
	if !startOK || !endOK {
		t.Fatal("reading text has no pointer positions")
	}
	if err := driver.Press(start.X, start.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(end.X, end.Y+3); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(end.X, end.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.readingSelection.Empty() {
		t.Fatal("reading drag did not select text")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "标题\nBody bold" {
		t.Fatalf("reading copy = %q", got)
	}
	if state.mode != readMode || state.session.Current().Text() != source {
		t.Fatal("reading copy changed mode or source")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.readingSelection.Empty() {
		t.Fatal("Escape retained the reading selection")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "标题\nBody bold text\nTail" {
		t.Fatalf("reading select all = %q", got)
	}
	clickID(t, driver, renderedModeID)
	if !state.readingSelection.Empty() || !strings.Contains(state.session.Current().Text(), "**bold**") {
		t.Fatal("mode switch retained reading selection or changed Markdown")
	}
}

func TestReadingDragWithoutNativeCaptureKeepsSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("First\n\nSecond\n")
	clickID(t, driver, readModeID)
	start, _ := state.preview.blocks[0].view.CaretAt(0)
	end, _ := state.preview.blocks[1].view.CaretAt(len("Second"))
	for _, event := range []gfx.PointerEvent{
		{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, Target: readingRows.At(0), X: start.X, Y: start.Y + 3},
		{Kind: gfx.PointerMove, Button: gfx.PointerButtonPrimary, X: end.X, Y: end.Y + 3},
		{Kind: gfx.PointerUp, Button: gfx.PointerButtonPrimary, X: end.X, Y: end.Y + 3},
	} {
		if result := state.onPointer(event); !result.Handled {
			t.Fatalf("reading pointer event %v was ignored", event.Kind)
		}
	}
	if got := state.readingSelectedText(); got != "First\nSecond" {
		t.Fatalf("uncaptured drag copied %q", got)
	}
	if !contains(state.previewRect, ui.Point{X: end.X, Y: end.Y + 3}) {
		t.Fatal("drag fixture left the reading viewport")
	}
}

func TestReadingSelectAllIncludesTableCells(t *testing.T) {
	state, driver := testDriver(t)
	source := "Before\n\n| A | B |\n| --- | --- |\n| 中文 | Value |\n\nAfter\n"
	state.session.Current().Replace(source)
	clickID(t, driver, readModeID)
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "Before\nA\tB\n中文\tValue\nAfter" {
		t.Fatalf("reading table copy = %q", got)
	}
	if state.session.Current().Text() != source || state.mode != readMode {
		t.Fatal("reading table copy changed the document")
	}
}
