package vectorrender

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
)

const (
	pngMaxDimension = 4096
	pngMaxBytes     = 8 << 20
)

var (
	colGroupFill = color.NRGBA{R: 0xf6, G: 0xf8, B: 0xfa, A: 0x8c}
	colGroupEdge = color.NRGBA{R: 0x8b, G: 0x94, B: 0x9e, A: 0xff}
	colNodeFill  = color.NRGBA{R: 0xea, G: 0xf2, B: 0xfa, A: 0xff}
	colStroke    = color.NRGBA{R: 0x57, G: 0x6d, B: 0x84, A: 0xff}
	colInk       = color.NRGBA{R: 0x24, G: 0x29, B: 0x2f, A: 0xff}
	colWhite     = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

// PNG rasterizes scene into a PNG image at scale (clamped to [1, 4]), returning
// PNG bytes alongside pixel width and height.
func (scene Scene) PNG(scale float64) ([]byte, int, int, error) {
	if scene.Width <= 0 || scene.Height <= 0 {
		return nil, 0, 0, errors.New("empty vector scene")
	}
	if scale < 1 {
		scale = 1
	} else if scale > 4 {
		scale = 4
	}
	pxW := int(math.Ceil(scene.Width * scale))
	pxH := int(math.Ceil(scene.Height * scale))
	for (pxW > pngMaxDimension || pxH > pngMaxDimension) && scale > 1 {
		scale = max(1, scale/2)
		pxW = int(math.Ceil(scene.Width * scale))
		pxH = int(math.Ceil(scene.Height * scale))
	}
	if pxW <= 0 || pxH <= 0 || pxW > pngMaxDimension || pxH > pngMaxDimension || pxW > (8<<20)/pxH {
		return nil, 0, 0, errors.New("vector scene exceeds PNG bounds")
	}
	img := image.NewNRGBA(image.Rect(0, 0, pxW, pxH))
	scene.DrawOn(img, 0, 0, scale)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, 0, 0, err
	}
	if out.Len() > pngMaxBytes {
		return nil, 0, 0, errors.New("encoded PNG exceeds limit")
	}
	return out.Bytes(), pxW, pxH, nil
}

// DrawOn rasterizes scene onto img with logical origin (offsetX, offsetY) and scale factor.
func (scene Scene) DrawOn(img *image.NRGBA, offsetX, offsetY, scale float64) {
	if img == nil || scale <= 0 {
		return
	}
	for _, op := range scene.Ops {
		switch op.Kind {
		case Rect:
			fill, stroke := colNodeFill, colStroke
			if op.Group {
				fill, stroke = colGroupFill, colGroupEdge
			} else if custom, ok := parseHexColor(op.Fill); ok {
				fill = custom
			}
			x0, y0 := (offsetX+op.At.X)*scale, (offsetY+op.At.Y)*scale
			w, h := op.Width*scale, op.Height*scale
			rawR := op.Radius
			if !op.Group && rawR == 0 {
				rawR = 4
			}
			r := min(rawR*scale, min(w, h)/2)
			fillRoundedRect(img, x0, y0, w, h, r, fill)
			strokeW := max(1.0, op.Size*scale)
			if op.Size > 0 {
				strokeRoundedRect(img, x0, y0, w, h, r, strokeW, op.Dashed || op.Group, stroke)
			}
		case Polygon:
			if len(op.Points) >= 3 {
				fill := colStroke
				if op.Size > 0 {
					fill = colNodeFill
				}
				if custom, ok := parseHexColor(op.Fill); ok {
					fill = custom
				}
				shifted := make([]Point, len(op.Points))
				for i, p := range op.Points {
					shifted[i] = Point{X: offsetX + p.X, Y: offsetY + p.Y}
				}
				fillPolygon(img, shifted, scale, fill)
				if op.Size > 0 {
					strokePolyline(img, append(append([]Point(nil), shifted...), shifted[0]), scale, max(1.0, op.Size*scale), op.Dashed, colStroke)
				}
			}
		case Line:
			if len(op.Points) >= 2 && op.Size > 0 {
				shifted := make([]Point, len(op.Points))
				for i, p := range op.Points {
					shifted[i] = Point{X: offsetX + p.X, Y: offsetY + p.Y}
				}
				strokePolyline(img, shifted, scale, max(1.0, op.Size*scale), op.Dashed, colStroke)
			}
		case Text:
			if op.Label {
				x0 := (offsetX + op.At.X - 3) * scale
				y0 := (offsetY + op.At.Y - op.Size) * scale
				w := (op.Width + 6) * scale
				h := (op.Size + 4) * scale
				fillRoundedRect(img, x0, y0, w, h, 2*scale, colWhite)
			}
			if len(op.Points) > 0 {
				points := make([]Point, len(op.Points))
				for i, point := range op.Points {
					points[i] = Point{X: offsetX + point.X, Y: offsetY + point.Y}
				}
				fillPolygon(img, points, scale, colInk)
				continue
			}
			drawStyledSceneText(img, op, offsetX, offsetY, scale)
		}
	}
}

