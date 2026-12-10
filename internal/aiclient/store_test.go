package aiclient

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"markstack/internal/secrets"
)

func TestPrivateConfigStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	store := Store{Path: filepath.Join(dir, "ai.json"), Secrets: secrets.NewMemory()}
	defaults, err := store.Load()
	if err != nil || !reflect.DeepEqual(defaults, DefaultConfig()) || defaults.Provider != "disabled" || defaults.Temperature != 0.3 || defaults.TimeoutSeconds != 45 || defaults.ServerPort != 27182 || defaults.ServerEnabled || defaults.ServerAllowWrite {
		t.Fatalf("unexpected defaults: %+v (%v)", defaults, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("load created a directory: %v", err)
	}
	config := defaults
	config.CredentialMode = secrets.ModePrivate
	config.Provider = "ollama"
	config.BaseURL = "http://localhost:11434"
	config.APIKey = "private-ai-key"
	config.Temperature = 0
	config.MCPServers = []MCPServerConfig{{ID: "example", Name: "Example", Transport: "http", URL: "https://example.com/mcp", BearerToken: "private-external-key", TimeoutSeconds: 15}}
	if err := store.Save(config); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Open(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	oldInfo, err := previous.Stat()
	previous.Close()
	if err != nil {
		t.Fatal(err)
	}
	config.Model = "second"
	if err := store.Save(config); err != nil {
		t.Fatal(err)
	}
	newInfo, newErr := os.Stat(store.Path)
	if newErr != nil || os.SameFile(oldInfo, newInfo) {
		t.Fatalf("save did not replace the file: %v", newErr)
	}
	loaded, err := store.Load()
	if err != nil || !reflect.DeepEqual(loaded, config) {
		t.Fatalf("load round-trip mismatch: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0700 || newInfo.Mode().Perm() != 0600 {
			t.Fatalf("unexpected private permissions: %v", err)
		}
	}
	oversized := config
	oversized.SystemPrompt = string(bytes.Repeat([]byte{'x'}, maxConfigBytes+1))
	if err := store.Save(oversized); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("oversized save: %v", err)
	}
	if err := os.WriteFile(store.Path, []byte(oversized.SystemPrompt), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("oversized load: %v", err)
	}
}

func TestHeadlessConfigIsolation(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", "")
	if Enabled() {
		t.Fatal("headless config should require an explicit path")
	}
	path := filepath.Join(t.TempDir(), "ai.json")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", path)
	if got, err := DefaultPath(); !Enabled() || err != nil || got != path {
		t.Fatalf("explicit config path: %q (%v)", got, err)
	}
}
