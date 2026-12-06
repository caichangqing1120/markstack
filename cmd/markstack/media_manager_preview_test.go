package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/ui"
	"markstack/internal/markdownmedia"
)

func makeTestPNGBytes(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMediaManagerPreviewDecodeAndContain(t *testing.T) {
	root := t.TempDir()
	assetsDir := filepath.Join(root, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "hero.png"), makeTestPNGBytes(t, 120, 60, color.RGBA{R: 47, G: 107, B: 235, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "diagram.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}

	got := loadMediaThumbEntry(root, "assets/hero.png")
	if !got.loaded || !got.ok || got.width != 120 || got.height != 60 {
		t.Fatalf("unexpected decoded PNG entry: %+v", got)
	}

	svg := loadMediaThumbEntry(root, "assets/diagram.svg")
	if !svg.loaded || svg.ok {
		t.Fatalf("SVG should fallback cleanly without bitmap: %+v", svg)
	}

	escape := loadMediaThumbEntry(root, "../outside.png")
	if !escape.loaded || escape.ok {
		t.Fatalf("path traversal must be rejected: %+v", escape)
	}

	dst := fitRectContain(ui.Rect{X: 10, Y: 20, Width: 100, Height: 100}, 200, 100)
	if dst.Width != 100 || dst.Height != 50 || dst.X != 10 || dst.Y != 45 {
		t.Fatalf("unexpected contain rect: %+v", dst)
	}

	state := newModel()
	state.media.manager.orphans = true
	state.media.manager.selected = map[string]bool{"assets/b.png": true}
	rows := []markdownmedia.AuditedImage{
		{Relative: "assets/a.png", Bytes: 10},
		{Relative: "assets/b.png", Bytes: 20},
	}
	active := state.media.activeMediaPreview(rows)
	if active == nil || active.Relative != "assets/b.png" {
		t.Fatalf("expected checked orphan prioritized for preview, got %+v", active)
	}
}
