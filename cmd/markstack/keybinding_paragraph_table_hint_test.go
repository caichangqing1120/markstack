package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
)

func TestParagraphTableMenuHintsFollowReboundAndDisabledShortcuts(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| beta | value |\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if !state.table.active {
		t.Fatal("fixture did not activate an editable table cell")
	}
	custom := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'g'}
	setShortcutForLabelTest(t, state, keybindings.TableRowAbove, custom)
	var err error
	state.preferences.Shortcuts, err = state.preferences.Shortcuts.Disable(keybindings.TableAlignCenter)
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		action markdownedit.TableAction
		want   string
	}{
		{markdownedit.RowAbove, state.preferences.Shortcuts.Label(keybindings.TableRowAbove)},
		{markdownedit.AlignCenter, ""},
		{markdownedit.RowBelow, state.preferences.Shortcuts.Label(keybindings.TableRowBelow)},
		{markdownedit.TableFormat, ""},
	} {
		found := false
		for _, item := range state.menuCtrl().paragraphMenuItems() {
			if item.option.ID != tableMenuItems.At(int(sample.action)) {
				continue
			}
			found = true
			if item.option.Shortcut != sample.want {
				t.Errorf("table menu action %v shortcut = %q, want %q", sample.action, item.option.Shortcut, sample.want)
			}
			break
		}
		if !found {
			t.Errorf("table menu action %v is missing", sample.action)
		}
	}
}
