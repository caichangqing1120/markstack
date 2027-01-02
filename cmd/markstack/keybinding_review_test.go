package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

// eachPlatform runs body once per keybindings platform rule set, so the
// Windows/Linux and macOS behaviour is checked on one machine.
func eachPlatform(t *testing.T, body func(t *testing.T, platform keybindings.Platform)) {
	for _, sample := range []struct {
		name     string
		platform keybindings.Platform
	}{{"other", keybindings.PlatformOther}, {"darwin", keybindings.PlatformDarwin}} {
		t.Run(sample.name, func(t *testing.T) {
			t.Cleanup(keybindings.UsePlatform(sample.platform))
			body(t, sample.platform)
		})
	}
}

// A store that cannot be read stops a shortcut write and the sync
// collection instead of falling back to this window's copy.
func TestShortcutWriteAndSyncStopWhenPreferencesCannotBeRead(t *testing.T) {
	state, _, store := shortcutDriverWithStore(t)
	if err := store.Save(state.preferences); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if state.shortcutCtrl().setStyle(keybindings.StyleTypora) {
		t.Fatal("a style switch over an unreadable file succeeded")
	}
	if data, _ := os.ReadFile(store.Path); string(data) != "{broken" {
		t.Fatalf("the unreadable file was replaced: %s", data)
	}
	if state.preferences.Shortcuts.Style() != keybindings.StyleDefault || state.settingsError == "" {
		t.Fatal("a failed write changed the window or showed no error")
	}
	cfg := syncbackup.Config{SyncPreferences: true}
	if _, err := state.syncCoord().collectRawBackupFiles(cfg); err == nil {
		t.Fatal("sync collected preferences from an unreadable file")
	}
	if !state.syncCoord().preferencesChangedSince(map[string][]byte{syncPreferencesPath: []byte("{}")}) {
		t.Fatal("an unreadable file before applying remote preferences did not skip them")
	}
}

// Each write intent replaces only its own field over what is on disk.
func TestShortcutWriteIntentsKeepOtherFieldsOnDisk(t *testing.T) {
	primary, detached, store := detachedPair(t)
	// The group already has a shared value; then another process adds a
	// binding on disk. Switching style keeps that binding.
	if !primary.shortcutCtrl().setStyle(keybindings.StyleDefault) {
		t.Fatal(primary.settingsError)
	}
	onDisk, _ := store.Load()
	f5 := keymap.Chord{Key: gfx.KeyF5}
	bound, err := onDisk.Shortcuts.Bind(keybindings.FormatBold, f5)
	if err != nil {
		t.Fatal(err)
	}
	onDisk.Shortcuts = bound
	if err := store.Save(onDisk); err != nil {
		t.Fatal(err)
	}
	if !primary.shortcutCtrl().setStyle(keybindings.StyleTypora) {
		t.Fatal(primary.settingsError)
	}
	loaded, _ := store.Load()
	if loaded.ShortcutStyle != "typora" || !loaded.Shortcuts.Customized(keybindings.FormatBold) {
		t.Fatalf("switching style lost the binding on disk: style=%q", loaded.ShortcutStyle)
	}
	// B took an ordinary copy before A switched; B's font size change does
	// not bring the old style back.
	copyB := detached.preferences
	copyB.ShortcutStyle, copyB.Shortcuts = "", keybindings.Overrides{}
	if !primary.shortcutCtrl().setStyle(keybindings.StyleVSCode) {
		t.Fatal(primary.settingsError)
	}
	copyB.ReadingSize = session.DefaultFontSize + 2
	detached.changeSettings(copyB)
	loaded, _ = store.Load()
	if loaded.ShortcutStyle != "vscode" || loaded.ReadingSize != session.DefaultFontSize+2 {
		t.Fatalf("an ordinary save from an old copy changed shortcuts: style=%q size=%d", loaded.ShortcutStyle, loaded.ReadingSize)
	}
	// Recording over a binding saved on disk meanwhile keeps both.
	italic := keymap.Chord{Key: gfx.KeyF6}
	if err := primary.shortcutCtrl().setBinding(keybindings.FormatItalic, italic); err != nil {
		t.Fatal(err)
	}
	loaded, _ = store.Load()
	if !loaded.Shortcuts.Customized(keybindings.FormatBold) || !loaded.Shortcuts.Customized(keybindings.FormatItalic) {
		t.Fatal("recording dropped another binding")
	}
}

