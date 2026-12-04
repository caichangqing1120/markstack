package vectorrender_test

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"markstack/internal/exportpdf"
	"markstack/internal/vectorrender"
)

func TestTTFFallbackRendersCrispCJKAndASCIIGlyphs(t *testing.T) {
	vectorrender.SetFallbackFontLoader(exportpdf.BundledFont)

	if w := vectorrender.MeasureTextWidth("用户下单 Start", 14); w <= 40 {
		t.Fatalf("unexpected MeasureTextWidth: %v", w)
	}

	scene := vectorrender.Scene{
		Width:  220,
		Height: 80,
		Ops: []vectorrender.Op{
			{Kind: vectorrender.Rect, At: vectorrender.Point{X: 10, Y: 10}, Width: 200, Height: 60, Radius: 6, Size: 1.5, Fill: "#d8ebff"},
			{Kind: vectorrender.Text, At: vectorrender.Point{X: 24, Y: 46}, Width: 160, Size: 14, Text: "用户下单 Start", AlignLeft: true},
		},
	}
	pngBytes, w, h, err := scene.PNG(2)
	if err != nil {
		t.Fatalf("scene.PNG: %v", err)
	}
	if w != 440 || h != 160 {
		t.Fatalf("unexpected PNG dims %dx%d", w, h)
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	bounds := decoded.Bounds()
	if bounds != image.Rect(0, 0, 440, 160) {
		t.Fatalf("unexpected bounds %v", bounds)
	}

	// Render CJK-only vs another CJK-only scene to ensure distinct real outlines (not identical fallback bars).
	sceneA := vectorrender.Scene{Width: 120, Height: 60, Ops: []vectorrender.Op{{Kind: vectorrender.Text, At: vectorrender.Point{X: 16, Y: 40}, Width: 80, Size: 18, Text: "中文", AlignLeft: true}}}
	sceneB := vectorrender.Scene{Width: 120, Height: 60, Ops: []vectorrender.Op{{Kind: vectorrender.Text, At: vectorrender.Point{X: 16, Y: 40}, Width: 80, Size: 18, Text: "图表", AlignLeft: true}}}
	pngA, _, _, err := sceneA.PNG(2)
	if err != nil {
		t.Fatal(err)
	}
	pngB, _, _, err := sceneB.PNG(2)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(pngA, pngB) {
		t.Fatal("distinct CJK texts produced identical PNG output")
	}

	nonUniform := 0
	for y := 60; y < 105; y++ {
		for x := 40; x < 240; x++ {
			r, _, _, _ := decoded.At(x, y).RGBA()
			if r < 0x8000 {
				nonUniform++
			}
		}
	}
	if nonUniform < 50 {
		t.Fatalf("expected dark rasterized CJK+ASCII ink pixels, got %d", nonUniform)
	}
}
