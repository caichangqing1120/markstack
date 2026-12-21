package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
)

func bindNamedAction(t *testing.T, state *model, action keybindings.Action, key gfx.Key) {
	t.Helper()
	bindings, err := state.preferences.Shortcuts.Bind(action, keymap.Chord{Key: key})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
}

func TestNamedShortcutCapturedInSettingsSavesAndReleasesOldKey(t *testing.T) {
	state, driver := testDriver(t)
	path := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.session.Current().Replace("after")
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutBinding(t, state, driver, keybindings.FileSave)
	if err := driver.Key(gfx.KeyF2, 0); err != nil {
		t.Fatal(err)
	}
	if !state.preferences.Shortcuts.Matches(keybindings.FileSave, keybindingsEvent(gfx.KeyEvent{Key: gfx.KeyF2})) {
		t.Fatal("F2 was not captured by settings")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.settingsOpen {
		t.Fatalf("settings did not close: %v", err)
	}
	if _, err := driver.ShortcutChord(keymap.Primary, 's'); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "before" {
		t.Fatalf("old Save key still wrote file: %q, %v", data, err)
	}
	if err := driver.Key(gfx.KeyF2, 0); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "after" {
		t.Fatalf("F2 did not save the active document: %q, %v", data, err)
	}
}

func TestNamedShortcutFormatsRenderedSelectionAndReleasesOldKey(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("plain\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.SetSelection(text.Range{Start: 0, End: 5})
	bindNamedAction(t, state, keybindings.FormatBold, gfx.KeyF3)
	if _, err := driver.ShortcutChord(keymap.Primary, 'b'); err != nil || state.session.Current().Text() != "plain\n" {
		t.Fatalf("old Bold key still formatted: %q, %v", state.session.Current().Text(), err)
	}
	if err := driver.Key(gfx.KeyF3, 0); err != nil || state.session.Current().Text() != "**plain**\n" {
		t.Fatalf("F3 did not format rendered text: %q, %v", state.session.Current().Text(), err)
	}
}

func TestNamedShortcutExitsCodeBlockAndReleasesOldKey(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("```go\nline\n```\n\nAfter\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	bindNamedAction(t, state, keybindings.CodeExit, gfx.KeyF4)
	if err := driver.Key(gfx.KeyEnter, keymap.Primary); err != nil || !state.codeBlock.active {
		t.Fatalf("old CodeExit key still exited: %v, active=%v", err, state.codeBlock.active)
	}
	if err := driver.Key(gfx.KeyF4, 0); err != nil || state.codeBlock.active {
		t.Fatalf("F4 did not exit code block: %v, active=%v", err, state.codeBlock.active)
	}
}

func TestNamedShortcutRespectsConfirmationAndComposition(t *testing.T) {
	state, driver := testDriver(t)
	bindNamedAction(t, state, keybindings.FileNew, gfx.KeyF5)
	state.session.Current().Replace("draft")
	clickID(t, driver, tabClose.At(0))
	if err := driver.Key(gfx.KeyF5, 0); err != nil || len(state.session.Tabs) != 1 || state.session.Pending() == nil {
		t.Fatalf("named shortcut escaped confirmation: %v, tabs=%d", err, len(state.session.Tabs))
	}

	state, driver = testDriver(t)
	bindNamedAction(t, state, keybindings.FileNew, gfx.KeyF5)
	clickID(t, driver, sourceID)
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Text()
	if err := driver.Key(gfx.KeyF5, 0); err != nil || len(state.session.Tabs) != 1 || state.session.Current().Text() != before || state.pendingCompositionFocus() != sourceID {
		t.Fatalf("named shortcut changed composing document: %v, tabs=%d, text=%q", err, len(state.session.Tabs), state.session.Current().Text())
	}

	state, driver = testDriver(t)
	bindNamedAction(t, state, keybindings.FileNew, gfx.KeyF5)
	if err := driver.Key(gfx.KeyF5, 0); err != nil || len(state.session.Tabs) != 2 {
		t.Fatalf("named shortcut ran more than once or was lost: %v, tabs=%d", err, len(state.session.Tabs))
	}
}
