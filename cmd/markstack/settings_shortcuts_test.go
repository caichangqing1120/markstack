package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
	"markstack/internal/session"
)

func TestSettingsExposesShortcutsSection(t *testing.T) {
	state, driver := testDriver(t)
	state.openSettingsSection(settingsGeneral)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "快捷键") && !hasText(driver, "Keyboard Shortcuts") {
		t.Fatal("settings does not expose a keyboard shortcuts section")
	}
}

func TestSettingsShortcutsListsEveryCategoryAndScrolls(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsGeneral)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, settingsShortcutsID)
	if !hasText(driver, "快速打开文件") && !hasText(driver, "Quick Open File") {
		t.Fatal("first shortcut category is missing")
	}
	if state.settings.scrollbar.MaxOffsetY <= 0 {
		t.Fatal("shortcut list does not scroll")
	}
	state.settings.scroll = state.settings.scrollbar.MaxOffsetY
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "退出代码块") && !hasText(driver, "Exit Code Block") {
		t.Fatal("last shortcut category is missing at the bottom")
	}
}

func clickShortcutControl(t *testing.T, state *model, driver *app.Driver, button gfx.ID) {
	t.Helper()
	for attempt := 0; attempt < 30; attempt++ {
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == button {
				clickID(t, driver, button)
				return
			}
		}
		state.settings.scrollTo(state.settings.scroll + 320)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("shortcut control %v was not reachable through scrolling", button)
}

func clickShortcutBinding(t *testing.T, state *model, driver *app.Driver, action keybindings.Action) {
	t.Helper()
	clickShortcutControl(t, state, driver, shortcutBindingButtons.At(int(action)))
}

func TestSettingsShortcutCapturePersistsAndRejectsConflicts(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutBinding(t, state, driver, keybindings.FormatBold)
	custom := gfx.KeyEvent{Modifiers: keymap.Primary | gfx.ModifierAlt, Text: "k"}
	if result := state.onSettingsShortcut(custom); !result.Handled {
		t.Fatal("shortcut capture was not handled")
	}
	if !state.preferences.Shortcuts.Matches(keybindings.FormatBold, keybindingsEvent(custom)) || state.preferences.Shortcuts.Matches(keybindings.FormatBold, keybindingsEvent(gfx.KeyEvent{Modifiers: keymap.Primary, Text: "b"})) {
		t.Fatal("captured shortcut did not replace its default")
	}
	loaded, err := store.Load()
	if err != nil || loaded.Shortcuts != state.preferences.Shortcuts {
		t.Fatalf("shortcut was not persisted: %+v, %v", loaded.Shortcuts, err)
	}
	clickShortcutBinding(t, state, driver, keybindings.FormatBold)
	before := state.preferences
	state.onSettingsShortcut(gfx.KeyEvent{Modifiers: keymap.Primary, Text: "i"})
	if state.preferences != before || !strings.Contains(state.settings.feedback, "斜体") && !strings.Contains(state.settings.feedback, "Italic") {
		t.Fatalf("conflict should name owner without replacing settings: %q", state.settings.feedback)
	}
	state.onSettingsShortcut(gfx.KeyEvent{Modifiers: keymap.Primary, Text: "c"})
	if state.preferences != before || state.settings.feedback == "" {
		t.Fatal("native text shortcut changed the binding")
	}
}

