package syncbackup

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitPushRetriesWithInitializedCacheOnEmptyRemote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	for _, firstAttempt := range []string{"pull", "rejected_push"} {
		t.Run(firstAttempt, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			bare := filepath.Join(dir, "remote.git")
			if _, err := runGit(ctx, "", Secrets{}, "init", "--bare", "-b", "main", bare); err != nil {
				t.Fatal(err)
			}
			cfg := DefaultConfig()
			cfg.Provider = ProviderGit
			cfg.GitRepoURL = bare
			cfg.GitBranch = "main"
			cache := filepath.Join(dir, "cache")
			blob := []byte("encrypted backup\x00\r\n")
			if firstAttempt == "pull" {
				if _, err := PullGit(ctx, cfg, Secrets{}, cache); !errors.Is(err, ErrRemoteNotFound) {
					t.Fatalf("empty remote pull: got %v, want ErrRemoteNotFound", err)
				}
			} else {
				lock := filepath.Join(bare, "refs", "heads", "main.lock")
				if err := os.WriteFile(lock, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := PushGit(ctx, cfg, Secrets{}, cache, blob); err == nil || !strings.Contains(err.Error(), "git push:") {
					t.Fatalf("first push should fail at the locked remote: %v", err)
				}
				if err := os.Remove(lock); err != nil {
					t.Fatal(err)
				}
			}
			if err := PushGit(ctx, cfg, Secrets{}, cache, blob); err != nil {
				t.Fatalf("retry push with initialized cache: %v", err)
			}
			pulled, err := PullGit(ctx, cfg, Secrets{}, filepath.Join(dir, "pull-cache"))
			if err != nil || !bytes.Equal(pulled, blob) {
				t.Fatalf("pull after retry: data=%q err=%v", pulled, err)
			}
		})
	}
}

func TestGitCachePreservesRemoteErrors(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	for _, tc := range []struct {
		name        string
		status      int
		initialized bool
	}{
		{"fresh/unauthorized", http.StatusUnauthorized, false},
		{"fresh/unavailable", http.StatusServiceUnavailable, false},
		{"initialized/unauthorized", http.StatusUnauthorized, true},
		{"initialized/unavailable", http.StatusServiceUnavailable, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			ctx := context.Background()
			cache := filepath.Join(t.TempDir(), "cache")
			if tc.initialized {
				if _, err := runGit(ctx, "", Secrets{}, "init", "-b", "main", cache); err != nil {
					t.Fatal(err)
				}
				if _, err := runGit(ctx, cache, Secrets{}, "remote", "add", "origin", server.URL); err != nil {
					t.Fatal(err)
				}
			}
			cfg := DefaultConfig()
			cfg.Provider = ProviderGit
			cfg.GitRepoURL = server.URL
			if _, err := PullGit(ctx, cfg, Secrets{}, cache); err == nil || errors.Is(err, ErrRemoteNotFound) {
				t.Fatalf("remote HTTP %d must remain an error, got %v", tc.status, err)
			}
		})
	}
}

func TestGitCacheRejectsChangedOriginBeforeUsingCredentials(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	if _, err := runGit(context.Background(), "", Secrets{}, "init", "-b", "main", cache); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(dir, "original.git")
	if _, err := runGit(context.Background(), cache, Secrets{}, "remote", "add", "origin", original); err != nil {
		t.Fatal(err)
	}
	err := prepareGitRepo(context.Background(), filepath.Join(dir, "other.git"), "main", Secrets{GitToken: "{{SECRET_ructjy9j}}"}, cache)
	if err == nil || !strings.Contains(err.Error(), "origin") {
		t.Fatalf("reused a cache bound to another origin: %v", err)
	}
}
