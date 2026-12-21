package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
)

func TestPreferencesStoreDefaultsAndPrivateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "settings.json")
	store := PreferencesStore{Path: path}
	defaultState, err := store.Load()
	if err != nil || defaultState != (Preferences{Version: CurrentPreferencesVersion, HideFormatBar: true, SourceSize: 16, ReadingSize: 16, LineSpacing: "standard", EditorWidth: "standard", ReadingTheme: "standard", Language: "system", UITextSize: "medium", PDFPreset: "standard", TableAutoWidth: true, CodeTabSize: 4}) {
		t.Fatalf("missing preferences=%+v, %v", defaultState, err)
	}
	next := Preferences{Version: CurrentPreferencesVersion, Dark: true, SourceSize: 20, ReadingSize: 18, LineSpacing: "relaxed", EditorWidth: "wide", ReadingTheme: "soft", Language: "en", UITextSize: "large", ShowTabNumbers: true, AutoCheckUpdates: true, AutoUpdate: true, UpdateChannel: "beta", PDFHeader: true, PDFFooter: true, PDFPreset: "compact"}
	if err := store.Save(next); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded != next {
		t.Fatalf("reloaded preferences=%+v, %v", loaded, err)
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0700 {
		t.Fatalf("settings directory mode=%v, %v", info, err)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("settings file mode=%v, %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "recent.json")); !os.IsNotExist(err) {
		t.Fatalf("settings wrote recent history: %v", err)
	}
}

func TestPreferencesReadingThemesRoundTrip(t *testing.T) {
	for _, theme := range []string{
		"paper", "warm", "mist", "pine", "graphite", "sakura", "amber", "nord",
		"standard", "soft", "github", "parchment", "academic", "custom:my_theme-1",
	} {
		t.Run(theme, func(t *testing.T) {
			store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
			want := DefaultPreferences()
			want.ReadingTheme = theme
			for _, dark := range []bool{false, true} {
				want.Dark = dark
				if err := store.Save(want); err != nil {
					t.Fatal(err)
				}
				if got, err := store.Load(); err != nil || got != want {
					t.Fatalf("settings=%+v, %v; want %+v", got, err, want)
				}
			}
		})
	}
}

func TestPreferencesBodyFontRoundTripAndValidation(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	for _, font := range []string{"", "system", "serif", "mono"} {
		want := DefaultPreferences()
		want.BodyFont = font
		if err := store.Save(want); err != nil {
			t.Fatalf("save BodyFont=%q: %v", font, err)
		}
		if got, err := store.Load(); err != nil || got != want {
			t.Fatalf("load BodyFont=%q: got=%+v, err=%v", font, got, err)
		}
	}
	bad := DefaultPreferences()
	bad.BodyFont = "comic"
	if bad.Valid() {
		t.Fatal("accepted unknown BodyFont")
	}
	if err := store.Save(bad); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("saved unknown BodyFont: %v", err)
	}
}

func TestPreferencesRejectsUnknownUpdateChannel(t *testing.T) {
	state := DefaultPreferences()
	state.UpdateChannel = "nightly"
	if state.Valid() {
		t.Fatal("accepted an unknown update channel")
	}
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := store.Save(state); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("saved an unknown update channel: %v", err)
	}
}

func TestPreferencesUpdateSourceRoundTripAndValidation(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	for _, source := range []string{"", "cnb", "github"} {
		want := DefaultPreferences()
		want.UpdateSource = source
		if !want.Valid() {
			t.Fatalf("valid UpdateSource=%q rejected", source)
		}
		if err := store.Save(want); err != nil {
			t.Fatalf("save UpdateSource=%q: %v", source, err)
		}
		if source == "" {
			if raw, err := os.ReadFile(store.Path); err != nil || bytes.Contains(raw, []byte("updateSource")) {
				t.Fatalf("empty UpdateSource should be omitted: %s, %v", raw, err)
			}
		}
		if got, err := store.Load(); err != nil || got != want {
			t.Fatalf("load UpdateSource=%q: got=%+v, err=%v", source, got, err)
		}
	}
	for _, invalid := range []string{"unknown", "CNB", "GitHub", "mirror"} {
		bad := DefaultPreferences()
		bad.UpdateSource = invalid
		if bad.Valid() {
			t.Fatalf("accepted invalid UpdateSource=%q", invalid)
		}
		if err := store.Save(bad); !errors.Is(err, ErrCorruptPreferences) {
			t.Fatalf("saved invalid UpdateSource=%q: %v", invalid, err)
		}
	}
}

