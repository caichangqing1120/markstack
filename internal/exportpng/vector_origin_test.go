package exportpng

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"testing"

	"markstack/internal/exporthtml"
	"markstack/internal/vectorrender"
)

func TestScaledVectorKeepsItsPageOriginAfterParagraph(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, sceneWidth := range []float64{100, 200} {
			t.Run(fmt.Sprintf("dark-%v/width-%g", dark, sceneWidth), func(t *testing.T) {
				palette := defaultCardPalette()
				palette.dark = dark
				if dark {
					palette.cardBg = color.NRGBA{R: 0x22, G: 0x22, B: 0x1f, A: 255}
					palette.ink = color.NRGBA{R: 0xee, G: 0xea, B: 0xe1, A: 255}
				}
				img := image.NewNRGBA(image.Rect(0, 0, 500, 500))
				fillSolid(img, palette.cardBg)
				renderer := pngRenderer{img: img, pal: palette, y: 50}
				const x, width = 40.0, 100.0
				renderer.drawWrappedParagraph(x, 260, 14.5, 23, palette.ink, "CHART_GIT_BEGIN")
				renderer.y += 10
				origin := renderer.y
				previous := bytes.Clone(img.Pix[:int(origin*pngScale)*img.Stride])
				scene := vectorrender.Scene{Width: sceneWidth, Height: 80, Ops: []vectorrender.Op{{Kind: vectorrender.Rect, At: vectorrender.Point{X: 20, Y: 24}, Width: 40, Height: 20, Fill: "#ec1928"}}}
				renderer.drawVector(exporthtml.Vector{Scene: scene}, x, width)
				if !bytes.Equal(previous, img.Pix[:len(previous)]) {
					t.Error("fitting a technical scene repainted the preceding paragraph")
				}
				fit, inset := min(1.0, width/sceneWidth), 0.0
				if dark {
					inset = 8
				}
				px := int((x + 40*fit) * pngScale)
				py := int((origin + inset + 34*fit) * pngScale)
				if got := img.NRGBAAt(px, py); got != (color.NRGBA{R: 0xec, G: 0x19, B: 0x28, A: 255}) {
					t.Errorf("scene missed its absolute page position: pixel(%d,%d)=%v", px, py, got)
				}
				spacing := 12.0
				if dark {
					spacing = 28
				}
				if renderer.y != origin+scene.Height*fit+spacing {
					t.Error("drawing changed the reserved technical flow height")
				}
			})
		}
	}
}
