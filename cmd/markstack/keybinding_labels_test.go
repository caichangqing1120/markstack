package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
)

func setShortcutForLabelTest(t *testing.T, state *model, action keybindings.Action, chord keymap.Chord) {
	t.Helper()
	next, err := state.preferences.Shortcuts.Bind(action, chord)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = next
	state.invalidator.Invalidate()
}

func TestShortcutLabelsFollowOverridesAcrossSurfaces(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.HideFormatBar = false
	setShortcutForLabelTest(t, state, keybindings.FileSave, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'j'})
	setShortcutForLabelTest(t, state, keybindings.FormatBold, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'})
	setShortcutForLabelTest(t, state, keybindings.FontIncrease, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: '9'})
	setShortcutForLabelTest(t, state, keybindings.WritingFocus, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: '8'})
	setShortcutForLabelTest(t, state, keybindings.ViewSource, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: '7'})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	fileLabel := state.preferences.Shortcuts.Label(keybindings.FileSave)
	boldLabel := state.preferences.Shortcuts.Label(keybindings.FormatBold)
	fontLabel := state.preferences.Shortcuts.Label(keybindings.FontIncrease)
	if fileLabel == "" || boldLabel == "" || fontLabel == "" {
		t.Fatal("custom labels missing")
	}
	if got := m12Hit(t, driver, formatBoldID).Hint; !strings.Contains(got, boldLabel) {
		t.Fatalf("format tooltip %q lacks %q", got, boldLabel)
	}
	clickID(t, driver, appearancePopoverID)
	if got := m12Hit(t, driver, topFontIncreaseID).Hint; !strings.Contains(got, fontLabel) {
		t.Fatalf("font tooltip %q lacks %q", got, fontLabel)
	}
	clickID(t, driver, appearanceBackdropID)
	commands := state.paletteCtrl().commands()
	for _, sample := range []struct {
		name, want string
	}{{"Save", fileLabel}, {"Toggle Focus Mode", state.preferences.Shortcuts.Label(keybindings.WritingFocus)}, {"View: Source", state.preferences.Shortcuts.Label(keybindings.ViewSource)}} {
		found := false
		for _, entry := range commands {
			if entry.en == sample.name {
				found = true
				if entry.shortcut != sample.want {
					t.Errorf("palette %q shortcut = %q, want %q", sample.name, entry.shortcut, sample.want)
				}
			}
		}
		if !found {
			t.Fatalf("palette entry %q missing", sample.name)
		}
	}
	if got := state.menuCtrl().inlineFormatMenuItems()[0].option.Shortcut; got != boldLabel {
		t.Errorf("format menu bold = %q, want %q", got, boldLabel)
	}
	if got := state.menuCtrl().viewMenuOptions()[2].option.Shortcut; got != state.preferences.Shortcuts.Label(keybindings.ViewSource) {
		t.Errorf("view menu source = %q", got)
	}
	focusShortcut := ""
	for _, entry := range state.menuCtrl().viewMenuOptions() {
		if entry.option.ID == viewMenuItems.At(8) {
			focusShortcut = entry.option.Shortcut
			break
		}
	}
	if focusShortcut != state.preferences.Shortcuts.Label(keybindings.WritingFocus) {
		t.Errorf("view menu focus = %q, want %q", focusShortcut, state.preferences.Shortcuts.Label(keybindings.WritingFocus))
	}
	clickID(t, driver, fileMenuID)
	if !hasText(driver, fileLabel) {
		t.Fatalf("file menu lacks save shortcut %q", fileLabel)
	}
}

func TestDisabledShortcutsDisappearWithoutHidingActions(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.HideFormatBar = false
	for _, action := range []keybindings.Action{keybindings.FileSave, keybindings.FormatBold, keybindings.FontIncrease, keybindings.WritingFocus, keybindings.ViewSource} {
		var err error
		state.preferences.Shortcuts, err = state.preferences.Shortcuts.Disable(action)
		if err != nil {
			t.Fatal(err)
		}
		if got := state.preferences.Shortcuts.Label(action); got != "" {
			t.Fatalf("disabled action %s retains label %q", action.ID(), got)
		}
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := m12Hit(t, driver, formatBoldID).Hint; !strings.Contains(got, state.local("加粗", "Bold")) || strings.Contains(got, " · ") {
		t.Errorf("disabled shortcut left stale tooltip %q", got)
	}
	clickID(t, driver, appearancePopoverID)
	if got := m12Hit(t, driver, topFontIncreaseID).Hint; !strings.Contains(got, state.local("增大字号", "Increase font size")) || strings.Contains(got, " · ") {
		t.Errorf("disabled shortcut left stale tooltip %q", got)
	}
	clickID(t, driver, appearanceBackdropID)
	if got := state.menuCtrl().inlineFormatMenuItems()[0].option.Shortcut; got != "" {
		t.Errorf("disabled bold menu shortcut = %q", got)
	}
	if got := state.menuCtrl().viewMenuOptions()[2].option.Shortcut; got != "" {
		t.Errorf("disabled source view shortcut = %q", got)
	}
	for _, entry := range state.paletteCtrl().commands() {
		if entry.en == "Save" && entry.shortcut != "" {
			t.Errorf("disabled save palette shortcut = %q", entry.shortcut)
		}
	}
	clickID(t, driver, fileMenuID)
	if !m3HasHit(driver, saveID) {
		t.Fatal("disabled save shortcut hid the save menu action")
	}
	if upgradeExactLabel(driver, shortcutLabel("S")) {
		t.Fatal("disabled save shortcut remains visible")
	}
}

func TestFormatCommandActionIncludesSaveAndExcludesNativeHistory(t *testing.T) {
	for _, sample := range []struct {
		command formatCommand
		want    keybindings.Action
	}{{cmdBold, keybindings.FormatBold}, {cmdHeading3, keybindings.FormatHeading3}, {cmdCodeBlock, keybindings.FormatCodeBlock}, {cmdSave, keybindings.FileSave}, {cmdUndo, keybindings.None}, {cmdRedo, keybindings.None}, {cmdTable, keybindings.FormatTable}} {
		if got := formatCommandAction(sample.command); got != sample.want {
			t.Errorf("format command %v maps to %s, want %s", sample.command, got.ID(), sample.want.ID())
		}
	}
	if command, ok := formatCommandForAction(keybindings.FormatTable); !ok || command != cmdTable {
		t.Fatalf("insert table action maps back to %v, %v", command, ok)
	}
}

func TestSelectionClearHintFollowsBindingAndNativeHistoryStaysFixed(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.HideFormatBar = false
	state.session.Current().Replace("Body")
	clickID(t, driver, sourceID)
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	setShortcutForLabelTest(t, state, keybindings.FormatClear, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'j'})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got, want := m12Hit(t, driver, selectionFormatButtons.At(7)).Hint, state.preferences.Shortcuts.Label(keybindings.FormatClear); !strings.Contains(got, want) {
		t.Fatalf("clear selection tooltip %q lacks %q", got, want)
	}
	if got := m12Hit(t, driver, formatUndoID).Hint; !strings.Contains(got, shortcutLabel("Z")) {
		t.Fatalf("native undo tooltip changed: %q", got)
	}
	var err error
	state.preferences.Shortcuts, err = state.preferences.Shortcuts.Disable(keybindings.FormatClear)
	if err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := m12Hit(t, driver, selectionFormatButtons.At(7)).Hint; got != state.local("清除格式", "Clear formatting") {
		t.Fatalf("disabled clear selection tooltip retained shortcut: %q", got)
	}
}
