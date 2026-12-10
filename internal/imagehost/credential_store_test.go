package imagehost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/secrets"
)

type unavailableVault struct{}

func (unavailableVault) Get(string) (string, bool, error) { return "", false, secrets.ErrUnavailable }
func (unavailableVault) Set(string, string) error         { return secrets.ErrUnavailable }
func (unavailableVault) Delete(string) error              { return secrets.ErrUnavailable }
func testCredentialStore(t *testing.T) ConfigStore {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return ConfigStore{Path: filepath.Join(dir, "imagehost.json"), Secrets: secrets.NewMemory()}
}
func credentialConfig() Config {
	cfg := DefaultConfig()
	cfg.Mode = ModeHTTP
	cfg.HTTP.Endpoint = "https://upload.example"
	cfg.HTTP.Headers = map[string]string{"Authorization": "Bearer image-fixture-key", "X-Version": "1"}
	cfg.S3.SecretAccessKey = "s3-fixture-secret"
	return cfg
}
func TestSecretStoreMigrationIsAtomic(t *testing.T) {
	store := testCredentialStore(t)
	store.Secrets = unavailableVault{}
	raw := []byte(`{"mode":"http","http":{"endpoint":"https://upload.example","method":"POST","fileField":"file","headers":{"Authorization":"Bearer image-fixture-key"}}}`)
	if err := os.WriteFile(store.Path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := store.Load(); !errors.Is(err, secrets.ErrUnavailable) || cfg.HTTP.Headers["Authorization"] != "Bearer image-fixture-key" {
		t.Fatalf("failed migration lost usable config: %v", err)
	}
	if got, err := os.ReadFile(store.Path); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("migration failure changed original file")
	}
	store.Secrets = secrets.NewMemory()
	if cfg, err := store.Load(); err != nil || cfg.HTTP.Headers["Authorization"] != "Bearer image-fixture-key" {
		t.Fatalf("retry: %v", err)
	}
	file, err := os.ReadFile(store.Path)
	if err != nil || bytes.Contains(file, []byte("image-fixture-key")) {
		t.Fatal("migration retained plaintext")
	}
}
func TestCredentialsNeverSerializedAfterMigration(t *testing.T) {
	cfg := credentialConfig()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"image-fixture-key", "s3-fixture-secret"} {
		if bytes.Contains(raw, []byte(value)) {
			t.Fatal("ordinary JSON exposed a credential")
		}
	}
	store := testCredentialStore(t)
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.HTTP.Headers["Authorization"] != cfg.HTTP.Headers["Authorization"] || loaded.S3.SecretAccessKey != cfg.S3.SecretAccessKey {
		t.Fatalf("vault roundtrip: %v", err)
	}
	missing := store
	missing.Secrets = secrets.NewMemory()
	if _, err := missing.Load(); !errors.Is(err, secrets.ErrMissing) {
		t.Fatalf("copied refs silently became valid on another machine: %v", err)
	}
}
func TestSecretPortableRestoreAndSessionBoundary(t *testing.T) {
	source := testCredentialStore(t)
	cfg := credentialConfig()
	if err := source.Save(cfg); err != nil {
		t.Fatal(err)
	}
	bundle, err := source.ExportPortable(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	destination := testCredentialStore(t)
	imported, err := destination.ImportPortable(bundle)
	if err != nil || imported.HTTP.Headers["Authorization"] != cfg.HTTP.Headers["Authorization"] || imported.S3.SecretAccessKey != cfg.S3.SecretAccessKey {
		t.Fatalf("portable restore: %v", err)
	}
	file, err := os.ReadFile(destination.Path)
	if err != nil || bytes.Contains(file, []byte("image-fixture-key")) || bytes.Contains(file, []byte("s3-fixture-secret")) {
		t.Fatal("portable restore wrote plaintext")
	}
	cfg.CredentialMode = secrets.ModeSession
	if err := source.Save(cfg); err != nil {
		t.Fatal(err)
	}
	bundle, err = source.ExportPortable(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"image-fixture-key", "s3-fixture-secret"} {
		if bytes.Contains(bundle, []byte(value)) {
			t.Fatal("session backup carried a credential")
		}
	}
}

func TestSecretReferencesAccommodatePreviouslyLegalHeaderMetadata(t *testing.T) {
	cfg := credentialConfig()
	cfg.HTTP.Headers = make(map[string]string)
	for i := range 1000 {
		cfg.HTTP.Headers[fmt.Sprintf("X-Fixture-%d", i)] = ""
	}
	legacy, err := json.MarshalIndent(configJSON(cfg), "", "  ")
	if err != nil || len(legacy) > maxConfigBytes {
		t.Fatalf("fixture exceeded the existing config contract: %v", err)
	}
	store := testCredentialStore(t)
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(store.Path)
	if err != nil || len(file) <= maxConfigBytes {
		t.Fatal("fixture did not exercise reference metadata expansion")
	}
	loaded, err := store.Load()
	if err != nil || len(loaded.HTTP.Headers) != 1000 {
		t.Fatalf("legal headers lost during metadata migration: %v", err)
	}
	bundle, err := store.ExportPortable(cfg)
	if err != nil {
		t.Fatal(err)
	}
	destination := testCredentialStore(t)
	if restored, err := destination.ImportPortable(bundle); err != nil || len(restored.HTTP.Headers) != 1000 {
		t.Fatalf("expanded metadata portable roundtrip: %v", err)
	}
}
