package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"markstack/internal/aiclient"
	"markstack/internal/imagehost"
	"markstack/internal/secrets"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
)

// blockSnapshots makes every snapshot a restore records before replacing a
// Markdown file fail. Plain text files get no snapshot, so they are written
// and the next Markdown file fails.
func blockSnapshots(t *testing.T, state *model) {
	t.Helper()
	blocker := filepath.Join(canonicalTestDir(t), "snapshots")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	state.persistence.snapshots.Dir = blocker
}

// The first workspace files are written, the next one fails: a replaced
// file gets its old bytes and permissions back, a file the restore created
// is removed, and the open window shows the old text again.
func TestSyncRestoreSecondWorkspaceFileFailureRollsBackFirst(t *testing.T) {
	state := syncSafetyModel(t)
	root := state.session.Root
	first := filepath.Join(root, "a.txt")
	if err := os.WriteFile(first, []byte("first local\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte("second local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := state.session.Open(first); err != nil {
		t.Fatal(err)
	}
	doc := state.session.Current()
	blockSnapshots(t, state)
	files := map[string][]byte{
		"workspace/a.txt":    []byte("first remote\n"),
		"workspace/a-new.md": []byte("created\n"),
		"workspace/b.md":     []byte("second remote\n"),
	}
	// Each file the transaction wrote before the failure is on disk.
	journal := workspaceJournal{}
	if err := state.syncCoord().applyWorkspaceRestore(files, &journal); err == nil || len(journal.changes) != 2 {
		t.Fatalf("setup: the second step did not fail after two writes: %v, %d", err, len(journal.changes))
	}
	if err := journal.rollback(state); err != nil {
		t.Fatal(err)
	}
	err := state.syncCoord().applyRestoredFiles(files)
	if err == nil {
		t.Fatal("the restore did not fail")
	}
	if errors.Is(err, errRestoreNotReverted) {
		t.Fatalf("the rollback reported a failure: %v", err)
	}
	if data, _ := os.ReadFile(first); string(data) != "first local\n" {
		t.Fatalf("the first file was not rolled back: %q", data)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(first); info.Mode().Perm() != 0o640 {
			t.Fatalf("the first file's permissions changed: %v", info.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "a-new.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a file the restore created is still there: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "b.md")); string(data) != "second local\n" {
		t.Fatalf("the failed file changed: %q", data)
	}
	if doc.Text() != "first local\n" || doc.Dirty() || doc.VerifyDisk() != nil {
		t.Fatalf("the open document was not reloaded: %q dirty=%v disk=%v", doc.Text(), doc.Dirty(), doc.VerifyDisk())
	}
}

// A remote deletion that fails after the restored file was written and the
// first file was deleted puts both back.
func TestSyncDeltaDeletionFailureRollsBackWritesAndDeletions(t *testing.T) {
	state := syncSafetyModel(t)
	root := state.session.Root
	local := map[string]string{"a.txt": "a local\n", "b.txt": "b local\n", "c.md": "c local\n"}
	for name, data := range local {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// a.txt is written and b.txt deleted without a snapshot; deleting c.md
	// records one first, and that fails.
	blockSnapshots(t, state)
	err := state.syncCoord().applyRemoteChanges(map[string][]byte{"workspace/a.txt": []byte("a remote\n")}, []string{"b.txt", "c.md"})
	if err == nil {
		t.Fatal("the deletion did not fail")
	}
	if errors.Is(err, errRestoreNotReverted) {
		t.Fatalf("the rollback reported a failure: %v", err)
	}
	for name, want := range local {
		if data, _ := os.ReadFile(filepath.Join(root, name)); string(data) != want {
			t.Errorf("%s = %q, want %q", name, data, want)
		}
	}
}

// A restore fails in the workspace step and the rollback cannot release the
// restored credentials. The error says so, the files keep the references
// for a retry, and the settings page shows the cleanup failure.
func TestSyncRestoreRollbackReportsCredentialCleanupFailure(t *testing.T) {
	state := syncSafetyModel(t)
	state.preferences.Language = "en"
	dir := filepath.Join(canonicalTestDir(t), "private")
	vault := cleanupFailingVault{secrets.NewMemory()}
	state.ai.store = &aiclient.Store{Path: filepath.Join(dir, "ai.json"), Secrets: vault}
	state.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(dir, "imagehost.json"), Secrets: vault}
	files := restoreBundle(t, session.DefaultPreferences())
	delete(files, syncPreferencesPath)
	if err := os.Mkdir(filepath.Join(state.session.Root, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	files["workspace/dir/note.md"] = []byte("remote\n")
	blocker := filepath.Join(canonicalTestDir(t), "snapshots")
	if err := os.WriteFile(filepath.Join(state.session.Root, "dir", "note.md"), []byte("local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	state.persistence.snapshots.Dir = blocker

	err := state.syncCoord().applyRestoredFiles(files)
	if !errors.Is(err, secrets.ErrCleanup) {
		t.Fatalf("the cleanup failure was not returned: %v", err)
	}
	if !errors.Is(state.ai.loadErr, secrets.ErrCleanup) || !errors.Is(state.imageHost.loadErr, secrets.ErrCleanup) {
		t.Fatalf("the settings do not show the cleanup failure: ai=%v host=%v", state.ai.loadErr, state.imageHost.loadErr)
	}
	for _, path := range []string{state.ai.store.Path, state.imageHost.store.Path} {
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("the file with the retry journal is gone: %v", readErr)
		}
		var journal struct {
			Refs    map[string]string `json:"credentialRefs"`
			Cleanup map[string]string `json:"credentialCleanupRefs"`
		}
		if json.Unmarshal(raw, &journal) != nil || len(journal.Cleanup) == 0 || len(journal.Refs) != 0 {
			t.Fatalf("%s has no retry journal: %s", filepath.Base(path), raw)
		}
	}
	msg := state.syncCoord().restoreFailureText("Restore failed: ", err)
	if !errors.Is(err, errRestoreNotReverted) || !bytes.Contains([]byte(msg), []byte("could not remove restored credentials")) || !bytes.Contains([]byte(msg), []byte("could not be put back")) {
		t.Fatalf("the message hides the cleanup failure: %q", msg)
	}
}

// Corrupt local preferences, AI and image host files do not stop a restore
// that replaces them.
func TestSyncRestoreRepairsCorruptLocalConfiguration(t *testing.T) {
	primary, _, store := detachedPair(t)
	dir := filepath.Join(canonicalTestDir(t), "private")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewMemory()
	primary.ai.store = &aiclient.Store{Path: filepath.Join(dir, "ai.json"), Secrets: vault}
	primary.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(dir, "imagehost.json"), Secrets: vault}
	for _, path := range []string{store.Path, primary.ai.store.Path, primary.imageHost.store.Path} {
		if err := os.WriteFile(path, []byte(`{"unknownField":true}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	remote := session.DefaultPreferences()
	remote.ReadingSize = 19
	if err := primary.syncCoord().applyRestoredFiles(restoreBundle(t, remote)); err != nil {
		t.Fatalf("a corrupt local file stopped the restore: %v", err)
	}
	if loaded, err := store.Load(); err != nil || loaded.ReadingSize != 19 {
		t.Fatalf("preferences were not repaired: %v", err)
	}
	if cfg, err := primary.ai.store.Load(); err != nil || cfg.APIKey != "restored-key" {
		t.Fatalf("AI settings were not repaired: %v", err)
	}
	if cfg, err := primary.imageHost.store.Load(); err != nil || cfg.HTTP.Headers["Authorization"] != "restored-image-key" {
		t.Fatalf("image host settings were not repaired: %v", err)
	}
}

// A restore over corrupt local files that fails later writes the corrupt
// bytes back, so nothing is lost, and says the failure.
func TestSyncRestoreFailureOverCorruptLocalConfigurationKeepsBytes(t *testing.T) {
	primary, _, store := detachedPair(t)
	dir := filepath.Join(canonicalTestDir(t), "private")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewMemory()
	primary.ai.store = &aiclient.Store{Path: filepath.Join(dir, "ai.json"), Secrets: vault}
	primary.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(dir, "imagehost.json"), Secrets: vault}
	corrupt := map[string][]byte{}
	for _, path := range []string{store.Path, primary.ai.store.Path, primary.imageHost.store.Path} {
		data := []byte(`{"unknownField":"` + filepath.Base(path) + `"}`)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		corrupt[path] = data
	}
	files := restoreBundle(t, session.DefaultPreferences())
	primary.session.Root = canonicalTestDir(t)
	for _, rel := range []string{"ok.txt", "pk.md"} {
		if err := os.WriteFile(filepath.Join(primary.session.Root, rel), []byte("local\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		files["workspace/"+rel] = []byte("remote\n")
	}
	blockSnapshots(t, primary)
	err := primary.syncCoord().applyRestoredFiles(files)
	if err == nil {
		t.Fatal("the restore did not fail")
	}
	if errors.Is(err, errRestoreNotReverted) {
		t.Fatalf("kept bytes were reported as not put back: %v", err)
	}
	for path, want := range corrupt {
		if data, _ := os.ReadFile(path); !bytes.Equal(data, want) {
			t.Errorf("%s = %s, want the corrupt bytes back", filepath.Base(path), data)
		}
	}
	for _, rel := range []string{"ok.txt", "pk.md"} {
		if data, _ := os.ReadFile(filepath.Join(primary.session.Root, rel)); string(data) != "local\n" {
			t.Errorf("%s = %q", rel, data)
		}
	}
}

// A local AI file whose credentials are gone does not stop a restore, and
// a failure afterwards puts its references back.
func TestSyncRestoreOverMissingLocalCredential(t *testing.T) {
	state := syncSafetyModel(t)
	dir := filepath.Join(canonicalTestDir(t), "private")
	vault := secrets.NewMemory()
	state.ai.store = &aiclient.Store{Path: filepath.Join(dir, "ai.json"), Secrets: vault}
	state.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(dir, "imagehost.json"), Secrets: vault}
	old := aiclient.DefaultConfig()
	old.Provider, old.APIKey = "openai", "old-key"
	if err := state.ai.store.Save(old); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(state.ai.store.Path)
	var stored struct {
		Refs map[string]string `json:"credentialRefs"`
	}
	if err := json.Unmarshal(before, &stored); err != nil || len(stored.Refs) == 0 {
		t.Fatalf("setup: %v", err)
	}
	for _, ref := range stored.Refs {
		_ = vault.Delete(ref)
	}
	if _, err := state.ai.store.Load(); !errors.Is(err, secrets.ErrMissing) {
		t.Fatalf("setup: %v", err)
	}
	files := restoreBundle(t, session.DefaultPreferences())
	delete(files, syncPreferencesPath)
	t.Run("succeeds", func(t *testing.T) {
		if err := state.syncCoord().applyRestoredFiles(files); err != nil {
			t.Fatalf("a missing credential stopped the restore: %v", err)
		}
		if cfg, err := state.ai.store.Load(); err != nil || cfg.APIKey != "restored-key" {
			t.Fatalf("the restore did not replace the AI settings: %v", err)
		}
	})
}

// A remote restore checks local preferences and workspace files only: a
// corrupt AI file or an image host file whose credential is gone does not
// stop a restore that replaces them.
func TestSyncRestorePrecheckSkipsLocalCredentialExport(t *testing.T) {
	state := syncSafetyModel(t)
	dir := filepath.Join(canonicalTestDir(t), "private")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewMemory()
	state.ai.store = &aiclient.Store{Path: filepath.Join(dir, "ai.json"), Secrets: vault}
	state.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(dir, "imagehost.json"), Secrets: vault}
	if err := os.WriteFile(state.ai.store.Path, []byte(`{"unknownField":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	host := imagehost.DefaultConfig()
	host.Mode = imagehost.ModeHTTP
	host.HTTP.Endpoint = "https://images.example.com/local"
	host.HTTP.Headers = map[string]string{"Authorization": "local-key"}
	if err := state.imageHost.store.Save(host); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(state.imageHost.store.Path)
	var stored struct {
		Refs map[string]string `json:"credentialRefs"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil || len(stored.Refs) == 0 {
		t.Fatalf("setup: %v", err)
	}
	for _, ref := range stored.Refs {
		_ = vault.Delete(ref)
	}
	if err := os.WriteFile(filepath.Join(state.session.Root, "note.md"), []byte("local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := syncbackup.Config{SyncAIConfig: true, SyncWorkspace: true}
	if _, err := state.syncCoord().collectBackupFiles(cfg); err == nil {
		t.Fatal("setup: the local export did not fail")
	}
	local, err := state.syncCoord().collectRestoreInputs(cfg)
	if err != nil {
		t.Fatalf("the restore check exported local credentials: %v", err)
	}
	if string(local["workspace/note.md"]) != "local\n" {
		t.Fatalf("the workspace file was not collected: %v", local)
	}
	if _, ok := local["config/ai.json"]; ok {
		t.Fatal("the restore check collected the AI configuration")
	}
}
