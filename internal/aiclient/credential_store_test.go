package aiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/secrets"
)

type unavailableCredentials struct{}

func (unavailableCredentials) Get(string) (string, bool, error) {
	return "", false, secrets.ErrUnavailable
}
func (unavailableCredentials) Set(string, string) error { return secrets.ErrUnavailable }
func (unavailableCredentials) Delete(string) error      { return secrets.ErrUnavailable }

func credentialConfig() Config {
	cfg := DefaultConfig()
	cfg.Provider = "openai"
	cfg.APIKey = "legacy-fixture-key"
	return cfg
}
func testCredentialStore(t *testing.T) Store {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return Store{Path: filepath.Join(dir, "ai.json"), Secrets: secrets.NewMemory()}
}
func TestSecretStoreMigrationIsAtomic(t *testing.T) {
	store := testCredentialStore(t)
	store.Secrets = unavailableCredentials{}
	raw := []byte(`{"provider":"openai","apiKey":"legacy-fixture-key","temperature":0.3,"timeoutSeconds":45,"serverPort":27182}`)
	if err := os.WriteFile(store.Path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := store.Load(); !errors.Is(err, secrets.ErrUnavailable) || cfg.APIKey != "legacy-fixture-key" {
		t.Fatalf("failed migration discarded usable legacy config: %v", err)
	}
	if got, err := os.ReadFile(store.Path); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("failed migration changed original file")
	}
	store.Secrets = secrets.NewMemory()
	if cfg, err := store.Load(); err != nil || cfg.APIKey != "legacy-fixture-key" || cfg.CredentialMode != secrets.ModeVault {
		t.Fatalf("migration retry: %v", err)
	}
	if got, err := os.ReadFile(store.Path); err != nil || bytes.Contains(got, []byte("legacy-fixture-key")) {
		t.Fatal("successful migration retained plaintext")
	}
}
func TestCredentialsNeverSerializedAfterMigration(t *testing.T) {
	cfg := credentialConfig()
	cfg.Providers = []AIProviderProfile{{ID: "first", Provider: "openai", APIKey: "first-fixture-key", CustomHeaders: map[string]string{"X-Token": "first-header-fixture"}}, {ID: "second", Provider: "openai", APIKey: "second-fixture-key"}}
	cfg.ActiveProviderID = "first"
	cfg = cfg.Normalize()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"first-fixture-key", "second-fixture-key", "first-header-fixture"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("ordinary JSON exposed credential")
		}
	}
	store := testCredentialStore(t)
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.APIKey != "first-fixture-key" || loaded.Providers[1].APIKey != "second-fixture-key" || loaded.CustomHeaders["X-Token"] != "first-header-fixture" {
		t.Fatal("same-provider profiles shared or lost credentials")
	}
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(store.Path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("unchanged save changed stable references")
	}
}
func TestSecretPortableBackupUsesSavedConfigAndDestinationVault(t *testing.T) {
	source := testCredentialStore(t)
	cfg := credentialConfig()
	if err := source.Save(cfg); err != nil {
		t.Fatal(err)
	}
	saved, err := source.Load()
	if err != nil {
		t.Fatal(err)
	}
	draft := saved
	draft.APIKey = "unsaved-draft-fixture"
	bundle, err := source.ExportPortable(draft)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(bundle, []byte("unsaved-draft-fixture")) || !bytes.Contains(bundle, []byte("legacy-fixture-key")) {
		t.Fatal("backup exported a draft instead of saved configuration")
	}
	for _, ref := range saved.CredentialRefs {
		if bytes.Contains(bundle, []byte(ref)) {
			t.Fatal("portable bundle carried machine-local reference")
		}
	}
	destination := testCredentialStore(t)
	imported, err := destination.ImportPortable(bundle)
	if err != nil || imported.APIKey != "legacy-fixture-key" {
		t.Fatalf("import: %v", err)
	}
	for slot, ref := range imported.CredentialRefs {
		if ref == saved.CredentialRefs[slot] {
			t.Fatal("destination reused source-machine reference")
		}
	}
	file, err := os.ReadFile(destination.Path)
	if err != nil || bytes.Contains(file, []byte("legacy-fixture-key")) {
		t.Fatal("import persisted plaintext")
	}
	legacy := []byte(`{"provider":"openai","apiKey":"old-backup-fixture","temperature":0.3,"timeoutSeconds":45,"serverPort":27182}`)
	if restored, err := destination.ImportPortable(legacy); err != nil || restored.APIKey != "old-backup-fixture" {
		t.Fatalf("legacy encrypted backup import: %v", err)
	}
}
func TestSecretSessionBackupDoesNotResurrectSavedSecrets(t *testing.T) {
	store := testCredentialStore(t)
	cfg := credentialConfig()
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.CredentialMode = secrets.ModeSession
	cfg.APIKey = "session-only-fixture"
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.APIKey != "" || len(loaded.CredentialRefs) != 0 {
		t.Fatalf("session secret persisted: %v", err)
	}
	bundle, err := store.ExportPortable(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"legacy-fixture-key", "session-only-fixture"} {
		if bytes.Contains(bundle, []byte(value)) {
			t.Fatal("session backup resurrected persistent or session credentials")
		}
	}
}