func TestSettingsCapturesTwoBareFunctionKeysAcrossSaves(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutBinding(t, state, driver, keybindings.PaletteFiles)
	if err := driver.Key(gfx.KeyF2, 0); err != nil {
		t.Fatal(err)
	}
	if state.settingsError != "" || !state.preferences.Shortcuts.Matches(keybindings.PaletteFiles, keybindingsEvent(gfx.KeyEvent{Key: gfx.KeyF2})) {
		t.Fatalf("first function key did not save: settingsError=%q", state.settingsError)
	}
	clickShortcutBinding(t, state, driver, keybindings.PaletteCommands)
	if err := driver.Key(gfx.KeyF3, 0); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded != state.preferences || state.settingsError != "" ||
		!loaded.Shortcuts.Matches(keybindings.PaletteFiles, keybindingsEvent(gfx.KeyEvent{Key: gfx.KeyF2})) ||
		!loaded.Shortcuts.Matches(keybindings.PaletteCommands, keybindingsEvent(gfx.KeyEvent{Key: gfx.KeyF3})) {
		t.Fatalf("function key settings did not persist after second capture: %+v, %v, settingsError=%q", loaded.Shortcuts, err, state.settingsError)
	}
}

func TestSettingsShortcutResetOneAndAllPreservesOtherPreferences(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	first, err := state.preferences.Shortcuts.Bind(keybindings.FormatBold, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'})
	if err != nil {
		t.Fatal(err)
	}
	second, err := first.Bind(keybindings.FormatItalic, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'j'})
	if err != nil {
		t.Fatal(err)
	}
	changed := state.preferences
	changed.Dark, changed.Shortcuts = true, second
	state.changeSettings(changed)
	if state.settingsError != "" {
		t.Fatal(state.settingsError)
	}
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutBinding(t, state, driver, keybindings.FormatBold)
	clickShortcutControl(t, state, driver, shortcutResetButtons.At(int(keybindings.FormatBold)))
	if state.preferences.Shortcuts != second.Reset(keybindings.FormatBold) || !state.preferences.Dark || state.settings.capturing != keybindings.None {
		t.Fatal("reset one changed another shortcut or appearance")
	}
	state.settings.scroll = state.settings.scrollbar.MaxOffsetY
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, resetShortcutsID)
	if !state.settings.shortcutsResetAll || state.preferences.Shortcuts.IsZero() {
		t.Fatal("reset all did not require confirmation")
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == settingsWritingID && !hit.Disabled {
			t.Fatal("reset confirmation allowed switching settings pages")
		}
	}
	clickID(t, driver, cancelResetShortcutsID)
	if state.preferences.Shortcuts.IsZero() {
		t.Fatal("cancel reset all lost the existing binding")
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, resetShortcutsID)
	clickID(t, driver, confirmResetShortcutsID)
	loaded, err := store.Load()
	if err != nil || !state.preferences.Shortcuts.IsZero() || !loaded.Shortcuts.IsZero() || !state.preferences.Dark || !loaded.Dark {
		t.Fatalf("reset all changed unrelated preferences or did not persist: %+v, %v", loaded, err)
	}
}

