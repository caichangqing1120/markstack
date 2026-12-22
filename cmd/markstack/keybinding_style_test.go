package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
	"markstack/internal/session"
)

const ctrl = gfx.ModifierControl

func withStyle(t *testing.T, state *model, style keybindings.Style) {
	t.Helper()
	next := state.preferences.WithShortcutStyle(style.Name())
	state.preferences = next
}

func onOtherPlatform(t *testing.T) {
	t.Helper()
	t.Cleanup(keybindings.UsePlatform(keybindings.PlatformOther))
}

func shortcutDriverWithStore(t *testing.T) (*model, *app.Driver, session.PreferencesStore) {
	t.Helper()
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	return state, driver, store
}

// Typora on Windows/Linux: the code block key no longer deletes a column of a
// single-column table, and Reset Font Size no longer deletes the table.
func TestTyporaStyleTableKeysKeepTableSource(t *testing.T) {
	onOtherPlatform(t)
	const source = "| A |\n| --- |\n| one |\n"
	for _, sample := range []struct {
		name string
		char rune
	}{{"code block", 'k'}, {"reset font", '0'}} {
		t.Run(sample.name, func(t *testing.T) {
			state, driver := testDriver(t)
			withStyle(t, state, keybindings.StyleTypora)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedTableCells.At(1))
			if _, err := driver.ShortcutChord(ctrl|gfx.ModifierShift, sample.char); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(state.session.Current().Text(), "| A |\n| --- |\n") {
				t.Fatalf("%s changed the table: %q", sample.name, state.session.Current().Text())
			}
		})
	}
	t.Run("rebound", func(t *testing.T) {
		state, driver := testDriver(t)
		withStyle(t, state, keybindings.StyleTypora)
		shortcuts, err := state.preferences.Shortcuts.Bind(keybindings.FormatCodeBlock, keymap.Chord{Key: gfx.KeyF2})
		if err != nil {
			t.Fatal(err)
		}
		shortcuts, err = shortcuts.Bind(keybindings.FontReset, keymap.Chord{Key: gfx.KeyF3})
		if err != nil {
			t.Fatal(err)
		}
		state.preferences.Shortcuts = shortcuts
		state.session.Current().Replace(source)
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedTableCells.At(1))
		for _, char := range []rune{'k', '0'} {
			if _, err := driver.ShortcutChord(ctrl|gfx.ModifierShift, char); err != nil {
				t.Fatal(err)
			}
		}
		if state.session.Current().Text() != source {
			t.Fatalf("a freed style key deleted table content: %q", state.session.Current().Text())
		}
	})
}

func TestTyporaStyleViewAndFindKeysDispatch(t *testing.T) {
	onOtherPlatform(t)
	state, driver := testDriver(t)
	withStyle(t, state, keybindings.StyleTypora)
	sidebar := state.panes.Sidebar
	if _, err := driver.ShortcutChord(ctrl|gfx.ModifierShift, 'l'); err != nil {
		t.Fatal(err)
	}
	if state.panes.Sidebar == sidebar {
		t.Fatal("Ctrl+Shift+L did not toggle the sidebar")
	}
	outline := state.panes.Outline
	if _, err := driver.ShortcutChord(ctrl|gfx.ModifierShift, '1'); err != nil {
		t.Fatal(err)
	}
	if state.panes.Outline == outline {
		t.Fatal("Ctrl+Shift+1 did not toggle the outline")
	}
	if _, err := driver.ShortcutChord(ctrl, 'f'); err != nil {
		t.Fatal(err)
	}
	if !state.find.open {
		t.Fatal("Ctrl+F did not open find in document")
	}
	if got := state.preferences.Shortcuts.ResolveChord(keymap.Chord{Modifiers: ctrl | gfx.ModifierAlt, Char: 'f'}, keybindings.ContextGlobal); got != keybindings.SearchFilename {
		t.Fatalf("Ctrl+Alt+F resolves %s", got.ID())
	}
	for _, style := range keybindings.Styles() {
		if got := state.preferences.Shortcuts.WithStyle(style).ResolveChord(keymap.Chord{Modifiers: ctrl | gfx.ModifierShift, Char: 'v'}, keybindings.ContextRich); got != keybindings.PastePlain {
			t.Fatalf("style %d: Ctrl+Shift+V resolves %s", style, got.ID())
		}
	}
	if got := state.preferences.Shortcuts.ResolveChord(keymap.Chord{Modifiers: ctrl | gfx.ModifierShift, Char: 'm'}, keybindings.ContextMarkdown); got != keybindings.FormatMathBlock {
		t.Fatalf("Ctrl+Shift+M resolves %s", got.ID())
	}
}

