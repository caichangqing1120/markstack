package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
)

func TestCustomModifiedArrowRunsWhileTopMenuIsOpen(t *testing.T) {
	for _, binding := range []struct {
		name  string
		chord keymap.Chord
	}{
		{name: "modified-arrow", chord: keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Key: gfx.KeyDown}},
		{name: "function-key", chord: keymap.Chord{Key: gfx.KeyF2}},
	} {
		for _, menu := range []struct {
			name string
			id   gfx.ID
		}{
			{name: "file", id: fileMenuID},
			{name: "format", id: formatHeadingTriggerID},
		} {
			t.Run(binding.name+"/"+menu.name, func(t *testing.T) {
				state, driver := testDriver(t)
				state.preferences.HideFormatBar = false
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				bindings, err := state.preferences.Shortcuts.Bind(keybindings.FileNew, binding.chord)
				if err != nil {
					t.Fatal(err)
				}
				state.preferences.Shortcuts = bindings
				clickID(t, driver, menu.id)
				if err := driver.Key(binding.chord.Key, binding.chord.Modifiers); err != nil {
					t.Fatal(err)
				}
				if got := len(state.session.Tabs); got != 2 {
					t.Fatalf("custom New Document shortcut did not run in %s menu: tabs=%d focus=%v", menu.name, got, driver.Snapshot().Focused)
				}
			})
		}
	}
}

func TestTopMenuCapturesKeyboardOnlyWhileOpen(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.HideFormatBar = false
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	capture := newConfig(state).CaptureMenuKeys
	if capture == nil || capture() {
		t.Fatalf("top-menu capture must start disabled: callback=%v", capture != nil)
	}
	for _, menu := range []gfx.ID{fileMenuID, topExportMenuID, formatHeadingTriggerID} {
		clickID(t, driver, menu)
		if !capture() {
			t.Fatalf("open top menu %v did not capture keyboard", menu)
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		if capture() {
			t.Fatalf("closing top menu %v left keyboard capture active", menu)
		}
	}
}

func TestCustomModifiedSpaceRunsFromTopMenus(t *testing.T) {
	if keymap.Primary != gfx.ModifierMeta {
		t.Skip("macOS Command+Shift+Space binding")
	}
	chord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: ' '}
	for _, menu := range []struct {
		name string
		id   gfx.ID
	}{
		{name: "file", id: fileMenuID},
		{name: "format", id: formatHeadingTriggerID},
	} {
		for _, shape := range []string{"named", "text"} {
			t.Run(menu.name+"/"+shape, func(t *testing.T) {
				state, driver := testDriver(t)
				state.preferences.HideFormatBar = false
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				bindings, err := state.preferences.Shortcuts.Bind(keybindings.FileNew, chord)
				if err != nil {
					t.Fatal(err)
				}
				state.preferences.Shortcuts = bindings
				clickID(t, driver, menu.id)
				if shape == "named" {
					err = driver.Key(gfx.KeySpace, chord.Modifiers)
				} else {
					_, err = driver.ShortcutChord(chord.Modifiers, ' ')
				}
				if err != nil {
					t.Fatal(err)
				}
				if got := len(state.session.Tabs); got != 2 {
					t.Fatalf("modified Space %s event did not run in %s menu: tabs=%d", shape, menu.name, got)
				}
			})
		}
	}
}