// FillRoundedRect draws an anti-aliased rounded rectangle in pixel coordinates.
func FillRoundedRect(img *image.NRGBA, x, y, w, h, r float64, c color.NRGBA) {
	fillRoundedRect(img, x, y, w, h, r, c)
}

// MeasureTextWidth returns an accurate text advance width in pixels using the
// loaded fallback TrueType font when available, falling back to Approximate.
func MeasureTextWidth(value string, size float64) float64 {
	ttf := ensureFallbackFont()
	if ttf == nil || size <= 0 {
		return Approximate(value, size)
	}
	var width float64
	for _, r := range value {
		if g, ok := ttf.rasterize(r, size); ok {
			width += g.advanceUnitRatio * size
		} else {
			width += Approximate(string(r), size)
		}
	}
	return width
}

// DrawTextOnImage renders value at pixel coordinates (x, baselineY) and returns
// the final horizontal advance width in pixels.
func DrawTextOnImage(img *image.NRGBA, value string, x, baselineY, size float64, c color.NRGBA) float64 {
	drawSceneText(img, value, x, baselineY, size, 0, c)
	return MeasureTextWidth(value, size)
}

func blendPixel(img *image.NRGBA, x, y int, c color.NRGBA) {
	if !image.Pt(x, y).In(img.Rect) || c.A == 0 {
		return
	}
	if c.A == 0xff {
		img.SetNRGBA(x, y, c)
		return
	}
	dst := img.NRGBAAt(x, y)
	sa := float64(c.A) / 255.0
	da := float64(dst.A) / 255.0
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return
	}
	blend := func(sc, dc uint8) uint8 {
		v := (float64(sc)*sa + float64(dc)*da*(1-sa)) / outA
		return uint8(max(0, min(255, math.Round(v))))
	}
	img.SetNRGBA(x, y, color.NRGBA{
		R: blend(c.R, dst.R),
		G: blend(c.G, dst.G),
		B: blend(c.B, dst.B),
		A: uint8(max(0, min(255, math.Round(outA*255.0)))),
	})
}

func roundedContains(px, py, x, y, w, h, r float64) bool {
	if px < x || px > x+w || py < y || py > y+h {
		return false
	}
	if r <= 0 {
		return true
	}
	if px < x+r && py < y+r {
		return math.Hypot(px-(x+r), py-(y+r)) <= r
	}
	if px > x+w-r && py < y+r {
		return math.Hypot(px-(x+w-r), py-(y+r)) <= r
	}
	if px < x+r && py > y+h-r {
		return math.Hypot(px-(x+r), py-(y+h-r)) <= r
	}
	if px > x+w-r && py > y+h-r {
		return math.Hypot(px-(x+w-r), py-(y+h-r)) <= r
	}
	return true
}

func fillRoundedRect(img *image.NRGBA, x, y, w, h, r float64, c color.NRGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	minX := max(0, int(math.Floor(x)))
	maxX := min(img.Bounds().Dx()-1, int(math.Ceil(x+w)))
	minY := max(0, int(math.Floor(y)))
	maxY := min(img.Bounds().Dy()-1, int(math.Ceil(y+h)))
	for py := minY; py <= maxY; py++ {
		for px := minX; px <= maxX; px++ {
			if roundedContains(float64(px)+0.5, float64(py)+0.5, x, y, w, h, r) {
				blendPixel(img, px, py, c)
			}
		}
	}
}

