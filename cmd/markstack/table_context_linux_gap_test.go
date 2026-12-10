package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedLinuxTableCellSelectionRightClickOffersMenu(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	const source = "| A | B |\n| --- | --- |\n| beta | value |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if !state.table.active || state.table.input.String() != "beta" {
		t.Fatalf("fixture did not activate first data cell: %+v", state.table)
	}
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	value := state.table.input.String()
	x := state.table.textOrigin(value) + state.table.textCanvas.TextCaretStyle(value, state.table.textStyle, 2)
	band := state.table.textBand()
	result := state.onRenderedContextPointer(gfx.PointerEvent{
		Kind: gfx.PointerDown, Button: gfx.PointerButtonSecondary,
		Target: tableInputID, X: x, Y: band.Y + band.Height/2,
	})
	if !result.Handled || !state.renderedContext.open {
		t.Fatalf("Linux table cell right click has no app-owned menu: handled=%v open=%v", result.Handled, state.renderedContext.open)
	}
	if state.table.input.Selection() != (text.Range{Start: 0, End: 4}) || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("right click lost table selection or edited source: selection=%+v source=%q mode=%v", state.table.input.Selection(), state.session.Current().Text(), state.mode)
	}
}

func TestRenderedLinuxSpecialEditorContextRejectsComposition(t *testing.T) {
	for _, scenario := range []struct {
		name, source string
		activate     gfx.ID
	}{
		{"table cell", "| A | B |\n| --- | --- |\n| beta | value |\n", renderedTableCells.At(2)},
		{"code fence", "```go\nbeta\n```\n", renderedRows.At(0)},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.renderedContext.nativeTextMenu = false
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, scenario.activate)
			if err := driver.SelectText(0, 4); err != nil {
				t.Fatal(err)
			}
			point := specialEditorSelectedPoint(t, state, driver)
			if err := driver.Compose("pin"); err != nil {
				t.Fatal(err)
			}
			target := tableInputID
			if state.codeBlock.active {
				target = codeInputID
			}
			result := state.onRenderedContextPointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonSecondary, Target: target, X: point.X, Y: point.Y})
			if result.Handled || state.renderedContext.open || state.session.Current().Text() != scenario.source || state.mode != renderedMode {
				t.Fatalf("uncommitted preedit exposed context edit: handled=%v open=%v source=%q", result.Handled, state.renderedContext.open, state.session.Current().Text())
			}
		})
	}
}

