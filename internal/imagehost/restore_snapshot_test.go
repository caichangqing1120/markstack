package imagehost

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
	}
	if len(kept.CredentialRefs) != 0 || len(kept.HTTP.Headers) != 0 {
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
	next.S3.SecretAccessKey = "restored-secret"
	if err := store.Save(next); err != nil {
		t.Fatal(err)
	}
	restored, _, _ := store.loadRaw()
	vault.deleteErr = secrets.ErrUnavailable
	if err := store.RestoreSnapshot(snapshot); !errors.Is(err, secrets.ErrCleanup) {
		t.Fatalf("cleanup failure was not reported: %v", err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.S3.SecretAccessKey != credentialConfig().S3.SecretAccessKey {
		t.Fatalf("the old configuration is not back: %v", err)
	}
	kept, _, _ := store.loadRaw()
	if len(kept.CredentialCleanupRefs) == 0 {
		t.Fatal("the restored credential is not in the cleanup journal")
	}
	vault.deleteErr = nil
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	after, _, _ := store.loadRaw()
	for slot, ref := range restored.CredentialRefs {
		if after.CredentialRefs[slot] == ref {
			continue
		}
		if _, ok, _ := vault.Get(ref); ok {
			t.Error("the retry left the restored credential")
		}
	}
}

// A corrupt file does not stop a snapshot: a restore may replace it, and a
// rollback writes its bytes back.
func TestRestoreSnapshotCorruptFile(t *testing.T) {
	store := testCredentialStore(t)
	corrupt := []byte(`{"mode":"http","unknownField":true}`)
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
	if err := store.Save(credentialConfig()); err != nil {
		t.Fatal(err)
	}
	stored, _, _ := store.loadRaw()
	s3Ref := stored.CredentialRefs["s3/secretAccessKey"]
	if s3Ref == "" || len(stored.CredentialRefs) < 2 {
		t.Fatalf("setup: %v", stored.CredentialRefs)
	}
	if err := store.Secrets.Delete(s3Ref); err != nil {
		t.Fatal(err)
	}
	snapshot := store.Snapshot()
	if !errors.Is(snapshot.Unreadable(), secrets.ErrMissing) || !snapshot.Exact() {
		t.Fatalf("snapshot: %v exact=%v", snapshot.Unreadable(), snapshot.Exact())
	}
	if err := store.PrepareRestore(snapshot); err != nil {
		t.Fatal(err)
	}
	next := DefaultConfig()
	next.Mode = ModeHTTP
	next.HTTP.Endpoint = "https://restored.example"
	next.HTTP.Headers = map[string]string{"Authorization": "Bearer restored"}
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
		if ok != (ref != s3Ref) {
			t.Errorf("credential %s present=%v", slot, ok)
		}
	}
}