func TestInsertTableShortcutInsertsAndUndoes(t *testing.T) {
	onOtherPlatform(t)
	for _, sample := range []struct {
		name      string
		style     keybindings.Style
		modifiers gfx.Modifiers
	}{
		{"typora primary", keybindings.StyleTypora, ctrl},
		{"typora alternate", keybindings.StyleTypora, ctrl | gfx.ModifierAlt | gfx.ModifierShift},
		{"default", keybindings.StyleDefault, ctrl | gfx.ModifierAlt | gfx.ModifierShift},
	} {
		t.Run(sample.name, func(t *testing.T) {
			state, driver := testDriver(t)
			withStyle(t, state, sample.style)
			state.session.Current().Replace("Body")
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if _, err := driver.ShortcutChord(sample.modifiers, 't'); err != nil {
				t.Fatal(err)
			}
			if strings.Count(state.session.Current().Text(), "|") < 12 {
				t.Fatalf("no 3×3 table was inserted: %q", state.session.Current().Text())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(state.session.Current().Text()) != "Body" {
				t.Fatalf("undo did not restore the document: %q", state.session.Current().Text())
			}
		})
	}
}

func TestInsertTableMigrationKeepsUserKeys(t *testing.T) {
	onOtherPlatform(t)
	var loaded keybindings.Overrides
	if err := json.Unmarshal([]byte(`{"format.bold":"primary+alt+shift+t"}`), &loaded); err != nil {
		t.Fatalf("an existing binding on the new default was rejected: %v", err)
	}
	if loaded.ResolveChord(keymap.Chord{Modifiers: ctrl | gfx.ModifierAlt | gfx.ModifierShift, Char: 't'}, keybindings.ContextMarkdown) != keybindings.FormatBold ||
		len(loaded.Chords(keybindings.FormatTable)) != 0 || len(loaded.Occupied(keybindings.FormatTable)) != 1 {
		t.Fatal("insert table did not yield its new default to the user binding")
	}
	t.Cleanup(keybindings.UsePlatform(keybindings.PlatformDarwin))
	meta := gfx.ModifierMeta
	typewriter := keymap.Chord{Modifiers: meta | gfx.ModifierAlt, Char: 't'}
	var saved keybindings.Overrides
	if err := json.Unmarshal([]byte(`{"writing.typewriter":"primary+alt+t"}`), &saved); err != nil {
		t.Fatal(err)
	}
	typora := saved.WithStyle(keybindings.StyleTypora)
	if typora.ResolveChord(typewriter, keybindings.ContextMarkdown) != keybindings.WritingTypewriter {
		t.Fatal("the user's ⌥⌘T did not stay with Typewriter Mode")
	}
	if got := typora.Chords(keybindings.FormatTable); len(got) != 1 || got[0] != (keymap.Chord{Modifiers: meta | gfx.ModifierAlt | gfx.ModifierShift, Char: 't'}) {
		t.Fatalf("insert table keys = %v, want only ⌥⇧⌘T", got)
	}
	plain := (keybindings.Overrides{}).WithStyle(keybindings.StyleTypora)
	if plain.ResolveChord(typewriter, keybindings.ContextMarkdown) != keybindings.FormatTable {
		t.Fatal("⌥⌘T did not insert a table in the Typora style")
	}
	if plain.WithStyle(keybindings.StyleDefault).ResolveChord(typewriter, keybindings.ContextMarkdown) != keybindings.WritingTypewriter {
		t.Fatal("⌥⌘T did not return to Typewriter Mode in the default style")
	}
	var both keybindings.Overrides
	both = both.WithStyle(keybindings.StyleTypora)
	if err := json.Unmarshal([]byte(`{"format.bold":"primary+alt+t","format.italic":"primary+alt+shift+t"}`), &both); err != nil {
		t.Fatal(err)
	}
	if len(both.Chords(keybindings.FormatTable)) != 0 || len(both.Occupied(keybindings.FormatTable)) != 2 {
		t.Fatalf("insert table with both keys taken: chords=%v occupied=%v", both.Chords(keybindings.FormatTable), both.Occupied(keybindings.FormatTable))
	}
}

func pressSourceToggle(t *testing.T, driver *app.Driver) {
	t.Helper()
	toggle, ok := keybindings.StyleTypora.SourceToggleChord()
	if !ok {
		t.Fatal("Typora has no source toggle")
	}
	if _, err := driver.ShortcutChord(toggle.Modifiers, rune(toggle.Char)); err != nil {
		t.Fatal(err)
	}
}

func TestTyporaSourceToggleReturnsToPreviousMode(t *testing.T) {
	for _, start := range []viewMode{renderedMode, splitMode} {
		state, driver := testDriver(t)
		withStyle(t, state, keybindings.StyleTypora)
		state.session.Current().Replace("# Title\n\nBody")
		state.cmdReg().setViewMode(start)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		pressSourceToggle(t, driver)
		if state.mode != editMode {
			t.Fatalf("toggle from %v did not enter source mode", start)
		}
		pressSourceToggle(t, driver)
		if state.mode != start {
			t.Fatalf("toggle returned to %v, want %v", state.mode, start)
		}
	}
	state, driver := testDriver(t)
	withStyle(t, state, keybindings.StyleTypora)
	state.session.Current().Replace("Body")
	state.cmdReg().setViewMode(editMode)
	pressSourceToggle(t, driver)
	if state.mode != renderedMode {
		t.Fatalf("toggle without a record went to %v", state.mode)
	}
	defaults, driver := testDriver(t)
	defaults.session.Current().Replace("Body")
	defaults.cmdReg().setViewMode(renderedMode)
	for range 2 {
		if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierAlt, '1'); err != nil {
			t.Fatal(err)
		}
		if defaults.mode != editMode {
			t.Fatalf("default style source key left source mode: %v", defaults.mode)
		}
	}
}

