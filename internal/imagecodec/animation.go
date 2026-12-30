package imagecodec

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"sort"
	"time"
)

const (
	maxGIFFrames     = 240
	maxAnimatedBytes = 40 << 20
	maxCanvasPixels  = 4 << 20
)

// Animation owns complete immutable BGRA frames. Frame zero shares its
// backing storage with the ordinary preview and remains the export poster.
type Animation struct {
	frames []Pixels
	ends   []time.Duration
	loops  int
}

func (a *Animation) PixelBytes() int64 {
	if a == nil || len(a.frames) == 0 {
		return 0
	}
	return int64(len(a.frames[0].Pix)) * int64(len(a.frames))
}

func (p Preview) PixelBytes() int {
	if p.Animation != nil {
		return int(p.Animation.PixelBytes())
	}
	return len(p.Pix)
}

// At works in elapsed visible time. A zero wait means no more redraws.
func (a *Animation) At(elapsed time.Duration) (Pixels, int, time.Duration) {
	if a == nil || len(a.frames) == 0 {
		return Pixels{}, 0, 0
	}
	last := len(a.frames) - 1
	cycle := a.ends[last]
	elapsed = max(0, elapsed)
	// LoopCount specifies repetitions after the initial play. Using a
	// quotient avoids overflow on files with large delays and repeat counts.
	iteration := elapsed / cycle
	if a.loops != 0 && iteration > time.Duration(max(0, a.loops)) {
		return a.frames[last], last, 0
	}
	pos := elapsed % cycle
	i := sort.Search(len(a.ends), func(j int) bool { return pos < a.ends[j] })
	if i == last && a.loops != 0 && iteration == time.Duration(max(0, a.loops)) {
		return a.frames[i], i, 0
	}
	return a.frames[i], i, a.ends[i] - pos
}

type gifPlan struct{ width, height, frames int }

// Inspect the container before DecodeAll can allocate a palette or image
// for every frame. Skip length-prefixed blocks, never search inside compressed
// data for a separator. The stdlib decoder still validates LZW and palettes.
func inspectGIF(data []byte) gifPlan {
	if len(data) < 14 || len(data) > MaxBytes || (string(data[:6]) != "GIF89a" && string(data[:6]) != "GIF87a") {
		return gifPlan{}
	}
	word := func(i int) int { return int(binary.LittleEndian.Uint16(data[i : i+2])) }
	w, h := word(6), word(8)
	if !ValidDimensions(w, h) || w*h > maxCanvasPixels {
		return gifPlan{}
	}
	tableSize := func(flags byte) int {
		if flags&0x80 != 0 {
			return 6 << uint(flags&7)
		}
		return 0
	}
	i := 13 + tableSize(data[10])
	n := 0
	extensions := 0
	for i < len(data) {
		kind := data[i]
		i++
		switch kind {
		case 0x3b:
			if n < 2 {
				return gifPlan{}
			}
			return gifPlan{w, h, n}
		case 0x21:
			extensions++
			if extensions > maxGIFFrames*4 || i >= len(data) {
				return gifPlan{}
			}
			i++ // extension label
		case 0x2c:
			if i+9 > len(data) {
				return gifPlan{}
			}
			x, y, dx, dy := word(i), word(i+2), word(i+4), word(i+6)
			n++
			if dx < 1 || dy < 1 || x+dx > w || y+dy > h || n > maxGIFFrames || n > maxAnimatedBytes/(4*w*h) {
				return gifPlan{}
			}
			i += 9 + tableSize(data[i+8]) + 1 // descriptor, local table, LZW minimum
		default:
			return gifPlan{}
		}
		for {
			if i >= len(data) {
				return gifPlan{}
			}
			size := int(data[i])
			i++
			if size == 0 {
				break
			}
			i += size
		}
	}
	return gifPlan{}
}

// AnimationReservation includes decoded paletted frames, color tables,
// working canvases and output. Static-only files do not reserve animation space.
func AnimationReservation(data []byte) int64 {
	p := inspectGIF(data)
	if p.frames == 0 {
		return 0
	}
	return int64(p.width*p.height)*int64(p.frames*5+12) + int64(p.frames)*(16<<10) + (128 << 10)
}

// DecodeAnimatedPreview falls back to a single image for unsupported animation
// data. It never accepts a first frame that exceeds the ordinary image limits.
func DecodeAnimatedPreview(data []byte, budget int) (Preview, error) {
	if budget <= 0 || len(data) > MaxBytes {
		return Preview{}, ErrTooLarge
	}
	plan := inspectGIF(data)
	if plan.frames > 0 && plan.width*plan.height*4*plan.frames <= budget {
		if g, err := gif.DecodeAll(bytes.NewReader(data)); err == nil && len(g.Image) == plan.frames && g.Config.Width == plan.width && g.Config.Height == plan.height {
			a := composeGIF(g)
			p := NewPreview(data, a.frames[0])
			p.Animation = a
			return p, nil
		}
	}
	if w, h, err := ProbeDimensions(data); err == nil && w > budget/4/h {
		return Preview{}, ErrTooLarge
	}
	poster, err := DecodePreview(data)
	if err == nil && len(poster.Pix) > budget {
		return Preview{}, ErrTooLarge
	}
	return poster, err
}

func composeGIF(g *gif.GIF) *Animation {
	canvas := image.NewRGBA(image.Rect(0, 0, g.Config.Width, g.Config.Height))
	a := &Animation{loops: g.LoopCount}
	var saved []byte
	var elapsed time.Duration
	for i, f := range g.Image {
		disposal := byte(0)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			saved = append(saved[:0], canvas.Pix...)
		}
		draw.Draw(canvas, f.Bounds(), f, f.Bounds().Min, draw.Over)
		pix := make([]byte, len(canvas.Pix))
		for off := 0; off < len(pix); off += 4 {
			src := canvas.Pix[off : off+4]
			pix[off], pix[off+1], pix[off+2], pix[off+3] = src[2], src[1], src[0], src[3]
		}
		a.frames = append(a.frames, Pixels{Pix: pix, Width: g.Config.Width, Height: g.Config.Height, Stride: canvas.Stride})
		delay := g.Delay[i]
		if delay <= 0 {
			delay = 10
		}
		elapsed += time.Duration(max(2, delay)) * 10 * time.Millisecond
		a.ends = append(a.ends, elapsed)
		switch disposal {
		case gif.DisposalPrevious:
			copy(canvas.Pix, saved)
		case gif.DisposalBackground:
			var bg color.Color = color.Transparent
			if palette, ok := g.Config.ColorModel.(color.Palette); ok && int(g.BackgroundIndex) < len(palette) {
				bg = palette[g.BackgroundIndex]
				for _, c := range f.Palette {
					if _, _, _, alpha := c.RGBA(); alpha == 0 {
						bg = color.Transparent
						break
					}
				}
			}
			draw.Draw(canvas, f.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
		}
	}
	return a
}
