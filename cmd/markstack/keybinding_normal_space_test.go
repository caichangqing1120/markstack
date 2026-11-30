package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
)

func TestCustomModifiedSpaceRunsWithoutMenu(t *testing.T) {
	if keymap.Primary != gfx.ModifierMeta {
		t.Skip("macOS Command+Shift+Space binding")
	}
	chord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: ' '}
	for _, shape := range []string{"named", "text"} {
		t.Run(shape, func(t *testing.T) {
			state, driver := testDriver(t)
			bindings, err := state.preferences.Shortcuts.Bind(keybindings.FileNew, chord)
			if err != nil {
				t.Fatal(err)
			}
			state.preferences.Shortcuts = bindings
			if shape == "named" {
				err = driver.Key(gfx.KeySpace, chord.Modifiers)
			} else {
				_, err = driver.ShortcutChord(chord.Modifiers, ' ')
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := len(state.session.Tabs); got != 2 {
				t.Fatalf("custom New Document shortcut did not run: tabs=%d", got)
			}
		})
	}
}

func TestShortcutCaptureIgnoresKeyRelease(t *testing.T) {
	for _, entry := range []struct {
		name string
		run  func(*model, gfx.KeyEvent) gfx.EventResult
	}{
		{"key", (*model).onSettingsKey},
		{"shortcut", (*model).onSettingsShortcut},
	} {
		for _, sample := range []struct {
			name  string
			event gfx.KeyEvent
		}{
			{"modified", gfx.KeyEvent{Release: true, Text: "k", Modifiers: keymap.Primary | gfx.ModifierAlt}},
			{"escape", gfx.KeyEvent{Release: true, Key: gfx.KeyEscape}},
		} {
			t.Run(entry.name+"/"+sample.name, func(t *testing.T) {
				state, _ := testDriver(t)
				state.settingsOpen = true
				state.settings.section = settingsShortcuts
				state.settings.capturing = keybindings.FileNew
				before := state.preferences.Shortcuts
				result := entry.run(state, sample.event)
				if !result.Handled || state.settings.capturing != keybindings.FileNew || state.preferences.Shortcuts != before {
					t.Fatalf("released key changed the active capture: handled=%v capture=%s", result.Handled, state.settings.capturing.ID())
				}
			})
		}
	}
}

func TestShortcutSettingsGroupsEachCategoryOnce(t *testing.T) {
	groups := shortcutGroups()
	seenCategories := make(map[string]bool)
	seenActions := make(map[keybindings.Action]bool)
	for _, group := range groups {
		if seenCategories[group.category] {
			t.Errorf("duplicate shortcut settings category %q", group.category)
		}
		seenCategories[group.category] = true
		for _, action := range group.actions {
			if seenActions[action] {
				t.Errorf("duplicate shortcut action %s", action.ID())
			}
			seenActions[action] = true
		}
	}
	if got, want := len(seenActions), len(keybindings.Actions()); got != want {
		t.Fatalf("shortcut settings show %d actions, want %d", got, want)
	}
}
