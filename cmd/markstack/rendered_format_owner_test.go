package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestRenderedFormatShortcutCannotUseHiddenSourceSelection(t *testing.T) {
	for _, source := range []string{"Body\n\nTail\n", " "} {
		t.Run(strings.ReplaceAll(source, "\n", "_"), func(t *testing.T) {
			state, driver := testDriver(t)
			current := state.session.Current()
			current.Replace(source)
			clickID(t, driver, editModeID)
			current.Editor.SetSelection(text.Range{Start: 0, End: min(4, current.Editor.RuneCount())})
			beforeSelection := current.Editor.Selection()
			beforeHistory := current.Editor.CanUndo()
			clickID(t, driver, renderedModeID)
			if state.rich.active || state.table.active || state.codeBlock.active || state.selection.active {
				t.Fatal("fixture unexpectedly has an active rendered editor")
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'b'); err != nil {
				t.Fatal(err)
			}
			if current.Text() != source || state.mode != renderedMode || current.Editor.Selection() != beforeSelection || current.Editor.CanUndo() != beforeHistory || !strings.Contains(state.message, "源码") {
				t.Fatalf("hidden source selection was formatted: source=%q mode=%v message=%q", current.Text(), state.mode, state.message)
			}
		})
	}
}
