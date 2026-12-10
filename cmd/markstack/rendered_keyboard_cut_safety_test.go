package main

import (
	"testing"

	"github.com/vivaui/viva/text"
)

// QA-only until the CanCut-capable Viva fork is pinned.

func TestRenderedKeyboardCutRefusesInvisibleLinkWithoutCopying(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha [beta](https://example.com) tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	selection := state.rich.input.Selection()
	driver.SetClipboard("sentinel")
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode ||
		state.rich.input.Selection() != selection || driver.Clipboard() != "sentinel" {
		t.Fatalf("unsafe Cut changed source, mode, selection or clipboard: %q, %v, %+v, %q, message=%q", got, state.mode, state.rich.input.Selection(), driver.Clipboard(), state.message)
	}
}

func TestRenderedKeyboardCutCopiesAndDeletesOrdinarySelection(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Hello world\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(1, 5); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("sentinel")
	if handled, err := driver.ShortcutChord(primaryModifier(), 'x'); !handled || err != nil {
		t.Fatalf("Cut: handled=%v err=%v", handled, err)
	}
	if got := state.session.Current().Text(); got != "H world\n" || state.mode != renderedMode || driver.Clipboard() != "ello" {
		t.Fatalf("ordinary Cut: source=%q mode=%v clipboard=%q", got, state.mode, driver.Clipboard())
	}
}

func TestRenderedCodeKeyboardCutRejectsClosingFenceCollision(t *testing.T) {
	state, driver := testDriver(t)
	const source = "```go\n`x``\n```\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.codeBlock.active || driver.Snapshot().Focused != codeInputID {
		t.Fatal("code input was not focused")
	}
	if err := driver.SelectText(1, 2); err != nil {
		t.Fatal(err)
	}
	selection := state.codeBlock.input.Selection()
	if handled, err := driver.ShortcutChord(primaryModifier(), 'c'); !handled || err != nil || driver.Clipboard() != "x" ||
		state.codeBlock.input.Selection() != selection || state.session.Current().Text() != source {
		t.Fatalf("Copy of unsafe-to-cut code selection: handled=%v err=%v clipboard=%q", handled, err, driver.Clipboard())
	}
	driver.SetClipboard("sentinel")
	if handled, err := driver.ShortcutChord(primaryModifier(), 'x'); !handled || err != nil {
		t.Fatalf("Cut: handled=%v err=%v", handled, err)
	}
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode ||
		!state.codeBlock.active || state.codeBlock.input.String() != "`x``" ||
		state.codeBlock.input.Selection() != selection || driver.Clipboard() != "sentinel" {
		t.Fatalf("fence collision Cut: source=%q mode=%v input=%q selection=%+v want=%+v clipboard=%q",
			got, state.mode, state.codeBlock.input.String(), state.codeBlock.input.Selection(), selection, driver.Clipboard())
	}
}

func TestRenderedTableKeyboardCutEncodesRetainedBoundaryWhitespace(t *testing.T) {
	state, driver := testDriver(t)
	const source = "| A |\n| --- |\n| a b |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(1))
	if !state.table.active || driver.Snapshot().Focused != tableInputID {
		t.Fatal("table input was not focused")
	}
	if err := driver.SelectText(0, 1); err != nil {
		t.Fatal(err)
	}
	selection := state.table.input.Selection()
	if selection != (text.Range{Start: 0, End: 1}) {
		t.Fatalf("table selection=%+v", selection)
	}
	if handled, err := driver.ShortcutChord(primaryModifier(), 'c'); !handled || err != nil || driver.Clipboard() != "a" ||
		state.table.input.Selection() != selection || state.session.Current().Text() != source {
		t.Fatalf("Copy of table selection: handled=%v err=%v clipboard=%q", handled, err, driver.Clipboard())
	}
	driver.SetClipboard("sentinel")
	if handled, err := driver.ShortcutChord(primaryModifier(), 'x'); !handled || err != nil {
		t.Fatalf("Cut: handled=%v err=%v", handled, err)
	}
	const cut = "| A |\n| --- |\n| &#32;b |\n"
	if got := state.session.Current().Text(); got != cut || state.mode != renderedMode ||
		!state.table.active || state.table.input.String() != " b" ||
		state.table.input.Selection() != (text.Range{}) || driver.Clipboard() != "a" {
		t.Fatalf("table boundary Cut: source=%q mode=%v input=%q selection=%+v clipboard=%q",
			got, state.mode, state.table.input.String(), state.table.input.Selection(), driver.Clipboard())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || !state.table.active || state.table.input.Selection() != selection {
		t.Fatal("boundary Cut Undo lost the original bytes or selection")
	}
}

func TestRenderedCodeKeyboardCutPreservesSafeEditAndComposition(t *testing.T) {
	state, driver := testDriver(t)
	const source = "```go\nbody\n```\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(1, 3); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("sentinel")
	if handled, err := driver.ShortcutChord(primaryModifier(), 'x'); !handled || err != nil {
		t.Fatalf("safe code Cut: handled=%v err=%v", handled, err)
	}
	const cutSource = "```go\nby\n```\n"
	if state.session.Current().Text() != cutSource || driver.Clipboard() != "od" || state.mode != renderedMode {
		t.Fatalf("safe code Cut: source=%q clipboard=%q", state.session.Current().Text(), driver.Clipboard())
	}
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("sentinel")
	if handled, err := driver.ShortcutChord(primaryModifier(), 'x'); !handled || err != nil {
		t.Fatalf("code IME Cut: handled=%v err=%v", handled, err)
	}
	if _, composing := state.codeBlock.input.Composition(); !composing || state.session.Current().Text() != cutSource || driver.Clipboard() != "sentinel" || state.mode != renderedMode {
		t.Fatalf("code IME Cut: composing=%v source=%q clipboard=%q", composing, state.session.Current().Text(), driver.Clipboard())
	}
}

func TestRenderedTableKeyboardCutPreservesSafeEditAndComposition(t *testing.T) {
	state, driver := testDriver(t)
	const source = "| A |\n| --- |\n| body |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(1))
	if err := driver.SelectText(1, 3); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("sentinel")
	if handled, err := driver.ShortcutChord(primaryModifier(), 'x'); !handled || err != nil {
		t.Fatalf("safe table Cut: handled=%v err=%v", handled, err)
	}
	const cutSource = "| A |\n| --- |\n| by |\n"
	if state.session.Current().Text() != cutSource || driver.Clipboard() != "od" || state.mode != renderedMode {
		t.Fatalf("safe table Cut: source=%q clipboard=%q", state.session.Current().Text(), driver.Clipboard())
	}
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("sentinel")
	if handled, err := driver.ShortcutChord(primaryModifier(), 'x'); !handled || err != nil {
		t.Fatalf("table IME Cut: handled=%v err=%v", handled, err)
	}
	if _, composing := state.table.input.Composition(); !composing || state.session.Current().Text() != cutSource || driver.Clipboard() != "sentinel" || state.mode != renderedMode {
		t.Fatalf("table IME Cut: composing=%v source=%q clipboard=%q", composing, state.session.Current().Text(), driver.Clipboard())
	}
}
