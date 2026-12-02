package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedCrossBlockMultilinePasteAndUndoPreserveSource(test *testing.T) {
	state, driver, filename, original := renderedSourceCollisionFixture(test, "# 标题\n\n正文\n\n尾段\n", false, 1200)
	clickID(test, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		test.Fatal(err)
	}
	if !state.selection.active || !state.selection.editable {
		test.Fatal("cross-block selection was not editable")
	}
	driver.SetClipboard("新\n行")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		test.Fatal(err)
	}
	current := state.session.Current()
	if state.mode != renderedMode || current.Text() != "# 标题\r\n\r\n新\r\n行\r\n\r\n尾段\r\n" {
		test.Fatalf("paste %q", current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	expectRenderedCollisionSave(test, state, driver, filename, original)

}
