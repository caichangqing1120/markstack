package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
)

func detachedPair(t *testing.T) (primary, detached *model, store session.PreferencesStore) {
	t.Helper()
	// A driver keeps native calls (appearance) inside the test runtime.
	primary, _ = testDriver(t)
	store = session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	// Set the store directly: enablePreferences also applies the native
	// appearance, which needs the platform's main thread.
	primary.settingsStore = &store
	if err := store.Save(primary.preferences); err != nil {
		t.Fatal(err)
	}
	detached = newDetachedWindowModel(primary)
	t.Cleanup(detached.shutdownBackground)
	return primary, detached, store
}

func TestDetachedWindowShortcutWritesKeepOtherWindowsPreferences(t *testing.T) {
	primary, detached, store := detachedPair(t)
	// B changes the font size, then A switches style: both survive.
	next := detached.preferences
	next.ReadingSize = session.DefaultFontSize + 4
	detached.changeSettings(next)
	if detached.settingsError != "" {
		t.Fatal(detached.settingsError)
	}
	if !primary.shortcutCtrl().setStyle(keybindings.StyleTypora) {
		t.Fatal(primary.settingsError)
	}
	loaded, err := store.Load()
	if err != nil || loaded.ReadingSize != session.DefaultFontSize+4 || loaded.ShortcutStyle != "typora" {
		t.Fatalf("style write lost B's font size: size=%d style=%q %v", loaded.ReadingSize, loaded.ShortcutStyle, err)
	}
	if detached.preferences.Shortcuts.Style() != keybindings.StyleTypora {
		t.Fatal("the other window did not get the new style")
	}
	// A records a key, then B saves an ordinary preference from its copy:
	// the key and style stay.
	custom := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'}
	bound, err := primary.preferences.Shortcuts.Bind(keybindings.FormatHighlight, custom)
	if err != nil {
		t.Fatal(err)
	}
	if !changeShortcutsForTest(primary, bound) {
		t.Fatal(primary.settingsError)
	}
	stale := detached.preferences
	stale.ShortcutStyle, stale.Shortcuts = "", keybindings.Overrides{}
	detached.preferences = stale
	ordinary := detached.preferences
	ordinary.Dark = !ordinary.Dark
	ordinary.ShortcutStyle, ordinary.Shortcuts = stale.ShortcutStyle, stale.Shortcuts
	detached.changeSettings(ordinary)
	loaded, err = store.Load()
	if err != nil || loaded.ShortcutStyle != "typora" || !loaded.Shortcuts.Customized(keybindings.FormatHighlight) {
		t.Fatalf("an ordinary save from an old copy wrote shortcuts back: %q %v", loaded.ShortcutStyle, err)
	}
	if detached.preferences.Shortcuts.ResolveChord(custom, keybindings.ContextMarkdown) != keybindings.FormatHighlight {
		t.Fatal("the other window does not dispatch the new key")
	}
}

func TestDetachedWindowShortcutWriteFailureKeepsBothWindows(t *testing.T) {
	primary, detached, store := detachedPair(t)
	primary.changeSettings(primary.preferences)
	if err := os.WriteFile(store.Path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if primary.shortcutCtrl().setStyle(keybindings.StyleTypora) {
		t.Fatal("a failed write reported success")
	}
	if primary.preferences.Shortcuts.Style() != keybindings.StyleDefault || detached.preferences.Shortcuts.Style() != keybindings.StyleDefault || primary.settingsError == "" {
		t.Fatal("a failed style write changed a window")
	}
}

func TestSyncRestoreAppliesShortcutsToTheWholeGroup(t *testing.T) {
	primary, detached, _ := detachedPair(t)
	remote := primary.preferences.WithShortcutStyle("vscode")
	var err error
	remote.Shortcuts, err = remote.Shortcuts.Bind(keybindings.FormatBold, keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'k'})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(remote)
	if err := primary.syncCoord().applyRestoredFiles(map[string][]byte{syncPreferencesPath: raw}); err != nil {
		t.Fatal(err)
	}
	for _, window := range []*model{primary, detached} {
		if window.preferences.Shortcuts.Style() != keybindings.StyleVSCode || !window.preferences.Shortcuts.Customized(keybindings.FormatBold) {
			t.Fatal("a window kept the old shortcuts after restore")
		}
	}
	// A remote file with cross-platform and unknown-style content restores.
	future := `{"version":` + jsonInt(session.CurrentPreferencesVersion) + `,"sourceSize":16,"readingSize":16,"lineSpacing":"standard","editorWidth":"standard","readingTheme":"standard","language":"system","uiTextSize":"medium","tableAutoWidth":true,"codeTabSize":4,"autoCheckUpdates":false,"pdf_header":false,"pdf_footer":false,"pdf_preset":"standard","shortcutStyle":"obsidian","shortcuts":{"format.italic":"primary+ctrl+i","format.quote":"primary+shift+q"}}`
	if err := primary.syncCoord().applyRestoredFiles(map[string][]byte{syncPreferencesPath: []byte(future)}); err != nil {
		t.Fatalf("restore with paused bindings aborted: %v", err)
	}
	if primary.preferences.ShortcutStyle != "obsidian" || primary.preferences.Shortcuts.Count() != 2 {
		t.Fatal("restore lost the unknown style or paused bindings")
	}
}

func jsonInt(value int) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func syncShortcutModel(t *testing.T) *model {
	t.Helper()
	state := syncSafetyModel(t)
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	state.settingsStore = &store
	if err := store.Save(state.preferences); err != nil {
		t.Fatal(err)
	}
	state.sync.cfg.SyncPreferences = true
	return state
}

