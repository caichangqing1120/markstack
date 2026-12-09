package syncbackup

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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
