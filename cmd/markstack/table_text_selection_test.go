package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestRenderedCrossCellSelectionReplacesOnlySelectedTextInOneUndo(t *testing.T) {
	const source = "# Keep\n\n| A | B | C |\n| --- | --- | --- |\n| abc | def | ghi |\n\nTail\n"
	for _, backward := range []bool{false, true} {
		state, driver := testDriver(t)
		state.session.Current().Replace(source)
		clickID(t, driver, renderedModeID)
		current := state.session.Current()
		blocks := markdownedit.Parse([]byte(source))
		table := blocks[1]
		a, _ := markdownedit.TableTextOffset(table, markdownedit.TablePoint{Row: 1, Column: 0, Offset: 1})
		b, _ := markdownedit.TableTextOffset(table, markdownedit.TablePoint{Row: 1, Column: 2, Offset: 2})
		anchor := a
		if backward {
			anchor = b
		}
		state.rich, state.table = renderedEditor{}, tableEditor{}
		state.selection = renderedSelection{active: true, documentID: current.ID, source: source, first: 1, last: 1, anchorIndex: 1, extentIndex: 1, anchorOffset: anchor, firstOffset: a, lastOffset: b}
		state.selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
		if !state.selection.editable || state.selection.visible != "bc\tdef\tgh" {
			t.Fatalf("character selection remained an atomic table: %+v", state.selection)
		}
		result := state.applyRenderedSelectionCommand("中文|X", false)
		if !result.Handled || current.Text() != strings.Replace(source, "| abc | def | ghi |", "| a中文\\|X |  | i |", 1) {
			t.Fatalf("cross-cell edit=%q result=%+v", current.Text(), result)
		}
		state.stepSourceHistory(app.TextUndo, false)
		if current.Text() != source || !state.selection.active || state.selection.visible != "bc\tdef\tgh" || state.selection.anchorOffset != anchor {
			t.Fatalf("one Undo lost directed table selection: text=%q selection=%+v", current.Text(), state.selection)
		}
		state.stepSourceHistory(app.TextRedo, false)
		if current.Text() == source || !state.table.active || state.table.row != 1 || state.table.column != 0 || state.table.input.Caret() != len([]rune("a中文|X")) {
			t.Fatalf("Redo lost cell caret: text=%q table=%+v", current.Text(), state.table)
		}
	}
}

func TestRenderedCrossCellNativeDragCopyTypeAndIMECancel(t *testing.T) {
	const source = "Before\n\n| A | B | C |\n| --- | --- | --- |\n| abc | def | ghi |\n\nAfter\n"
	for _, backward := range []bool{false, true} {
		state, driver := testDriver(t)
		state.session.Current().Replace(source)
		clickID(t, driver, renderedModeID)
		a, okA := state.preview.blocks[1].table.cells[3].view.CaretAt(1)
		b, okB := state.preview.blocks[1].table.cells[5].view.CaretAt(2)
		if !okA || !okB {
			t.Fatal("table cells have no measured character positions")
		}
		if backward {
			a, b = b, a
		}
		if err := driver.Press(a.X, a.Y+3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if err := driver.Move(b.X, b.Y+3); err != nil {
			t.Fatal(err)
		}
		if err := driver.Release(b.X, b.Y+3, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		if !state.selection.active || state.selection.tableText == nil || state.selection.visible != "bc\tdef\tgh" || driver.Snapshot().Focused != renderedSelectionID {
			t.Fatalf("native drag=%+v focus=%v", state.selection, driver.Snapshot().Focused)
		}
		if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil || driver.Clipboard() != "bc\tdef\tgh" {
			t.Fatalf("native copy=%q err=%v", driver.Clipboard(), err)
		}
		state.onTableSelectionTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"})
		if state.pendingCompositionFocus() != renderedSelectionID || state.session.Current().Text() != source {
			t.Fatal("cross-cell IME preedit entered source")
		}
		state.onTableSelectionTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
		if !state.selection.active || state.selection.visible != "bc\tdef\tgh" || state.session.Current().Text() != source {
			t.Fatal("IME cancel lost the original table selection")
		}
		if err := driver.Type("中文"); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Text() != strings.Replace(source, "| abc | def | ghi |", "| a中文 |  | i |", 1) || !state.table.active {
			t.Fatalf("native replacement=%q table=%+v", state.session.Current().Text(), state.table)
		}
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Text() != source || !state.selection.active || state.selection.visible != "bc\tdef\tgh" {
			t.Fatal("native replacement did not Undo as one transaction")
		}
	}
}

func TestRenderedCrossCellShiftArrowAndAtomicObjectNavigation(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| pre$x^2$post | next |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	state.table.input.MoveTo(len([]rune("pre")), false)
	state.onTableCellTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextMoveRight})
	if state.table.input.Caret() != len([]rune("pre$x^2$")) {
		t.Fatalf("caret entered atomic formula syntax: %d", state.table.input.Caret())
	}
	state.table.input.SetSelection(text.Range{Start: 3, End: 8})
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil || driver.Clipboard() != "$x^2$" {
		t.Fatalf("atomic copy=%q err=%v", driver.Clipboard(), err)
	}
	state.table.input.MoveTo(state.table.input.RuneCount(), false)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyRight, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active {
		t.Fatalf("first Shift+Right ignored: table=%+v focus=%v", state.table, driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyRight, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || state.selection.visible != "\tn" {
		t.Fatalf("Shift+Right stopped at the cell boundary: %+v", state.selection)
	}
}

func TestRenderedTableEnterAddsRowShiftEnterKeepsCellAndComposition(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| first | second |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	result, handled := (eventRouter{state}).dispatchTableInputKey(gfx.KeyEvent{Target: tableInputID, Key: gfx.KeyEnter})
	if !handled || !result.Handled || state.table.row != 2 || state.table.column != 0 || len(markdownedit.Parse([]byte(state.session.Current().Text()))[0].Cells) != 6 {
		t.Fatalf("Enter did not insert a row and enter its first cell: text=%q table=%+v", state.session.Current().Text(), state.table)
	}
	state.stepSourceHistory(app.TextUndo, false)
	(eventRouter{state}).dispatchTableInputKey(gfx.KeyEvent{Target: tableInputID, Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift})
	if !strings.Contains(state.session.Current().Text(), "second<br>") || state.table.row != 1 || state.table.column != 1 {
		t.Fatalf("Shift+Enter did not keep the cell: %q", state.session.Current().Text())
	}
	before := state.session.Current().Text()
	state.onTableCellTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "中文"})
	(eventRouter{state}).dispatchTableInputKey(gfx.KeyEvent{Target: tableInputID, Key: gfx.KeyEnter})
	if state.session.Current().Text() != before || !state.table.tableComposing() {
		t.Fatal("Enter routed before IME committed")
	}
}