func TestPreferencesFormattingToolbarDefaultsCollapsedMigratesV2AndPreservesV3OptIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "settings.json")
	store := PreferencesStore{Path: path}
	defaults, err := store.Load()
	if err != nil || !defaults.HideFormatBar || defaults.Version != CurrentPreferencesVersion {
		t.Fatalf("default v3 toolbar preference: %+v, %v", defaults, err)
	}
	if err := store.Save(defaults); err != nil {
		t.Fatal(err)
	}
	if reloaded, err := store.Load(); err != nil || !reloaded.HideFormatBar || reloaded.Version != CurrentPreferencesVersion {
		t.Fatalf("reloaded default v3 toolbar preference: %+v, %v", reloaded, err)
	}

	// Explicit v3 opt-in (HideFormatBar: false) must survive save & reload even when omitted by omitempty.
	optIn := defaults
	optIn.HideFormatBar = false
	if err := store.Save(optIn); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || bytes.Contains(saved, []byte("hideFormatBar")) {
		t.Fatalf("false hideFormatBar should be omitted in JSON: %s, %v", saved, err)
	}
	if loadedOptIn, err := store.Load(); err != nil || loadedOptIn.HideFormatBar || loadedOptIn.Version != CurrentPreferencesVersion {
		t.Fatalf("v3 explicit opt-in was lost on reload: %+v, %v", loadedOptIn, err)
	}

	// Upgrading from persisted v1 or v2 files must auto-collapse HideFormatBar once to true and bump Version to 3.
	for _, raw := range []string{
		`{"version":1,"dark":false,"sourceSize":16,"readingSize":16,"readingTheme":"standard"}`,
		`{"version":2,"dark":true,"sourceSize":16,"readingSize":18,"readingTheme":"soft","language":"zh-CN","uiTextSize":"medium","pdf_preset":"standard"}`,
		`{"version":2,"dark":false,"hideFormatBar":false,"sourceSize":16,"readingSize":16,"readingTheme":"github","language":"en","uiTextSize":"medium","pdf_preset":"standard"}`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		migrated, err := store.Load()
		if err != nil || !migrated.HideFormatBar || migrated.Version != CurrentPreferencesVersion {
			t.Fatalf("legacy payload %s did not migrate to v3 collapsed toolbar: %+v, %v", raw, migrated, err)
		}
	}
}

func TestPreferencesAppearanceModeAndShowTitleExtValidation(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	for _, mode := range []string{"", "light", "dark", "system"} {
		for _, showExt := range []bool{false, true} {
			want := DefaultPreferences()
			want.AppearanceMode = mode
			want.ShowTitleExt = showExt
			if !want.Valid() {
				t.Fatalf("valid preferences rejected: mode=%q showExt=%v", mode, showExt)
			}
			if err := store.Save(want); err != nil {
				t.Fatalf("save mode=%q showExt=%v: %v", mode, showExt, err)
			}
			raw, err := os.ReadFile(store.Path)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "" && bytes.Contains(raw, []byte("appearanceMode")) {
				t.Fatalf("empty AppearanceMode should be omitted: %s", raw)
			}
			if !showExt && bytes.Contains(raw, []byte("showTitleExt")) {
				t.Fatalf("false ShowTitleExt should be omitted: %s", raw)
			}
			if got, err := store.Load(); err != nil || got != want {
				t.Fatalf("roundtrip mode=%q showExt=%v: got=%+v, err=%v", mode, showExt, got, err)
			}
		}
	}
	for _, badMode := range []string{"auto", "Light", "DARK", "System", "sepia"} {
		bad := DefaultPreferences()
		bad.AppearanceMode = badMode
		if bad.Valid() {
			t.Fatalf("accepted invalid AppearanceMode=%q", badMode)
		}
		if err := store.Save(bad); !errors.Is(err, ErrCorruptPreferences) {
			t.Fatalf("saved invalid AppearanceMode=%q: %v", badMode, err)
		}
	}
}

func TestPreferencesShortcutsAreSparseComparableAndKeepLegacySettings(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	defaults := DefaultPreferences()
	if err := store.Save(defaults); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.Path)
	if err != nil || bytes.Contains(data, []byte(`"shortcuts"`)) {
		t.Fatalf("defaults persisted an empty shortcut table: %s, %v", data, err)
	}
	legacy, err := store.Load()
	if err != nil || legacy != defaults || !legacy.Shortcuts.IsZero() {
		t.Fatalf("legacy defaults changed: %+v, %v", legacy, err)
	}
	custom, err := legacy.Shortcuts.Bind(keybindings.FormatBold, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'})
	if err != nil {
		t.Fatal(err)
	}
	custom, err = custom.Disable(keybindings.FormatItalic)
	if err != nil {
		t.Fatal(err)
	}
	legacy.Shortcuts = custom
	if err := store.Save(legacy); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded != legacy || loaded.Shortcuts.Resolve(sessionKeyEvent(gfx.KeyEvent{Text: "k", Modifiers: keymap.Primary | gfx.ModifierAlt}), keybindings.ContextMarkdown) != keybindings.FormatBold {
		t.Fatalf("custom bindings did not roundtrip: %+v, %v", loaded, err)
	}
	data, err = os.ReadFile(store.Path)
	if err != nil || len(data) > maxPreferencesBytes || !bytes.Contains(data, []byte(`"format.bold"`)) || bytes.Contains(data, []byte(`"file.save"`)) {
		t.Fatalf("settings did not stay sparse and bounded: %s, %v", data, err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	raw["shortcuts"] = json.RawMessage(`{"format.bold":"primary+alt+k","format.italic":"primary+alt+k"}`)
	corrupt, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("conflicting shortcuts loaded: %v", err)
	}
	if err := store.Save(defaults); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("corrupt existing shortcuts were overwritten: %v", err)
	}
	if got, err := os.ReadFile(store.Path); err != nil || !bytes.Equal(got, corrupt) {
		t.Fatalf("corrupt existing file changed: %s, %v", got, err)
	}
}

func TestPreferencesBareFunctionShortcutSurvivesReloadAndSecondSave(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	first := DefaultPreferences()
	var err error
	first.Shortcuts, err = first.Shortcuts.Bind(keybindings.PaletteFiles, keymap.Chord{Key: gfx.KeyF2})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	if loaded, err := store.Load(); err != nil || loaded != first {
		t.Fatalf("first saved shortcut could not reload: %+v, %v", loaded, err)
	}
	second := first
	second.Shortcuts, err = second.Shortcuts.Bind(keybindings.PaletteCommands, keymap.Chord{Key: gfx.KeyF3})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(second); err != nil {
		t.Fatalf("second save rejected the first shortcut: %v", err)
	}
	if loaded, err := store.Load(); err != nil || loaded != second {
		t.Fatalf("second saved shortcut could not reload: %+v, %v", loaded, err)
	}
}

