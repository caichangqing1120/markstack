package vectorrender

import (
	"bytes"
	"image/png"
	"testing"
)

func TestScenePNGProducesValid2xPNG(t *testing.T) {
	scene := Scene{
		Width:    180,
		Height:   90,
		Baseline: 45,
		Ops: []Op{
			{Kind: Rect, At: Point{10, 10}, Width: 70, Height: 30, Radius: 6, Size: 1.5},
			{Kind: Text, At: Point{24, 30}, Size: 13, Width: 30, Text: "Start"},
			{Kind: Line, Points: []Point{{80, 25}, {120, 25}}, Size: 1.5},
			{Kind: Polygon, Points: []Point{{120, 25}, {112, 21}, {112, 29}}, Size: 0},
			{Kind: Rect, At: Point{122, 10}, Width: 48, Height: 30, Radius: 4, Size: 1.2, Group: true},
		},
	}
	data, w, h, err := scene.PNG(2)
	if err != nil {
		t.Fatalf("PNG rasterize failed: %v", err)
	}
	if w != 360 || h != 180 {
		t.Fatalf("dimensions = %dx%d, want 360x180", w, h)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("invalid PNG output: %v", err)
	}
	nonZero := 0
	for y := 0; y < decoded.Bounds().Dy(); y++ {
		for x := 0; x < decoded.Bounds().Dx(); x++ {
			_, _, _, a := decoded.At(x, y).RGBA()
			if a > 0 {
				nonZero++
			}
		}
	}
	if nonZero < 500 {
		t.Fatalf("expected non-trivial rendered pixels, got %d", nonZero)
	}
}
