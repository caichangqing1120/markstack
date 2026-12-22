package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"markstack/internal/aiclient"
	"markstack/internal/imagehost"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestSettingsSyncEncryptedBackupAndWebDAVRoundTrip(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	notePath := filepath.Join(root, "sync-note.md")
	if err := os.WriteFile(notePath, []byte("# Encrypted Sync Note\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var storedBlob []byte
	davServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			storedBlob = data
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			if len(storedBlob) == 0 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(storedBlob)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer davServer.Close()

	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv(syncbackup.EnvConfigPath, filepath.Join(privDir, "sync.json"))

	state, driver := testDriver(t)
	prefStore := session.PreferencesStore{Path: filepath.Join(privDir, "settings.json")}
	if err := state.enablePreferences(prefStore); err != nil {
		t.Fatal(err)
	}
	syncStore := syncbackup.StoreForPath(filepath.Join(privDir, "sync.json"))
	if err := state.sync.enableSyncBackup(syncStore); err != nil {
		t.Fatal(err)
	}
	state.session.Root = root
	var exported []byte
	state.sync.exportDialog = func(blob []byte) error {
		exported = blob
		return nil
	}
	state.sync.importDialog = func() ([]byte, error) {
		return exported, nil
	}

	if err := driver.Resize(1200, 800); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsSync)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Set passphrase and export locally.
	clickID(t, driver, syncPassphraseID)
	if err := driver.Type("my-passphrase-2026"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, syncExportLocalID)
	if len(exported) == 0 {
		t.Fatal("local encrypted backup did not produce payload")
	}

	// Mutate local workspace note & dark preference, then restore from local backup.
	if err := os.WriteFile(notePath, []byte("# Overwritten\n"), 0644); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, syncRestoreLocalID)
	restoredNote, err := os.ReadFile(notePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(restoredNote) != "# Encrypted Sync Note\n" {
		t.Fatalf("restored note mismatch: %q", string(restoredNote))
	}

	// Configure WebDAV sync & run remote push + pull.
	clickID(t, driver, syncProviderSelectID)
	clickID(t, driver, syncProviderWebDAVID)
	clickID(t, driver, syncDAVEndpointID)
	if err := driver.Type(davServer.URL + "/dav"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, syncDAVUserID)
	if err := driver.Type("user1"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, syncDAVPassID)
	if err := driver.Type("pass1"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, syncNowID)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		mu.Lock()
		n := len(storedBlob)
		mu.Unlock()
		if n > 0 && !state.sync.busy() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	pushedLen := len(storedBlob)
	mu.Unlock()
	if pushedLen == 0 {
		t.Fatalf("WebDAV sync did not upload encrypted bundle; feedback=%q", state.sync.form.feedback)
	}

	// Overwrite note locally and pull back from WebDAV.
	if err := os.WriteFile(notePath, []byte("# Modified locally\n"), 0644); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, syncPullID)
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		data, _ := os.ReadFile(notePath)
		if string(data) == "# Encrypted Sync Note\n" && !state.sync.busy() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, _ := os.ReadFile(notePath)
	if string(data) != "# Encrypted Sync Note\n" {
		t.Fatalf("remote pull did not restore note: %q (feedback=%q)", string(data), state.sync.form.feedback)
	}
}

