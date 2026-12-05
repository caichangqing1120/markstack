package syncbackup

import (
	"bytes"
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
