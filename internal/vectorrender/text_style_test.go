package vectorrender_test

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/exportpdf"
	"markstack/internal/vectorrender"
)

func TestPNGTextConsumesBoldItalicAndMonospaceGlyphs(t *testing.T) {
	vectorrender.SetFallbackFontLoader(exportpdf.BundledFont)
	render := func(value string, bold, italic, mono bool) (image.Image, []byte) {
		t.Helper()
		scene := vectorrender.Scene{Width: 300, Height: 64, Ops: []vectorrender.Op{{Kind: vectorrender.Text, At: vectorrender.Point{X: 8, Y: 48}, Size: 40, Width: 280, Text: value, Bold: bold, Italic: italic, Mono: mono}}}
		data, _, _, err := scene.PNG(2)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return img, data
	}
	ink := func(img image.Image) float64 {
		var sum float64
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				_, _, _, a := img.At(x, y).RGBA()
				sum += float64(a) / 65535
			}
		}
		return sum
	}
	plain, plainPNG := render("hello world", false, false, false)
	bold, boldPNG := render("hello world", true, false, false)
	if bytes.Equal(plainPNG, boldPNG) || ink(bold) <= ink(plain)*1.1 {
		t.Error("bold flag did not produce visibly heavier glyphs")
	}
	if dir := os.Getenv("MARKSTACK_MATH_OUTLINES_ARTIFACT_DIR"); dir != "" {
		for name, data := range map[string][]byte{"regular": plainPNG, "bold": boldPNG} {
			if err := os.WriteFile(filepath.Join(dir, "text-"+name+".png"), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		name               string
		bold, italic, mono bool
	}{
		{"italic", false, true, false}, {"bold-italic", true, true, false},
		{"mono", false, false, true}, {"mono-bold", true, false, true},
		{"mono-italic", false, true, true}, {"mono-bold-italic", true, true, true},
	} {
		_, styled := render("hello world", tc.bold, tc.italic, tc.mono)
		if bytes.Equal(plainPNG, styled) {
			t.Errorf("%s flag still paints ordinary glyphs", tc.name)
		}
		if dir := os.Getenv("MARKSTACK_MATH_OUTLINES_ARTIFACT_DIR"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, "text-"+tc.name+".png"), styled, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	italic, _ := render("IIII", false, true, false)
	var topX, topN, bottomX, bottomN float64
	for y := 30; y < 100; y++ {
		for x := 0; x < italic.Bounds().Dx(); x++ {
			_, _, _, alpha := italic.At(x, y).RGBA()
			if alpha < 0x8000 {
				continue
			}
			if y < 52 {
				topX, topN = topX+float64(x), topN+1
			} else if y > 75 {
				bottomX, bottomN = bottomX+float64(x), bottomN+1
			}
		}
	}
	if topN == 0 || bottomN == 0 || topX/topN-bottomX/bottomN < 2 {
		t.Error("italic flag did not produce a visible rightward slant")
	}
	starts := func(img image.Image) []int {
		var result []int
		inGlyph := false
		for x := 0; x < img.Bounds().Dx(); x++ {
			found := false
			for y := 0; y < img.Bounds().Dy(); y++ {
				_, _, _, alpha := img.At(x, y).RGBA()
				found = found || alpha >= 0x8000
			}
			if found && !inGlyph {
				result = append(result, x)
			}
			inGlyph = found
		}
		return result
	}
	iMi, _ := render("iMi", false, false, true)
	iii, _ := render("iii", false, false, true)
	a, b := starts(iMi), starts(iii)
	if len(a) != 3 || len(b) != 3 || math.Abs(float64(a[2]-b[2])) > 1 {
		t.Fatalf("monospace advance depends on character width: iMi=%v iii=%v", a, b)
	}
	narrow := vectorrender.Scene{Width: 160, Height: 64, Ops: []vectorrender.Op{{Kind: vectorrender.Text, At: vectorrender.Point{X: 8, Y: 48}, Size: 40, Width: 40, Text: "iiiiiiii", Mono: true}}}
	data, _, _, err := narrow.PNG(2)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if glyphs := starts(img); len(glyphs) != 8 {
		t.Fatalf("monospace fitting truncated a narrow-letter run: %v", glyphs)
	}
	chinese, _ := render("中文", false, false, false)
	chineseBold, _ := render("中文", true, false, false)
	if ink(chineseBold) <= ink(chinese)*1.05 {
		t.Error("publication-font fallback discarded bold on Chinese text")
	}
	_, chinesePlain := render("中文", false, false, false)
	_, chineseItalic := render("中文", false, true, false)
	if bytes.Equal(chinesePlain, chineseItalic) {
		t.Error("publication-font fallback discarded italic on Chinese text")
	}
}
