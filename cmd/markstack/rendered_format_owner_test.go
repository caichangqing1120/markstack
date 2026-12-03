package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestRenderedFormatShortcutRestoresProvenNativeTarget(t *testing.T) {
	for _, source := range []string{"Body\n\nTail\n", " "} {
		t.Run(strings.ReplaceAll(source, "\n", "_"), func(t *testing.T) {
			state, driver := testDriver(t)
			current := state.session.Current()
			current.Replace(source)
			clickID(t, driver, editModeID)
			current.Editor.SetSelection(text.Range{Start: 0, End: min(4, current.Editor.RuneCount())})

			clickID(t, driver, renderedModeID)
			if state.rich.active || state.table.active || state.codeBlock.active || state.selection.active {
				t.Fatal("fixture unexpectedly has an active rendered editor")
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'b'); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode {
				t.Fatal("format shortcut switched modes")
			}
			if source == "Body\n\nTail\n" {
				if current.Text() != "**Body**\n\nTail\n" {
					t.Fatalf("native text selection was not formatted: %q", current.Text())
				}
				if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || current.Text() != source {
					t.Fatal("native-target format did not undo")
				}
			} else if current.Text() != source {
				t.Fatal("whitespace-only source was rewritten")
			}

		})
	}
}