func TestRenderedLinuxTableContextLiteralPasteAndNoop(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	const source = "| A | B |\n| --- | --- |\n| beta | value |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	point := specialEditorSelectedPoint(t, state, driver)
	driver.SetClipboard("|")
	openSpecialEditorContext(t, state, driver, point)
	clickID(t, driver, renderedContextItems.At(renderedContextPaste))
	if state.session.Current().Text() != strings.Replace(source, "beta", "\\|", 1) || driver.Clipboard() != "|" || state.mode != renderedMode || state.table.input.String() != "|" || state.message != "" {
		t.Fatalf("unsafe Paste changed cell, source, clipboard or mode: source=%q value=%q message=%q", state.session.Current().Text(), state.table.input.String(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	state.table.input.SetSelection(text.Range{End: 4})
	driver.SetClipboard("beta")
	state.message = ""
	openSpecialEditorContext(t, state, driver, point)
	clickID(t, driver, renderedContextItems.At(renderedContextPaste))
	if state.session.Current().Text() != source || state.message != "" {
		t.Fatalf("identical Paste reported a false unsafe edit: source=%q message=%q", state.session.Current().Text(), state.message)
	}
}

func TestRenderedLinuxSpecialEditorContextActions(t *testing.T) {
	for _, scenario := range []struct {
		name, source, cut, paste string
		activate                 gfx.ID
	}{
		{"table cell", "| A | B |\n| --- | --- |\n| beta | value |\n", "| A | B |\n| --- | --- |\n|  | value |\n", "| A | B |\n| --- | --- |\n| gamma | value |\n", renderedTableCells.At(2)},
		{"code fence", "```go\nbeta\n```\n", "```go\n```\n", "```go\ngamma\n```\n", renderedRows.At(0)},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.renderedContext.nativeTextMenu = false
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, scenario.activate)
			if err := driver.SelectText(0, 4); err != nil {
				t.Fatal(err)
			}
			point := specialEditorSelectedPoint(t, state, driver)
			openSpecialEditorContext(t, state, driver, point)
			clickID(t, driver, renderedContextItems.At(renderedContextCopy))
			if driver.Clipboard() != "beta" || state.session.Current().Text() != scenario.source {
				t.Fatalf("Copy changed clipboard/source: clipboard=%q source=%q", driver.Clipboard(), state.session.Current().Text())
			}
			openSpecialEditorContext(t, state, driver, point)
			clickID(t, driver, renderedContextItems.At(renderedContextCut))
			if got := state.session.Current().Text(); got != scenario.cut || driver.Clipboard() != "beta" || state.mode != renderedMode {
				t.Fatalf("Cut = %q clipboard=%q mode=%v, want %q", got, driver.Clipboard(), state.mode, scenario.cut)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != scenario.source {
				t.Fatalf("Cut Undo = %q, %v", state.session.Current().Text(), err)
			}
			if err := driver.SelectText(0, 4); err != nil {
				t.Fatal(err)
			}
			driver.SetClipboard("gamma")
			point = specialEditorSelectedPoint(t, state, driver)
			openSpecialEditorContext(t, state, driver, point)
			clickID(t, driver, renderedContextItems.At(renderedContextPaste))
			if got := state.session.Current().Text(); got != scenario.paste || state.mode != renderedMode {
				t.Fatalf("Paste = %q mode=%v, want %q", got, state.mode, scenario.paste)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != scenario.source {
				t.Fatalf("Paste Undo = %q, %v", state.session.Current().Text(), err)
			}
		})
	}
}

func TestRenderedLinuxCodeGutterRightClickCannotCutOldSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	const source = "```go\nbeta\n```\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	selected := specialEditorSelectedPoint(t, state, driver)
	hit := contextMenuHit(t, driver, codeInputID)
	point := gfx.Point{X: hit.X + 3, Y: selected.Y}
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open {
		clickID(t, driver, renderedContextItems.At(renderedContextCut))
		t.Fatal("right click in the code gutter offered Cut for the old selection")
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("gutter right click changed source or mode: %q", state.session.Current().Text())
	}
}

func TestRenderedLinuxSpecialEditorContextCaretPasteAndSelectAll(t *testing.T) {
	for _, scenario := range []struct {
		name, source, pasted string
		activate             gfx.ID
	}{
		{"table cell", "| A | B |\n| --- | --- |\n| beta | value |\n", "| A | B |\n| --- | --- |\n| beXta | value |\n", renderedTableCells.At(2)},
		{"code fence", "```go\nbeta\n```\n", "```go\nbeXta\n```\n", renderedRows.At(0)},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.renderedContext.nativeTextMenu = false
			state.session.Current().Replace(scenario.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, scenario.activate)
			if err := driver.SelectText(0, 4); err != nil {
				t.Fatal(err)
			}
			point := specialEditorSelectedPoint(t, state, driver)
			if state.table.active {
				state.table.input.MoveTo(0, false)
			} else {
				state.codeBlock.input.MoveTo(0, false)
			}
			driver.SetClipboard("X")
			openSpecialEditorContext(t, state, driver, point)
			clickID(t, driver, renderedContextItems.At(renderedContextPaste))
			if got := state.session.Current().Text(); got != scenario.pasted || state.mode != renderedMode {
				t.Fatalf("caret Paste = %q mode=%v, want %q", got, state.mode, scenario.pasted)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != scenario.source {
				t.Fatalf("caret Paste Undo = %q, %v", state.session.Current().Text(), err)
			}
			point = specialEditorSelectedPoint(t, state, driver)
			openSpecialEditorContext(t, state, driver, point)
			clickID(t, driver, renderedContextItems.At(renderedContextSelectAll))
			var selected text.Range
			if state.table.active {
				selected = state.table.input.Selection()
			} else if state.codeBlock.active {
				selected = state.codeBlock.input.Selection()
			}
			if scenario.name == "table cell" {
				// Table Select All from the menu is document-wide.
				if state.table.active || !state.selection.active || !strings.Contains(state.selection.visible, "beta") ||
					state.mode != renderedMode || state.session.Current().Text() != scenario.source {
					t.Fatalf("table Select All = active:%v selection:%+v source=%q mode=%v", state.table.active, state.selection, state.session.Current().Text(), state.mode)
				}
				return
			}
			if selected != (text.Range{Start: 0, End: 4}) || state.mode != renderedMode || state.session.Current().Text() != scenario.source {
				t.Fatalf("Select All = %+v source=%q mode=%v", selected, state.session.Current().Text(), state.mode)
			}
		})
	}
}

func TestRenderedLinuxSpecialContextRejectsStaleSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	const source = "| A | B |\n| --- | --- |\n| beta | value |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	openSpecialEditorContext(t, state, driver, specialEditorSelectedPoint(t, state, driver))
	context := state.renderedContext
	state.table.input.MoveTo(0, false)
	result := performRenderedContextAction(state, context, renderedContextCut)
	if result.ClipboardText != "" || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("stale menu cut old selection: clipboard=%q source=%q", result.ClipboardText, state.session.Current().Text())
	}
}

func TestRenderedLinuxSpecialContextShortcutActsOnOriginalSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	const source = "| A | B |\n| --- | --- |\n| beta | value |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	openSpecialEditorContext(t, state, driver, specialEditorSelectedPoint(t, state, driver))
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if driver.Clipboard() != "beta" || state.renderedContext.open || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("Copy shortcut from popup = clipboard %q open=%v source=%q", driver.Clipboard(), state.renderedContext.open, state.session.Current().Text())
	}
}

func specialEditorSelectedPoint(t *testing.T, state *model, driver *app.Driver) gfx.Point {
	t.Helper()
	if state.table.active {
		value := state.table.input.String()
		band := state.table.textBand()
		return gfx.Point{
			X: state.table.textOrigin(value) + state.table.textCanvas.TextCaretStyle(value, state.table.textStyle, 2),
			Y: band.Y + band.Height/2,
		}
	}
	if !state.codeBlock.active {
		t.Fatal("no active special editor")
	}
	hit := contextMenuHit(t, driver, codeInputID)
	y := hit.Y + min(hit.Height/2, 12)
	for x := hit.X + 1; x < hit.X+hit.Width-1; x += 2 {
		offset, virtual, ok := state.codeBlock.view.OffsetWithVirtualAt(gfx.Point{X: x, Y: y})
		if ok && virtual == 0 && offset == 2 {
			return gfx.Point{X: x, Y: y}
		}
	}
	t.Fatal("could not find selected code glyph")
	return gfx.Point{}
}

func openSpecialEditorContext(t *testing.T, state *model, driver *app.Driver, point gfx.Point) {
	t.Helper()
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open {
		t.Fatalf("right click at %+v did not open Linux fallback", point)
	}
}
