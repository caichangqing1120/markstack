package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedCrossBlockMultilinePasteRefusesWithoutSourceChange(test *testing.T) {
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
	if state.mode != renderedMode || current.Text() != string(original[3:]) || current.Dirty() || !state.selection.active || !strings.Contains(state.message, "源码模式") {
		test.Fatalf("unsafe paste changed source or mode: mode=%v source=%q dirty=%v message=%q", state.mode, current.Text(), current.Dirty(), state.message)
	}
	expectRenderedCollisionSave(test, state, driver, filename, original)
}
