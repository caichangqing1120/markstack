package syncbackup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/privatefile"
)

func TestConfigLoadMissingFilesUsesDefaults(t *testing.T) {
	for _, existingDirectory := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing-directory", true: "existing-directory"}[existingDirectory], func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "private")
			if existingDirectory {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			store := StoreForPath(filepath.Join(dir, "sync.json"))
			cfg, sec, err := store.Load()
			if err != nil || cfg != DefaultConfig() || sec != (Secrets{}) {
				t.Fatalf("unconfigured sync: cfg=%+v secretsEmpty=%v err=%v", cfg, sec == (Secrets{}), err)
			}
			if _, err := os.Stat(store.Path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("reading defaults created config: %v", err)
			}
		})
	}
}

func TestConfigLoadMissingSecretsPreservesConfig(t *testing.T) {
	store := StoreForPath(filepath.Join(t.TempDir(), "private", "sync.json"))
	want := DefaultConfig()
	want.Provider = ProviderWebDAV
	want.WebDAVEndpoint = "https://dav.example.com/notes"
	if err := store.Save(want, Secrets{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.SecretsFile()); err != nil {
		t.Fatal(err)
	}
	got, sec, err := store.Load()
	if err != nil || got != want || sec != (Secrets{}) {
		t.Fatalf("config lost without credentials: cfg=%+v secretsEmpty=%v err=%v", got, sec == (Secrets{}), err)
	}
}

func TestConfigLoadKeepsRealErrors(t *testing.T) {
	for _, target := range []string{"config", "secrets", "non-regular-config"} {
		t.Run(target, func(t *testing.T) {
			store := StoreForPath(filepath.Join(t.TempDir(), "private", "sync.json"))
			if err := store.Save(DefaultConfig(), Secrets{}); err != nil {
				t.Fatal(err)
			}
			path, want := store.Path, ErrCorruptConfig
			if target == "secrets" {
				path = store.SecretsFile()
			}
			if target == "non-regular-config" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
				want = privatefile.ErrUnsafe
			} else if err := os.WriteFile(path, []byte("broken JSON"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := store.Load(); !errors.Is(err, want) {
				t.Fatalf("real load error hidden: got %v, want %v", err, want)
			}
		})
	}
}
