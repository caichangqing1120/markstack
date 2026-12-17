package aiclient

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"testing"

	"markstack/internal/secrets"
)

// A rollback to "no file" whose credential cleanup fails keeps the file
// with the restored references in its cleanup journal and reports
// ErrCleanup; a later rollback deletes them and only then the file.
func TestRestoreSnapshotCleanupFailureKeepsRetryJournal(t *testing.T) {
	store := testCredentialStore(t)
	vault := &cleanupRetryVault{Memory: secrets.NewMemory()}
	store.Secrets = vault
	absent := store.Snapshot()
	if err := store.Save(credentialConfig()); err != nil {
		t.Fatal(err)
	}
	restored, _, err := store.loadRaw()
	if err != nil || len(restored.CredentialRefs) == 0 {
		t.Fatalf("setup: %v", err)
	}
	vault.deleteErr = secrets.ErrUnavailable
	if err := store.RestoreSnapshot(absent); !errors.Is(err, secrets.ErrCleanup) {
		t.Fatalf("cleanup failure was not reported: %v", err)
	}
	kept, exists, err := store.loadRaw()
	if err != nil || !exists {
		t.Fatalf("the file with the retry journal was removed: %v", err)
	}
	for _, ref := range restored.CredentialRefs {
		if _, ok := kept.CredentialCleanupRefs[ref]; !ok {
			t.Errorf("reference %s is not in the cleanup journal", ref)
		}
		if _, ok, _ := vault.Get(ref); !ok {
			t.Error("a credential was reported as not removed but is gone")
		}
	}
	if len(kept.CredentialRefs) != 0 || kept.APIKey != "" {
		t.Fatal("the kept file still uses the restored credentials")
	}
	vault.deleteErr = nil
	if err := store.RestoreSnapshot(absent); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the retry did not remove the file: %v", err)
	}
	for _, ref := range restored.CredentialRefs {
		if _, ok, _ := vault.Get(ref); ok {
			t.Error("the retry left a restored credential")
		}
	}
}

// A rollback to an existing configuration whose cleanup fails writes the
// old configuration back, journals the restored credential and lets a
// later save remove it.
func TestRestoreSnapshotCleanupFailureOverExistingConfig(t *testing.T) {
	store := testCredentialStore(t)
	vault := &cleanupRetryVault{Memory: secrets.NewMemory()}
	store.Secrets = vault
	if err := store.Save(credentialConfig()); err != nil {
		t.Fatal(err)
	}
	snapshot := store.Snapshot()
	next := credentialConfig()
	next.APIKey = "restored-key"
	if err := store.Save(next); err != nil {
		t.Fatal(err)
	}
	restored, _, _ := store.loadRaw()
	vault.deleteErr = secrets.ErrUnavailable
	if err := store.RestoreSnapshot(snapshot); !errors.Is(err, secrets.ErrCleanup) {
		t.Fatalf("cleanup failure was not reported: %v", err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.APIKey != credentialConfig().APIKey {
		t.Fatalf("the old configuration is not back: %v", err)
	}
	kept, _, _ := store.loadRaw()
	for _, ref := range restored.CredentialRefs {
		if _, ok := kept.CredentialCleanupRefs[ref]; !ok {
			t.Error("the restored credential is not in the cleanup journal")
		}
	}
	vault.deleteErr = nil
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	for _, ref := range restored.CredentialRefs {
		if _, ok, _ := vault.Get(ref); ok {
			t.Error("the retry left the restored credential")
		}
	}
}

// A corrupt file does not stop a snapshot: a restore may replace it, and a
// rollback writes its bytes back.
func TestRestoreSnapshotCorruptFile(t *testing.T) {
	store := testCredentialStore(t)
	corrupt := []byte(`{"provider":"openai","unknownField":true}`)
	if err := os.WriteFile(store.Path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	snapshot := store.Snapshot()
	if !errors.Is(snapshot.Unreadable(), ErrCorruptStore) || !snapshot.Exact() {
		t.Fatalf("snapshot: %v exact=%v", snapshot.Unreadable(), snapshot.Exact())
	}
	if err := store.PrepareRestore(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(credentialConfig()); err != nil {
		t.Fatalf("the restore could not replace the corrupt file: %v", err)
	}
	if err := store.RestoreSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(store.Path); !bytes.Equal(data, corrupt) {
		t.Fatalf("the corrupt bytes are not back: %s", data)
	}
}

// A file whose credentials are partly missing does not stop a snapshot. A
// restore replaces it; a rollback puts its references and the credentials
// that were still there back.
func TestRestoreSnapshotMissingCredential(t *testing.T) {
	store := testCredentialStore(t)
	cfg := credentialConfig()
	cfg.CustomHeaders = map[string]string{"X-Key": "header-value"}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	stored, _, _ := store.loadRaw()
	apiRef := stored.CredentialRefs[mainSlot(stored)+"/apiKey"]
	if apiRef == "" || len(stored.CredentialRefs) != 2 {
		t.Fatalf("setup: %v", stored.CredentialRefs)
	}
	if err := store.Secrets.Delete(apiRef); err != nil {
		t.Fatal(err)
	}
	snapshot := store.Snapshot()
	if !errors.Is(snapshot.Unreadable(), secrets.ErrMissing) || !snapshot.Exact() {
		t.Fatalf("snapshot: %v exact=%v", snapshot.Unreadable(), snapshot.Exact())
	}
	if err := store.PrepareRestore(snapshot); err != nil {
		t.Fatal(err)
	}
	next := credentialConfig()
	next.APIKey = "restored-key"
	if err := store.Save(next); err != nil {
		t.Fatalf("the restore could not replace the file: %v", err)
	}
	if err := store.RestoreSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	back, _, _ := store.loadRaw()
	if !maps.Equal(back.CredentialRefs, stored.CredentialRefs) || len(back.CredentialCleanupRefs) != 0 {
		t.Fatalf("references are not back: %v cleanup=%v", back.CredentialRefs, back.CredentialCleanupRefs)
	}
	for slot, ref := range stored.CredentialRefs {
		_, ok, _ := store.Secrets.Get(ref)
		if ok != (ref != apiRef) {
			t.Errorf("credential %s present=%v", slot, ok)
		}
	}
}
