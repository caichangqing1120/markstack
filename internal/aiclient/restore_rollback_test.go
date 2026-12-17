package aiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"testing"

	"markstack/internal/secrets"
)

// faultVault is a vault whose entries can be listed and whose reads, writes
// and deletes fail on demand.
type faultVault struct {
	values    map[string]string
	getErr    map[string]error
	setsLeft  int // Set fails once this many more calls succeeded; -1 never
	deleteErr error
}

func newFaultVault() *faultVault {
	return &faultVault{values: make(map[string]string), getErr: make(map[string]error), setsLeft: -1}
}
func (v *faultVault) Get(key string) (string, bool, error) {
	if err := v.getErr[key]; err != nil {
		return "", false, err
	}
	value, ok := v.values[key]
	return value, ok, nil
}
func (v *faultVault) Set(key, value string) error {
	if v.setsLeft == 0 {
		return secrets.ErrUnavailable
	}
	if v.setsLeft > 0 {
		v.setsLeft--
	}
	v.values[key] = value
	return nil
}
func (v *faultVault) Delete(key string) error {
	if v.deleteErr != nil {
		return v.deleteErr
	}
	delete(v.values, key)
	return nil
}

// storedRefs is what the file on disk names, whether or not it loads.
func storedRefs(t *testing.T, path string) (refs, cleanup map[string]string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields struct {
		Refs    map[string]string `json:"credentialRefs"`
		Cleanup map[string]string `json:"credentialCleanupRefs"`
	}
	_ = json.Unmarshal(raw, &fields)
	return fields.Refs, fields.Cleanup
}

// assertNoOrphans fails when the vault holds a credential the file neither
// uses nor journals for cleanup: nothing could ever remove it.
func assertNoOrphans(t *testing.T, path string, vault *faultVault) {
	t.Helper()
	refs, cleanup := storedRefs(t, path)
	named := make(map[string]bool)
	for _, ref := range refs {
		named[ref] = true
	}
	for ref := range cleanup {
		named[ref] = true
	}
	for _, key := range slices.Sorted(maps.Keys(vault.values)) {
		if !named[key] {
			t.Errorf("credential %s is in the vault but the file does not name it", key)
		}
	}
}

