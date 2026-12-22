package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
)

func TestRenderedTableContextShiftArrowBindingDoesNotBecomeMenuNavigation(t *testing.T) {
	state, driver := keyboardAuditFixture(t)
	chord := keymap.Chord{Modifiers: gfx.ModifierShift, Key: gfx.KeyDown}
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.TableRowBelow, chord)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	openTableContext(t, driver)
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if label := tableActionShortcut(&state.preferences.Shortcuts, markdownedit.RowBelow); label == "" {
		t.Fatal("table submenu did not advertise the custom Shift+Down binding")
	}
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "| A | B |\n| --- | --- |\n| beta | value |\n|   |   |\n" || state.mode != renderedMode {
		t.Fatalf("Shift+Down navigated menu instead of executing displayed binding: source=%q mode=%v focus=%v", got, state.mode, driver.Snapshot().Focused)
	}
}