func strokeRoundedRect(img *image.NRGBA, x, y, w, h, r, strokeW float64, dashed bool, c color.NRGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	half := strokeW / 2
	minX := max(0, int(math.Floor(x-half)))
	maxX := min(img.Bounds().Dx()-1, int(math.Ceil(x+w+half)))
	minY := max(0, int(math.Floor(y-half)))
	maxY := min(img.Bounds().Dy()-1, int(math.Ceil(y+h+half)))
	innerW, innerH := max(0, w-2*half), max(0, h-2*half)
	innerR := max(0, r-half)
	for py := minY; py <= maxY; py++ {
		for px := minX; px <= maxX; px++ {
			fx, fy := float64(px)+0.5, float64(py)+0.5
			outer := roundedContains(fx, fy, x-half, y-half, w+strokeW, h+strokeW, r+half)
			inner := innerW > 0 && innerH > 0 && roundedContains(fx, fy, x+half, y+half, innerW, innerH, innerR)
			if outer && !inner {
				if dashed && (int(fx+fy)/6)%2 == 1 {
					continue
				}
				blendPixel(img, px, py, c)
			}
		}
	}
}

func strokeSegment(img *image.NRGBA, p0, p1 Point, strokeW float64, dashed bool, dashOffset float64, c color.NRGBA) float64 {
	dx, dy := p1.X-p0.X, p1.Y-p0.Y
	dist := math.Hypot(dx, dy)
	if dist < 0.01 {
		return dashOffset
	}
	radius := max(0.5, strokeW/2)
	steps := int(math.Ceil(dist * 2))
	for s := 0; s <= steps; s++ {
		t := float64(s) / float64(steps)
		pos := dashOffset + t*dist
		if dashed && math.Mod(pos, 18) > 10 {
			continue
		}
		cx, cy := p0.X+t*dx, p0.Y+t*dy
		minX := max(0, int(math.Floor(cx-radius)))
		maxX := min(img.Bounds().Dx()-1, int(math.Ceil(cx+radius)))
		minY := max(0, int(math.Floor(cy-radius)))
		maxY := min(img.Bounds().Dy()-1, int(math.Ceil(cy+radius)))
		for py := minY; py <= maxY; py++ {
			for px := minX; px <= maxX; px++ {
				if math.Hypot(float64(px)+0.5-cx, float64(py)+0.5-cy) <= radius {
					img.SetNRGBA(px, py, c)
				}
			}
		}
	}
	return dashOffset + dist
}

func strokePolyline(img *image.NRGBA, pts []Point, scale, strokeW float64, dashed bool, c color.NRGBA) {
	dash := 0.0
	for i := 1; i < len(pts); i++ {
		a := Point{X: pts[i-1].X * scale, Y: pts[i-1].Y * scale}
		b := Point{X: pts[i].X * scale, Y: pts[i].Y * scale}
		dash = strokeSegment(img, a, b, strokeW, dashed, dash, c)
	}
}

