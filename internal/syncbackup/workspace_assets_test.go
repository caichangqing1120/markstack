package syncbackup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCollectWorkspaceRichAndMediaRespectsBoundsAndHiddenPaths(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("notes/rich.mh", []byte("<p>Hello rich</p>"))
	mustWrite("assets/cover.png", []byte("png-data-small"))
	mustWrite("assets/huge.png", bytes.Repeat([]byte("X"), 1024))
	mustWrite(".hidden/secret.png", []byte("hidden"))
	mustWrite("readme.md", []byte("# ignored here"))

	files, err := CollectWorkspaceRichAndMedia(root, 256, 512)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["workspace/notes/rich.mh"]; !ok {
		t.Fatalf("expected workspace/notes/rich.mh, got %v", files)
	}
	if _, ok := files["workspace/assets/cover.png"]; !ok {
		t.Fatalf("expected workspace/assets/cover.png, got %v", files)
	}
	if _, ok := files["workspace/assets/huge.png"]; ok {
		t.Fatal("oversized image should have been skipped")
	}
	if _, ok := files["workspace/.hidden/secret.png"]; ok {
		t.Fatal("hidden directory asset must be skipped")
	}
	if _, ok := files["workspace/readme.md"]; ok {
		t.Fatal("markdown notes should remain owned by SyncWorkspace")
	}
}

func TestCollectWorkspaceRichAndMediaSkipsBuildDirsEntryCapAndContext(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, dir := range []string{
		"node_modules", "vendor", "dist", "build", "target", "coverage", "out",
		"__pycache__", "VENV", "Pods", "DerivedData", "_build", "Bower_Components",
	} {
		mustWrite(dir+"/pkg/skip.png", []byte("skip"))
	}
	for i := range 8 {
		mustWrite(fmt.Sprintf("assets/img-%02d.png", i), []byte("ok"))
	}

	files, err := CollectWorkspaceRichAndMedia(root, 1024, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 8 {
		t.Fatalf("expected only 8 assets (skipping all build/dep dirs), got %d: %v", len(files), files)
	}

	capped, err := collectWorkspaceRichAndMedia(context.Background(), root, 1024, 4096, 100, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(capped) != 3 {
		t.Fatalf("expected candidate cap of 3, got %d", len(capped))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CollectWorkspaceRichAndMediaContext(ctx, root, 1024, 4096); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
