package aiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"markstack/internal/secrets"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCredentialBoundaryIncludesCLIAndMCP(t *testing.T) {
	cfg := DefaultConfig()
	cfg.CLIEnv = map[string]string{"HTTPS_PROXY": "cli-secret-fixture"}
	cfg.Providers = []AIProviderProfile{{ID: "cli", Provider: "disabled", CLIEnv: map[string]string{"HTTPS_PROXY": "profile-secret-fixture"}}}
	cfg.MCPServers = []MCPServerConfig{{ID: "mcp", Name: "MCP", Transport: "stdio", Command: "test", TimeoutSeconds: 15, BearerToken: "bearer-secret-fixture", Headers: map[string]string{"X-Key": "header-secret-fixture"}, Env: map[string]string{"KEY": "env-secret-fixture"}}}
	values := []string{"cli-secret-fixture", "profile-secret-fixture", "bearer-secret-fixture", "header-secret-fixture", "env-secret-fixture"}
	ordinary, _ := json.Marshal(cfg)
	for _, value := range values {
		if bytes.Contains(ordinary, []byte(value)) {
			t.Errorf("ordinary JSON leaked %s", value)
		}
	}
	store := testCredentialStore(t)
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(store.Path)
	for _, value := range values {
		if bytes.Contains(raw, []byte(value)) {
			t.Errorf("Vault config leaked %s", value)
		}
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(credentialValues(loaded), credentialValues(cfg)) {
		t.Fatal("secret round trip failed")
	}
	bundle, err := store.ExportPortable(cfg)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := testCredentialStore(t).ImportPortable(bundle)
	if err != nil || restored.MCPServers[0].Env["KEY"] != cfg.MCPServers[0].Env["KEY"] {
		t.Fatalf("portable round trip: %v", err)
	}
	for _, mode := range []string{secrets.ModePrivate, secrets.ModeSession} {
		oldRefs := loaded.CredentialRefs
		loaded.CredentialMode = mode
		if err := store.Save(loaded); err != nil {
			t.Fatal(err)
		}
		for _, ref := range oldRefs {
			if _, ok, err := store.Secrets.Get(ref); err != nil || ok {
				t.Errorf("%s retained old Vault entry", mode)
			}
		}
		if mode == secrets.ModeSession {
			bundle, err := store.ExportPortable(loaded)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range values {
				if bytes.Contains(bundle, []byte(value)) {
					t.Errorf("session backup leaked %s", value)
				}
			}
		}
		loaded.CredentialMode = secrets.ModeVault
		if err := store.Save(loaded); err != nil {
			t.Fatal(err)
		}
		loaded, err = store.Load()
		if err != nil {
			t.Fatal(err)
		}
	}
}

type cleanupRetryVault struct {
	*secrets.Memory
	deleteErr error
	deletes   int
}

func (store *cleanupRetryVault) Delete(key string) error {
	store.deletes++
	if store.deleteErr != nil {
		return store.deleteErr
	}
	return store.Memory.Delete(key)
}

func TestModeCleanupSurvivesRestartAndRetry(t *testing.T) {
	for _, mode := range []string{secrets.ModeSession, secrets.ModePrivate} {
		t.Run(mode, func(t *testing.T) {
			store := testCredentialStore(t)
			vault := &cleanupRetryVault{Memory: secrets.NewMemory()}
			store.Secrets = vault
			if err := store.Save(credentialConfig()); err != nil {
				t.Fatal(err)
			}
			cfg, err := store.Load()
			if err != nil {
				t.Fatal(err)
			}
			refs := cfg.CredentialRefs
			cfg.CredentialMode = mode
			vault.deleteErr = secrets.ErrDenied
			if err := store.Save(cfg); !errors.Is(err, secrets.ErrCleanup) {
				t.Fatalf("cleanup error=%v", err)
			}
			raw, err := os.ReadFile(store.Path)
			if err != nil {
				t.Fatal(err)
			}
			for _, ref := range refs {
				if !bytes.Contains(raw, []byte(ref)) {
					t.Error("failed cleanup lost the only retry reference")
				}
			}
			bundle, err := store.ExportPortable(cfg)
			if err != nil {
				t.Fatal(err)
			}
			for _, ref := range refs {
				if bytes.Contains(bundle, []byte(ref)) {
					t.Error("portable export leaked pending local reference")
				}
			}
			if _, err := testCredentialStore(t).ImportPortable(raw); !errors.Is(err, secrets.ErrMissing) {
				t.Fatalf("import accepted local cleanup references: %v", err)
			}
			restarted := Store{Path: store.Path, Secrets: vault}
			retryCfg, err := restarted.Load()
			if err != nil {
				t.Fatal(err)
			}
			if err := restarted.Save(retryCfg); !errors.Is(err, secrets.ErrCleanup) {
				t.Fatalf("successive save hid cleanup failure: %v", err)
			}
			vault.deleteErr = nil
			cfg, err = restarted.Load()
			if err != nil {
				t.Fatal(err)
			}
			if err := restarted.Save(cfg); err != nil {
				t.Fatal(err)
			}
			for _, ref := range refs {
				if _, exists, err := vault.Get(ref); err != nil || exists {
					t.Errorf("retry did not delete %s", ref)
				}
			}
		})
	}
}

func TestLegacySessionLoadScrubsInlineSecretsWithoutVaultAccess(t *testing.T) {
	store := testCredentialStore(t)
	store.Secrets = unavailableCredentials{}
	cfg := DefaultConfig()
	cfg.CredentialMode = secrets.ModeSession
	cfg.CLIEnv = map[string]string{"HTTPS_PROXY": "legacy-session-proxy"}
	cfg.MCPServers = []MCPServerConfig{{ID: "mcp", Name: "MCP", Transport: "stdio", Command: "test", TimeoutSeconds: 15, BearerToken: "legacy-session-bearer", Headers: map[string]string{"X-Key": "legacy-session-header"}, Env: map[string]string{"KEY": "legacy-session-env"}}}
	raw, err := json.Marshal(configJSON(cfg))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		loaded, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		if len(credentialValues(loaded)) != 0 {
			t.Fatal("legacy session load exposed credentials")
		}
		data, err := os.ReadFile(store.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range credentialValues(cfg) {
			if bytes.Contains(data, []byte(value)) {
				t.Errorf("legacy secret left on disk: %s", value)
			}
		}
	}
}

func TestLegacySessionScrubReportsAtomicWriteFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX directory permission failure fixture")
	}
	store := testCredentialStore(t)
	store.Secrets = unavailableCredentials{}
	cfg := DefaultConfig()
	cfg.CredentialMode = secrets.ModeSession
	cfg.CLIEnv = map[string]string{"HTTPS_PROXY": "legacy-session-proxy"}
	raw, err := json.Marshal(configJSON(cfg))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(store.Path)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	if _, err := store.Load(); !errors.Is(err, ErrWriteStore) {
		t.Fatalf("failed scrub was hidden: %v", err)
	}
	after, err := os.ReadFile(store.Path)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatal("failed atomic scrub corrupted old config")
	}
}
