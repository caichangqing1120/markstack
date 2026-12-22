package imagecodec

import "testing"

func TestThumbnailKeepsPixelBounds(t *testing.T) {
	src := Preview{Pixels: Pixels{Width: 4, Height: 2, Stride: 20, Pix: make([]byte, 40)}, ID: 123}
	src.Pix[0], src.Pix[8] = 7, 19
	got := Thumbnail(src, 2)
	if got.Width != 2 || got.Height != 1 || got.Stride != 8 || len(got.Pix) != 8 || got.Pix[0] != 7 || got.Pix[4] != 19 || got.ID == src.ID {
		t.Fatalf("bad sampling %+v", got)
	}
	for _, tc := range []struct{ maxDim, stride, size int }{{0, 20, 40}, {4, 20, 40}, {1, 0, 40}, {1, 12, 40}, {1, 20, 35}} {
		bad := src
		bad.Stride, bad.Pix = tc.stride, src.Pix[:tc.size]
		out := Thumbnail(bad, tc.maxDim)
		if out.ID != bad.ID || out.Stride != bad.Stride || &out.Pix[0] != &bad.Pix[0] {
			t.Errorf("unexpected resize for %+v", tc)
		}
	}
}
