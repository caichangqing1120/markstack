package main

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"testing"
)

func TestMarkdownCommandPasteKeepsFollowingBlocksAndAtomicHistory(t *testing.T) {
	state, driver := testDriver(t)
	const source = "abcd\n\n# Tail\n\nkeep\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(2, false)
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "```go\nx"}); err != nil {
		t.Fatal(err)
	}
	want := "ab\n\n```go\nx\n```\n\ncd\n\n# Tail\n\nkeep\n"
	if state.session.Current().Text() != want || state.mode != renderedMode {
		t.Fatalf("paste %q message=%q", state.session.Current().Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source {
		t.Fatal("paste did not undo in one step")
	}
}
func TestMarkdownCommandEnterSelectionAndComposingGuard(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("abcd\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.SetSelection(text.Range{Start: 1, End: 3})
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "a\n\nd\n\nTail\n" {
		t.Fatal(state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.rich.input.Selection() != (text.Range{Start: 1, End: 3}) {
		t.Fatal("Undo lost selection")
	}
	before := state.session.Current().Text()
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "pin"}); err != nil {
		t.Fatal(err)
	}
	// Native Return may first confirm an IME candidate. Test the structural
	// command while the preedit still belongs to the native input.
	state.insertRenderedNewline()

	if state.session.Current().Text() != before {
		t.Fatal("preedit committed source")
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
		t.Fatal(err)
	}
}

func TestMarkdownCommandRejectedPasteKeepsCrossSelectionAndRedo(t *testing.T) {
	state, driver := testDriver(t)
	const source = "# Title\n\nBody\n\nTail\n"
	state.session.Current().Replace(source)
	current := state.session.Current()
	current.Editor.MoveTo(current.Editor.RuneCount(), false)
	current.Editor.Insert("X")
	current.Editor.Undo()
	if !current.Editor.CanRedo() {
		t.Fatal("fixture has no Redo")
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	selection := state.selection
	result := state.applyRenderedSelectionCommand("<script>\nx", false)
	if state.session.Current().Text() != source || !state.selection.active || state.selection.sourceSelection != selection.sourceSelection || result.Focus != renderedSelectionID || state.message == "" || !current.Editor.CanRedo() {
		t.Fatalf("rejected paste lost selection: source=%q result=%+v message=%q", state.session.Current().Text(), result, state.message)
	}
}
func TestMarkdownCommandMathFenceClosesInCommandLayer(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("$$\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "$$\n\n$$\n\nTail\n" || state.mode != renderedMode {
		t.Fatalf("math trigger %q mode=%v message=%q", state.session.Current().Text(), state.mode, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "$$\n\nTail\n" {
		t.Fatal("math trigger did not undo atomically")
	}
}
