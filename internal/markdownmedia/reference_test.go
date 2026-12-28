package markdownmedia

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestReferenceImagesLocalOnlyAndBounded(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "notes.md")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"a.png", "b.png"} {
		if err := os.WriteFile(filepath.Join(root, file), buffer.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := Access{Root: root, Path: path, Saved: path}
	files := []string{"https://example.invalid/private", "../secret", "a.png", "a.png", "b.png"}
	got := a.ReferenceImages(context.Background(), files, 256)
	if len(got) != 1 || got["a.png"].Width != 8 {
		t.Fatalf("bad budget or failed local image: %d", len(got))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if len(a.ReferenceImages(ctx, files, 1024)) > 0 {
		t.Fatal("cancelled scan published images")
	}
	if len(a.ReferenceImages(context.Background(), files, 255)) > 0 {
		t.Fatal("decoded over budget")
	}
}