func TestTyporaSourceToggleOnlyEntersForRichHTML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.mh")
	if err := os.WriteFile(path, []byte("<p>Body</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	withStyle(t, state, keybindings.StyleTypora)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.cmdReg().setViewMode(renderedMode)
	for range 2 {
		pressSourceToggle(t, driver)
		if state.mode != editMode {
			t.Fatalf("an .mh document left source mode: %v", state.mode)
		}
	}
}

// replayNativeMenu does what Viva's runMenuShortcut → painter.menuShortcut
// does for a menu click (app/menu_bar.go:93, app/painter.go:737): it offers
// the item's chord with the focused control as target, a character chord to
// the shortcut handler and a named-key chord to the key handler, and runs
// OnSelect only when nothing took it. Viva does not expose that path to a
// Driver, so the test repeats it.
func replayNativeMenu(state *model, driver *app.Driver, item app.MenuBarItem) {
	if chord := item.Shortcut; chord.Valid() {
		event := gfx.KeyEvent{Key: chord.Key, Modifiers: chord.Modifiers, Target: driver.Snapshot().Focused}
		handler := state.onKey
		if chord.Char != 0 {
			event.Key, event.Text, handler = gfx.KeyUnknown, strings.ToLower(string(chord.Char)), state.onShortcut
		}
		if handler(event).Handled {
			return
		}
	}
	if item.OnSelect != nil {
		item.OnSelect()
	}
}

func TestNativeSourceMenuNeverCarriesTyporaToggle(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.Language = "en"
	withStyle(t, state, keybindings.StyleTypora)
	state.session.Current().Replace("Body")
	state.cmdReg().setViewMode(editMode)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	item, ok := findRegistryNativeItem(state.menuCtrl().buildNativeMenus(), "Source Mode")
	if !ok {
		t.Fatal("no Source Mode menu item")
	}
	toggle, _ := keybindings.StyleTypora.SourceToggleChord()
	want := keymap.Chord{Modifiers: primaryModifier() | gfx.ModifierAlt, Char: '1'}
	if item.Shortcut == toggle || item.Shortcut != want {
		t.Fatalf("Source Mode menu chord = %+v, want %+v", item.Shortcut, want)
	}
	replayNativeMenu(state, driver, item)
	if state.mode != editMode {
		t.Fatalf("choosing Source Mode from the menu left source mode: %v", state.mode)
	}
	if label := state.cmdReg().shortcutLabel(keybindings.ViewSource); label != keycapLabel(want) {
		t.Fatalf("in-app Source Mode label = %q, want %q", label, keycapLabel(want))
	}
	// A loaded file gives the alternate key to another action: the menu
	// item carries no chord rather than one that does something else.
	taken := state.preferences.Shortcuts
	if err := json.Unmarshal([]byte(`{"format.bold":"primary+alt+1"}`), &taken); err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = taken
	item, _ = findRegistryNativeItem(state.menuCtrl().buildNativeMenus(), "Source Mode")
	if item.Shortcut != (keymap.Chord{}) {
		t.Fatalf("menu kept a chord owned by another action: %+v", item.Shortcut)
	}
	replayNativeMenu(state, driver, item)
	if state.mode != editMode {
		t.Fatal("menu without a chord left source mode")
	}
	// A user key for Source Mode itself that only enters is used.
	own := keymap.Chord{Modifiers: primaryModifier() | gfx.ModifierAlt, Char: '9'}
	custom, err := taken.Bind(keybindings.ViewSource, own)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = custom
	if item, _ = findRegistryNativeItem(state.menuCtrl().buildNativeMenus(), "Source Mode"); item.Shortcut != own {
		t.Fatalf("menu chord = %+v, want the user's %+v", item.Shortcut, own)
	}
}

func TestNativeMenuKeyIncludesShortcutStyle(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	before := state.menuCtrl().currentNativeMenuKey()
	withStyle(t, state, keybindings.StyleTypora)
	if state.menuCtrl().currentNativeMenuKey() == before {
		t.Fatal("switching style did not change the native menu key")
	}
}

func TestVSCodeStyleDispatch(t *testing.T) {
	onOtherPlatform(t)
	state, driver := testDriver(t)
	withStyle(t, state, keybindings.StyleVSCode)
	state.session.Current().Replace("word")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if got := state.preferences.Shortcuts.ResolveChord(keymap.Chord{Modifiers: ctrl, Char: 'b'}, keybindings.ContextRich); got != keybindings.FormatBold {
		t.Fatalf("Ctrl+B resolves %s", got.ID())
	}
	if got := state.preferences.Shortcuts.ResolveChord(keymap.Chord{Modifiers: ctrl | gfx.ModifierShift, Char: ']'}, keybindings.ContextRich); got != keybindings.TabNext {
		t.Fatalf("Ctrl+Shift+] resolves %s", got.ID())
	}
	if got := state.preferences.Shortcuts.ResolveChord(keymap.Chord{Modifiers: gfx.ModifierAlt, Char: 's'}, keybindings.ContextRich); got != keybindings.FormatStrike {
		t.Fatalf("Alt+S resolves %s", got.ID())
	}
	t.Cleanup(keybindings.UsePlatform(keybindings.PlatformDarwin))
	for _, key := range []gfx.Key{gfx.KeyLeft, gfx.KeyRight} {
		if got := state.preferences.Shortcuts.ResolveChord(keymap.Chord{Modifiers: gfx.ModifierMeta | gfx.ModifierAlt, Key: key}, keybindings.ContextRich); got != keybindings.None {
			t.Fatalf("⌥⌘ arrow resolves %s instead of history navigation", got.ID())
		}
	}
}

func TestSettingsShortcutStyleSegmentsSwitchKeepBindingsAndPersist(t *testing.T) {
	state, driver, store := shortcutDriverWithStore(t)
	custom := keymap.Chord{Modifiers: primaryModifier() | gfx.ModifierAlt, Char: 'k'}
	bound, err := state.preferences.Shortcuts.Bind(keybindings.FormatHighlight, custom)
	if err != nil {
		t.Fatal(err)
	}
	if !changeShortcutsForTest(state, bound) {
		t.Fatal(state.settingsError)
	}
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	stops := 0
	for _, hit := range driver.Snapshot().Hits {
		if _, ok := hit.ID.In(shortcutStyleButtons); ok && !hit.SkipTab {
			stops++
		}
	}
	if stops != 1 {
		t.Fatalf("style segments have %d Tab stops, want 1", stops)
	}
	clickID(t, driver, shortcutStyleButtons.At(int(keybindings.StyleTypora)))
	loaded, err := store.Load()
	if err != nil || loaded.ShortcutStyle != "typora" || state.preferences.Shortcuts.Style() != keybindings.StyleTypora {
		t.Fatalf("clicking Typora did not persist: %q, %v", loaded.ShortcutStyle, err)
	}
	if state.preferences.Shortcuts.ResolveChord(custom, keybindings.ContextMarkdown) != keybindings.FormatHighlight {
		t.Fatal("switching style lost the user binding")
	}
	result := state.onSettingsKey(gfx.KeyEvent{Key: gfx.KeyRight, Target: shortcutStyleButtons.At(int(keybindings.StyleTypora))})
	if !result.Handled || state.preferences.Shortcuts.Style() != keybindings.StyleVSCode {
		t.Fatal("Right did not move to VS Code")
	}
	state.onSettingsKey(gfx.KeyEvent{Key: gfx.KeyHome, Target: shortcutStyleButtons.At(int(keybindings.StyleVSCode))})
	loaded, err = store.Load()
	if err != nil || loaded.ShortcutStyle != "" || state.preferences.Shortcuts.Style() != keybindings.StyleDefault || loaded.Shortcuts.Count() != 1 {
		t.Fatalf("Home did not return to the default style: %q, %v", loaded.ShortcutStyle, err)
	}
	data, _ := os.ReadFile(store.Path)
	if strings.Contains(string(data), "shortcutStyle") {
		t.Fatalf("the default style was written: %s", data)
	}
}

func TestSettingsClearAllCountsBeforeClearingAndKeepsStyle(t *testing.T) {
	// primary+ctrl+i is usable on macOS and paused on Windows/Linux, so the
	// sample is valid under both rule sets.
	eachPlatform(t, func(t *testing.T, platform keybindings.Platform) {
		state, driver, store := shortcutDriverWithStore(t)
		var shortcuts keybindings.Overrides
		if err := json.Unmarshal([]byte(`{"format.bold":"primary+alt+k","format.quote":"primary+ctrl+i","format.italic":""}`), &shortcuts); err != nil {
			t.Fatal(err)
		}
		if !state.shortcutCtrl().setStyle(keybindings.StyleTypora) || !changeShortcutsForTest(state, shortcuts) {
			t.Fatal(state.settingsError)
		}
		state.openSettingsSection(settingsShortcuts)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickShortcutControl(t, state, driver, resetShortcutsID)
		remote := 1
		if platform == keybindings.PlatformDarwin {
			remote = 0
		}
		if !state.settings.shortcutsResetAll || state.settings.shortcuts.clearCount != 3 || state.settings.shortcuts.clearRemote != remote {
			t.Fatalf("clear counts = %d / %d", state.settings.shortcuts.clearCount, state.settings.shortcuts.clearRemote)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if !hasText(driver, "3") || driver.Snapshot().Focused != cancelResetShortcutsID {
			t.Fatal("confirmation does not show the count or focus Cancel")
		}
		clickID(t, driver, confirmResetShortcutsID)
		loaded, err := store.Load()
		if err != nil || !loaded.Shortcuts.IsZero() || loaded.ShortcutStyle != "typora" || state.preferences.Shortcuts.Style() != keybindings.StyleTypora {
			t.Fatalf("clear all did not clear bindings and keep the style: %+v, %v", loaded.ShortcutStyle, err)
		}
	})
}

func TestSettingsResetRejectsRevivedConflictWithoutWriting(t *testing.T) {
	onOtherPlatform(t)
	state, driver, store := shortcutDriverWithStore(t)
	var shortcuts keybindings.Overrides
	if err := json.Unmarshal([]byte(`{"palette.commands":"primary+shift+p","format.highlight":"ctrl+shift+p"}`), &shortcuts); err != nil {
		t.Fatal(err)
	}
	if !changeShortcutsForTest(state, shortcuts) {
		t.Fatal(state.settingsError)
	}
	before, _ := os.ReadFile(store.Path)
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickShortcutControl(t, state, driver, shortcutResetButtons.At(int(keybindings.PaletteCommands)))
	after, _ := os.ReadFile(store.Path)
	if string(before) != string(after) || state.preferences.Shortcuts != shortcuts || !strings.Contains(state.settings.feedback, state.local("高亮", "Highlight")) {
		t.Fatalf("revived conflict reset changed state: feedback=%q", state.settings.feedback)
	}
	// Restoring the suspended binding asks first, then deletes its text.
	clickShortcutControl(t, state, driver, shortcutResetButtons.At(int(keybindings.FormatHighlight)))
	if state.settings.shortcuts.resetPending != keybindings.FormatHighlight {
		t.Fatal("restoring a suspended binding did not ask for confirmation")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, confirmResetSuspendedID)
	loaded, err := store.Load()
	if err != nil || loaded.Shortcuts.Customized(keybindings.FormatHighlight) || !loaded.Shortcuts.Customized(keybindings.PaletteCommands) {
		t.Fatalf("confirmed restore did not delete only the suspended text: %v", err)
	}
}

func TestShortcutSearchQueryParsing(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	primaryName := "ctrl"
	if keybindings.CurrentPlatform() == keybindings.PlatformDarwin {
		primaryName = "cmd"
	}
	for _, query := range []string{primaryName + "+b", strings.ToUpper(primaryName[:1]) + primaryName[1:] + "+B", "primary+b"} {
		if !shortcutMatchesQuery(state, keybindings.FormatBold, query) {
			t.Errorf("%q did not find Bold", query)
		}
	}
	if keybindings.CurrentPlatform() == keybindings.PlatformDarwin && !shortcutMatchesQuery(state, keybindings.FormatBold, "⌘B") {
		t.Error("⌘B did not find Bold")
	}
	plus := primaryName + "++"
	if !shortcutMatchesQuery(state, keybindings.FontIncrease, plus) {
		t.Errorf("%q did not find Increase Font Size", plus)
	}
	for _, action := range keybindings.Actions() {
		if action != keybindings.FontIncrease && shortcutMatchesQuery(state, action, plus) {
			t.Errorf("%q also matched %s", plus, action.ID())
		}
	}
	if !shortcutMatchesQuery(state, keybindings.FormatTable, "插入表格") || !shortcutMatchesQuery(state, keybindings.FormatTable, "insert table") {
		t.Error("name search did not find Insert Table")
	}
}

func TestSettingsShortcutSearchFiltersAndEscapeClears(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsShortcuts)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	full := state.settings.scrollbar.MaxOffsetY
	state.settings.shortcuts.search = text.NewEditor("insert table")
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.settings.scrollbar.MaxOffsetY >= full {
		t.Fatalf("filtered list kept the full scroll range: %v >= %v", state.settings.scrollbar.MaxOffsetY, full)
	}
	visible := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == shortcutBindingButtons.At(int(keybindings.FormatTable)) {
			visible = true
		}
		if hit.ID == shortcutBindingButtons.At(int(keybindings.FormatBold)) {
			t.Fatal("search kept an unrelated row")
		}
	}
	if !visible {
		t.Fatal("search hid the matching row")
	}
	result := state.onSettingsKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: shortcutSearchID})
	if !result.Handled || state.settings.shortcuts.query() != "" || !state.settingsOpen {
		t.Fatal("Escape did not clear only the search")
	}
}

