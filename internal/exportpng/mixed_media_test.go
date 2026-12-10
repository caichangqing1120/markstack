package exportpng

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestImageMixedParagraphKeepsEveryImageInSourceOrder(t *testing.T) {
	fixture := func(ink color.NRGBA) []byte {
		var data bytes.Buffer
		picture := image.NewNRGBA(image.Rect(0, 0, 8, 4))
		for y := range 4 {
			for x := range 8 {
				picture.SetNRGBA(x, y, ink)
			}
		}
		if err := png.Encode(&data, picture); err != nil {
			t.Fatal(err)
		}
		return data.Bytes()
	}
	red, blue := fixture(color.NRGBA{R: 247, G: 9, B: 17, A: 255}), fixture(color.NRGBA{R: 11, G: 29, B: 243, A: 255})
	var loaded []string
	data, err := RenderMarkdown([]byte("Before ![A](red.png) between [![B](blue.png)](https://example.com) after.\n"), func(name string) ([]byte, error) {
		loaded = append(loaded, name)
		if name == "red.png" {
			return red, nil
		}
		return blue, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 2 || loaded[0] != "red.png" || loaded[1] != "blue.png" {
		t.Fatalf("mixed images dropped or reordered: %v", loaded)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	redY, blueY := -1, -1
	for y := decoded.Bounds().Min.Y; y < decoded.Bounds().Max.Y; y++ {
		for x := decoded.Bounds().Min.X; x < decoded.Bounds().Max.X; x++ {
			pixel := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
			if pixel == (color.NRGBA{R: 247, G: 9, B: 17, A: 255}) && redY < 0 {
				redY = y
			}
			if pixel == (color.NRGBA{R: 11, G: 29, B: 243, A: 255}) && blueY < 0 {
				blueY = y
			}
		}
	}
	if redY < 0 || blueY <= redY {
		t.Fatalf("drawn image order lost: red=%d blue=%d", redY, blueY)
	}
}
