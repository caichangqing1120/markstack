package vectorrender_test

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/mathrender"
)

func TestMathOutlinePNGRetainsLetterAndOperatorCounters(t *testing.T) {
	for _, tc := range []struct {
		source string
		holes  int
	}{
		{`\mathscr{B}`, 2}, {`\bigoplus`, 4}, {`\bigotimes`, 4},
	} {
		t.Run(tc.source, func(t *testing.T) {
			scene, err := mathrender.Layout(tc.source, 96, nil)
			if err != nil {
				t.Fatal(err)
			}
			data, _, _, err := scene.PNG(2)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			bounds := img.Bounds()
			visited := make([]bool, bounds.Dx()*bounds.Dy())
			holes := 0
			for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
				for x := bounds.Min.X; x < bounds.Max.X; x++ {
					index := (y-bounds.Min.Y)*bounds.Dx() + x - bounds.Min.X
					_, _, _, alpha := img.At(x, y).RGBA()
					if visited[index] || alpha >= 0x4000 {
						continue
					}
					queue := []image.Point{{X: x, Y: y}}
					visited[index] = true
					edge := false
					for len(queue) > 0 {
						point := queue[0]
						queue = queue[1:]
						if point.X == bounds.Min.X || point.Y == bounds.Min.Y || point.X == bounds.Max.X-1 || point.Y == bounds.Max.Y-1 {
							edge = true
						}
						for _, step := range []image.Point{{X: -1}, {X: 1}, {Y: -1}, {Y: 1}} {
							next := point.Add(step)
							if !next.In(bounds) {
								continue
							}
							i := (next.Y-bounds.Min.Y)*bounds.Dx() + next.X - bounds.Min.X
							_, _, _, a := img.At(next.X, next.Y).RGBA()
							if !visited[i] && a < 0x4000 {
								visited[i] = true
								queue = append(queue, next)
							}
						}
					}
					if !edge {
						holes++
					}
				}
			}
			if dir := os.Getenv("MARKSTACK_MATH_OUTLINES_ARTIFACT_DIR"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("glyph-%x.png", []rune(scene.Ops[0].Text)[0])), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if holes != tc.holes {
				t.Fatalf("glyph counters filled or opened: got %d want %d", holes, tc.holes)
			}
		})
	}
}
