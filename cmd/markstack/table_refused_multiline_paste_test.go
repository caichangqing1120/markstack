package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestRenderedTableMultilinePasteUsesLiteralBreaks(t *testing.T) {
	for _, clipboard := range []string{"One\nTwo", "One\r\nTwo"} {
		t.Run(strings.ReplaceAll(clipboard, "\r", "CR"), func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "| A | B |\n| --- | --- |\n| beta | value |\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedTableCells.At(2))
			if err := driver.SelectText(0, 4); err != nil {
				t.Fatal(err)
			}
			selection := state.table.input.Selection()
			if selection != (text.Range{Start: 0, End: 4}) {
				t.Fatalf("fixture selection: %+v", selection)
			}
			driver.SetClipboard(clipboard)
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != strings.Replace(source, "beta", "One<br>Two", 1) || state.mode != renderedMode ||
				state.table.input.String() != "One\nTwo" || state.table.input.Selection() != (text.Range{Start: 7, End: 7}) || state.message != "" {
				t.Fatalf("multiline cell paste changed source/selection/mode: %q, value=%q selection=%+v mode=%v message=%q",
					got, state.table.input.String(), state.table.input.Selection(), state.mode, state.message)
			}
		})
	}
}

func TestRenderedTablePlainPasteAndUndoRemainAvailable(t *testing.T) {
	state, driver := testDriver(t)
	const source = "| A | B |\n| --- | --- |\n| beta | value |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("safe")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "| safe | value |") || state.mode != renderedMode {
		t.Fatalf("plain paste failed: %q, mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("Undo did not restore original cell: %q", got)
	}
}
