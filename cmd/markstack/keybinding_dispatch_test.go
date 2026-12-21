package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
)

func TestSettingsCapturesShortcutThroughKeyboard(t *testing.T) {
	state, driver := testDriver(t)
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutBinding(t, state, driver, keybindings.FormatBold)
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'k'); err != nil {
		t.Fatal(err)
	}
	if !state.preferences.Shortcuts.Matches(keybindings.FormatBold, keybindingsEvent(gfx.KeyEvent{Modifiers: keymap.Primary | gfx.ModifierAlt, Text: "k"})) {
		t.Fatal("settings did not capture the real keyboard shortcut")
	}
	clickShortcutBinding(t, state, driver, keybindings.FormatBold)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.settingsOpen || state.settings.capturing != keybindings.None {
		t.Fatal("Escape should cancel recording without closing settings")
	}
}
