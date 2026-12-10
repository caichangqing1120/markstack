package vectorrender

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/gomonobolditalic"
	"golang.org/x/image/font/gofont/gomonoitalic"
)

var textStyleFonts [8]struct {
	once sync.Once
	font *ttfFont
}

func sceneTextFont(op Op) *ttfFont {
	index := 0
	if op.Bold {
		index |= 1
	}
	if op.Italic {
		index |= 2
	}
	if op.Mono {
		index |= 4
	}
	if index == 0 {
		return nil
	}
	entry := &textStyleFonts[index]
	entry.once.Do(func() {
		data := [8][]byte{nil, gobold.TTF, goitalic.TTF, gobolditalic.TTF, gomono.TTF, gomonobold.TTF, gomonoitalic.TTF, gomonobolditalic.TTF}[index]
		font, err := parseTTF(data)
		if err != nil {
			panic(fmt.Sprintf("invalid bundled Go text-style font: %v", err))
		}
		entry.font = font
	})
	return entry.font
}

func drawStyledSceneText(img *image.NRGBA, op Op, offsetX, offsetY, scale float64) {
	font := sceneTextFont(op)
	if font == nil {
		drawSceneText(img, op.Text, (offsetX+op.At.X)*scale, (offsetY+op.At.Y)*scale, op.Size*scale, op.Width*scale, colInk)
		return
	}
	fallback := ensureFallbackFont()
	size := op.Size * scale
	type run struct {
		glyph    *alphaGlyph
		value    rune
		advance  float64
		fallback bool
	}
	var runs []run
	width := 0.0
	for _, value := range op.Text {
		glyph, ok := font.rasterize(value, size)
		usedFallback := !ok
		if !ok && fallback != nil {
			glyph, ok = fallback.rasterize(value, size)
		}
		advance := Approximate(string(value), size)
		if ok {
			advance = glyph.advanceUnitRatio * size
		}
		runs = append(runs, run{glyph: glyph, value: value, advance: advance, fallback: usedFallback})
		width += advance
	}
	fit := 1.0
	if op.Width > 0 && width > op.Width*scale {
		fit = op.Width * scale / width
	}
	x, baseline := (offsetX+op.At.X)*scale, int(math.Round((offsetY+op.At.Y)*scale))
	for _, run := range runs {
		if run.glyph != nil {
			shear, strength := 0.0, 0.0
			if run.fallback {
				if op.Italic {
					shear = .2
				}
				if op.Bold {
					strength = max(1, size*.025)
				}
			}
			drawFittedAlphaGlyph(img, x, baseline, run.glyph, fit, shear, strength, colInk)
		} else {
			drawSceneText(img, string(run.value), x, float64(baseline), size, 0, colInk)
		}
		x += run.advance * fit
	}
}

// Keep the shared scene's advance while retaining full styled runs. This avoids
// truncating narrow-letter monospace runs at the old proportional-text guard.
func drawFittedAlphaGlyph(img *image.NRGBA, x float64, baseline int, glyph *alphaGlyph, fit, shear, strength float64, ink color.NRGBA) {
	if fit == 1 && shear == 0 && strength == 0 {
		drawAlphaGlyph(img, int(math.Round(x)), baseline, glyph, ink)
		return
	}
	for y := 0; y < glyph.height; y++ {
		left := int(math.Round(x + (float64(glyph.offsetX)-float64(glyph.offsetY+y)*shear)*fit))
		for dx := 0; dx < int(math.Ceil(float64(glyph.width)*fit)); dx++ {
			source := max(0, min(float64(glyph.width-1), (float64(dx)+.5)/fit-.5))
			a := int(source)
			b := min(a+1, glyph.width-1)
			weight := source - float64(a)
			alpha := float64(glyph.alpha[y*glyph.width+a])*(1-weight) + float64(glyph.alpha[y*glyph.width+b])*weight
			pixel := ink
			pixel.A = uint8(float64(ink.A) * alpha / 255)
			for stroke := 0; stroke <= int(math.Ceil(strength*fit)); stroke++ {
				blendPixel(img, left+dx+stroke, baseline+glyph.offsetY+y, pixel)
			}
		}
	}
}
