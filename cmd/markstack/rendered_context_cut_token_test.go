package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedContextCutWholeBoldTokenKeepsSurroundingSource(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha **beta** and [linked](https://example.com) tail\n"
	const want = "Alpha  and [linked](https://example.com) tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedContextItems.At(renderedContextCut) {
			found = true
			if hit.Disabled {
				t.Fatal("Cut is disabled for a whole simple bold token")
			}
			break
		}
	}
	if !found {
		t.Fatal("Cut is missing from the context menu")
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCut))
	if got := state.session.Current().Text(); got != want || driver.Clipboard() != "beta" || state.mode != renderedMode {
		t.Fatalf("Cut = %q, clipboard=%q, mode=%v", got, driver.Clipboard(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("undo = %q, %v", state.session.Current().Text(), err)
	}
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil || state.session.Current().Text() != want || driver.Clipboard() != "beta" {
		t.Fatalf("keyboard Cut = %q, clipboard=%q, err=%v", state.session.Current().Text(), driver.Clipboard(), err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("keyboard Cut undo = %q, %v", state.session.Current().Text(), err)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil || state.session.Current().Text() != want {
		t.Fatalf("keyboard Cut redo = %q, %v", state.session.Current().Text(), err)
	}
}
