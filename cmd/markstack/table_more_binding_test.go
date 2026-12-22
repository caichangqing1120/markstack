package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
)

const tableMoreBindingSource = "| A | B |\n| --- | --- |\n| one | two |\n"

func tableMoreBindingFixture(t *testing.T) (*model, *app.Driver) {
	t.Helper()
	state, driver := testDriver(t)
	state.session.Current().Replace(tableMoreBindingSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	return state, driver
}

func TestTableMoreShortcutRebindsAndDisablesWithoutChangingTable(t *testing.T) {
	state, driver := tableMoreBindingFixture(t)
	defaultHint := tableControlHit(t, driver.Snapshot().Hits, tableMoreID).Hint
	if !strings.Contains(defaultHint, state.preferences.Shortcuts.Label(keybindings.TableMore)) {
		t.Fatalf("more button lacks its default binding: %q", defaultHint)
	}
	custom := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'g'}
	bound, err := state.preferences.Shortcuts.Bind(keybindings.TableMore, custom)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bound
	if err := driver.Key(gfx.KeyDown, gfx.ModifierAlt); err != nil || state.table.moreOpen {
		t.Fatalf("old Alt+Down still opens table menu: %v", err)
	}
	if _, err := driver.ShortcutChord(custom.Modifiers, rune(custom.Char)); err != nil || !state.table.moreOpen || state.session.Current().Text() != tableMoreBindingSource {
		t.Fatalf("custom printable chord did not open table menu: %v, source=%q", err, state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.table.moreOpen {
		t.Fatalf("Escape did not close the table menu: %v", err)
	}
	disabled, err := bound.Disable(keybindings.TableMore)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = disabled
	if err := driver.Key(gfx.KeyDown, gfx.ModifierAlt); err != nil || state.table.moreOpen {
		t.Fatalf("disabled Alt+Down opened table menu: %v", err)
	}
	if _, err := driver.ShortcutChord(custom.Modifiers, rune(custom.Char)); err != nil || state.table.moreOpen {
		t.Fatalf("disabled custom chord opened table menu: %v", err)
	}
}

func TestTableMoreShortcutCanBeCapturedInSettingsAndRespectsIME(t *testing.T) {
	state, driver := testDriver(t)
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutBinding(t, state, driver, keybindings.TableMore)
	if err := driver.Key(gfx.KeyF2, 0); err != nil || !state.preferences.Shortcuts.Matches(keybindings.TableMore, keybindingsEvent(gfx.KeyEvent{Key: gfx.KeyF2})) {
		t.Fatalf("settings did not capture Table More: %v", err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.settingsOpen {
		t.Fatalf("settings did not close: %v", err)
	}
	state.session.Current().Replace(tableMoreBindingSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyF2, 0); err != nil || state.table.moreOpen || !state.table.tableComposing() || state.session.Current().Text() != tableMoreBindingSource {
		t.Fatalf("shortcut displaced table IME: %v, source=%q", err, state.session.Current().Text())
	}
	if err := driver.Compose(""); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyF2, 0); err != nil || !state.table.moreOpen {
		t.Fatalf("captured F2 did not open table menu: %v", err)
	}
}