// openShortcutPage opens the shortcut settings with bindings stored.
func openShortcutPage(t *testing.T, data string) (*model, *app.Driver, session.PreferencesStore) {
	t.Helper()
	state, driver, store := shortcutDriverWithStore(t)
	var shortcuts keybindings.Overrides
	if err := json.Unmarshal([]byte(data), &shortcuts); err != nil {
		t.Fatal(err)
	}
	if !changeShortcutsForTest(state, shortcuts) {
		t.Fatal(state.settingsError)
	}
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	return state, driver, store
}

// A binding recorded in another window while the clear-all confirmation is
// open makes the dialog show the new count and ask again; confirming the
// refreshed dialog then clears what it shows.
func TestSettingsClearAllAsksAgainAfterAnotherWindowChange(t *testing.T) {
	eachPlatform(t, func(t *testing.T, platform keybindings.Platform) {
		// primary+ctrl+i: usable on macOS, paused on Windows/Linux.
		state, driver, store := openShortcutPage(t, `{"format.bold":"primary+alt+k","format.quote":"primary+ctrl+i","format.italic":""}`)
		clickShortcutControl(t, state, driver, resetShortcutsID)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		panel := &state.settings.shortcuts
		wantRemote := 1
		if platform == keybindings.PlatformDarwin {
			wantRemote = 0
		}
		if !state.settings.shortcutsResetAll || panel.clearCount != 3 || panel.clearRemote != wantRemote {
			t.Fatalf("clear counts = %d / %d", panel.clearCount, panel.clearRemote)
		}
		if !hasText(driver, "3") || driver.Snapshot().Focused != cancelResetShortcutsID {
			t.Fatalf("dialog does not show 3 or focus Cancel: focus=%v", driver.Snapshot().Focused)
		}
		// Escape cancels.
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		if state.settings.shortcutsResetAll {
			t.Fatal("Escape did not cancel the confirmation")
		}
		clickShortcutControl(t, state, driver, resetShortcutsID)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		// Another window records a fourth binding on disk.
		onDisk, _ := store.Load()
		fourth, err := onDisk.Shortcuts.Bind(keybindings.FormatHighlight, keymap.Chord{Key: gfx.KeyF7})
		if err != nil {
			t.Fatal(err)
		}
		onDisk.Shortcuts = fourth
		if err := store.Save(onDisk); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(store.Path)
		clickID(t, driver, confirmResetShortcutsID)
		after, _ := os.ReadFile(store.Path)
		if string(before) != string(after) || !state.settings.shortcutsResetAll || panel.clearCount != 4 {
			t.Fatalf("a stale confirmation cleared: count=%d open=%v", panel.clearCount, state.settings.shortcutsResetAll)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !hasText(driver, "4") {
			t.Fatal("the refreshed dialog does not show the new count")
		}
		clickID(t, driver, confirmResetShortcutsID)
		loaded, err := store.Load()
		if err != nil || !loaded.Shortcuts.IsZero() || state.settings.shortcutsResetAll {
			t.Fatalf("confirming the refreshed dialog did not clear: %v", err)
		}
	})
}

// Restoring a paused binding: recording stops while the dialog is open, a
// key pressed then writes nothing, and a binding another window recorded
// for the action meanwhile is not deleted.
func TestSettingsSuspendedRestoreBlocksRecordingAndRechecks(t *testing.T) {
	t.Cleanup(keybindings.UsePlatform(keybindings.PlatformOther))
	state, driver, store := openShortcutPage(t, `{"format.highlight":"primary+ctrl+i"}`)
	clickShortcutControl(t, state, driver, shortcutBindingButtons.At(int(keybindings.FormatHighlight)))
	if state.settings.capturing != keybindings.FormatHighlight {
		t.Fatal("clicking the keycap did not start recording")
	}
	clickShortcutControl(t, state, driver, shortcutResetButtons.At(int(keybindings.FormatHighlight)))
	if state.settings.shortcuts.resetPending != keybindings.FormatHighlight || state.settings.capturing != keybindings.None {
		t.Fatal("opening the restore confirmation kept recording")
	}
	before, _ := os.ReadFile(store.Path)
	if err := driver.Key(gfx.KeyF4, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(gfx.ModifierControl|gfx.ModifierAlt, 'k'); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(store.Path); string(before) != string(after) {
		t.Fatalf("a key pressed during the confirmation was recorded: %s", after)
	}
	// Another window records F5 for Highlight: the binding is usable here
	// now, so confirming must not delete it.
	onDisk, _ := store.Load()
	recorded, err := onDisk.Shortcuts.Bind(keybindings.FormatHighlight, keymap.Chord{Key: gfx.KeyF5})
	if err != nil {
		t.Fatal(err)
	}
	onDisk.Shortcuts = recorded
	if err := store.Save(onDisk); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, confirmResetSuspendedID)
	loaded, _ := store.Load()
	if !loaded.Shortcuts.Customized(keybindings.FormatHighlight) || loaded.Shortcuts.ResolveChord(keymap.Chord{Key: gfx.KeyF5}, keybindings.ContextRich) != keybindings.FormatHighlight {
		t.Fatal("confirming deleted the binding another window just recorded")
	}
	if state.settings.shortcuts.resetPending != keybindings.None {
		t.Fatal("the dialog stayed open for a binding that is no longer paused")
	}
}

// The conflict banner scrolls the first conflicting row into view and
// focuses its keycap.
func TestSettingsShowConflictsScrollsAndFocusesRow(t *testing.T) {
	state, driver, _ := shortcutDriverWithStore(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	// Bold takes Italic's inherited Primary+I: a user occupation.
	var occupying keybindings.Overrides
	if err := json.Unmarshal([]byte(`{"format.bold":"primary+i"}`), &occupying); err != nil {
		t.Fatal(err)
	}
	if !changeShortcutsForTest(state, occupying) {
		t.Fatal(state.settingsError)
	}
	target := firstConflictAction(&state.preferences.Shortcuts)
	if target != keybindings.FormatItalic {
		t.Fatalf("first conflict = %s", target.ID())
	}
	state.openSettingsSection(settingsShortcuts)
	state.settings.shortcuts.search = text.NewEditor("bold")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, shortcutConflictShowID)
	for range 4 {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	id := shortcutBindingButtons.At(int(target))
	visible := false
	viewport := state.settings.scrollbar.Viewport
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id && hit.Bounds.Y >= viewport.Y && hit.Bounds.Y+hit.Bounds.Height <= viewport.Y+viewport.Height {
			visible = true
		}
	}
	if state.settings.shortcuts.query() != "" || !visible || driver.Snapshot().Focused != id || state.settings.scroll == 0 {
		t.Fatalf("show conflicts: query=%q visible=%v focused=%v scroll=%v", state.settings.shortcuts.query(), visible, driver.Snapshot().Focused == id, state.settings.scroll)
	}
	if state.settings.shortcuts.jump != keybindings.None {
		t.Fatal("the jump stayed pending after the row took focus")
	}
}

// Restore checks every part first: a damaged AI part leaves preferences,
// both windows and the disk unchanged.
func TestSyncRestoreFailureChangesNothing(t *testing.T) {
	primary, detached, store := detachedPair(t)
	before, _ := os.ReadFile(store.Path)
	remote := primary.preferences.WithShortcutStyle("typora")
	raw, _ := json.Marshal(remote)
	err := primary.syncCoord().applyRestoredFiles(map[string][]byte{
		syncPreferencesPath: raw,
		"config/ai.json":    []byte(`{"version":1,"kind":"ai","config":"broken"}`),
	})
	if err == nil {
		t.Fatal("a damaged AI part restored")
	}
	if after, _ := os.ReadFile(store.Path); string(before) != string(after) {
		t.Fatal("preferences were written before the restore failed")
	}
	for _, window := range []*model{primary, detached} {
		if window.preferences.Shortcuts.Style() != keybindings.StyleDefault {
			t.Fatal("a window took the shortcuts of a failed restore")
		}
	}
	for _, version := range []string{`0`, `-1`} {
		var fields map[string]any
		_ = json.Unmarshal(raw, &fields)
		fields["version"] = json.Number(version)
		data, _ := json.Marshal(fields)
		if err := primary.syncCoord().applyRestoredFiles(map[string][]byte{syncPreferencesPath: data}); !errors.Is(err, session.ErrCorruptPreferences) {
			t.Fatalf("version %s restored: %v", version, err)
		}
	}
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	delete(fields, "version")
	data, _ := json.Marshal(fields)
	if err := primary.syncCoord().applyRestoredFiles(map[string][]byte{syncPreferencesPath: data}); !errors.Is(err, session.ErrCorruptPreferences) {
		t.Fatalf("a missing version restored: %v", err)
	}
	if primary.preferences.Shortcuts.Style() != keybindings.StyleDefault {
		t.Fatal("a rejected version changed the shortcuts")
	}
}

// Recording moves a yielding action's inherited key also when that action's
// own binding is paused here; the result is what loading it gives.
func TestSettingsRecordingTakesKeyOfPausedPastePlain(t *testing.T) {
	t.Cleanup(keybindings.UsePlatform(keybindings.PlatformOther))
	state, driver, store := openShortcutPage(t, `{"format.paste_plain":"primary+ctrl+i"}`)
	clickShortcutControl(t, state, driver, shortcutBindingButtons.At(int(keybindings.FormatBold)))
	if _, err := driver.ShortcutChord(gfx.ModifierControl|gfx.ModifierShift, 'v'); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.Shortcuts.ResolveChord(keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Char: 'v'}, keybindings.ContextRich) != keybindings.FormatBold {
		t.Fatalf("recording Ctrl+Shift+V for Bold: feedback=%q %v", state.settings.feedback, err)
	}
}