func TestPaletteStyleCommandsSwitchAndToast(t *testing.T) {
	state, _, store := shortcutDriverWithStore(t)
	state.preferences.Language = "en"
	var typora paletteEntry
	for _, entry := range state.paletteCtrl().commands() {
		if entry.en == "Shortcut Style: Typora" {
			typora = entry
		}
	}
	if typora.run == nil {
		t.Fatal("no Typora palette command")
	}
	typora.run()
	loaded, err := store.Load()
	if err != nil || loaded.ShortcutStyle != "typora" || state.toast.label != "Switched to the Typora shortcut style" {
		t.Fatalf("palette switch: style=%q toast=%q %v", loaded.ShortcutStyle, state.toast.label, err)
	}
	var occupying keybindings.Overrides
	occupying = occupying.WithStyle(keybindings.StyleTypora)
	if err := json.Unmarshal([]byte(`{"format.bold":"primary+alt+q"}`), &occupying); err != nil {
		t.Fatal(err)
	}
	if !changeShortcutsForTest(state, occupying) {
		t.Fatal(state.settingsError)
	}
	state.shortcutCtrl().switchFromPalette(keybindings.StyleDefault)
	if !strings.HasSuffix(state.toast.label, " · 1 conflicts") {
		t.Fatalf("toast does not count the conflict: %q", state.toast.label)
	}
}