func fillPolygon(img *image.NRGBA, pts []Point, scale float64, c color.NRGBA) {
	minY, maxY := img.Bounds().Dy()-1, 0
	scaled := make([]Point, len(pts))
	for i, p := range pts {
		sx, sy := p.X*scale, p.Y*scale
		scaled[i] = Point{X: sx, Y: sy}
		minY = min(minY, int(math.Floor(sy)))
		maxY = max(maxY, int(math.Ceil(sy)))
	}
	minY = max(0, minY)
	maxY = min(img.Bounds().Dy()-1, maxY)
	var xs []float64
	for py := minY; py <= maxY; py++ {
		fy := float64(py) + 0.5
		xs = xs[:0]
		n := len(scaled)
		j := n - 1
		for i := 0; i < n; j, i = i, i+1 {
			pi, pj := scaled[i], scaled[j]
			if (pi.Y <= fy && pj.Y > fy) || (pj.Y <= fy && pi.Y > fy) {
				x := pi.X + (fy-pi.Y)*(pj.X-pi.X)/(pj.Y-pi.Y)
				xs = append(xs, x)
			}
		}
		if len(xs) < 2 {
			continue
		}
		for a := 0; a < len(xs); a++ {
			for b := a + 1; b < len(xs); b++ {
				if xs[b] < xs[a] {
					xs[a], xs[b] = xs[b], xs[a]
				}
			}
		}
		// Retraced contour bridges contribute two equal crossings, not a filled
		// one-pixel span. Cancel the pair before rounding coverage to pixels.
		count := 0
		for _, x := range xs {
			if count > 0 && math.Abs(xs[count-1]-x) < 1e-7 {
				count--
			} else {
				xs[count] = x
				count++
			}
		}
		xs = xs[:count]
		for k := 0; k+1 < len(xs); k += 2 {
			x0 := max(0, int(math.Floor(xs[k])))
			x1 := min(img.Bounds().Dx()-1, int(math.Ceil(xs[k+1])))
			for px := x0; px <= x1; px++ {
				blendPixel(img, px, py, c)
			}
		}
	}
}

func parseHexColor(hex string) (color.NRGBA, bool) {
	if len(hex) == 0 || hex[0] != '#' {
		return color.NRGBA{}, false
	}
	hex = hex[1:]
	nibble := func(b byte) (uint8, bool) {
		switch {
		case b >= '0' && b <= '9':
			return b - '0', true
		case b >= 'a' && b <= 'f':
			return b - 'a' + 10, true
		case b >= 'A' && b <= 'F':
			return b - 'A' + 10, true
		default:
			return 0, false
		}
	}
	if len(hex) == 3 {
		r, ok1 := nibble(hex[0])
		g, ok2 := nibble(hex[1])
		b, ok3 := nibble(hex[2])
		if !ok1 || !ok2 || !ok3 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: r*16 + r, G: g*16 + g, B: b*16 + b, A: 0xff}, true
	}
	if len(hex) != 6 {
		return color.NRGBA{}, false
	}
	pair := func(hi, lo byte) (uint8, bool) {
		a, ok1 := nibble(hi)
		b, ok2 := nibble(lo)
		return a*16 + b, ok1 && ok2
	}
	r, ok1 := pair(hex[0], hex[1])
	g, ok2 := pair(hex[2], hex[3])
	b, ok3 := pair(hex[4], hex[5])
	if !ok1 || !ok2 || !ok3 {
		return color.NRGBA{}, false
	}
	return color.NRGBA{R: r, G: g, B: b, A: 0xff}, true
}

func drawSceneText(img *image.NRGBA, value string, x, baselineY, size, boxWidth float64, c color.NRGBA) {
	if value == "" || size <= 0 {
		return
	}
	ttf := ensureFallbackFont()
	pixelScale := max(1, int(math.Round(size/10.0)))
	glyphH := 7 * pixelScale
	topY := int(math.Round(baselineY)) - glyphH
	cursorX := x
	baseYInt := int(math.Round(baselineY))
	stepASCII := float64(6 * pixelScale)
	stepWide := float64(7 * pixelScale)
	for _, r := range value {
		if ttf != nil {
			if g, ok := ttf.rasterize(r, size); ok {
				drawAlphaGlyph(img, int(math.Round(cursorX)), baseYInt, g, c)
				cursorX += g.advanceUnitRatio * size
				if boxWidth > 0 && cursorX > x+boxWidth*1.4 {
					break
				}
				continue
			}
		}
		if r == ' ' {
			cursorX += stepASCII / 2
			continue
		}
		if glyph, ok := tinyFont5x7[r]; ok {
			drawBitmapGlyph(img, int(math.Round(cursorX)), topY, pixelScale, glyph, c)
			cursorX += stepASCII
		} else if r >= 0x20 && r <= 0x7e {
			// Generic ASCII fallback box outline
			drawBitmapGlyph(img, int(math.Round(cursorX)), topY, pixelScale, [7]uint8{0x1e, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1e}, c)
			cursorX += stepASCII
		} else {
			// Compact fallback bar when no TrueType font is configured
			w := max(2, int(stepWide)-pixelScale)
			fillRoundedRect(img, cursorX, float64(topY+pixelScale), float64(w), float64(glyphH-pixelScale), float64(pixelScale)/2, withGlyphFallbackAlpha(c))
			cursorX += stepWide
		}
		if boxWidth > 0 && cursorX > x+boxWidth*1.4 {
			break
		}
	}
}