// The search finds a bare function key, the symbol form of plus, and
// Escape while composing keeps the settings page open.
func TestSettingsShortcutSearchFunctionKeysPlusAndComposingEscape(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	typora := state.preferences.WithShortcutStyle("typora")
	state.preferences = typora
	if !shortcutMatchesQuery(state, keybindings.WritingFocus, "F8") || !shortcutMatchesQuery(state, keybindings.WritingFocus, "f8") {
		t.Error("F8 did not find Focus Mode")
	}
	if keybindings.CurrentPlatform() == keybindings.PlatformDarwin && !shortcutMatchesQuery(state, keybindings.FontIncrease, "⌘+") {
		t.Error("⌘+ did not find Increase Font Size")
	}
	if chord, ok := keybindings.ParseShortcutQuery("⌘+"); !ok || chord.Char != '+' || chord.Modifiers != gfx.ModifierMeta {
		t.Errorf("⌘+ parsed as %+v, %v", chord, ok)
	}
	composing, driver := testDriver(t)
	composing.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, shortcutSearchID)
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !composing.settingsOpen {
		t.Fatal("Escape while composing closed the settings page")
	}
}

// The notes beside a row: a paused binding shows keycaps, not stored text;
// a style's yield is named even when the action keeps another key; a move
// note disappears when the user kept the key.
func TestSettingsShortcutNotesUseKeycapsAndFinalOwners(t *testing.T) {
	t.Cleanup(keybindings.UsePlatform(keybindings.PlatformOther))
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	view := settingsView{state: state}
	var paused keybindings.Overrides
	if err := json.Unmarshal([]byte(`{"format.italic":"primary+ctrl+i"}`), &paused); err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = paused
	if note := view.shortcutNote(keybindings.FormatItalic); strings.Contains(note, "primary") || !strings.Contains(note, "⌃⌘I") {
		t.Fatalf("paused note = %q", note)
	}
	state.preferences = state.preferences.WithShortcutStyle("typora")
	state.preferences.Shortcuts = (keybindings.Overrides{}).WithStyle(keybindings.StyleTypora)
	yielding := keybindings.None
	for _, action := range keybindings.Actions() {
		if len(state.preferences.Shortcuts.Yielded(action)) > 0 && len(state.preferences.Shortcuts.Chords(action)) > 0 {
			yielding = action
			break
		}
	}
	if yielding == keybindings.None {
		t.Fatal("no Typora action keeps a key after yielding one")
	}
	if note := view.shortcutNote(yielding); note == "" {
		t.Fatalf("%s shows no yield note", yielding.ID())
	}
	t.Cleanup(keybindings.UsePlatform(keybindings.PlatformDarwin))
	var kept keybindings.Overrides
	kept = kept.WithStyle(keybindings.StyleTypora)
	if err := json.Unmarshal([]byte(`{"writing.typewriter":"primary+alt+t"}`), &kept); err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = kept
	if note := view.shortcutNote(keybindings.WritingTypewriter); strings.Contains(note, view.actionName(keybindings.FormatTable)) {
		t.Fatalf("typewriter kept ⌥⌘T but the note says it moved: %q", note)
	}
	state.preferences.Shortcuts = (keybindings.Overrides{}).WithStyle(keybindings.StyleTypora)
	if note := view.shortcutNote(keybindings.WritingTypewriter); !strings.Contains(note, view.actionName(keybindings.FormatTable)) {
		t.Fatalf("typewriter move note missing: %q", note)
	}
}

