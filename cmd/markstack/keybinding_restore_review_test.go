package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/aiclient"
	"markstack/internal/imagehost"
	"markstack/internal/keybindings"
	"markstack/internal/secrets"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
)

// Another instance changes a binding on disk to one paused here while this
// window still shows the old one. Restoring it here must ask first instead
// of deleting the new binding silently.
func TestSettingsRestoreAsksWhenStoredBindingBecamePaused(t *testing.T) {
	eachPlatform(t, func(t *testing.T, platform keybindings.Platform) {
		// Paused here: primary+ctrl+i on Windows/Linux, primary+shift+q on macOS.
		paused := `"primary+ctrl+i"`
		if platform == keybindings.PlatformDarwin {
			paused = `"primary+shift+q"`
		}
		state, driver, store := openShortcutPage(t, `{"format.highlight":"f5"}`)
		onDisk, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		var changed keybindings.Overrides
		if err := json.Unmarshal([]byte(`{"format.highlight":`+paused+`}`), &changed); err != nil {
			t.Fatal(err)
		}
		onDisk.Shortcuts = changed.WithStyle(onDisk.Shortcuts.Style())
		if err := store.Save(onDisk); err != nil {
			t.Fatal(err)
		}
		if _, ok := state.preferences.Shortcuts.Suspended(keybindings.FormatHighlight); ok {
			t.Fatal("setup: this window already sees the paused binding")
		}
		before, _ := os.ReadFile(store.Path)
		clickShortcutControl(t, state, driver, shortcutResetButtons.At(int(keybindings.FormatHighlight)))
		if after, _ := os.ReadFile(store.Path); !bytes.Equal(before, after) {
			t.Fatalf("restore deleted the new binding without asking: %s", after)
		}
		if state.settings.shortcuts.resetPending != keybindings.FormatHighlight {
			t.Fatal("restore did not open the confirmation for the paused binding")
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if driver.Snapshot().Focused != cancelResetSuspendedID {
			t.Fatal("the confirmation does not start on Cancel")
		}
		clickID(t, driver, confirmResetSuspendedID)
		loaded, err := store.Load()
		if err != nil || loaded.Shortcuts.Customized(keybindings.FormatHighlight) {
			t.Fatalf("confirming did not restore the binding: %v", err)
		}
	})
}

// A refreshed clear-all dialog puts the keyboard back on Cancel.
func TestSettingsRefreshedConfirmationFocusesCancel(t *testing.T) {
	state, driver, store := openShortcutPage(t, `{"format.bold":"primary+alt+k"}`)
	clickShortcutControl(t, state, driver, resetShortcutsID)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != confirmResetShortcutsID {
		t.Fatalf("setup: Tab did not reach Clear All: %v", driver.Snapshot().Focused)
	}
	onDisk, _ := store.Load()
	more, err := onDisk.Shortcuts.Bind(keybindings.FormatItalic, keymap.Chord{Key: gfx.KeyF7})
	if err != nil {
		t.Fatal(err)
	}
	onDisk.Shortcuts = more
	if err := store.Save(onDisk); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.settings.shortcutsResetAll || state.settings.shortcuts.clearCount != 2 || driver.Snapshot().Focused != cancelResetShortcutsID {
		t.Fatalf("refreshed dialog: open=%v count=%d focus=%v", state.settings.shortcutsResetAll, state.settings.shortcuts.clearCount, driver.Snapshot().Focused)
	}
}

// The bottom card of the shortcut page fits in the scroll range.
func TestSettingsShortcutPageHeightCoversClearCard(t *testing.T) {
	state, driver, _ := openShortcutPage(t, `{"format.bold":"primary+alt+k"}`)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	state.settings.scroll = 1 << 20
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	viewport := state.settings.scrollbar.Viewport
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == resetShortcutsID {
			if hit.Bounds.Y+hit.Bounds.Height > viewport.Y+viewport.Height {
				t.Fatalf("the clear button is cut off: bottom %v > %v", hit.Bounds.Y+hit.Bounds.Height, viewport.Y+viewport.Height)
			}
			return
		}
	}
	t.Fatal("the clear button is not shown at the bottom")
}

// failingVault refuses every write, as a locked or broken system vault.
type failingVault struct{}

func (failingVault) Get(string) (string, bool, error) { return "", false, nil }
func (failingVault) Set(string, string) error         { return secrets.ErrUnavailable }
func (failingVault) Delete(string) error              { return secrets.ErrUnavailable }

