package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"markstack/internal/session"
)

func TestGlobalAndWorkspaceThemesPrecedenceAndRefresh(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	directory, err := store.Directory()
	if err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(directory, "themes")
	workspace := t.TempDir()
	local := filepath.Join(workspace, ".markstack", "themes")
	write := func(dir, slug, name string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, slug+".json")
		if err := os.WriteFile(path, []byte(`{"name":"`+name+`","light":{"paper":"#ffffff","ink":"#111111"}}`), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	globalPath := write(global, "global", "Global Theme")
	write(global, "shared", "Global Shared")
	write(local, "shared", "Workspace Shared")
	if themes := state.chrome.workspaceThemes(state.session.Root, state.settingsStore); len(themes) != 2 {
		t.Fatalf("global themes require an unrelated workspace: %+v", themes)
	}
	state.session.Root = workspace
	themes := state.chrome.workspaceThemes(state.session.Root, state.settingsStore)
	if len(themes) != 2 || !slices.ContainsFunc(themes, func(pack CustomThemePack) bool { return pack.Key == "custom:shared" && pack.Name == "Workspace Shared" }) {
		t.Fatalf("workspace must override a global slug without changing its key: %+v", themes)
	}
	before, err := os.Stat(global)
	if err != nil {
		t.Fatal(err)
	}
	write(global, "global", "Edited Theme")
	stamp := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(globalPath, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(global, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	themes = state.chrome.workspaceThemes(state.session.Root, state.settingsStore)
	if !slices.ContainsFunc(themes, func(pack CustomThemePack) bool { return pack.Name == "Edited Theme" }) {
		t.Fatal("editing a theme in place did not refresh the cached cards")
	}
	commands := state.paletteCtrl().commands()
	if !slices.ContainsFunc(commands, func(entry paletteEntry) bool { return entry.en == "Custom Theme: Edited Theme" }) {
		t.Fatal("the command palette did not consume the same refreshed themes")
	}
	state.openSettingsSection(settingsGeneral)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, themeDirectoryID)
	if revealed, ok := driver.LastRevealedPath(); !ok || filepath.Clean(revealed) != filepath.Clean(global) {
		t.Fatalf("theme directory did not open safely: %q %t", revealed, ok)
	}
	if raw, err := os.ReadFile(globalPath); err != nil || string(raw) == "" {
		t.Fatal("opening themes overwrote a user file")
	}
}