func TestRenderedTableNativeEnterAndShiftEnterRouteDistinctCommands(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| first | second |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.table.active || state.table.row != 2 || state.table.column != 0 || strings.Contains(state.session.Current().Text(), "<br>") {
		t.Fatalf("native Enter did not add a row: %q", state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || !state.table.active || state.table.row != 1 || state.table.column != 1 {
		t.Fatal("native Enter Undo did not restore the original cell")
	}
	if err := driver.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state.session.Current().Text(), "second<br>") || state.table.row != 1 || state.table.column != 1 {
		t.Fatalf("native Shift+Enter changed table structure: %q", state.session.Current().Text())
	}
}

func TestRenderedTableAtomicObjectsReplaceCopyAndDeleteAsWhole(t *testing.T) {
	for _, atom := range []string{"$x^2$", "![示意图](p.png)", "![](p.png)", "![引用][p]"} {
		t.Run(atom, func(t *testing.T) {
			source := "| A |\r\n| --- |\r\n| 前" + atom + "后 |\r\n\r\n[p]: p.png\r\n"
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedTableCells.At(1))
			if !state.table.active || state.table.input == nil {
				t.Fatalf("atomic object cell is not editable: %q", atom)
			}
			value := state.table.cell.Visible
			start, end := 1, utf8.RuneCountInString(value)-1
			state.table.input.SetSelection(text.Range{Start: start, End: end})
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil || driver.Clipboard() != atom {
				t.Fatalf("complete object copy=%q err=%v", driver.Clipboard(), err)
			}
			if err := driver.Type("$y$"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != strings.Replace(source, atom, "\\$y\\$", 1) {
				t.Fatalf("full selected object replacement lost intent: %q", got)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			state.table.input.MoveTo(end, false)
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != strings.Replace(source, atom, "", 1) {
				t.Fatalf("Backspace split atomic source: %q", got)
			}
		})
	}
}

func TestRenderedCrossCellIMECommitPreservesNativeCaretAndRejectsUnknown(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| abc | def |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	block := markdownedit.Parse([]byte(source))[0]
	selectTableTextRange(state, 0, block, markdownedit.TablePoint{Row: 1, Column: 0, Offset: 1}, markdownedit.TablePoint{Row: 1, Column: 1, Offset: 2})
	state.onTableSelectionTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "中文", MarkedSelection: app.TextRange{Start: 1, End: 1}})
	state.onTableSelectionTextEvent(app.TextEvent{Kind: app.TextUnmark})
	if state.session.Current().Text() != strings.Replace(source, "| abc | def |", "| a中文 | f |", 1) || !state.table.active || state.table.input.Caret() != 2 {
		t.Fatalf("IME caret did not stay inside committed replacement: %q %+v", state.session.Current().Text(), state.table)
	}
	state.stepSourceHistory(app.TextUndo, false)
	state.stepSourceHistory(app.TextRedo, false)
	if !state.table.active || state.table.input.Caret() != 2 {
		t.Fatal("Redo lost committed IME caret")
	}
	unknown := "| A | B | C |\n| --- | --- | --- |\n| left | <unknown>raw</unknown> | right |\n"
	state.session.Current().Replace(unknown)
	state.parseEditableMarkdown(unknown)
	block = markdownedit.Parse([]byte(unknown))[0]
	selectTableTextRange(state, 0, block, markdownedit.TablePoint{Row: 1, Column: 0, Offset: 2}, markdownedit.TablePoint{Row: 1, Column: 2, Offset: 2})
	before := state.selection.sourceSelection
	state.applyRenderedSelectionCommand("X", false)
	if state.session.Current().Text() != unknown || !state.selection.active || state.selection.sourceSelection != before || tableSelectionTextInput(state) != nil {
		t.Fatal("unknown crossed cell left a partial edit or lost selection")
	}
}

