package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedCrossBlockSelectionRightClickOtherParagraphOpensFreshContext(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\nSecond\n\nThird\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(3, false)
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || state.selection.last != 1 {
		t.Fatalf("fixture requires a cross-block selection ending at Second: %+v", state.selection)
	}
	point, ok := state.preview.blocks[2].view.CaretAt(2)
	if !ok {
		t.Fatal("fixture requires a visible position in Third")
	}
	if err := driver.ClickButton(point.X, point.Y+point.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("right click changed source/mode: %q, %v", state.session.Current().Text(), state.mode)
	}
	if !state.renderedContext.open || state.renderedContext.target != richInputID ||
		state.rich.index != 2 || state.renderedContext.value != "Third" || state.selection.active {
		t.Fatalf("right click outside cross-block selection did not target Third: menu=%+v rich=%+v selection=%+v",
			state.renderedContext, state.rich, state.selection)
	}
}

func TestRenderedLocalSelectionRightClickOutsideSelectionOffersParagraphAtNewCaret(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	hit := contextMenuHit(t, driver, richInputID)
	selected := selectedRichTextPoint(t, state, driver)
	if err := driver.ClickButton(hit.X+hit.Width-8, selected.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode ||
		state.rich.input.Selection().Start != state.rich.input.Selection().End {
		t.Fatalf("right click outside selection changed source/mode or kept dangerous selection: %q, %v, %+v",
			state.session.Current().Text(), state.mode, state.rich.input.Selection())
	}
	if !state.renderedContext.open || state.renderedContext.target != richInputID ||
		state.renderedContext.selection != (text.Range{Start: state.rich.input.Caret(), End: state.rich.input.Caret()}) ||
		!hasText(driver, state.local("段落格式", "Paragraph format")) {
		t.Fatalf("right click outside selection needs another click for paragraph menu: open=%v target=%v selection=%+v native=%+v",
			state.renderedContext.open, state.renderedContext.target, state.renderedContext.selection, driver.TextMenu())
	}
}

func TestRenderedInactiveTableCellRightClickOpensCellContext(t *testing.T) {
	state, driver := testDriver(t)
	const source = "| A | B |\n| --- | --- |\n| one | two |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	hit := contextMenuHit(t, driver, renderedTableCells.At(2))
	point := gfx.Point{X: hit.X + hit.Width/2, Y: hit.Y + hit.Height/2}
	if target, ok := driver.HitTest(point.X, point.Y); !ok || target != renderedTableCells.At(2) {
		t.Fatalf("fixture does not hit the first data cell: target=%v ok=%v", target, ok)
	}
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("right click changed table source or mode: %q, %v", state.session.Current().Text(), state.mode)
	}
	if !state.table.active || state.table.row != 1 || state.table.column != 0 ||
		!state.renderedContext.open && driver.TextMenu() == nil {
		t.Fatalf("first right click on table cell has no cell context: table.active=%v row=%d col=%d custom=%v native=%+v",
			state.table.active, state.table.row, state.table.column, state.renderedContext.open, driver.TextMenu())
	}
}

func TestRenderedActiveSpecialEditorRightClickUsesAppMenuOnMac(t *testing.T) {
	for _, scenario := range []struct {
		name, source string
		activate     gfx.ID
		input        gfx.ID
	}{
		{"table cell", "| A | B |\n| --- | --- |\n| beta | value |\n", renderedTableCells.At(2), tableInputID},
		{"code block", "```go\nbeta\n```\n", renderedRows.At(0), codeInputID},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.renderedContext.nativeTextMenu = true
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, scenario.activate)
			if err := driver.SelectText(0, 4); err != nil {
				t.Fatal(err)
			}
			point := specialEditorSelectedPoint(t, state, driver)
			if target, ok := driver.HitTest(point.X, point.Y); !ok || target != scenario.input {
				t.Fatalf("fixture does not hit the active editor: target=%v ok=%v", target, ok)
			}
			if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != scenario.source || state.mode != renderedMode {
				t.Fatalf("right click changed source or mode: %q, %v", state.session.Current().Text(), state.mode)
			}
			if !state.renderedContext.open || state.renderedContext.target != scenario.input || driver.TextMenu() != nil {
				t.Fatalf("active editor right click used native menu: app=%v target=%v native=%+v",
					state.renderedContext.open, state.renderedContext.target, driver.TextMenu())
			}
		})
	}
}
