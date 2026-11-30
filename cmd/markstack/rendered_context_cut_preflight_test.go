package main

import (
	"testing"

	"github.com/vivaui/viva/text"
)

func TestRenderedContextCutDisablesLinkLabelThatCannotBeDeleted(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha [beta](https://example.com) tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	selection := state.rich.input.Selection()
	if selection != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("selected link label = %+v", selection)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID != renderedContextItems.At(renderedContextCut) {
			continue
		}
		if !hit.Disabled {
			t.Fatalf("Cut was enabled even though deleting the full link label is unsafe: block=%+v message=%q", state.rich.block, state.message)
		}
		return
	}
	t.Fatal("Cut is missing from the context menu")
}

func TestRenderedContextCutDoesNotCopyWhenLinkLabelCannotBeDeleted(t *testing.T) {
	for _, shortcut := range []bool{false, true} {
		name := "menu action"
		if shortcut {
			name = "menu-open shortcut"
		}
		t.Run(name, func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "Alpha [beta](https://example.com) tail\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			selection := state.rich.input.Selection()
			driver.SetClipboard("sentinel")
			if shortcut {
				if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
					t.Fatal(err)
				}
			} else if result := state.performRenderedContextAction(state.renderedContext, renderedContextCut); result.ClipboardText != "" {
				t.Fatalf("refused Cut returned clipboard text %q, message=%q, input=%q, block=%+v", result.ClipboardText, state.message, state.rich.input.String(), state.rich.block)
			}
			if got := state.session.Current().Text(); got != source || state.mode != renderedMode || state.rich.input.Selection() != selection || driver.Clipboard() != "sentinel" {
				t.Fatalf("refused Cut changed source, mode, selection or clipboard: %q, %v, %+v, %q, input=%q, message=%q", got, state.mode, state.rich.input.Selection(), driver.Clipboard(), state.rich.input.String(), state.message)
			}
		})
	}
}