// A user key for Source Mode shows in the in-window menu and the palette
// even when it cannot ride on a native menu item.
func TestSourceModeCustomKeyLabelsMenusAndPalette(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	custom, err := state.preferences.Shortcuts.Bind(keybindings.ViewSource, keymap.Chord{Key: gfx.KeyF5})
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = custom
	if label := state.cmdReg().shortcutLabel(keybindings.ViewSource); label != keycapLabel(keymap.Chord{Key: gfx.KeyF5}) {
		t.Fatalf("Source Mode label = %q", label)
	}
	if chord := state.cmdReg().menuChord(keybindings.ViewSource); chord != (keymap.Chord{}) {
		t.Fatalf("a bare function key went on the native menu: %+v", chord)
	}
}

// An open command palette in one window follows a style switch made in
// another window of the group.
func TestOpenPaletteFollowsStyleSwitchInAnotherWindow(t *testing.T) {
	primary, detached, _ := detachedPair(t)
	primary.paletteCtrl().open(false, gfx.ID{})
	if !detached.shortcutCtrl().setStyle(keybindings.StyleVSCode) {
		t.Fatal(detached.settingsError)
	}
	for _, entry := range primary.palette.entries {
		if entry.en == "Shortcut Style: VS Code" && !entry.current || entry.en == "Shortcut Style: Typora" && entry.current {
			t.Fatal("the open palette still marks the old style")
		}
	}
}