func TestPreferencesAllDisabledShortcutsRemainWithinLimit(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	state := DefaultPreferences()
	for _, action := range keybindings.Actions() {
		var err error
		state.Shortcuts, err = state.Shortcuts.Disable(action)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Save(state); err != nil {
		t.Fatalf("valid complete override set exceeded 4KiB: %v", err)
	}
	if got, err := store.Load(); err != nil || got != state {
		t.Fatalf("complete override set did not roundtrip: %+v, %v", got, err)
	}
}

func TestPreferencesCodeEditorDefaultsOnAndPersistsOptOut(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	defaults, err := store.Load()
	if err != nil || defaults.HideCodeLineNumbers || defaults.DisableCodeWrap {
		t.Fatalf("new code editor preferences: %+v, %v", defaults, err)
	}
	if err := store.Save(defaults); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(store.Path); err != nil || bytes.Contains(saved, []byte("hideCodeLineNumbers")) || bytes.Contains(saved, []byte("disableCodeWrap")) {
		t.Fatalf("default preference fields should be omitted: %s, %v", saved, err)
	}
	legacy, err := store.Load()
	if err != nil || legacy.HideCodeLineNumbers || legacy.DisableCodeWrap {
		t.Fatalf("legacy preferences disabled line numbers or wrap: %+v, %v", legacy, err)
	}
	legacy.HideCodeLineNumbers, legacy.DisableCodeWrap = true, true
	if err := store.Save(legacy); err != nil {
		t.Fatal(err)
	}
	if disabled, err := store.Load(); err != nil || !disabled.HideCodeLineNumbers || !disabled.DisableCodeWrap {
		t.Fatalf("code editor opt-outs were not saved: %+v, %v", disabled, err)
	}
}

func TestPreferencesAutoSaveDefaultsOffAndReadsLegacyVersionOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "settings.json")
	store := PreferencesStore{Path: path}
	if state, err := store.Load(); err != nil || state.AutoSave {
		t.Fatalf("new settings unexpectedly auto-save: %+v, %v", state, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"version":1,"dark":false,"sourceSize":16,"readingSize":16,"readingTheme":"standard"}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	state, err := store.Load()
	if err != nil || state.AutoSave || state.AutoCheckUpdates || state.AutoUpdate || state.ShowTabNumbers || state.Language != "system" || state.UITextSize != "medium" {
		t.Fatalf("legacy settings unexpectedly auto-save: %+v, %v", state, err)
	}
	if !state.Valid() || state.PDFHeader || state.PDFFooter || state.PDFPreset != "standard" || state.LineSpacing != "standard" || state.EditorWidth != "standard" {
		t.Fatalf("legacy PDF preferences did not default: %+v", state)
	}
	state.AutoSave = true
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || !loaded.AutoSave {
		t.Fatalf("enabled auto-save did not persist: %+v, %v", loaded, err)
	}
}

func TestPreferencesFontRangeAndLayoutOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "settings.json")
	store := PreferencesStore{Path: path}
	state := DefaultPreferences()
	for size := 12; size <= 32; size++ {
		state.SourceSize, state.ReadingSize = size, 44-size
		if !state.Valid() {
			t.Fatalf("font size %d rejected: %+v", size, state)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		fields         string
		spacing, width string
	}{{`"lineSpacing":"","editorWidth":""`, "standard", "standard"}, {`"lineSpacing":"compact","editorWidth":"full"`, "compact", "full"}, {`"lineSpacing":"double"`, "", ""}, {`"editorWidth":"narrow"`, "", ""}} {
		data := `{"version":1,"sourceSize":13,"readingSize":31,"readingTheme":"standard",` + scenario.fields + `}`
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := store.Load()
		if scenario.spacing == "" {
			if !errors.Is(err, ErrCorruptPreferences) {
				t.Fatalf("invalid settings %s: %v", data, err)
			}
		} else if err != nil || got.LineSpacing != scenario.spacing || got.EditorWidth != scenario.width || got.SourceSize != 13 || got.ReadingSize != 31 {
			t.Fatalf("settings %s loaded as %+v, %v", data, got, err)
		}
	}
}

