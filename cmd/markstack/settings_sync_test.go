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

	"markstack/internal/session"
	"markstack/internal/syncbackup"
)

func TestSettingsSyncEncryptedBackupAndWebDAVRoundTrip(t *testing.T) {
	root := evalPathClean(t.TempDir())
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
	if err := state.enableSyncBackup(syncStore); err != nil {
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
		if n > 0 && state.sync.form != nil && state.sync.form.scan.ready == nil {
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
		if string(data) == "# Encrypted Sync Note\n" && state.sync.form.scan.ready == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, _ := os.ReadFile(notePath)
	if string(data) != "# Encrypted Sync Note\n" {
		t.Fatalf("remote pull did not restore note: %q (feedback=%q)", string(data), state.sync.form.feedback)
	}
}