func TestSecretUnavailableVaultCannotEraseReferencesOnSettingsSave(t *testing.T) {
	store := testCredentialStore(t)
	if err := store.Save(credentialConfig()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	store.Secrets = unavailableCredentials{}
	cfg, err := store.Load()
	if !errors.Is(err, secrets.ErrUnavailable) {
		t.Fatal(err)
	}
	cfg.Temperature = 0.7
	if err := store.Save(cfg); !errors.Is(err, secrets.ErrUnavailable) {
		t.Fatalf("unavailable credential was treated as an intentional deletion: %v", err)
	}
	after, err := os.ReadFile(store.Path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("settings save erased inaccessible credential references")
	}
	// Explicit session mode saves settings, but must report failed vault cleanup.
	cfg.CredentialMode = secrets.ModeSession
	if err := store.Save(cfg); !errors.Is(err, secrets.ErrCleanup) {
		t.Fatalf("missing cleanup failure: %v", err)
	}
}

func TestSecretMissingVaultValueCannotEraseReferenceOnNonSecretSave(t *testing.T) {
	store := testCredentialStore(t)
	if err := store.Save(credentialConfig()); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range saved.CredentialRefs {
		if err := store.Secrets.Delete(ref); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load()
	if !errors.Is(err, secrets.ErrMissing) || cfg.APIKey != "" {
		t.Fatalf("missing vault fixture: %v", err)
	}
	cfg.ServerPort++
	if err := store.Save(cfg); !errors.Is(err, secrets.ErrMissing) {
		t.Fatalf("missing credential was treated as explicit removal: %v", err)
	}
	after, err := os.ReadFile(store.Path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("non-secret save erased a missing credential reference")
	}
	for _, mode := range []string{secrets.ModePrivate, secrets.ModeSession} {
		t.Run(mode, func(t *testing.T) {
			if err := os.WriteFile(store.Path, before, 0600); err != nil {
				t.Fatal(err)
			}
			selected := cfg
			selected.CredentialMode = mode
			if err := store.Save(selected); err != nil {
				t.Fatalf("explicit storage mode was blocked: %v", err)
			}
		})
	}
}

func TestSecretPortableRejectsBareMachineReferencesAndPreservesFailedDestination(t *testing.T) {
	source := testCredentialStore(t)
	if err := source.Save(credentialConfig()); err != nil {
		t.Fatal(err)
	}
	local, err := os.ReadFile(source.Path)
	if err != nil {
		t.Fatal(err)
	}
	destination := testCredentialStore(t)
	if _, err := destination.ImportPortable(local); !errors.Is(err, secrets.ErrMissing) {
		t.Fatalf("bare machine reference was imported: %v", err)
	}
	if err := destination.Save(credentialConfig()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(destination.Path)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := source.ExportPortable(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	destination.Secrets = unavailableCredentials{}
	if _, err := destination.ImportPortable(bundle); !errors.Is(err, secrets.ErrUnavailable) {
		t.Fatalf("unavailable destination vault: %v", err)
	}
	after, err := os.ReadFile(destination.Path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed portable import replaced destination config")
	}
}