// H50: StyleDefault dispatches Primary+F to find-in-document, Primary+Alt+F to
// filename filter, keeps Primary+Shift+O on ViewOutline, and migrates a v4
// S4 preferences file without dropping keys or introducing conflicts.
func TestKeybindingStyleDefaultSearchAndV4MigrationDispatch(t *testing.T) {
	state, driver := testDriver(t)
	if _, err := driver.ShortcutChord(primaryModifier(), 'f'); err != nil {
		t.Fatal(err)
	}
	if !state.find.open || driver.Snapshot().Focused != findInputID {
		t.Fatalf("StyleDefault Primary+F did not open document find: open=%v focus=%v", state.find.open, driver.Snapshot().Focused)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierAlt, 'f'); err != nil {
		t.Fatal(err)
	}
	if !state.panes.Sidebar || driver.Snapshot().Focused != searchID {
		t.Fatalf("StyleDefault Primary+Alt+F did not focus filename search: sidebar=%v focus=%v", state.panes.Sidebar, driver.Snapshot().Focused)
	}
	outline := state.panes.Outline
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'o'); err != nil {
		t.Fatal(err)
	}
	if state.panes.Outline == outline {
		t.Fatal("StyleDefault Primary+Shift+O did not toggle outline")
	}

	// End-to-end v4 S4 preferences load via enablePreferences.
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store := session.PreferencesStore{Path: filepath.Join(dir, "settings.json")}
	v4S4 := `{"version":4,"sourceSize":16,"readingSize":16,"lineSpacing":"standard","editorWidth":"standard","readingTheme":"standard","language":"system","uiTextSize":"medium","tableAutoWidth":true,"codeTabSize":4,"pdf_preset":"standard","shortcuts":{"search.document":"primary+alt+k","format.bold":"primary+alt+f"}}`
	if err := os.WriteFile(store.Path, []byte(v4S4), 0o600); err != nil {
		t.Fatal(err)
	}
	migratedState, migratedDriver := testDriver(t)
	if err := migratedState.enablePreferences(store); err != nil {
		t.Fatalf("enablePreferences on v4 S4 failed: %v", err)
	}
	if migratedState.preferences.Version != session.CurrentPreferencesVersion || migratedState.preferences.Shortcuts.ConflictCount() != 0 {
		t.Fatalf("v4 S4 migration state: version=%d conflicts=%d", migratedState.preferences.Version, migratedState.preferences.Shortcuts.ConflictCount())
	}
	if _, err := migratedDriver.ShortcutChord(primaryModifier(), 'f'); err != nil {
		t.Fatal(err)
	}
	if migratedDriver.Snapshot().Focused != searchID {
		t.Fatalf("v4 S4 migrated Primary+F did not preserve SearchFilename: focus=%v", migratedDriver.Snapshot().Focused)
	}
}
