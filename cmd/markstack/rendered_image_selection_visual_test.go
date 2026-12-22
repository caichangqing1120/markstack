package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestRenderedSelectAllHighlightsOnlyStandaloneImageBounds(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "image.md")
	source := "# Gallery\n\n![Photo](photo.png)\n\nAfter\n"
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.png"), imagePNG(t, 240, 80), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1500, 850); err != nil {
		t.Fatal(err)
	}
	selectAllRenderedBlocksForImageTest(t, state, driver)
	layout := state.preview.blocks[1]
	if layout.imageWidth <= 0 || layout.imageWidth >= layout.width-50 {
		t.Fatalf("fixture image cannot expose spare column width: image=%.1f column=%.1f", layout.imageWidth, layout.width)
	}
	left, _ := state.markdownColumn(state.previewRect)
	rects := renderedUnmappedSelectionRects(state, driver, 1)
	if len(rects) == 0 {
		t.Fatal("standalone image has no visible selection")
	}
	for _, rect := range rects {
		if rect.X+rect.Width > left+layout.imageWidth+1 || rect.Y+rect.Height > state.previewRect.Y+previewTopInset-state.previewScroll+layout.top+layout.imageHeight+1 {
			t.Fatalf("standalone image selection spills into blank column or padding: selection=%+v image=%.1fx%.1f", rect, layout.imageWidth, layout.imageHeight)
		}
	}
	if current := state.session.Current(); current.Text() != source || current.Dirty() || current.Editor.CanUndo() {
		t.Fatal("selecting the standalone image changed source or history")
	}
}

func TestRenderedSelectAllHighlightsOnlyInlineMediaRuns(t *testing.T) {
	path, source := inlineImageFixture(t)
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1500, 850); err != nil {
		t.Fatal(err)
	}
	selectAllRenderedBlocksForImageTest(t, state, driver)
	layout := state.preview.blocks[1]
	var right float32
	for _, run := range layout.inline {
		right = max(right, run.bounds.X+run.bounds.Width)
	}
	if len(layout.inline) == 0 || right >= layout.width-50 {
		t.Fatalf("fixture media cannot expose spare column width: runs=%d right=%.1f column=%.1f", len(layout.inline), right, layout.width)
	}
	left, _ := state.markdownColumn(state.previewRect)
	rects := renderedUnmappedSelectionRects(state, driver, 1)
	if len(rects) == 0 {
		t.Fatal("mixed inline media has no visible selection")
	}
	for _, rect := range rects {
		if rect.X+rect.Width > left+right+1 {
			t.Fatalf("inline media selection spills into blank column: selection=%+v mediaRight=%.1f", rect, left+right)
		}
	}
	if current := state.session.Current(); current.Text() != source || current.Dirty() || current.Editor.CanUndo() {
		t.Fatal("selecting mixed inline media changed source or history")
	}
}

func TestRenderedSelectAllRetainsCodeBlockFill(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Heading\n\n```go\nbody\n```\n\nTail\n")
	if err := driver.Resize(1500, 850); err != nil {
		t.Fatal(err)
	}
	selectAllRenderedBlocksForImageTest(t, state, driver)
	layout := state.preview.blocks[1]
	rects := renderedUnmappedSelectionRects(state, driver, 1)
	for _, rect := range rects {
		if rect.Width >= layout.width-2 {
			return
		}
	}
	t.Fatalf("unmapped code block lost its full-width selection fill: %+v", rects)
}

func selectAllRenderedBlocksForImageTest(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	clickID(t, driver, renderedModeID)
	current := state.session.Current()
	state.selection = renderedSelection{
		active: true, documentID: current.ID, source: current.Text(),
		first: 0, last: len(state.parsed.Blocks) - 1,
		lastOffset: len(markdownview.Plain(&state.parsed, len(state.parsed.Blocks)-1)),
	}
	blocks := markdownedit.Parse([]byte(current.Text()))
	state.selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func renderedUnmappedSelectionRects(state *model, driver *app.Driver, index int) []ui.Rect {
	layout := state.preview.blocks[index]
	top := state.previewRect.Y + previewTopInset - state.previewScroll + layout.top
	_, palette := state.look()
	selected := palette.accent
	selected.Alpha = 0.18
	var rects []ui.Rect
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Kind == app.RectanglePrimitive && primitive.Color == selected &&
			primitive.Bounds.Y < top+layout.height && primitive.Bounds.Y+primitive.Bounds.Height > top {
			rects = append(rects, primitive.Bounds)
		}
	}
	return rects
}