// corruptWithJournal saves cfg, then next while deletion fails, so the file
// has references and a cleanup journal, and adds an unknown field so it no
// longer loads.
func corruptWithJournal(t *testing.T, store Store, vault *faultVault, cfg, next Config) []byte {
	t.Helper()
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	vault.deleteErr = secrets.ErrUnavailable
	if err := store.Save(next); !errors.Is(err, secrets.ErrCleanup) {
		t.Fatalf("setup: %v", err)
	}
	vault.deleteErr = nil
	raw, _ := os.ReadFile(store.Path)
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields["unknownField"] = true
	corrupt, _ := json.Marshal(fields)
	corrupt = append(corrupt, '\n')
	if err := os.WriteFile(store.Path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	return corrupt
}

// A restore over a corrupt file releases the credentials it still names
// and those in its cleanup journal; a rollback puts them and the exact
// bytes back.
func TestRestoreOverCorruptFileReleasesItsCredentials(t *testing.T) {
	store := testCredentialStore(t)
	vault := newFaultVault()
	store.Secrets = vault
	corrupt := corruptWithJournal(t, store, vault, firstConfig(), secondConfig())
	refs, cleanup := storedRefs(t, store.Path)
	if len(refs) < 2 || len(cleanup) == 0 {
		t.Fatalf("setup: refs=%v cleanup=%v", refs, cleanup)
	}
	old := maps.Clone(vault.values)
	snapshot := store.Snapshot()
	if !errors.Is(snapshot.Unreadable(), ErrCorruptStore) || !snapshot.Exact() {
		t.Fatalf("snapshot: %v exact=%v", snapshot.Unreadable(), snapshot.Exact())
	}
	if err := store.PrepareRestore(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(restoredConfig()); err != nil {
		t.Fatal(err)
	}
	for key := range old {
		if _, ok := vault.values[key]; ok {
			t.Errorf("the restore left credential %s of the corrupt file", key)
		}
	}
	assertNoOrphans(t, store.Path, vault)
	if err := store.RestoreSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(store.Path); !bytes.Equal(data, corrupt) {
		t.Fatalf("the corrupt bytes are not back: %q", data)
	}
	for _, ref := range refs {
		if vault.values[ref] != old[ref] {
			t.Errorf("credential %s is not back", ref)
		}
	}
	assertNoOrphans(t, store.Path, vault)
}

// A credential that cannot be read may still exist: a snapshot that could
// not read one is not exact, and the restore leaves the file alone rather
// than drop its reference.
func TestRestoreKeepsFileWhenCredentialUnreadable(t *testing.T) {
	store := testCredentialStore(t)
	vault := newFaultVault()
	store.Secrets = vault
	if err := store.Save(firstConfig()); err != nil {
		t.Fatal(err)
	}
	refs, _ := storedRefs(t, store.Path)
	keys := slices.Sorted(maps.Values(refs))
	if len(keys) < 2 {
		t.Fatalf("setup: %v", refs)
	}
	delete(vault.values, keys[0])
	vault.getErr[keys[1]] = secrets.ErrUnavailable
	before, _ := os.ReadFile(store.Path)
	snapshot := store.Snapshot()
	if snapshot.Unreadable() == nil || snapshot.Exact() {
		t.Fatalf("snapshot: %v exact=%v", snapshot.Unreadable(), snapshot.Exact())
	}
	if err := store.PrepareRestore(snapshot); !errors.Is(err, secrets.ErrUnavailable) {
		t.Fatalf("the restore went on without the unreadable credential: %v", err)
	}
	if after, _ := os.ReadFile(store.Path); !bytes.Equal(before, after) {
		t.Fatalf("the file changed: %s", after)
	}
}

// A rollback whose second credential write fails deletes the one it wrote,
// or journals it when that fails too, and a retry finishes the rollback.
func TestRollbackCredentialWriteFailureLeavesNoOrphan(t *testing.T) {
	for _, deleteFails := range []bool{false, true} {
		name := "compensated"
		if deleteFails {
			name = "journaled"
		}
		t.Run(name, func(t *testing.T) {
			store := testCredentialStore(t)
			vault := newFaultVault()
			store.Secrets = vault
			if err := store.Save(threeCredentialConfig()); err != nil {
				t.Fatal(err)
			}
			refs, _ := storedRefs(t, store.Path)
			keys := slices.Sorted(maps.Values(refs))
			if len(keys) != 3 {
				t.Fatalf("setup: %v", refs)
			}
			delete(vault.values, keys[0])
			raw, _ := os.ReadFile(store.Path)
			raw = append(raw, '\n')
			if err := os.WriteFile(store.Path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			snapshot := store.Snapshot()
			if !errors.Is(snapshot.Unreadable(), secrets.ErrMissing) || !snapshot.Exact() {
				t.Fatalf("snapshot: %v exact=%v", snapshot.Unreadable(), snapshot.Exact())
			}
			if err := store.PrepareRestore(snapshot); err != nil {
				t.Fatal(err)
			}
			if err := store.Save(restoredConfig()); err != nil {
				t.Fatal(err)
			}
			vault.setsLeft = 1
			if deleteFails {
				vault.deleteErr = secrets.ErrUnavailable
			}
			err := store.RestoreSnapshot(snapshot)
			if err == nil {
				t.Fatal("the rollback did not report the failed write")
			}
			if deleteFails != errors.Is(err, secrets.ErrCleanup) {
				t.Fatalf("cleanup failure reported=%v: %v", errors.Is(err, secrets.ErrCleanup), err)
			}
			assertNoOrphans(t, store.Path, vault)
			vault.setsLeft, vault.deleteErr = -1, nil
			if err := store.RestoreSnapshot(snapshot); err != nil {
				t.Fatal(err)
			}
			if data, _ := os.ReadFile(store.Path); !bytes.Equal(data, raw) {
				t.Fatalf("the bytes are not back: %q", data)
			}
			if got := slices.Sorted(maps.Keys(vault.values)); !slices.Equal(got, keys[1:]) {
				t.Fatalf("vault = %v, want %v", got, keys[1:])
			}
		})
	}
}

// A rollback writes the bytes of a file it could not load back unchanged.
func TestRollbackKeepsUnloadableBytes(t *testing.T) {
	cases := map[string]func(t *testing.T, store Store) []byte{
		"missing credential with final newline": func(t *testing.T, store Store) []byte {
			if err := store.Save(firstConfig()); err != nil {
				t.Fatal(err)
			}
			refs, _ := storedRefs(t, store.Path)
			for _, ref := range refs {
				_ = store.Secrets.Delete(ref)
				break
			}
			raw, _ := os.ReadFile(store.Path)
			return append(raw, '\n')
		},
		"null":          func(*testing.T, Store) []byte { return []byte("null\n") },
		"invalid UTF-8": func(*testing.T, Store) []byte { return []byte("{\"mode\":\"\xff\"}\n") },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			store := testCredentialStore(t)
			store.Secrets = newFaultVault()
			raw := setup(t, store)
			if err := os.WriteFile(store.Path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			snapshot := store.Snapshot()
			if snapshot.Unreadable() == nil || !snapshot.Exact() {
				t.Fatalf("snapshot: %v exact=%v", snapshot.Unreadable(), snapshot.Exact())
			}
			if err := store.PrepareRestore(snapshot); err != nil {
				t.Fatal(err)
			}
			if err := store.Save(restoredConfig()); err != nil {
				t.Fatal(err)
			}
			if err := store.RestoreSnapshot(snapshot); err != nil {
				t.Fatal(err)
			}
			if data, _ := os.ReadFile(store.Path); !bytes.Equal(data, raw) {
				t.Fatalf("bytes = %q, want %q", data, raw)
			}
			assertNoOrphans(t, store.Path, store.Secrets.(*faultVault))
		})
	}
}

func firstConfig() Config {
	cfg := credentialConfig()
	cfg.CustomHeaders = map[string]string{"X-First": "first-header"}
	return cfg
}
func secondConfig() Config {
	cfg := firstConfig()
	cfg.APIKey = "second-key"
	return cfg
}
func threeCredentialConfig() Config {
	cfg := credentialConfig()
	cfg.CustomHeaders = map[string]string{"X-A": "header-a", "X-B": "header-b"}
	return cfg
}
func restoredConfig() Config {
	cfg := credentialConfig()
	cfg.APIKey = "restored-key"
	return cfg
}