// The snapshot a sync collected no longer matches: the local shortcut change
// stays, remote preferences are skipped, and the preference baseline goes
// back to its value at the start, on both the delta and the full restore.
func TestSyncSkipsPreferencesChangedDuringSyncAndKeepsBaseline(t *testing.T) {
	for _, path := range []string{"delta", "restore"} {
		for _, hadBaseline := range []bool{true, false} {
			name := path + "/no-baseline"
			if hadBaseline {
				name = path + "/baseline"
			}
			t.Run(name, func(t *testing.T) {
				state := syncShortcutModel(t)
				collected, err := state.syncCoord().preferenceSnapshot()
				if err != nil {
					t.Fatal(err)
				}
				started := map[string]string{"workspace/a.md": "a"}
				if hadBaseline {
					started[syncPreferencesPath] = "before"
				}
				// The user switches style while the sync runs.
				if !state.shortcutCtrl().setStyle(keybindings.StyleTypora) {
					t.Fatal(state.settingsError)
				}
				remote := session.DefaultPreferences().WithShortcutStyle("vscode")
				remoteRaw, _ := json.Marshal(remote)
				data := syncOpResult{
					key:      syncOperationKey(state),
					local:    map[string][]byte{syncPreferencesPath: collected},
					baseline: started,
				}
				if path == "delta" {
					data.merged = &syncbackup.MergeResult{
						ToWriteLocal: map[string][]byte{syncPreferencesPath: remoteRaw},
						NextBaseline: map[string]string{syncPreferencesPath: "remote", "workspace/a.md": "a2"},
					}
				} else {
					data.restored = map[string][]byte{syncPreferencesPath: remoteRaw}
				}
				ch := make(chan panelScanResult[syncOpResult], 1)
				ch <- panelScanResult[syncOpResult]{data: data}
				state.sync.scan.ready = ch
				state.syncCoord().drainSync()
				if state.preferences.Shortcuts.Style() != keybindings.StyleTypora {
					t.Fatal("remote preferences replaced the local shortcut change")
				}
				got, has := state.sync.syncStateData.Baseline[syncPreferencesPath]
				if hadBaseline && (!has || got != "before") || !hadBaseline && has {
					t.Fatalf("preference baseline = %q, %v", got, has)
				}
				if path == "delta" && state.sync.syncStateData.Baseline["workspace/a.md"] != "a2" {
					t.Fatal("workspace baseline was not advanced")
				}
			})
		}
	}
}

// With nothing changed locally the remote preferences apply as before, and
// the next sync after a skip compares again instead of treating the old
// remote as synchronized.
func TestSyncAppliesUnchangedPreferencesAndComparesAgainAfterSkip(t *testing.T) {
	state := syncShortcutModel(t)
	collected, _ := state.syncCoord().preferenceSnapshot()
	remote := state.preferences.WithShortcutStyle("vscode")
	remoteRaw, _ := json.Marshal(remote)
	ch := make(chan panelScanResult[syncOpResult], 1)
	ch <- panelScanResult[syncOpResult]{data: syncOpResult{
		key:      syncOperationKey(state),
		local:    map[string][]byte{syncPreferencesPath: collected},
		baseline: map[string]string{},
		merged: &syncbackup.MergeResult{
			ToWriteLocal: map[string][]byte{syncPreferencesPath: remoteRaw},
			NextBaseline: map[string]string{syncPreferencesPath: "remote"},
		},
	}}
	state.sync.scan.ready = ch
	state.syncCoord().drainSync()
	if state.preferences.Shortcuts.Style() != keybindings.StyleVSCode || state.sync.syncStateData.Baseline[syncPreferencesPath] != "remote" {
		t.Fatal("unchanged local preferences did not take the remote ones")
	}
	// After a skip the baseline still holds the start value, so the next
	// merge sees the local change and keeps it instead of fast-forwarding
	// to the old remote preferences.
	local, _ := state.syncCoord().preferenceSnapshot()
	oldRemote := []byte("{\"old\":true}\n")
	started := map[string]string{syncPreferencesPath: syncbackup.ContentHash(oldRemote)}
	merged := syncbackup.MergeTrees(started, map[string][]byte{syncPreferencesPath: local}, map[string][]byte{syncPreferencesPath: oldRemote}, true, syncbackup.RemoteTreeMeta{}, "d", "d", time.Time{})
	if _, pulled := merged.ToWriteLocal[syncPreferencesPath]; pulled || string(merged.MergedRemote[syncPreferencesPath]) != string(local) {
		t.Fatal("the next sync treated the old remote preferences as synchronized")
	}
}

func TestSyncSnapshotUsesGroupShortcutsWithoutWorkspace(t *testing.T) {
	state := syncShortcutModel(t)
	state.session.Root = ""
	detached := newDetachedWindowModel(state)
	t.Cleanup(detached.shutdownBackground)
	if !detached.shortcutCtrl().setStyle(keybindings.StyleTypora) {
		t.Fatal(detached.settingsError)
	}
	// The primary window still holds an older copy in its preferences.
	state.preferences.ShortcutStyle = ""
	files, err := state.syncCoord().collectRawBackupFiles(scopedSyncConfig(state))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files[syncPreferencesPath]), `"shortcutStyle": "typora"`) {
		t.Fatalf("the upload does not carry the group's style: %s", files[syncPreferencesPath])
	}
	same, _ := state.syncCoord().preferenceSnapshot()
	if string(same) != string(files[syncPreferencesPath]) {
		t.Fatal("collection and comparison serialize differently")
	}
}

// changeShortcutsForTest stores a whole set of user bindings the way the
// settings page writes a change: over the newest stored preferences.
func changeShortcutsForTest(state *model, keys keybindings.Overrides) bool {
	return state.shortcutCtrl().changeBindings(func(keybindings.Overrides) (keybindings.Overrides, error) {
		return keys, nil
	}) == nil
}
