package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
)

func TestCustomFileShortcutReplacesDefault(t *testing.T) {
	state, driver := testDriver(t)
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.FileNew, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'n'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	if _, err := driver.ShortcutChord(keymap.Primary, 'n'); err != nil {
		t.Fatal(err)
	}
	if len(state.session.Tabs) != 1 {
		t.Fatal("old new-document shortcut still ran after remapping")
	}
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'n'); err != nil {
		t.Fatal(err)
	}
	if len(state.session.Tabs) != 2 {
		t.Fatal("custom new-document shortcut did not run")
	}
}

func TestCustomFormatShortcutReplacesDefaultInRenderedMode(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("plain\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.SetSelection(text.Range{Start: 0, End: 5})
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.FormatBold, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	if _, err := driver.ShortcutChord(keymap.Primary, 'b'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "plain\n" || state.mode != renderedMode {
		t.Fatal("old bold shortcut still formatted after remapping")
	}
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'k'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "**plain**\n" || state.mode != renderedMode {
		t.Fatalf("custom bold shortcut failed: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
}

func TestUnboundShortcutDoesNotDismissFileMenu(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, fileMenuID)
	if !state.chrome.fileMenuOpen {
		t.Fatal("file menu was not opened")
	}
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'z'); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.fileMenuOpen {
		t.Fatal("unbound shortcut dismissed the file menu")
	}
}

func TestCustomViewShortcutReplacesDefault(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, renderedModeID)
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.ViewRead, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'r'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, '3'); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode {
		t.Fatal("old read-view shortcut still ran")
	}
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'r'); err != nil {
		t.Fatal(err)
	}
	if state.mode != readMode {
		t.Fatal("custom read-view shortcut did not run")
	}
}

func TestRenderedViewCanReceiveCustomShortcut(t *testing.T) {
	state, driver := testDriver(t)
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.ViewRendered, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: '4'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, '4'); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode {
		t.Fatalf("custom rendered-view shortcut did not switch views: %v", state.mode)
	}
}

func TestRenderedViewBindingAppearsInMenuAndPalette(t *testing.T) {
	state := newModel()
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.ViewRendered, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: '4'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	want := state.preferences.Shortcuts.Label(keybindings.ViewRendered)
	if got := state.menuCtrl().viewMenuOptions()[0].option.Shortcut; got != want {
		t.Fatalf("rendered view menu shortcut=%q want %q", got, want)
	}
	for _, entry := range state.paletteCtrl().commands() {
		if entry.zh == "视图：排版" {
			if entry.shortcut != want {
				t.Fatalf("rendered view palette shortcut=%q want %q", entry.shortcut, want)
			}
			return
		}
	}
	t.Fatal("rendered view command missing from palette")
}

func TestCustomTableShortcutReplacesDefault(t *testing.T) {
	state, driver := testDriver(t)
	const source = "| Name | State |\n| --- | --- |\n| One | Open |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.TableRowBelow, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'j'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierShift, 'j'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source {
		t.Fatal("old table shortcut still inserted a row")
	}
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'j'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() == source || state.mode != renderedMode {
		t.Fatalf("custom table shortcut failed: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
}

func TestCustomTabNavigationShortcutReplacesDefault(t *testing.T) {
	state, driver := testDriver(t)
	state.session.NewDocument()
	state.session.Active = 0
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.TabNext, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'g'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	if err := driver.Key(gfx.KeyTab, gfx.ModifierControl); err != nil {
		t.Fatal(err)
	}
	if state.session.Active != 0 {
		t.Fatal("old tab navigation chord still ran")
	}
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'g'); err != nil {
		t.Fatal(err)
	}
	if state.session.Active != 1 {
		t.Fatal("custom tab navigation chord did not run")
	}
}

func TestCustomCodeExitShortcutReplacesDefault(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("```go\nline\n```\n\nAfter\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.codeBlock.active {
		t.Fatal("fenced code editor did not open")
	}
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.CodeExit, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'e'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	if err := driver.Key(gfx.KeyEnter, keymap.Primary); err != nil {
		t.Fatal(err)
	}
	if !state.codeBlock.active {
		t.Fatal("old code-exit shortcut still ran")
	}
	if _, err := driver.ShortcutChord(keymap.Primary|gfx.ModifierAlt, 'e'); err != nil {
		t.Fatal(err)
	}
	if state.codeBlock.active || state.mode != renderedMode {
		t.Fatalf("custom code-exit shortcut failed: mode=%v active=%v", state.mode, state.codeBlock.active)
	}
}

func TestTableActionHintTracksCustomAndDisabledShortcut(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| Name | State |\n| --- | --- |\n| One | Open |\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.TableRowBelow, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'j'})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var hint string
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == tableActions.At(int(markdownedit.RowBelow)) {
			hint = hit.Hint
		}
	}
	if !strings.Contains(hint, state.preferences.Shortcuts.Label(keybindings.TableRowBelow)) || strings.Contains(hint, "Shift") {
		t.Fatalf("table action hint did not follow custom shortcut: %q", hint)
	}
	bindings, err = bindings.Disable(keybindings.TableRowBelow)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == tableActions.At(int(markdownedit.RowBelow)) && strings.Contains(hit.Hint, "(") {
			t.Fatalf("disabled shortcut remained in table action hint: %q", hit.Hint)
		}
	}
}