func withGlyphFallbackAlpha(c color.NRGBA) color.NRGBA {
	c.A = 0xc0
	return c
}

func drawBitmapGlyph(img *image.NRGBA, x0, y0, s int, rows [7]uint8, c color.NRGBA) {
	for row := 0; row < 7; row++ {
		bits := rows[row]
		for col := 0; col < 5; col++ {
			if bits&(1<<uint(4-col)) == 0 {
				continue
			}
			for dy := 0; dy < s; dy++ {
				for dx := 0; dx < s; dx++ {
					blendPixel(img, x0+col*s+dx, y0+row*s+dy, c)
				}
			}
		}
	}
}

// tinyFont5x7 covers printable ASCII for standalone pure-Go PNG fallback.
var tinyFont5x7 = map[rune][7]uint8{
	'!': {0x04, 0x04, 0x04, 0x04, 0x04, 0x00, 0x04},
	'"': {0x0a, 0x0a, 0x0a, 0x00, 0x00, 0x00, 0x00},
	'#': {0x0a, 0x0a, 0x1f, 0x0a, 0x1f, 0x0a, 0x0a},
	'%': {0x19, 0x1a, 0x04, 0x04, 0x0b, 0x13, 0x00},
	'&': {0x0c, 0x12, 0x14, 0x08, 0x15, 0x12, 0x0d},
	'(': {0x02, 0x04, 0x08, 0x08, 0x08, 0x04, 0x02},
	')': {0x08, 0x04, 0x02, 0x02, 0x02, 0x04, 0x08},
	'*': {0x00, 0x04, 0x15, 0x0e, 0x15, 0x04, 0x00},
	'+': {0x00, 0x04, 0x04, 0x1f, 0x04, 0x04, 0x00},
	',': {0x00, 0x00, 0x00, 0x00, 0x04, 0x04, 0x08},
	'-': {0x00, 0x00, 0x00, 0x1f, 0x00, 0x00, 0x00},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0c, 0x0c},
	'/': {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
	':': {0x00, 0x0c, 0x0c, 0x00, 0x0c, 0x0c, 0x00},
	';': {0x00, 0x0c, 0x0c, 0x00, 0x04, 0x04, 0x08},
	'<': {0x02, 0x04, 0x08, 0x10, 0x08, 0x04, 0x02},
	'=': {0x00, 0x00, 0x1f, 0x00, 0x1f, 0x00, 0x00},
	'>': {0x08, 0x04, 0x02, 0x01, 0x02, 0x04, 0x08},
	'?': {0x0e, 0x11, 0x02, 0x04, 0x04, 0x00, 0x04},
	'[': {0x0e, 0x08, 0x08, 0x08, 0x08, 0x08, 0x0e},
	']': {0x0e, 0x02, 0x02, 0x02, 0x02, 0x02, 0x0e},
	'_': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x1f},
	'0': {0x0e, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0e},
	'1': {0x04, 0x0c, 0x04, 0x04, 0x04, 0x04, 0x0e},
	'2': {0x0e, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1f},
	'3': {0x1f, 0x02, 0x04, 0x02, 0x01, 0x11, 0x0e},
	'4': {0x02, 0x06, 0x0a, 0x12, 0x1f, 0x02, 0x02},
	'5': {0x1f, 0x10, 0x1e, 0x01, 0x01, 0x11, 0x0e},
	'6': {0x06, 0x08, 0x10, 0x1e, 0x11, 0x11, 0x0e},
	'7': {0x1f, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0e, 0x11, 0x11, 0x0e, 0x11, 0x11, 0x0e},
	'9': {0x0e, 0x11, 0x11, 0x0f, 0x01, 0x02, 0x0c},
	'A': {0x0e, 0x11, 0x11, 0x1f, 0x11, 0x11, 0x11},
	'B': {0x1e, 0x11, 0x11, 0x1e, 0x11, 0x11, 0x1e},
	'C': {0x0e, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0e},
	'D': {0x1c, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1c},
	'E': {0x1f, 0x10, 0x10, 0x1e, 0x10, 0x10, 0x1f},
	'F': {0x1f, 0x10, 0x10, 0x1e, 0x10, 0x10, 0x10},
	'G': {0x0e, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0f},
	'H': {0x11, 0x11, 0x11, 0x1f, 0x11, 0x11, 0x11},
	'I': {0x0e, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0e},
	'J': {0x07, 0x02, 0x02, 0x02, 0x12, 0x12, 0x0c},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1f},
	'M': {0x11, 0x1b, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0e, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0e},
	'P': {0x1e, 0x11, 0x11, 0x1e, 0x10, 0x10, 0x10},
	'Q': {0x0e, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0d},
	'R': {0x1e, 0x11, 0x11, 0x1e, 0x14, 0x12, 0x11},
	'S': {0x0f, 0x10, 0x10, 0x0e, 0x01, 0x01, 0x1e},
	'T': {0x1f, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0e},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0a, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1b, 0x11},
	'X': {0x11, 0x11, 0x0a, 0x04, 0x0a, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0a, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1f, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1f},
	'a': {0x00, 0x00, 0x0e, 0x01, 0x0f, 0x11, 0x0f},
	'b': {0x10, 0x10, 0x1e, 0x11, 0x11, 0x11, 0x1e},
	'c': {0x00, 0x00, 0x0f, 0x10, 0x10, 0x10, 0x0f},
	'd': {0x01, 0x01, 0x0f, 0x11, 0x11, 0x11, 0x0f},
	'e': {0x00, 0x00, 0x0e, 0x11, 0x1f, 0x10, 0x0e},
	'f': {0x06, 0x08, 0x1c, 0x08, 0x08, 0x08, 0x08},
	'g': {0x00, 0x00, 0x0f, 0x11, 0x0f, 0x01, 0x0e},
	'h': {0x10, 0x10, 0x1e, 0x11, 0x11, 0x11, 0x11},
	'i': {0x04, 0x00, 0x0c, 0x04, 0x04, 0x04, 0x0e},
	'j': {0x02, 0x00, 0x06, 0x02, 0x02, 0x12, 0x0c},
	'k': {0x10, 0x10, 0x12, 0x14, 0x18, 0x14, 0x12},
	'l': {0x0c, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0e},
	'm': {0x00, 0x00, 0x1a, 0x15, 0x15, 0x11, 0x11},
	'n': {0x00, 0x00, 0x1e, 0x11, 0x11, 0x11, 0x11},
	'o': {0x00, 0x00, 0x0e, 0x11, 0x11, 0x11, 0x0e},
	'p': {0x00, 0x00, 0x1e, 0x11, 0x1e, 0x10, 0x10},
	'q': {0x00, 0x00, 0x0f, 0x11, 0x0f, 0x01, 0x01},
	'r': {0x00, 0x00, 0x16, 0x19, 0x10, 0x10, 0x10},
	's': {0x00, 0x00, 0x0f, 0x10, 0x0e, 0x01, 0x1e},
	't': {0x08, 0x08, 0x1c, 0x08, 0x08, 0x08, 0x06},
	'u': {0x00, 0x00, 0x11, 0x11, 0x11, 0x13, 0x0d},
	'v': {0x00, 0x00, 0x11, 0x11, 0x11, 0x0a, 0x04},
	'w': {0x00, 0x00, 0x11, 0x11, 0x15, 0x15, 0x0a},
	'x': {0x00, 0x00, 0x11, 0x0a, 0x04, 0x0a, 0x11},
	'y': {0x00, 0x00, 0x11, 0x11, 0x0f, 0x01, 0x0e},
	'z': {0x00, 0x00, 0x1f, 0x02, 0x04, 0x08, 0x1f},
}