func TestSettingsShortcutResetNamesReclaimedDefaultConflictWithoutChangingFile(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	freed, err := state.preferences.Shortcuts.Bind(keybindings.FormatBold, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'})
	if err != nil {
		t.Fatal(err)
	}
	occupied, err := freed.Bind(keybindings.FormatItalic, keymap.Chord{Modifiers: keymap.Primary, Char: 'b'})
	if err != nil {
		t.Fatal(err)
	}
	next := state.preferences
	next.Shortcuts = occupied
	state.changeSettings(next)
	if state.settingsError != "" {
		t.Fatal(state.settingsError)
	}
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutControl(t, state, driver, shortcutResetButtons.At(int(keybindings.FormatBold)))
	if state.preferences.Shortcuts != occupied || state.settingsError != "" ||
		!strings.Contains(state.settings.feedback, state.local("斜体", "Italic")) {
		t.Fatalf("reset did not identify the conflicting command: feedback=%q settingsError=%q", state.settings.feedback, state.settingsError)
	}
	if !hasText(driver, state.settings.feedback) {
		t.Fatalf("reset conflict is not visible in settings: %q", state.settings.feedback)
	}
	after, err := os.ReadFile(store.Path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("conflicting reset changed the persisted settings: %v, %q", err, after)
	}
}

func TestSettingsShortcutCaptureWriteFailureKeepsBindings(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	state.changeSettings(state.preferences)
	if state.settingsError != "" {
		t.Fatal(state.settingsError)
	}
	const corrupt = "{broken settings"
	if err := os.WriteFile(store.Path, []byte(corrupt), 0600); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutBinding(t, state, driver, keybindings.FormatBold)
	before := state.preferences
	state.onSettingsShortcut(gfx.KeyEvent{Modifiers: keymap.Primary | gfx.ModifierAlt, Text: "k"})
	stored, err := os.ReadFile(store.Path)
	if err != nil || string(stored) != corrupt || state.preferences != before || state.settingsError == "" || state.settings.capturing != keybindings.FormatBold {
		t.Fatalf("failed save changed binding, bytes or capture state: %q, %+v, %q, %v", stored, state.preferences, state.settingsError, err)
	}
}

func TestSettingsShortcutsEveryActionReachableAtMinimumSize(t *testing.T) {
	for _, language := range []string{"zh-CN", "en"} {
		t.Run(language, func(t *testing.T) {
			state, driver := testDriver(t)
			state.preferences.Language = language
			if err := driver.Resize(740, 500); err != nil {
				t.Fatal(err)
			}
			state.openSettingsSection(settingsShortcuts)
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			seen := make(map[keybindings.Action]bool)
			for attempt := 0; attempt < 30; attempt++ {
				frame := driver.Snapshot()
				for _, problem := range headless.CheckLayout(frame) {
					if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
						t.Fatalf("shortcut layout at offset %v: %+v", state.settings.scroll, problem)
					}
				}
				for _, action := range keybindings.Actions() {
					for _, hit := range frame.Hits {
						if hit.ID == shortcutBindingButtons.At(int(action)) {
							zh, en, _ := action.Labels()
							label := en
							if language == "zh-CN" {
								label = zh
							}
							if !strings.Contains(hit.Label, label) {
								t.Errorf("shortcut control %s does not name the action: %q", action.ID(), hit.Label)
							}
							seen[action] = true
						}
					}
				}
				if state.settings.scroll == state.settings.scrollbar.MaxOffsetY {
					break
				}
				state.settings.scrollTo(state.settings.scroll + 320)
				state.invalidator.Invalidate()
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
			}
			for _, action := range keybindings.Actions() {
				if !seen[action] {
					t.Errorf("action %s is not reachable", action.ID())
				}
			}
		})
	}
}

func TestSettingsShortcutCaptureEscapeAndNativeComposition(t *testing.T) {
	state, driver := testDriver(t)
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutBinding(t, state, driver, keybindings.FormatBold)
	if result := state.onSettingsKey(gfx.KeyEvent{Key: gfx.KeyEscape}); !result.Handled || state.settings.capturing != keybindings.None || !state.settingsOpen {
		t.Fatal("Escape did not cancel only the shortcut capture")
	}
	clickShortcutBinding(t, state, driver, keybindings.FormatBold)
	before := state.preferences
	state.onSettingsKey(gfx.KeyEvent{Key: gfx.KeyTab})
	if state.preferences != before || state.settings.capturing != keybindings.FormatBold {
		t.Fatal("plain Tab changed a shortcut or dismissed capture")
	}
	state.session.Current().Editor.SetMarkedText("ni", state.session.Current().Editor.Selection())
	if state.pendingCompositionFocus() == (gfx.ID{}) {
		t.Fatal("fixture did not start native composition")
	}
	state.onSettingsShortcut(gfx.KeyEvent{Modifiers: keymap.Primary | gfx.ModifierAlt, Text: "k"})
	if state.preferences != before || state.settings.capturing != keybindings.FormatBold || state.pendingCompositionFocus() == (gfx.ID{}) {
		t.Fatal("shortcut capture changed settings or discarded pending composition")
	}
	state.session.Current().Editor.CancelComposition()
}
