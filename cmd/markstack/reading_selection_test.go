package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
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

func TestReadingSelectionShortcutsLeaveFindInputAlone(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("First\n\nSecond\n")
	clickID(t, driver, readModeID)
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, findDocumentID)
	if err := driver.Type("First"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != findInputID || state.findEditor.Selection().Start == state.findEditor.Selection().End {
		t.Fatal("reading Select All stole focus from the find field")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "First" {
		t.Fatalf("find copied %q instead of its selected query", got)
	}
	if err := driver.Type("Second"); err != nil {
		t.Fatal(err)
	}
	if state.findEditor.String() != "Second" || state.mode != readMode {
		t.Fatalf("find query after selection = %q mode=%v", state.findEditor.String(), state.mode)
	}
}

func TestReadingModeCopiesCardText(t *testing.T) {
	state, driver := testDriver(t)
	source := "---\ntitle: 原文\n---\n\n> [!NOTE] Custom\n> First **bold**\n\n# Tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, readModeID)
	if len(state.preview.blocks) != 3 || state.preview.blocks[0].card.label == "" || state.preview.blocks[1].card.label == "" {
		t.Fatal("fixture has no reading cards")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "title: 原文\nFirst bold\nTail" {
		t.Fatalf("reading card copy = %q", got)
	}
	if state.mode != readMode || state.session.Current().Text() != source {
		t.Fatal("copying cards changed the source or mode")
	}
	content := state.preview.blocks[1].card.content
	start, startOK := content.blocks[0].view.CaretAt(0)
	end, endOK := content.blocks[0].view.CaretAt(len("First bold"))
	if !startOK || !endOK {
		t.Fatal("callout body has no selectable text positions")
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
	if got := state.readingSelectedText(); got != "First bold" {
		t.Fatalf("dragged callout text = %q", got)
	}
	column, _ := state.markdownColumn(state.previewRect)
	metadata := &state.preview.blocks[0]
	style := metadataCardStyle(metadata.inlineSize)
	x := column + markdownCardInset
	y := state.previewRect.Y + previewTopInset - state.previewScroll + metadata.top + markdownCardHeader + 3
	from := x + state.preview.readingCanvas.TextWidthStyle("title: ", style)
	to := from + state.preview.readingCanvas.TextWidthStyle("原文", style)
	if err := driver.Press(from, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(to, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(to, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.readingSelectedText(); got != "原文" {
		t.Fatalf("dragged metadata text = %q", got)
	}
}

func TestReadingModeCopiesTableInsideCallout(t *testing.T) {
	state, driver := testDriver(t)
	source := "> [!NOTE]\n> | A | B |\n> | --- | --- |\n> | 左 | 右 |\n\n# Tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, readModeID)
	if len(state.preview.blocks) != 2 || state.preview.blocks[0].card.content == nil ||
		len(state.preview.blocks[0].card.content.blocks) != 1 || state.preview.blocks[0].card.content.blocks[0].kind != markdown.Table {
		t.Fatal("fixture did not render the callout table")
	}
	rowFound := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == readingRows.At(0) {
			rowFound = true
			if hit.Label != "A\tB\n左\t右" {
				t.Fatalf("reading hit exposed raw Markdown: %q", hit.Label)
			}
		}
	}
	if !rowFound {
		t.Fatal("reading callout has no selectable hit")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "A\tB\n左\t右\nTail" {
		t.Fatalf("callout table copy = %q", got)
	}
	if state.session.Current().Text() != source || state.mode != readMode {
		t.Fatal("copying the nested table changed the document")
	}
	table := &state.preview.blocks[0].card.content.blocks[0].table
	start, startOK := table.cells[0].view.CaretAt(0)
	end, endOK := table.cells[3].view.CaretAt(len("右"))
	if !startOK || !endOK {
		t.Fatal("nested table cells have no pointer positions")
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
	if got := state.readingSelectedText(); got != "A\tB\n左\t右" {
		t.Fatalf("nested table drag copy = %q", got)
	}
}

func TestReadingMetadataSoftWrapCopiesLogicalLine(t *testing.T) {
	state, driver := testDriver(t)
	value := "title: " + strings.Repeat("长标题 需要原样保留 ", 12)
	source := "---\n" + value + "\n---\n\n# Tail\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, readModeID)
	card := &state.preview.blocks[0].card
	if !card.metadata || len(card.metadataRows) < 2 || card.readingText() != value {
		t.Fatalf("metadata did not wrap without changing text: rows=%v text=%q", card.metadataRows, card.readingText())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != value+"\nTail" {
		t.Fatalf("wrapped YAML copy = %q", got)
	}
	column, _ := state.markdownColumn(state.previewRect)
	block := &state.preview.blocks[0]
	baseY := state.previewRect.Y + previewTopInset - state.previewScroll + block.top + markdownCardHeader
	last := len(card.metadataRows) - 1
	end := column + markdownCardInset + state.preview.readingCanvas.TextWidthStyle(card.metadataRows[last], metadataCardStyle(block.inlineSize))
	if err := driver.Press(column+markdownCardInset, baseY+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(end, baseY+float32(last)*block.lineHeight+3); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(end, baseY+float32(last)*block.lineHeight+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.readingSelectedText(); got != strings.TrimRight(value, " ") {
		t.Fatalf("drag over visual wrap inserted or removed text: %q", got)
	}
}

func TestReadingTechnicalTextCanBeDragged(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Before ==highlight== after\n\n> [!NOTE]\n> Callout ==mark== text\n")
	clickID(t, driver, readModeID)
	for _, scenario := range []struct {
		block int
		from  int
		to    int
		want  string
	}{
		{0, len("Before "), len("Before highlight"), "highlight"},
		{1, len("Callout "), len("Callout mark"), "mark"},
	} {
		block := &state.preview.blocks[scenario.block]
		if block.card.content != nil {
			block = &block.card.content.blocks[0]
		}
		if len(block.technical) == 0 {
			t.Fatalf("block %d has no technical runs", scenario.block)
		}
		start := block.technicalCaret(state.preview.readingCanvas, scenario.from, false)
		end := block.technicalCaret(state.preview.readingCanvas, scenario.to, false)
		if err := driver.Press(start.X, start.Y+3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if err := driver.Move(end.X, end.Y+3); err != nil {
			t.Fatal(err)
		}
		if err := driver.Release(end.X, end.Y+3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if got := state.readingSelectedText(); got != scenario.want {
			t.Fatalf("technical block %d copy = %q", scenario.block, got)
		}
	}
}

func TestReadingCodeSelectionHasVisibleHighlight(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("```go\nalpha\nbeta\n```\n")
	clickID(t, driver, readModeID)
	block := &state.preview.blocks[0]
	start, startOK := block.view.CaretAt(0)
	end, endOK := block.view.CaretAt(len("alpha"))
	if !startOK || !endOK {
		t.Fatal("code block has no selectable positions")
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
	if got := state.readingSelectedText(); got != "alpha" {
		t.Fatalf("code selection copied %q", got)
	}
	_, palette := state.look()
	selection := palette.accent
	selection.Alpha = .25
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color == selection && primitive.Bounds.Y >= start.Y-1 && primitive.Bounds.Y <= start.Y+start.Height {
			return
		}
	}
	t.Fatal("reading code selection was copied without visible highlight")
}