// restoreBundle is a backup with preferences, AI and image host parts, each
// carrying a credential.
func restoreBundle(t *testing.T, prefs session.Preferences) map[string][]byte {
	t.Helper()
	source := newModel()
	t.Cleanup(source.shutdownBackground)
	dir := filepath.Join(canonicalTestDir(t), "private")
	vault := secrets.NewMemory()
	source.ai.store = &aiclient.Store{Path: filepath.Join(dir, "ai.json"), Secrets: vault}
	source.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(dir, "imagehost.json"), Secrets: vault}
	profile := aiclient.AIProviderProfile{ID: "restored", Provider: "openai", Model: "restored-model", APIKey: "restored-key"}
	aiCfg := aiclient.DefaultConfig().WithProfile(profile)
	aiCfg.ActiveProviderID, aiCfg.Providers = profile.ID, []aiclient.AIProviderProfile{profile}
	if err := source.ai.store.Save(aiCfg); err != nil {
		t.Fatal(err)
	}
	hostCfg := imagehost.DefaultConfig()
	hostCfg.Mode = imagehost.ModeHTTP
	hostCfg.HTTP.Endpoint = "https://images.example.com/restored"
	hostCfg.HTTP.Headers = map[string]string{"Authorization": "restored-image-key"}
	if err := source.imageHost.store.Save(hostCfg); err != nil {
		t.Fatal(err)
	}
	files, err := source.syncCoord().collectBackupFiles(syncbackup.Config{SyncAIConfig: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["config/ai.json"]; !ok {
		t.Fatal("setup: the bundle has no AI part")
	}
	if _, ok := files["config/imagehost.json"]; !ok {
		t.Fatal("setup: the bundle has no image host part")
	}
	raw, _ := json.Marshal(prefs)
	files[syncPreferencesPath] = raw
	return files
}

// A restore that fails after its checks, in the AI, the image host or the
// workspace step, leaves preferences, AI and image host settings as they
// were on disk, also when the disk is newer than the window that restores.
func TestSyncRestoreFailureKeepsAllPartsAsOnDisk(t *testing.T) {
	for _, step := range []string{"ai", "imagehost", "workspace"} {
		t.Run(step, func(t *testing.T) {
			primary, detached, store := detachedPair(t)
			dir := filepath.Join(canonicalTestDir(t), "private")
			vault := secrets.NewMemory()
			primary.ai.store = &aiclient.Store{Path: filepath.Join(dir, "ai.json"), Secrets: vault}
			hostPath := filepath.Join(dir, "imagehost.json")
			primary.imageHost.store = &imagehost.ConfigStore{Path: hostPath, Secrets: vault}
			oldAI := aiclient.DefaultConfig().WithProfile(aiclient.AIProviderProfile{ID: "old", Provider: "openai", Model: "old-model", APIKey: "old-key"})
			oldAI.ActiveProviderID = "old"
			oldAI.Providers = []aiclient.AIProviderProfile{{ID: "old", Provider: "openai", Model: "old-model", APIKey: "old-key"}}
			if err := primary.ai.store.Save(oldAI); err != nil {
				t.Fatal(err)
			}
			loadedAI, err := primary.ai.store.Load()
			if err != nil {
				t.Fatal(err)
			}
			primary.ai.config = loadedAI
			aiBefore, _ := os.ReadFile(primary.ai.store.Path)
			// The image host has no file yet; a failed restore must not
			// leave one behind.
			hostMemory := primary.imageHost.cfg

			// The disk is newer than the primary window: the detached window
			// saved 22px, and another instance a style and a binding.
			size := detached.preferences
			size.ReadingSize = 22
			detached.changeSettings(size)
			if detached.settingsError != "" {
				t.Fatal(detached.settingsError)
			}
			onDisk, _ := store.Load()
			onDisk = onDisk.WithShortcutStyle("vscode")
			bound, err := onDisk.Shortcuts.Bind(keybindings.FormatBold, keymap.Chord{Key: gfx.KeyF5})
			if err != nil {
				t.Fatal(err)
			}
			onDisk.Shortcuts = bound
			if err := store.Save(onDisk); err != nil {
				t.Fatal(err)
			}
			wantPrefs, _ := store.Load()

			remote := session.DefaultPreferences().WithShortcutStyle("typora")
			remote.ReadingSize = 18
			files := restoreBundle(t, remote)
			switch step {
			case "ai":
				primary.ai.store.Secrets = failingVault{}
			case "imagehost":
				primary.imageHost.store.Secrets = failingVault{}
			case "workspace":
				root := canonicalTestDir(t)
				primary.session.Root = root
				if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("local\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				// The snapshot taken before a restore cannot be written.
				blocker := filepath.Join(canonicalTestDir(t), "snapshots")
				if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
					t.Fatal(err)
				}
				primary.persistence.snapshots.Dir = blocker
				files["workspace/note.md"] = []byte("remote\n")
			}
			if err := primary.syncCoord().applyRestoredFiles(files); err == nil {
				t.Fatal("the restore did not fail")
			}

			gotPrefs, err := store.Load()
			if err != nil || gotPrefs.ReadingSize != 22 || gotPrefs.ShortcutStyle != "vscode" || !gotPrefs.Shortcuts.SameBindings(wantPrefs.Shortcuts) {
				t.Fatalf("preferences on disk changed: size=%d style=%q %v", gotPrefs.ReadingSize, gotPrefs.ShortcutStyle, err)
			}
			for _, window := range []*model{primary, detached} {
				if window.preferences.Shortcuts.Style() == keybindings.StyleTypora || window.preferences.ReadingSize == 18 {
					t.Fatal("a window kept the preferences of the failed restore")
				}
			}
			// A rollback stores the old credential again under a new vault
			// reference, so the file is compared by what it holds.
			if aiAfter, _ := os.ReadFile(primary.ai.store.Path); !bytes.Equal(aiBefore, aiAfter) && step == "ai" {
				t.Fatalf("the AI configuration on disk changed before the AI step failed: %s", aiAfter)
			}
			if primary.ai.config.ActiveProviderID != "old" || primary.ai.config.APIKey != "old-key" {
				t.Fatalf("the AI settings in memory changed: %q", primary.ai.config.ActiveProviderID)
			}
			// Read back through the working vault the failing one stood for.
			primary.ai.store.Secrets, primary.imageHost.store.Secrets = vault, vault
			reloadedAI, err := primary.ai.store.Load()
			if err != nil || reloadedAI.APIKey != "old-key" || reloadedAI.ActiveProviderID != "old" || reloadedAI.Model != "old-model" {
				t.Fatalf("the old AI credential is gone: %v", err)
			}
			if _, err := os.Stat(hostPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a failed restore left an image host file: %v", err)
			}
			if primary.imageHost.cfg.HTTP.Endpoint != hostMemory.HTTP.Endpoint || primary.imageHost.cfg.Mode != hostMemory.Mode {
				t.Fatal("the image host settings in memory changed")
			}
			if step == "workspace" {
				if data, _ := os.ReadFile(filepath.Join(primary.session.Root, "note.md")); string(data) != "local\n" {
					t.Fatalf("the workspace file changed: %q", data)
				}
			}
		})
	}
}

// A sync that skips the preferences says so instead of reporting success.
func TestSyncReportsSkippedPreferences(t *testing.T) {
	state := syncShortcutModel(t)
	state.preferences.Language = "en"
	collected, err := state.syncCoord().preferenceSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !state.shortcutCtrl().setStyle(keybindings.StyleTypora) {
		t.Fatal(state.settingsError)
	}
	remoteRaw, _ := json.Marshal(session.DefaultPreferences().WithShortcutStyle("vscode"))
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
	if state.sync.feedbackTone != feedbackWarning || state.sync.feedback != "Sync finished; preferences were skipped and will be retried next time" {
		t.Fatalf("feedback = %q (%v)", state.sync.feedback, state.sync.feedbackTone)
	}
}

// A single restore that has to ask first does not show the error an earlier
// save left behind.
func TestSettingsRestoreConfirmationClearsOldError(t *testing.T) {
	eachPlatform(t, func(t *testing.T, platform keybindings.Platform) {
		paused := `"primary+ctrl+i"`
		if platform == keybindings.PlatformDarwin {
			paused = `"primary+shift+q"`
		}
		state, driver, store := openShortcutPage(t, `{"format.highlight":"f5"}`)
		state.settingsError = "Couldn't save settings: an earlier failure"
		state.message = state.settingsError
		onDisk, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		var changed keybindings.Overrides
		if err := json.Unmarshal([]byte(`{"format.highlight":`+paused+`}`), &changed); err != nil {
			t.Fatal(err)
		}
		onDisk.Shortcuts = changed.WithStyle(onDisk.Shortcuts.Style())
		if err := store.Save(onDisk); err != nil {
			t.Fatal(err)
		}
		clickShortcutControl(t, state, driver, shortcutResetButtons.At(int(keybindings.FormatHighlight)))
		if state.settings.shortcuts.resetPending != keybindings.FormatHighlight {
			t.Fatal("setup: the confirmation did not open")
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if state.settingsError != "" || state.message != "" || hasText(driver, "an earlier failure") {
			t.Fatalf("the confirmation shows the old error: %q", state.settingsError)
		}
	})
}