// A style write from a detached window queues the sync of the primary
// window, which runs synchronization.
func TestDetachedShortcutWriteQueuesTheGroupSync(t *testing.T) {
	primary, detached, _ := detachedPair(t)
	primary.sync.cfg = syncbackup.Config{Provider: syncbackup.ProviderWebDAV, AutoSync: true, SyncPreferences: true}
	primary.sync.secrets.Passphrase = "test"
	primary.sync.autoInHeadless = true
	t.Cleanup(func() {
		if primary.sync.autoTimer != nil {
			primary.sync.autoTimer.Stop()
		}
	})
	if !detached.shortcutCtrl().setStyle(keybindings.StyleTypora) {
		t.Fatal(detached.settingsError)
	}
	if !primary.sync.autoDirty {
		t.Fatal("the primary window did not queue a sync for the detached window's change")
	}
}

// Leaving source mode by another way ends the round trip; a closed
// document's record is dropped.
func TestTyporaSourceRoundTripEndsWhenLeftAnotherWay(t *testing.T) {
	state, driver := testDriver(t)
	withStyle(t, state, keybindings.StyleTypora)
	state.session.Current().Replace("Body")
	state.cmdReg().setViewMode(splitMode)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	pressSourceToggle(t, driver)
	if state.mode != editMode {
		t.Fatal("toggle did not enter source mode")
	}
	state.cmdReg().setViewMode(renderedMode)
	state.cmdReg().setViewMode(editMode)
	pressSourceToggle(t, driver)
	if state.mode != renderedMode {
		t.Fatalf("after leaving by the menu the toggle returned to %v", state.mode)
	}
	closed := &session.Document{}
	state.chrome.view.RememberSourceReturn(closed, splitMode)
	state.chrome.view.KeepSourceReturn(openDocumentKeys(state.session.Tabs))
	if _, ok := state.chrome.view.SourceReturnMode(closed); ok {
		t.Fatal("a closed document kept its record")
	}
}

// Typora's row delete key on a focused table cell: Primary+Shift+D deletes
// the row; Primary+Shift+Backspace no longer claims to.
func TestTyporaTableRowDeleteUsesReachableKey(t *testing.T) {
	onOtherPlatform(t)
	const source = "| A |\n| --- |\n| one two |\n| three |\n"
	state, driver := testDriver(t)
	withStyle(t, state, keybindings.StyleTypora)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(1))
	if got := state.preferences.Shortcuts.Chords(keybindings.TableRowDelete); len(got) != 1 || got[0] != (keymap.Chord{Modifiers: ctrl | gfx.ModifierShift, Char: 'd'}) {
		t.Fatalf("row delete keys = %v", got)
	}
	if _, err := driver.ShortcutChord(ctrl|gfx.ModifierShift, 'd'); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(state.session.Current().Text(), "one two") || !strings.Contains(state.session.Current().Text(), "three") {
		t.Fatalf("Ctrl+Shift+D did not delete the row: %q", state.session.Current().Text())
	}
}