func TestSettingsSyncRestoresAIImageHostSurvivesCloseAndAutoSyncs(t *testing.T) {
	root := workspace.CleanResolvedPath(t.TempDir())
	if err := os.WriteFile(filepath.Join(root, "doc.md"), []byte("# Doc\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var storedBlob []byte
	pushCount := 0
	davServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			storedBlob = data
			pushCount++
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			if len(storedBlob) == 0 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(storedBlob)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer davServer.Close()

	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(privDir, "ai.json"))
	t.Setenv("MARKSTACK_IMAGEHOST_PATH", filepath.Join(privDir, "imagehost.json"))
	t.Setenv(syncbackup.EnvConfigPath, filepath.Join(privDir, "sync.json"))

	state, driver := testDriver(t)
	if err := state.enablePreferences(session.PreferencesStore{Path: filepath.Join(privDir, "settings.json")}); err != nil {
		t.Fatal(err)
	}
	state.mcpCoord().loadAIConfig()
	state.imageHost.loadImageHost()
	if err := state.sync.enableSyncBackup(syncbackup.StoreForPath(filepath.Join(privDir, "sync.json"))); err != nil {
		t.Fatal(err)
	}
	state.session.Root = root

	// Seed AI & ImageHost configs and verify collect -> restore round-trip.
	aiCfg := aiclient.DefaultConfig()
	aiCfg.Provider = "openai"
	aiCfg.APIKey = "sk-sync-roundtrip"
	aiCfg.Model = "gpt-5.4"
	if err := state.ai.store.Save(aiCfg); err != nil {
		t.Fatal(err)
	}
	state.ai.config = aiCfg
	hostCfg := imagehost.DefaultConfig()
	hostCfg.Mode = "http"
	hostCfg.HTTP.Endpoint = "https://img.example.com/upload"
	if err := state.imageHost.store.Save(hostCfg); err != nil {
		t.Fatal(err)
	}
	state.imageHost.cfg = hostCfg

	// Seed .mh rich note and local image asset to verify optional SyncMediaAndRich round-trip.
	richPath := filepath.Join(root, "visual.mh")
	assetPath := filepath.Join(root, "assets", "hero.png")
	if err := os.MkdirAll(filepath.Dir(assetPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(richPath, []byte("<p>Rich synced note</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(assetPath, []byte("local-image-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	syncCoord := syncCoordinator{state: state}
	files, err := syncCoord.collectBackupFiles(syncbackup.Config{
		SyncPreferences:  true,
		SyncAIConfig:     true,
		SyncWorkspace:    true,
		SyncMediaAndRich: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["config/ai.json"]; !ok {
		t.Fatal("expected config/ai.json in backup archive")
	}
	if _, ok := files["config/imagehost.json"]; !ok {
		t.Fatal("expected config/imagehost.json in backup archive")
	}
	if _, ok := files["workspace/visual.mh"]; !ok {
		t.Fatal("expected workspace/visual.mh when SyncMediaAndRich is enabled")
	}
	if _, ok := files["workspace/assets/hero.png"]; !ok {
		t.Fatal("expected workspace/assets/hero.png when SyncMediaAndRich is enabled")
	}

	// Overwrite local AI, image host & local asset state, then restore.
	state.ai.config = aiclient.DefaultConfig()
	state.imageHost.cfg = imagehost.DefaultConfig()
	_ = os.Remove(richPath)
	_ = os.Remove(assetPath)
	if err := syncCoord.applyRestoredFiles(files); err != nil {
		t.Fatal(err)
	}
	if state.ai.config.Model != "gpt-5.4" || state.imageHost.cfg.HTTP.Endpoint != "https://img.example.com/upload" {
		t.Fatalf("restored configs mismatch: ai=%q host=%q", state.ai.config.Model, state.imageHost.cfg.HTTP.Endpoint)
	}
	if restoredAsset, err := os.ReadFile(assetPath); err != nil || string(restoredAsset) != "local-image-bytes" {
		t.Fatalf("expected restored local image asset, got %q err=%v", string(restoredAsset), err)
	}
	if restoredRich, err := os.ReadFile(richPath); err != nil || string(restoredRich) != "<p>Rich synced note</p>" {
		t.Fatalf("expected restored .mh note, got %q err=%v", string(restoredRich), err)
	}

	// Enable auto-sync, trigger manual push and immediately close Settings: upload must finish cleanly.
	state.sync.cfg.Provider = syncbackup.ProviderWebDAV
	state.sync.cfg.WebDAVEndpoint = davServer.URL + "/dav"
	state.sync.cfg.AutoSync = true
	state.sync.cfg.SyncWorkspace = true
	state.sync.secrets.Passphrase = "auto-sync-pass-2026"
	state.sync.autoDelay = 10 * time.Millisecond
	state.sync.autoInHeadless = true

	state.openSettingsSection(settingsSync)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, syncNowID)
	state.dismissSettings()
	if state.sync.form != nil {
		t.Fatal("expected sync form closed after dismissSettings")
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		mu.Lock()
		c := pushCount
		mu.Unlock()
		if c >= 1 && !state.sync.busy() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	c1 := pushCount
	mu.Unlock()
	if c1 < 1 {
		t.Fatalf("closing Settings aborted background sync; feedback=%q", state.sync.feedback)
	}

	// Trigger debounced auto-sync while Settings remains closed.
	state.syncCoord().scheduleAutoSync()
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		mu.Lock()
		c := pushCount
		mu.Unlock()
		if c >= 2 && !state.sync.busy() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	c2 := pushCount
	mu.Unlock()
	if c2 < 2 {
		t.Fatalf("debounced scheduleAutoSync did not upload while Settings closed; pushes=%d feedback=%q", c2, state.sync.feedback)
	}
}
