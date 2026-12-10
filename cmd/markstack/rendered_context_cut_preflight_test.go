package main

import (
	"testing"

	"fmt"
)

func TestRenderedContextLinkLabelCutIsEnabled(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha [beta](https://example.com) tail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedContextItems.At(renderedContextCut) {
			if hit.Disabled {
				t.Fatal("command-backed link Cut is disabled")
			}
			return
		}
	}
	t.Fatal("Cut is missing")
}

func TestRenderedContextLinkLabelCutIsAtomic(t *testing.T) {
	for _, shortcut := range []bool{false, true} {
		t.Run(fmt.Sprint(shortcut), func(t *testing.T) {
			state, driver, filename, original := renderedSourceCollisionFixture(t, "Alpha [beta](https://example.com) tail\n", false, 1200)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			if shortcut {
				if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
					t.Fatal(err)
				}
				if driver.Clipboard() != "beta" {
					t.Fatal("shortcut lost clipboard")
				}
			} else {
				r := performRenderedContextAction(state, state.renderedContext, renderedContextCut)
				if r.ClipboardText != "beta" {
					t.Fatal("menu Cut lost clipboard")
				}
				state.closeRenderedContextMenu()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
			}
			if state.session.Current().Text() != "Alpha  tail\r\n" {
				t.Fatalf("link markers leaked: %q", state.session.Current().Text())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			expectRenderedCollisionSave(t, state, driver, filename, original)
		})
	}
}
