package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/keybindings"
)

func TestNamedPaletteShortcutsRebuildAndSwitchOpenPanel(t *testing.T) {
	state, driver := testDriver(t)
	bindNamedAction(t, state, keybindings.PaletteFiles, gfx.KeyF2)
	bindNamedAction(t, state, keybindings.PaletteCommands, gfx.KeyF3)
	if err := driver.Key(gfx.KeyF2, 0); err != nil || state.palette.query == nil || !state.palette.files {
		t.Fatalf("F2 did not open quick files: %v", err)
	}
	if err := driver.Type("draft"); err != nil {
		t.Fatal(err)
	}
	first := state.palette.query
	if err := driver.Key(gfx.KeyF2, 0); err != nil || state.palette.query == first || state.palette.query.String() != "" || !state.palette.files {
		t.Fatalf("F2 did not rebuild the open file palette: %v, query=%q", err, state.palette.query.String())
	}
	if err := driver.Type("draft"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyF3, 0); err != nil || state.palette.query == nil || state.palette.query.String() != "" || state.palette.files {
		t.Fatalf("F3 did not switch to the command palette: %v", err)
	}
	if err := driver.Type("save"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyF2, 0); err != nil || state.palette.query == nil || state.palette.query.String() != "" || !state.palette.files {
		t.Fatalf("F2 did not switch back to quick files: %v", err)
	}
}

func TestNamedPaletteShortcutDoesNotReplacePendingIMEOrEscapeModal(t *testing.T) {
	state, driver := testDriver(t)
	bindNamedAction(t, state, keybindings.PaletteFiles, gfx.KeyF2)
	bindNamedAction(t, state, keybindings.PaletteCommands, gfx.KeyF3)
	if err := driver.Key(gfx.KeyF2, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	owner := state.palette.query
	if _, composing := owner.Composition(); !composing {
		t.Fatal("fixture did not retain pending palette composition")
	}
	if err := driver.Key(gfx.KeyF3, 0); err != nil || state.palette.query != owner || !state.palette.files {
		t.Fatalf("named shortcut replaced composing palette: %v", err)
	}
	if _, composing := owner.Composition(); !composing || driver.Snapshot().Focused != paletteInputID {
		t.Fatal("named shortcut lost IME focus or marked text")
	}

	state, driver = testDriver(t)
	bindNamedAction(t, state, keybindings.PaletteFiles, gfx.KeyF2)
	state.openSettingsSection(settingsGeneral)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyF2, 0); err != nil || !state.settingsOpen || state.palette.query != nil {
		t.Fatalf("named shortcut escaped settings modal: %v", err)
	}
}