func TestRenderedCrossCellDragExtendsIntoAdjacentParagraphAndBlankExits(t *testing.T) {
	const source = "Before\n\n| A | B |\n| --- | --- |\n| abc | def |\n\nAfter\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	start, _ := state.preview.blocks[1].table.cells[2].view.CaretAt(1)
	end, _ := state.preview.blocks[2].view.CaretAt(3)
	if err := driver.Press(start.X, start.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(end.X, end.Y+3); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(end.X, end.Y+3, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || state.selection.first != 1 || state.selection.last != 2 || state.selection.visible != "bc\tdef\nAft" {
		t.Fatalf("drag stopped at the table boundary: %+v", state.selection)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil || driver.Clipboard() != "bc\tdef\nAft" {
		t.Fatalf("adjacent paragraph copy=%q err=%v", driver.Clipboard(), err)
	}
	state.selection = renderedSelection{}
	activateTableCell(state, 2)
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	pointX, pointY := state.previewRect.X+state.previewRect.Width-8, state.previewRect.Y+state.previewRect.Height-15
	for range 2 {
		if err := driver.Click(pointX, pointY); err != nil {
			t.Fatal(err)
		}
	}
	if state.table.active || state.selection.active || state.session.Current().Text() != source {
		t.Fatal("blank clicks retained table editing or selected remote text")
	}
}

func TestRenderedCrossCellWholeCharacterRangeKeepsTableAndDocumentSelectAllRemovesIt(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| one |  |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	block := markdownedit.Parse([]byte(source))[0]
	selectTableTextRange(state, 0, block, markdownedit.TablePoint{Row: 0, Column: 0}, markdownedit.TablePoint{Row: 1, Column: 1})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	selected := selectionColorForTest(state)
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Kind == app.RectanglePrimitive && primitive.Color == selected && primitive.Bounds.Width > state.preview.blocks[0].table.width-3 {
			t.Fatal("character selection painted a full table row")
		}
	}
	state.applyRenderedSelectionCommand("", false)
	if !strings.Contains(state.session.Current().Text(), "| --- | --- |") || strings.Contains(state.session.Current().Text(), "one") {
		t.Fatalf("character clear removed table structure: %q", state.session.Current().Text())
	}
	state.stepSourceHistory(app.TextUndo, false)
	selectAllRenderedFromContext(state)
	if state.selection.tableText != nil || !state.selection.wholeDocument {
		t.Fatal("document Select All became a table character selection")
	}
	state.applyRenderedSelectionCommand("", false)
	if strings.Contains(state.session.Current().Text(), "|") {
		t.Fatalf("document Select All only cleared cell text: %q", state.session.Current().Text())
	}
}

func TestRenderedTableUnsupportedFormulaDecorationStaysInsideItsAtomicCell(t *testing.T) {
	const atom = `$\notARealCommand{x}$`
	const source = "| A | B |\n| --- | --- |\n| pre" + atom + "post | next |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	layout := &state.preview.blocks[0]
	cell := &layout.table.cells[2]
	var last technicalRun
	found := false
	for _, run := range cell.technical {
		if run.fallback {
			last, found = run, true
		}
	}
	if !found {
		t.Fatal("fixture did not create the unsupported formula decoration")
	}
	left, _ := state.markdownColumn(state.previewRect)
	top := state.previewRect.Y + previewTopInset - state.previewScroll + layout.top + layout.table.rows[0]
	point := ui.Point{X: left + 13 + last.bounds.X + last.bounds.Width - 1, Y: top + 6 + last.bounds.Y + last.bounds.Height/2}
	block := markdownedit.Parse([]byte(source))[0]
	got, ok := tablePointAtPointer(state, 0, block, point)
	if !ok || got.Row != 1 || got.Column != 0 || got.Offset != len("pre"+atom) {
		t.Fatalf("formula decoration became source text in another cell: %+v ok=%v", got, ok)
	}
}

func TestRenderedCrossCellEnterAddsRowAndUndoKeepsCharacterSelection(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| abc | def |\n| ghi | jkl |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	block := markdownedit.Parse([]byte(source))[0]
	selectTableTextRange(state, 0, block, markdownedit.TablePoint{Row: 1, Column: 0, Offset: 1}, markdownedit.TablePoint{Row: 2, Column: 1, Offset: 2})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	before := state.selection.visible
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.table.active || state.table.row != 3 || state.table.column != 0 || !strings.Contains(state.session.Current().Text(), "| abc | def |\n| ghi | jkl |") || len(markdownedit.Parse([]byte(state.session.Current().Text()))[0].Cells) != 8 {
		t.Fatalf("selected Enter did not add a row below the caret: %q", state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || !state.selection.active || state.selection.visible != before {
		t.Fatal("row insertion Undo lost the previous cross-cell character selection")
	}
}