// Typora and VS Code keys pressed for real change the document or the
// interface, not only what Resolve returns.
func TestStyleKeysChangeDocumentAndInterface(t *testing.T) {
	onOtherPlatform(t)
	t.Run("typora filename search", func(t *testing.T) {
		state, driver := testDriver(t)
		withStyle(t, state, keybindings.StyleTypora)
		state.panes.Sidebar = false
		if _, err := driver.ShortcutChord(ctrl|gfx.ModifierAlt, 'f'); err != nil {
			t.Fatal(err)
		}
		if !state.panes.Sidebar || state.find.open {
			t.Fatal("Ctrl+Alt+F did not open the filename search")
		}
	})
	t.Run("typora math block", func(t *testing.T) {
		state, driver := testDriver(t)
		withStyle(t, state, keybindings.StyleTypora)
		state.session.Current().Replace("Body")
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		if _, err := driver.ShortcutChord(ctrl|gfx.ModifierShift, 'm'); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(state.session.Current().Text(), "$$") {
			t.Fatalf("Ctrl+Shift+M did not insert a math block: %q", state.session.Current().Text())
		}
	})
	for _, style := range keybindings.Styles() {
		t.Run("plain paste "+style.Name(), func(t *testing.T) {
			state, driver, _, _ := renderedSourceCollisionFixture(t, "Alpha\n", false, 740)
			withStyle(t, state, style)
			clickID(t, driver, renderedRows.At(0))
			driver.SetClipboard("**x**")
			if _, err := driver.ShortcutChord(ctrl|gfx.ModifierShift, 'v'); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(state.session.Current().Text(), markdownedit.LiteralMarkdown("**x**")) {
				t.Fatalf("Ctrl+Shift+V did not paste plain text: %q", state.session.Current().Text())
			}
		})
	}
	t.Run("vscode bold strike and tabs", func(t *testing.T) {
		state, driver := testDriver(t)
		withStyle(t, state, keybindings.StyleVSCode)
		state.session.Current().Replace("word")
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		if err := driver.SelectText(0, 4); err != nil {
			t.Fatal(err)
		}
		if _, err := driver.ShortcutChord(ctrl, 'b'); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(state.session.Current().Text(), "**word**") {
			t.Fatalf("Ctrl+B did not bold: %q", state.session.Current().Text())
		}
		if err := driver.SelectText(0, 4); err != nil {
			t.Fatal(err)
		}
		if _, err := driver.ShortcutChord(gfx.ModifierAlt, 's'); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(state.session.Current().Text(), "~~") {
			t.Fatalf("Alt+S did not strike through: %q", state.session.Current().Text())
		}
		state.newDocument()
		state.session.Active = 0
		if _, err := driver.ShortcutChord(ctrl|gfx.ModifierShift, ']'); err != nil {
			t.Fatal(err)
		}
		if state.session.Active != 1 {
			t.Fatalf("Ctrl+Shift+] went to tab %d, want the next tab", state.session.Active)
		}
	})
}

// VS Code style: the history keys Primary+Alt+← and → still walk the
// history instead of switching tabs.
func TestVSCodeStyleKeepsHistoryNavigation(t *testing.T) {
	dir := workspace.CleanResolvedPath(t.TempDir())
	first, second := filepath.Join(dir, "index.md"), filepath.Join(dir, "guide.md")
	if err := os.WriteFile(first, []byte("See [Guide](guide.md).\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("Guide\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	withStyle(t, state, keybindings.StyleVSCode)
	m5OpenWorkspace(t, driver, dir)
	state.openFile(first)
	if res := state.followMarkdownLink("guide.md"); !res.Handled || state.session.Current().Path != second {
		t.Fatal("following the link failed")
	}
	if err := driver.Key(gfx.KeyLeft, primaryModifier()|gfx.ModifierAlt); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Path != first {
		t.Fatalf("back went to %s", state.session.Current().Path)
	}
	if err := driver.Key(gfx.KeyRight, primaryModifier()|gfx.ModifierAlt); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Path != second {
		t.Fatalf("forward went to %s", state.session.Current().Path)
	}
}
