package main

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestRenderedSelectAllHighlightsTableIncludingEmptyCells(t *testing.T) {
	const source = "# Heading\n\n| Name | Status |\n| --- | --- |\n| item | |\n\n```go\nbody\n```\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(2))
	for range 2 {
		if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
			t.Fatal(err)
		}
	}
	if state.mode != renderedMode || state.codeBlock.active || !state.selection.active || state.selection.first != 0 || state.selection.last != 2 {
		t.Fatalf("select-all did not cover visible document: mode=%v selection=%+v", state.mode, state.selection)
	}
	table := state.preview.blocks[1]
	top := state.previewRect.Y + previewTopInset - state.previewScroll + table.top
	selected := selectionColorForTest(state)
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Kind == app.RectanglePrimitive && primitive.Color == selected &&
			primitive.Bounds.Y < top+table.height && primitive.Bounds.Y+primitive.Bounds.Height > top &&
			primitive.Bounds.Width >= table.table.width-2 && primitive.Bounds.Height >= table.table.rows[0]-2 {
			return
		}
	}
	t.Fatalf("selected table, including its empty cell, has no selection fill in %+v", ui.Rect{X: state.previewRect.X, Y: top, Width: table.table.width, Height: table.height})
}

func TestRenderedPartialTableSelectionHighlightsOnlySelectedText(t *testing.T) {
	const source = "| Name | Status |\n| --- | --- |\n| item | |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	current := state.session.Current()
	state.selection = renderedSelection{
		active: true, documentID: current.ID, source: current.Text(),
		first: 0, last: 0, firstOffset: 0, lastOffset: len("Name"),
	}
	blocks := markdownedit.Parse([]byte(current.Text()))
	state.selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	table := state.preview.blocks[0]
	x, _ := state.markdownColumn(state.previewRect)
	top := state.previewRect.Y + previewTopInset - state.previewScroll + table.top
	selected := selectionColorForTest(state)
	firstCell, secondCell := false, false
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Kind != app.RectanglePrimitive || primitive.Color != selected || primitive.Bounds.Y >= top+table.table.rows[0] || primitive.Bounds.Y+primitive.Bounds.Height <= top {
			continue
		}
		firstCell = firstCell || primitive.Bounds.X >= x && primitive.Bounds.X < x+table.table.columns[0]
		secondCell = secondCell || primitive.Bounds.X+primitive.Bounds.Width > x+table.table.columns[0]
	}
	if !firstCell || secondCell {
		t.Fatalf("partial table selection painted wrong cells: first=%v second=%v", firstCell, secondCell)
	}
}

func selectionColorForTest(state *model) ui.Color {
	_, palette := state.look()
	color := palette.accent
	color.Alpha = 0.25
	return color
}