func TestPreferencesPDFPresetValidation(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	state := DefaultPreferences()
	for _, preset := range []string{"standard", "compact", "academic", "tech", "official", "", "unknown"} {
		state.PDFPreset = preset
		err := store.Save(state)
		if preset == "" || preset == "unknown" {
			if state.Valid() || !errors.Is(err, ErrCorruptPreferences) {
				t.Fatalf("accepted invalid PDF preset %q: %v", preset, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("saving preset %q: %v", preset, err)
		}
		if got, err := store.Load(); err != nil || got.PDFPreset != preset {
			t.Fatalf("loading preset %q: %+v, %v", preset, got, err)
		}
	}
}

func TestPreferencesStoreRejectsCorruptValuesAndExistingBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "settings.json")
	store := PreferencesStore{Path: path}
	for _, state := range []Preferences{
		{Version: CurrentPreferencesVersion + 1, SourceSize: 16, ReadingSize: 16, LineSpacing: "standard", EditorWidth: "standard", ReadingTheme: "standard", Language: "system", UITextSize: "medium", PDFPreset: "standard"},
		{Version: 0, SourceSize: 16, ReadingSize: 16, ReadingTheme: "standard"},
		{Version: 1, SourceSize: 11, ReadingSize: 16, ReadingTheme: "standard", Language: "system", UITextSize: "medium", PDFPreset: "standard"},
		{Version: 1, SourceSize: 16, ReadingSize: 33, ReadingTheme: "standard", Language: "system", UITextSize: "medium", PDFPreset: "standard"},
		{Version: 1, SourceSize: 16, ReadingSize: 16, ReadingTheme: "unknown"},
		{Version: 1, SourceSize: 16, ReadingSize: 16, ReadingTheme: "standard", Language: "unknown"},
		{Version: 1, SourceSize: 16, ReadingSize: 16, ReadingTheme: "standard", UITextSize: "huge"},
	} {
		if err := store.Save(state); !errors.Is(err, ErrCorruptPreferences) {
			t.Fatalf("invalid settings %+v accepted: %v", state, err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("invalid settings created file: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte(`{"version":1,"sourceSize":16,"readingSize":16,"readingTheme":"standard","unexpected":true}`)
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("unknown setting field=%v", err)
	}
	if err := store.Save(DefaultPreferences()); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("corrupt file overwritten: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, corrupt) {
		t.Fatalf("corrupt bytes changed: %q, %v", data, err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte{'x'}, maxPreferencesBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("oversized settings=%v", err)
	}
}

func TestPreferencesAllActionsCustomShortcutsExceedLegacy4KiBLimit(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	state := DefaultPreferences()
	state.Dark = true
	state.AppearanceMode = "system"
	state.ShowTitleExt = true
	state.AutoSave = true
	state.TypewriterMode = true
	state.FocusMode = true
	state.HideFormatBar = true
	state.HideCodeLineNumbers = true
	state.DisableCodeWrap = true
	state.ShowTabNumbers = true
	state.AlwaysShowTabs = true
	state.AutoCheckUpdates = true
	state.AutoUpdate = true
	state.UpdateChannel = "stable"
	state.PDFHeader = true
	state.PDFFooter = true
	state.HidePDFTOC = true
	state.PDFEmojiFallback = true
	state.PDFDisableSystemSerif = true
	state.PDFPreset = "academic"
	state.ReadingTheme = "custom:" + strings.Repeat("t", 64)
	state.RichCopyTheme = "wechat-blue"
	state.BodyFont = "serif"
	state.WikiLinkStyle = "wikilink"
	state.CJKVisualSpacing = true
	state.PunctCompression = "edges"
	state.SmartPunctuation = true
	state.DisableSpellCheck = true
	state.Labs = LabsFlags{Graph: true, GhostText: true, MCPServer: true, CSVGrid: true, FocusTimer: true}
	state.WritingGoalWords = 50000
	actions := keybindings.Actions()
	// Bind every action to a distinct multi-modifier chord so the JSON payload
	// exceeds the legacy 4096-byte ceiling while staying well under 16 KiB.
	pool := make([]keymap.Chord, 0, 192)
	modSets := []gfx.Modifiers{
		keymap.Primary | gfx.ModifierAlt | gfx.ModifierShift,
		keymap.Primary | gfx.ModifierControl | gfx.ModifierAlt | gfx.ModifierShift,
		keymap.Primary | gfx.ModifierAlt,
		gfx.ModifierAlt | gfx.ModifierShift,
	}
	namedKeys := []gfx.Key{
		gfx.KeyBackspace, gfx.KeyDelete, gfx.KeyPageUp, gfx.KeyPageDown,
		gfx.KeyHome, gfx.KeyEnd, gfx.KeyInsert, gfx.KeyF10, gfx.KeyF11, gfx.KeyF12,
		gfx.KeyF1, gfx.KeyF2, gfx.KeyF3, gfx.KeyF4, gfx.KeyF5, gfx.KeyF6, gfx.KeyF7, gfx.KeyF8, gfx.KeyF9,
	}
	for _, mods := range modSets {
		for _, k := range namedKeys {
			pool = append(pool, keymap.Chord{Modifiers: mods, Key: k})
		}
		for ch := byte('a'); ch <= 'z'; ch++ {
			pool = append(pool, keymap.Chord{Modifiers: mods, Char: ch})
		}
		for ch := byte('0'); ch <= '9'; ch++ {
			pool = append(pool, keymap.Chord{Modifiers: mods, Char: ch})
		}
	}
	nextChord := 0
	for _, action := range actions {
		bound := false
		for nextChord < len(pool) {
			candidate, err := state.Shortcuts.Bind(action, pool[nextChord])
			nextChord++
			if err == nil {
				state.Shortcuts = candidate
				bound = true
				break
			}
		}
		if !bound {
			t.Fatalf("could not find unique chord for action %q", action)
		}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= 4<<10 {
		t.Fatalf("expected full custom shortcut payload > 4096 bytes, got %d", len(raw))
	}
	if err := store.Save(state); err != nil {
		t.Fatalf("Save with %d-byte custom shortcuts failed: %v", len(raw), err)
	}
	loaded, err := store.Load()
	if err != nil || loaded != state {
		t.Fatalf("Load roundtrip failed: err=%v equal=%v", err, loaded == state)
	}
}

func TestPreferencesStoreRejectsSymlinkAndLooseDirectory(t *testing.T) {
	root := t.TempDir()
	private := filepath.Join(root, "private")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(private, "settings.json")
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	store := PreferencesStore{Path: path}
	if _, err := store.Load(); !errors.Is(err, ErrUnsafePreferencesPath) {
		t.Fatalf("symlink load=%v", err)
	}
	if err := store.Save(DefaultPreferences()); !errors.Is(err, ErrUnsafePreferencesPath) {
		t.Fatalf("symlink save=%v", err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "private" {
		t.Fatalf("outside file changed: %q, %v", data, err)
	}
	if runtime.GOOS != "windows" {
		loose := filepath.Join(root, "loose")
		if err := os.Mkdir(loose, 0755); err != nil {
			t.Fatal(err)
		}
		if err := (PreferencesStore{Path: filepath.Join(loose, "settings.json")}).Save(DefaultPreferences()); !errors.Is(err, ErrUnsafePreferencesPath) {
			t.Fatalf("loose directory accepted=%v", err)
		}
	}
}

func TestPreferencesStoreRefusesWidePermissionExistingFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced via chmod on Windows NTFS")
	}
	root := t.TempDir()
	private := filepath.Join(root, "private")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(private, "settings.json")
	data := []byte(`{"version":1,"dark":false,"sourceSize":16,"readingSize":16,"readingTheme":"standard"}`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	store := PreferencesStore{Path: path}
	if _, err := store.Load(); !errors.Is(err, ErrUnsafePreferencesPath) {
		t.Fatalf("wide-permission file loaded: %v", err)
	}
	if err := store.Save(DefaultPreferences()); !errors.Is(err, ErrUnsafePreferencesPath) {
		t.Fatalf("wide-permission file overwritten: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("wide-permission bytes changed: %q, %v", got, err)
	}
}

func TestPreferencesStoreRejectsParentSwappedBeforeOpen(t *testing.T) {
	parent := t.TempDir()
	private := filepath.Join(parent, "private")
	outside := filepath.Join(parent, "outside")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outside, 0700); err != nil {
		t.Fatal(err)
	}
	store := PreferencesStore{Path: filepath.Join(private, "settings.json")}
	err := store.save(DefaultPreferences(), func() {
		if err := os.Rename(private, filepath.Join(parent, "old-private")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, private); err != nil {
			t.Fatal(err)
		}
	})
	if !errors.Is(err, ErrUnsafePreferencesPath) {
		t.Fatalf("swapped parent=%v", err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("outside directory changed: %v, %v", entries, err)
	}
}

func TestPreferencesShortcutStyleRoundTripsAndKeepsUserBindings(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	prefs := DefaultPreferences().WithShortcutStyle("typora")
	highlight := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'}
	var err error
	prefs.Shortcuts, err = prefs.Shortcuts.Bind(keybindings.FormatHighlight, highlight)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.ShortcutStyle != "typora" || loaded.Shortcuts.Style() != keybindings.StyleTypora || loaded.Shortcuts != prefs.Shortcuts {
		t.Fatalf("style did not reload: %+v, %v", loaded.ShortcutStyle, err)
	}
	back := loaded.WithShortcutStyle("")
	if err := store.Save(back); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(store.Path)
	if bytes.Contains(data, []byte("shortcutStyle")) || bytes.Contains(data, []byte(`""`)) && bytes.Contains(data, []byte(`"format.italic"`)) {
		t.Fatalf("default style or yields were written: %s", data)
	}
	again, err := store.Load()
	if err != nil || again.Shortcuts.Style() != keybindings.StyleDefault || again.Shortcuts.Resolve(sessionKeyEvent(gfx.KeyEvent{Text: "k", Modifiers: highlight.Modifiers}), keybindings.ContextMarkdown) != keybindings.FormatHighlight {
		t.Fatalf("switching back lost the user binding: %v", err)
	}
}

func TestPreferencesShortcutFieldOrderAndUnknownStyle(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := store.Save(DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(store.Path)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	body := strings.TrimSuffix(strings.TrimSpace(string(data)), "}")
	before := body + `,"shortcutStyle":"vscode","shortcuts":{"format.bold":"primary+alt+k"}}`
	after := body + `,"shortcuts":{"format.bold":"primary+alt+k"},"shortcutStyle":"vscode"}`
	var results []Preferences
	for _, sample := range []string{before, after} {
		if err := os.WriteFile(store.Path, []byte(sample), 0600); err != nil {
			t.Fatal(err)
		}
		loaded, err := store.Load()
		if err != nil {
			t.Fatalf("field order broke loading: %v", err)
		}
		results = append(results, loaded)
	}
	if results[0] != results[1] || results[0].Shortcuts.Style() != keybindings.StyleVSCode {
		t.Fatal("field order changed the loaded shortcuts")
	}
	future := body + `,"shortcutStyle":"obsidian"}`
	if err := os.WriteFile(store.Path, []byte(future), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.ShortcutStyle != "obsidian" || loaded.Shortcuts.Style() != keybindings.StyleDefault {
		t.Fatalf("unknown style = %q, %v", loaded.ShortcutStyle, err)
	}
	loaded.Dark = !loaded.Dark
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	written, _ := os.ReadFile(store.Path)
	if !bytes.Contains(written, []byte(`"shortcutStyle":"obsidian"`)) {
		t.Fatalf("unknown style was not written back: %s", written)
	}
}

func TestPreferencesLegacyFileStabilizesAfterSecondSave(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	legacy := `{"version":1,"sourceSize":16,"readingSize":16,"lineSpacing":"standard","editorWidth":"standard","readingTheme":"standard","language":"system","uiTextSize":"medium","tableAutoWidth":true,"codeTabSize":4,"autoCheckUpdates":false,"pdf_header":false,"pdf_footer":false,"pdf_preset":"standard","shortcuts":{"format.highlight":"primary+shift+h"}}`
	if err := os.MkdirAll(filepath.Dir(store.Path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := store.Load()
	if err != nil {
		t.Fatalf("legacy file did not load: %v", err)
	}
	chord := sessionKeyEvent(gfx.KeyEvent{Text: "h", Modifiers: keymap.Primary | gfx.ModifierShift})
	if first.Shortcuts.Resolve(chord, keybindings.ContextMarkdown) != keybindings.FormatHighlight || first.Shortcuts.Resolve(chord, keybindings.ContextTable) != keybindings.TableColumnLeft {
		t.Fatal("the shared legacy key lost an owner")
	}
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	once, _ := os.ReadFile(store.Path)
	second, err := store.Load()
	if err != nil || second != first {
		t.Fatalf("first save changed meaning: %v", err)
	}
	if err := store.Save(second); err != nil {
		t.Fatal(err)
	}
	twice, _ := os.ReadFile(store.Path)
	if !bytes.Equal(once, twice) {
		t.Fatalf("second save changed bytes:\n%s\n%s", once, twice)
	}
}

// The Typora-only Primary+Enter sharing applies to inherited keys; storage
// keeps the fixed shared list after a style switch and reload.
func TestPreferencesStyleSharedKeyReloadsWithFixedStorageList(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	prefs := DefaultPreferences().WithShortcutStyle("typora")
	enter := keymap.Chord{Modifiers: keymap.Primary, Key: gfx.KeyEnter}
	var err error
	prefs.Shortcuts, err = prefs.Shortcuts.Bind(keybindings.TableRowBelow, enter)
	if err != nil {
		t.Fatalf("recording the style-shared key failed: %v", err)
	}
	if _, err := prefs.Shortcuts.Bind(keybindings.CodeExit, enter); err == nil {
		t.Fatal("a second stored binding on the style-shared key was accepted")
	}
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded != prefs {
		t.Fatalf("style-shared binding did not reload: %v", err)
	}
	event := sessionKeyEvent(gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: keymap.Primary})
	if loaded.Shortcuts.Resolve(event, keybindings.ContextTable) != keybindings.TableRowBelow || loaded.Shortcuts.Resolve(event, keybindings.ContextCode) != keybindings.CodeExit {
		t.Fatal("reloaded Typora shared key lost an owner")
	}
	data, _ := os.ReadFile(store.Path)
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(data, &raw)
	raw["shortcuts"] = json.RawMessage(`{"table.row_below":"primary+enter","code.exit":"primary+enter"}`)
	both, _ := json.Marshal(raw)
	if err := os.WriteFile(store.Path, both, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("two stored bindings on the style-shared key loaded: %v", err)
	}
}

// A newer version may name its style with any characters; the name is kept
// and written back, and the shortcuts use the default style meanwhile.
func TestPreferencesKeepAnyUnknownStyleName(t *testing.T) {
	for _, name := range []string{"future-v2.0", "VSCode.Next", "思源", strings.Repeat("long-style-", 8)} {
		store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
		prefs := DefaultPreferences().WithShortcutStyle(name)
		if err := store.Save(prefs); err != nil {
			t.Fatalf("%q: save: %v", name, err)
		}
		loaded, err := store.Load()
		if err != nil || loaded.ShortcutStyle != name || loaded.Shortcuts.Style() != keybindings.StyleDefault {
			t.Fatalf("%q: loaded %q, %v", name, loaded.ShortcutStyle, err)
		}
	}
}

// Restored preferences keep the version check of a stored file: a missing,
// zero, negative or future version is refused before it is migrated.
func TestPreferencesRestorableRejectsVersionsOutsideRange(t *testing.T) {
	good := DefaultPreferences()
	raw, _ := json.Marshal(good)
	for _, version := range []string{"", "0", "-1", strconv.Itoa(CurrentPreferencesVersion + 1)} {
		var fields map[string]any
		_ = json.Unmarshal(raw, &fields)
		if version == "" {
			delete(fields, "version")
		} else {
			fields["version"], _ = strconv.Atoi(version)
		}
		data, _ := json.Marshal(fields)
		var prefs Preferences
		if err := json.Unmarshal(data, &prefs); err != nil {
			t.Fatal(err)
		}
		if _, err := prefs.Restorable(); !errors.Is(err, ErrCorruptPreferences) {
			t.Errorf("version %q restored: %v", version, err)
		}
	}
	old := good
	old.Version = 1
	restored, err := old.WithShortcutStyle("typora").Restorable()
	if err != nil || restored.Version != CurrentPreferencesVersion || restored.Shortcuts.Style() != keybindings.StyleTypora {
		t.Fatalf("a known older version did not migrate: %+v, %v", restored.Version, err)
	}
}

// An unknown style name is kept whatever its characters, within a loose
// bound: overlong names and control characters mark the file as corrupt.
func TestPreferencesStyleNameBound(t *testing.T) {
	for _, name := range []string{strings.Repeat("x", 129), "bad\nname", "tab\tname", "nul\x00"} {
		if DefaultPreferences().WithShortcutStyle(name).Valid() {
			t.Errorf("%q was accepted", name)
		}
	}
	for _, name := range []string{strings.Repeat("x", 128), "Future Style 2.0", "思源·笔记"} {
		if !DefaultPreferences().WithShortcutStyle(name).Valid() {
			t.Errorf("%q was rejected", name)
		}
	}
}

// A corrupt preference file does not stop a snapshot: a restore may replace
// it, and a rollback writes its bytes back. Without a file the rollback
// removes the one the restore wrote.
func TestPreferencesSnapshotCorruptAndAbsent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store := PreferencesStore{Path: filepath.Join(dir, "settings.json")}
	absent := store.Snapshot()
	if absent.Unreadable() != nil || !absent.Exact() {
		t.Fatalf("absent snapshot: %v", absent.Unreadable())
	}
	if err := store.Save(DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	if err := store.RestoreSnapshot(absent); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the file the restore wrote is still there: %v", err)
	}

	corrupt := []byte(`{"version":1,"unknownField":true}`)
	if err := os.WriteFile(store.Path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	snapshot := store.Snapshot()
	if !errors.Is(snapshot.Unreadable(), ErrCorruptPreferences) || !snapshot.Exact() {
		t.Fatalf("corrupt snapshot: %v exact=%v", snapshot.Unreadable(), snapshot.Exact())
	}
	if err := store.Save(DefaultPreferences()); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("setup: Save replaced a corrupt file: %v", err)
	}
	if err := store.PrepareRestore(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(DefaultPreferences()); err != nil {
		t.Fatalf("the restore could not replace the corrupt file: %v", err)
	}
	if err := store.RestoreSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(store.Path); !bytes.Equal(data, corrupt) {
		t.Fatalf("the corrupt bytes are not back: %s", data)
	}
	// A file changed after the snapshot is not removed.
	if err := os.WriteFile(store.Path, []byte(`{"other":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.PrepareRestore(snapshot); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("a changed file was removed: %v", err)
	}
}

// H50: Preferences v4 -> v5 safe migration for S1-S5 on StyleDefault and no-op
// on Typora/VSCode presets via PreferencesStore.Load and Restorable.
func TestPreferencesV4ToV5SearchShortcutMigration(t *testing.T) {
	pf := keymap.Chord{Modifiers: keymap.Primary, Char: 'f'}
	pAltF := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'f'}
	pAltK := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'}
	pShiftO := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierShift, Char: 'o'}

	basePayload := `"sourceSize":16,"readingSize":16,"lineSpacing":"standard","editorWidth":"standard","readingTheme":"standard","language":"system","uiTextSize":"medium","tableAutoWidth":true,"codeTabSize":4,"pdf_preset":"standard"`

	cases := []struct {
		name           string
		version        int
		style          string
		shortcutsJSON  string
		wantDoc        keymap.Chord
		wantDocAbsent  bool
		wantFile       keymap.Chord
		wantFileAbsent bool
		wantBold       keymap.Chord
		wantZeroOv     bool
	}{
		{
			name:       "S1_default_empty",
			version:    4,
			wantDoc:    pf,
			wantFile:   pAltF,
			wantZeroOv: true,
		},
		{
			name:          "S2_custom_search_document",
			version:       4,
			shortcutsJSON: `{"search.document":"primary+alt+k"}`,
			wantDoc:       pAltK,
			wantFile:      pAltF,
		},
		{
			name:           "S3_disabled_search_filename",
			version:        4,
			shortcutsJSON:  `{"search.filename":""}`,
			wantDoc:        pf,
			wantFileAbsent: true,
		},
		{
			name:          "S4_third_party_holds_primary_alt_f",
			version:       4,
			shortcutsJSON: `{"search.document":"primary+alt+k","format.bold":"primary+alt+f"}`,
			wantDoc:       pAltK,
			wantFile:      pf,
			wantBold:      pAltF,
		},
		{
			name:          "S5_third_party_holds_primary_f",
			version:       4,
			shortcutsJSON: `{"search.filename":"primary+alt+k","format.bold":"primary+f"}`,
			wantDoc:       pAltF,
			wantFile:      pAltK,
			wantBold:      pf,
		},
		{
			name:           "typora_preset_noop",
			version:        4,
			style:          "typora",
			shortcutsJSON:  `{"search.document":"primary+alt+k","format.bold":"primary+alt+f"}`,
			wantDoc:        pAltK,
			wantFileAbsent: true,
			wantBold:       pAltF,
		},
		{
			name:          "vscode_preset_noop",
			version:       4,
			style:         "vscode",
			shortcutsJSON: `{"search.filename":"primary+alt+k","format.bold":"primary+f"}`,
			wantDocAbsent: true,
			wantFile:      pAltK,
			wantBold:      pf,
		},
		{
			name:           "v5_already_migrated_noop",
			version:        5,
			shortcutsJSON:  `{"search.document":"primary+alt+k","format.bold":"primary+alt+f"}`,
			wantDoc:        pAltK,
			wantFileAbsent: true,
			wantBold:       pAltF,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "private")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			store := PreferencesStore{Path: filepath.Join(dir, "settings.json")}
			var sb strings.Builder
			sb.WriteString(`{"version":`)
			sb.WriteString(strconv.Itoa(tc.version))
			sb.WriteString(`,`)
			sb.WriteString(basePayload)
			if tc.style != "" {
				sb.WriteString(`,"shortcutStyle":"`)
				sb.WriteString(tc.style)
				sb.WriteString(`"`)
			}
			if tc.shortcutsJSON != "" {
				sb.WriteString(`,"shortcuts":`)
				sb.WriteString(tc.shortcutsJSON)
			}
			sb.WriteString(`}`)
			payload := []byte(sb.String())
			if err := os.WriteFile(store.Path, payload, 0600); err != nil {
				t.Fatal(err)
			}

			loaded, err := store.Load()
			if err != nil {
				t.Fatalf("Load() failed: %v", err)
			}
			if loaded.Version != CurrentPreferencesVersion {
				t.Fatalf("Version = %d, want %d", loaded.Version, CurrentPreferencesVersion)
			}
			if !loaded.Valid() || loaded.Shortcuts.Validate() != nil {
				t.Fatalf("migrated preferences invalid: valid=%v validate=%v", loaded.Valid(), loaded.Shortcuts.Validate())
			}
			if tc.wantZeroOv && !loaded.Shortcuts.IsZero() {
				t.Fatalf("expected zero overrides, got count=%d", loaded.Shortcuts.Count())
			}
			if tc.style == "" && tc.version < 5 {
				if loaded.Shortcuts.ConflictCount() != 0 {
					t.Fatalf("StyleDefault v4->v5 introduced %d conflicts", loaded.Shortcuts.ConflictCount())
				}
				if got := loaded.Shortcuts.Chords(keybindings.ViewOutline); len(got) != 1 || got[0] != pShiftO {
					t.Fatalf("ViewOutline changed: got=%v want=[%v]", got, pShiftO)
				}
			}
			gotDoc := loaded.Shortcuts.Chords(keybindings.SearchDocument)
			if tc.wantDocAbsent {
				if len(gotDoc) != 0 {
					t.Fatalf("SearchDocument = %v, want empty", gotDoc)
				}
			} else if len(gotDoc) != 1 || gotDoc[0] != tc.wantDoc {
				t.Fatalf("SearchDocument = %v, want [%v]", gotDoc, tc.wantDoc)
			}
			gotFile := loaded.Shortcuts.Chords(keybindings.SearchFilename)
			if tc.wantFileAbsent {
				if len(gotFile) != 0 {
					t.Fatalf("SearchFilename = %v, want empty", gotFile)
				}
			} else if len(gotFile) != 1 || gotFile[0] != tc.wantFile {
				t.Fatalf("SearchFilename = %v, want [%v]", gotFile, tc.wantFile)
			}
			if tc.wantBold != (keymap.Chord{}) {
				if gotBold := loaded.Shortcuts.Chords(keybindings.FormatBold); len(gotBold) != 1 || gotBold[0] != tc.wantBold {
					t.Fatalf("FormatBold = %v, want [%v]", gotBold, tc.wantBold)
				}
			}

			// Verify Save + reload round-trip stabilizes cleanly at Version 5.
			if err := store.Save(loaded); err != nil {
				t.Fatalf("Save() migrated preferences failed: %v", err)
			}
			reloaded, err := store.Load()
			if err != nil || reloaded != loaded {
				t.Fatalf("reload mismatch: err=%v equal=%v", err, reloaded == loaded)
			}

			// Verify Restorable() produces the exact same migrated preferences.
			var decoded Preferences
			if err := json.Unmarshal(payload, &decoded); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			restored, err := decoded.Restorable()
			if err != nil || restored != loaded {
				t.Fatalf("Restorable() mismatch: err=%v equal=%v", err, restored == loaded)
			}
		})
	}
}

func TestPreferencesWritingGoalModeAndTypographyFieldsRoundTripAndValidation(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	defaults := DefaultPreferences()
	if defaults.WritingGoalMode != "" || defaults.TypographyPanguSpace || defaults.TypographyQuoteStyle != "" {
		t.Fatalf("unexpected non-zero defaults: %+v", defaults)
	}
	if err := store.Save(defaults); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, omitted := range []string{`"writingGoalMode"`, `"typographyPanguSpace"`, `"typographyQuoteStyle"`} {
		if bytes.Contains(raw, []byte(omitted)) {
			t.Fatalf("zero-value field %s should be omitted from JSON: %s", omitted, raw)
		}
	}

	for _, mode := range []string{"", "total", "daily"} {
		for _, pangu := range []bool{false, true} {
			for _, quote := range []string{"", "keep", "curly", "corner"} {
				want := DefaultPreferences()
				want.WritingGoalMode = mode
				want.TypographyPanguSpace = pangu
				want.TypographyQuoteStyle = quote
				if !want.Valid() {
					t.Fatalf("valid fields rejected: mode=%q pangu=%v quote=%q", mode, pangu, quote)
				}
				if err := store.Save(want); err != nil {
					t.Fatalf("save failed: mode=%q pangu=%v quote=%q: %v", mode, pangu, quote, err)
				}
				got, err := store.Load()
				if err != nil || got != want {
					t.Fatalf("round-trip failed: mode=%q pangu=%v quote=%q got=%+v err=%v", mode, pangu, quote, got, err)
				}
			}
		}
	}

	for _, badMode := range []string{"weekly", "Total", "DAILY", "session"} {
		bad := DefaultPreferences()
		bad.WritingGoalMode = badMode
		if bad.Valid() || !errors.Is(store.Save(bad), ErrCorruptPreferences) {
			t.Fatalf("accepted invalid WritingGoalMode=%q", badMode)
		}
	}
	for _, badQuote := range []string{"straight", "Corner", "CURLY", "cjk"} {
		bad := DefaultPreferences()
		bad.TypographyQuoteStyle = badQuote
		if bad.Valid() || !errors.Is(store.Save(bad), ErrCorruptPreferences) {
			t.Fatalf("accepted invalid TypographyQuoteStyle=%q", badQuote)
		}
	}
}
