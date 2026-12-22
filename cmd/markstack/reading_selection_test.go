package main

import (
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownsyntax"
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
	if state.reading.Selection.Empty() {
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
	if !state.reading.Selection.Empty() {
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
	if !state.reading.Selection.Empty() || !strings.Contains(state.session.Current().Text(), "**bold**") {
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
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != "First\nSecond" {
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
	if driver.Snapshot().Focused != findInputID || state.find.input.Editor.Selection().Start == state.find.input.Editor.Selection().End {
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
	if state.find.input.Editor.String() != "Second" || state.mode != readMode {
		t.Fatalf("find query after selection = %q mode=%v", state.find.input.Editor.String(), state.mode)
	}
}

func TestReadingCanSelectVisibleTextWithFindOpen(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("First highlight\n\nSecond\n")
	clickID(t, driver, readModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("First"); err != nil {
		t.Fatal(err)
	}
	start, startOK := state.preview.blocks[0].view.CaretAt(0)
	end, endOK := state.preview.blocks[0].view.CaretAt(len("First"))
	if !startOK || !endOK {
		t.Fatal("find result has no selectable position")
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
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != "First" || !state.find.open {
		t.Fatalf("reading selection with Find open = %q, find=%v", got, state.find.open)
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
	clickID(t, driver, propertyExpandID)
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
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != "First bold" {
		t.Fatalf("dragged callout text = %q", got)
	}
	column, _ := state.markdownColumn(state.previewRect)
	metadata := &state.preview.blocks[0]
	style := metadataCardStyle(metadata.inlineSize)
	x := column + markdownCardInset
	y := state.previewRect.Y + previewTopInset - state.previewScroll + metadata.top + markdownCardHeader + 3
	from := x + state.preview.reuse.readingCanvas.TextWidthStyle("title: ", style)
	to := from + state.preview.reuse.readingCanvas.TextWidthStyle("原文", style)
	if err := driver.Press(from, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(to, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(to, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != "原文" {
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
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != "A\tB\n左\t右" {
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
	clickID(t, driver, propertyExpandID)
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
	end := column + markdownCardInset + state.preview.reuse.readingCanvas.TextWidthStyle(card.metadataRows[last], metadataCardStyle(block.inlineSize))
	if err := driver.Press(column+markdownCardInset, baseY+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(end, baseY+float32(last)*block.lineHeight+3); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(end, baseY+float32(last)*block.lineHeight+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != strings.TrimRight(value, " ") {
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
		start := block.technicalCaret(state.preview.reuse.readingCanvas, scenario.from, false)
		end := block.technicalCaret(state.preview.reuse.readingCanvas, scenario.to, false)
		if err := driver.Press(start.X, start.Y+3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if err := driver.Move(end.X, end.Y+3); err != nil {
			t.Fatal(err)
		}
		if err := driver.Release(end.X, end.Y+3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != scenario.want {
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
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != "alpha" {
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

func TestReadingTechnicalTableCellUsesPaintedTextPositions(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| Before $x$ after | B |\n| :---: | --- |\n| 1 | 2 |\n")
	clickID(t, driver, readModeID)
	block := &state.preview.blocks[0]
	cell := &block.table.cells[0]
	if len(cell.technical) < 2 || !strings.HasPrefix(cell.technical[0].text, "Before") {
		t.Fatalf("table cell did not render technical text: %+v", cell.technical)
	}
	column, _ := state.markdownColumn(state.previewRect)
	left := column + 13 + tableTextInset(cell.align, block.table.columns[0], cell.technicalWidth)
	top := state.previewRect.Y + previewTopInset - state.previewScroll + block.top + 6
	run := cell.technical[0]
	startX := left + run.bounds.X
	endX := startX + state.preview.reuse.readingCanvas.TextCaretStyle(run.text, run.style, len("Before"))
	y := top + run.rowTop + 3
	if err := driver.Press(startX, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(endX, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(endX, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != "Before" {
		t.Fatalf("technical table drag copied %q", got)
	}
}

func TestReadingFormulaIsOneSelectableObject(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Before $x$ after\n")
	clickID(t, driver, readModeID)
	block := &state.preview.blocks[0]
	formula := -1
	for index := range block.technical {
		if block.technical[index].scene.Width > 0 {
			formula = index
			break
		}
	}
	if formula < 0 {
		t.Fatal("formula did not render as a scene")
	}
	run := block.technical[formula]
	y := block.technicalOrigin.Y + run.rowTop + 3
	left := block.technicalOrigin.X + run.bounds.X + 1
	right := block.technicalOrigin.X + run.bounds.X + run.bounds.Width - 1
	start, startOK := state.readingSelectionPoint(gfx.Point{X: left, Y: y})
	end, endOK := state.readingSelectionPoint(gfx.Point{X: right, Y: y})
	if !startOK || !endOK || start.Offset != run.start || end.Offset != run.start+run.visibleLength() {
		t.Fatalf("formula offsets = %+v, %+v, run=%+v", start, end, run)
	}
	if err := driver.Press(left, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(right, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(right, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got == "" {
		t.Fatal("formula drag copied nothing")
	}
	_, palette := state.look()
	selection := palette.accent
	selection.Alpha = .25
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color == selection && primitive.Bounds.X <= left && primitive.Bounds.X+primitive.Bounds.Width >= right {
			return
		}
	}
	t.Fatal("selected formula has no visual highlight")
}

func TestReadingMixedImageParagraphCopiesVisibleText(t *testing.T) {
	path, source := inlineImageFixture(t)
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, readModeID)
	block := &state.preview.blocks[1]
	if len(block.inline) == 0 || block.inlineText == "" {
		t.Fatal("fixture has no mixed image paragraph")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "图片\n"+block.inlineText+"\n尾段" || strings.Contains(got, "![") {
		t.Fatalf("mixed image copy = %q", got)
	}
	run := block.inline[0]
	column, _ := state.markdownColumn(state.previewRect)
	x := column + run.bounds.X
	y := state.previewRect.Y + previewTopInset - state.previewScroll + block.top + run.bounds.Y + 3
	end := x + state.preview.reuse.readingCanvas.TextCaretStyle(run.text, gfx.TextStyle{Size: block.inlineSize}, len("前文"))
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(end, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(end, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != "前文" || state.session.Current().Text() != source {
		t.Fatalf("mixed visible selection = %q source=%q", got, state.session.Current().Text())
	}
}

func TestReadingCopyDoesNotResurrectReplacedParagraphBehindImage(t *testing.T) {
	path, _ := inlineImageFixture(t)
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.session.Current().Replace("# Title\n\nOld paragraph\n")
	clickID(t, driver, readModeID)
	if state.preview.blocks[1].view.TextLen() == 0 {
		t.Fatal("fixture did not lay out the old paragraph")
	}
	state.session.Current().Replace("# Title\n\n![红](assets/red.png)\n\nTail\n")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.preview.blocks[1].image.Width == 0 {
		t.Fatal("standalone image did not replace the paragraph")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "Title\nTail" {
		t.Fatalf("image copy resurrected stale text: %q", got)
	}
}

func TestReadingDisplayFormulaIsSelectableAndCopied(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Intro\n\n$$\n\\frac{x}{b}\n$$\n\nTail\n")
	clickID(t, driver, readModeID)
	block := &state.preview.blocks[1]
	if !state.preview.displayMath[1] || block.vector.Width == 0 || block.sourceText != `\frac{x}{b}` {
		t.Fatalf("display formula layout = %+v text=%q", block.vector, block.sourceText)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "Intro\n\\frac{x}{b}\nTail" {
		t.Fatalf("display math copy = %q", got)
	}
	column, _ := state.markdownColumn(state.previewRect)
	y := state.previewRect.Y + previewTopInset - state.previewScroll + block.top + 10
	left, leftOK := state.readingSelectionPoint(gfx.Point{X: column + 1, Y: y})
	right, rightOK := state.readingSelectionPoint(gfx.Point{X: column + block.width - 1, Y: y})
	if !leftOK || !rightOK || left.Offset != 0 || right.Offset != len(block.sourceText) {
		t.Fatalf("display formula pointer offsets = %+v %+v", left, right)
	}
	startX, endX := column+block.width/4, column+block.width*3/4
	if err := driver.Press(startX, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(endX, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(endX, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.preview.readingSelectedText(&state.reading, &state.parsed); got != block.sourceText || state.mode != readMode {
		t.Fatalf("drag over display equation = %q mode=%v", got, state.mode)
	}
	clickID(t, driver, technicalPreviewRows.At(1))
	if state.mode != renderedMode || !state.codeBlock.active {
		t.Fatal("single click on display equation no longer opens its editor")
	}
}

func TestReadingMermaidVectorsCopySourceBodies(t *testing.T) {
	state, driver := testDriver(t)
	source := "```mermaid\ngraph LR\nA[Start] --> B[End]\n```\n\n> [!NOTE]\n> ```mermaid\n> graph LR\n> A[One] --> B[Two]\n> ```\n"
	state.session.Current().Replace(source)
	clickID(t, driver, readModeID)
	if len(state.preview.blocks) != 2 || state.preview.blocks[0].vector.Width == 0 || state.preview.blocks[1].card.content == nil ||
		len(state.preview.blocks[1].card.content.blocks) != 1 || state.preview.blocks[1].card.content.blocks[0].vector.Width == 0 {
		t.Fatal("Mermaid fixtures were not rendered as vectors")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	want := "graph LR\nA[Start] --> B[End]\ngraph LR\nA[One] --> B[Two]"
	if got := driver.Clipboard(); got != want || state.session.Current().Text() != source {
		t.Fatalf("Mermaid reading copy = %q", got)
	}
}

func TestCenteredFormulaHeadingUsesPaintedWidth(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# $\\frac{a}{b}$" + markdownsyntax.CenterHeadingMarker + "\n\nTail\n")
	clickID(t, driver, readModeID)
	block := &state.preview.blocks[0]
	if len(block.technical) == 0 || block.technical[0].scene.Width == 0 {
		t.Fatal("heading formula was not rendered")
	}
	left, right := block.technical[0].bounds.X, block.technical[0].bounds.X+block.technical[0].bounds.Width
	for _, run := range block.technical[1:] {
		left = min(left, run.bounds.X)
		right = max(right, run.bounds.X+run.bounds.Width)
	}
	if math.Abs(float64((left+right)/2-block.width/2)) > 2 || block.centerX != 0 {
		t.Fatalf("formula heading is off center: left=%v right=%v width=%v offset=%v", left, right, block.width, block.centerX)
	}
}
