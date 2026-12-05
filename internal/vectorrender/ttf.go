package vectorrender

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"math"
	"sort"
	"sync"
)

var (
	fallbackFontMu     sync.Mutex
	fallbackFontLoader func() ([]byte, error)
	fallbackFontTried  bool
	fallbackFont       *ttfFont
)

// SetFallbackFontLoader registers an optional lazy TrueType font loader used by
// Scene.PNG to rasterize CJK and Latin glyphs with smooth anti-aliased outlines.
func SetFallbackFontLoader(loader func() ([]byte, error)) {
	fallbackFontMu.Lock()
	defer fallbackFontMu.Unlock()
	fallbackFontLoader = loader
	if loader != nil {
		fallbackFontTried = false
		fallbackFont = nil
	}
}

func ensureFallbackFont() *ttfFont {
	fallbackFontMu.Lock()
	if fallbackFontTried {
		f := fallbackFont
		fallbackFontMu.Unlock()
		return f
	}
	loader := fallbackFontLoader
	fallbackFontTried = true
	fallbackFontMu.Unlock()
	if loader == nil {
		return nil
	}
	data, err := loader()
	if err != nil || len(data) == 0 {
		return nil
	}
	parsed, err := parseTTF(data)
	if err != nil {
		return nil
	}
	fallbackFontMu.Lock()
	fallbackFont = parsed
	fallbackFontMu.Unlock()
	return parsed
}

type ttfPoint struct {
	x, y    float64
	onCurve bool
}

type ttfContour []ttfPoint

type cmapFmt4Seg struct {
	start, end uint16
	delta      int16
	rangeOff   uint16
	idOffset   int
}

type cmapFmt12Group struct {
	startChar, endChar, startGlyph uint32
}

type glyphKey struct {
	r  rune
	px int
}

type alphaGlyph struct {
	width, height    int
	offsetX, offsetY int
	advanceUnitRatio float64
	alpha            []uint8
}

type ttfFont struct {
	data             []byte
	tables           map[string][]byte
	unitsPerEm       uint16
	indexToLocFormat int16
	numGlyphs        int
	numHMetrics      int
	loca             []byte
	glyf             []byte
	hmtx             []byte
	fmt4             []cmapFmt4Seg
	fmt4Table        []byte
	fmt12            []cmapFmt12Group

	cacheMu sync.RWMutex
	cache   map[glyphKey]*alphaGlyph
}

func parseTTF(data []byte) (*ttfFont, error) {
	if len(data) < 12 {
		return nil, errors.New("ttf too short")
	}
	sfnt := binary.BigEndian.Uint32(data[:4])
	if sfnt != 0x00010000 && sfnt != 0x74727565 {
		return nil, errors.New("unsupported sfnt tag")
	}
	numTables := int(binary.BigEndian.Uint16(data[4:6]))
	if len(data) < 12+numTables*16 {
		return nil, errors.New("truncated table directory")
	}
	tables := make(map[string][]byte, numTables)
	for i := range numTables {
		rec := data[12+i*16:]
		tag := string(rec[:4])
		off := int(binary.BigEndian.Uint32(rec[8:12]))
		size := int(binary.BigEndian.Uint32(rec[12:16]))
		if off < 0 || size < 0 || off+size > len(data) {
			return nil, errors.New("invalid table bounds")
		}
		tables[tag] = data[off : off+size]
	}
	for _, req := range []string{"head", "maxp", "loca", "glyf", "cmap", "hhea", "hmtx"} {
		if _, ok := tables[req]; !ok {
			return nil, errors.New("missing required ttf table: " + req)
		}
	}
	head := tables["head"]
	maxp := tables["maxp"]
	hhea := tables["hhea"]
	if len(head) < 54 || len(maxp) < 6 || len(hhea) < 36 {
		return nil, errors.New("truncated font header tables")
	}
	unitsPerEm := binary.BigEndian.Uint16(head[18:20])
	if unitsPerEm == 0 {
		return nil, errors.New("zero unitsPerEm")
	}
	f := &ttfFont{
		data:             data,
		tables:           tables,
		unitsPerEm:       unitsPerEm,
		indexToLocFormat: int16(binary.BigEndian.Uint16(head[50:52])),
		numGlyphs:        int(binary.BigEndian.Uint16(maxp[4:6])),
		numHMetrics:      int(binary.BigEndian.Uint16(hhea[34:36])),
		loca:             tables["loca"],
		glyf:             tables["glyf"],
		hmtx:             tables["hmtx"],
		cache:            make(map[glyphKey]*alphaGlyph, 256),
	}
	if err := f.parseCmap(tables["cmap"]); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *ttfFont) parseCmap(cmap []byte) error {
	if len(cmap) < 4 {
		return errors.New("truncated cmap")
	}
	numSubtables := int(binary.BigEndian.Uint16(cmap[2:4]))
	if len(cmap) < 4+numSubtables*8 {
		return errors.New("truncated cmap subtables")
	}
	bestFmt12Off := -1
	bestFmt4Off := -1
	for i := range numSubtables {
		rec := cmap[4+i*8:]
		pid := binary.BigEndian.Uint16(rec[0:2])
		eid := binary.BigEndian.Uint16(rec[2:4])
		off := int(binary.BigEndian.Uint32(rec[4:8]))
		if off < 0 || off+4 > len(cmap) {
			continue
		}
		format := binary.BigEndian.Uint16(cmap[off : off+2])
		if format == 12 && ((pid == 3 && eid == 10) || (pid == 0 && eid == 4) || bestFmt12Off < 0) {
			bestFmt12Off = off
		} else if format == 4 && ((pid == 3 && eid == 1) || (pid == 0 && eid == 3) || bestFmt4Off < 0) {
			bestFmt4Off = off
		}
	}
	if bestFmt12Off >= 0 {
		sub := cmap[bestFmt12Off:]
		if len(sub) >= 16 {
			nGroups := int(binary.BigEndian.Uint32(sub[12:16]))
			if len(sub) >= 16+nGroups*12 {
				f.fmt12 = make([]cmapFmt12Group, nGroups)
				for i := range nGroups {
					g := sub[16+i*12:]
					f.fmt12[i] = cmapFmt12Group{
						startChar:  binary.BigEndian.Uint32(g[0:4]),
						endChar:    binary.BigEndian.Uint32(g[4:8]),
						startGlyph: binary.BigEndian.Uint32(g[8:12]),
					}
				}
			}
		}
	}
	if bestFmt4Off >= 0 {
		sub := cmap[bestFmt4Off:]
		if len(sub) >= 14 {
			segCount := int(binary.BigEndian.Uint16(sub[6:8])) / 2
			endOff := 14
			startOff := endOff + segCount*2 + 2
			deltaOff := startOff + segCount*2
			rangeOff := deltaOff + segCount*2
			if len(sub) >= rangeOff+segCount*2 {
				f.fmt4Table = sub
				f.fmt4 = make([]cmapFmt4Seg, segCount)
				for i := range segCount {
					f.fmt4[i] = cmapFmt4Seg{
						end:      binary.BigEndian.Uint16(sub[endOff+i*2:]),
						start:    binary.BigEndian.Uint16(sub[startOff+i*2:]),
						delta:    int16(binary.BigEndian.Uint16(sub[deltaOff+i*2:])),
						rangeOff: binary.BigEndian.Uint16(sub[rangeOff+i*2:]),
						idOffset: rangeOff + i*2,
					}
				}
			}
		}
	}
	if len(f.fmt12) == 0 && len(f.fmt4) == 0 {
		return errors.New("no usable cmap subtable")
	}
	return nil
}

func (f *ttfFont) glyphIndex(r rune) uint16 {
	if r < 0 {
		return 0
	}
	code := uint32(r)
	if len(f.fmt12) > 0 {
		i := sort.Search(len(f.fmt12), func(idx int) bool {
			return f.fmt12[idx].endChar >= code
		})
		if i < len(f.fmt12) && code >= f.fmt12[i].startChar && code <= f.fmt12[i].endChar {
			gid := f.fmt12[i].startGlyph + (code - f.fmt12[i].startChar)
			if int(gid) < f.numGlyphs {
				return uint16(gid)
			}
		}
	}
	if code <= 0xffff && len(f.fmt4) > 0 {
		c16 := uint16(code)
		i := sort.Search(len(f.fmt4), func(idx int) bool {
			return f.fmt4[idx].end >= c16
		})
		if i < len(f.fmt4) && c16 >= f.fmt4[i].start && c16 <= f.fmt4[i].end {
			seg := f.fmt4[i]
			var gid uint16
			if seg.rangeOff == 0 {
				gid = uint16(int32(c16) + int32(seg.delta))
			} else {
				addr := seg.idOffset + int(seg.rangeOff) + 2*int(c16-seg.start)
				if addr >= 0 && addr+2 <= len(f.fmt4Table) {
					val := binary.BigEndian.Uint16(f.fmt4Table[addr:])
					if val != 0 {
						gid = uint16(int32(val) + int32(seg.delta))
					}
				}
			}
			if int(gid) < f.numGlyphs {
				return gid
			}
		}
	}
	if fb := fallbackMathRune(r); fb != r {
		return f.glyphIndex(fb)
	}
	return 0
}

func fallbackMathRune(r rune) rune {
	switch r {
	case 'ℒ', 'ℓ':
		if r == 'ℓ' {
			return 'l'
		}
		return 'L'
	case 'ℋ', 'ℍ':
		return 'H'
	case 'ℛ', 'ℝ', 'ℜ':
		return 'R'
	case 'ℕ':
		return 'N'
	case 'ℤ':
		return 'Z'
	case 'ℚ':
		return 'Q'
	case 'ℂ':
		return 'C'
	case 'ℙ':
		return 'P'
	case 'ℰ', '𝔼':
		return 'E'
	case 'ℱ':
		return 'F'
	case 'ℳ':
		return 'M'
	case 'ℬ':
		return 'B'
	case 'ℐ', 'ℑ':
		return 'I'
	}
	// Mathematical Alphanumeric Symbols block (U+1D400 .. U+1D7FF)
	switch {
	case r >= 0x1D400 && r <= 0x1D6A3:
		// 13 alphabets × (26 upper + 26 lower) = 676 code points
		off := int(r - 0x1D400)
		slot := off % 52
		if slot < 26 {
			return rune('A' + slot)
		}
		return rune('a' + (slot - 26))
	case r >= 0x1D7CE && r <= 0x1D7FF:
		return rune('0' + int(r-0x1D7CE)%10)
	}
	return r
}

func (f *ttfFont) advanceWidth(gid uint16) uint16 {
	if f.numHMetrics <= 0 || len(f.hmtx) < 4 {
		return f.unitsPerEm / 2
	}
	idx := min(int(gid), f.numHMetrics-1)
	if idx*4+2 > len(f.hmtx) {
		return f.unitsPerEm / 2
	}
	return binary.BigEndian.Uint16(f.hmtx[idx*4:])
}

func (f *ttfFont) glyphRange(gid uint16) (start, end int, ok bool) {
	if int(gid) >= f.numGlyphs {
		return 0, 0, false
	}
	if f.indexToLocFormat == 0 {
		off := int(gid) * 2
		if off+4 > len(f.loca) {
			return 0, 0, false
		}
		start = int(binary.BigEndian.Uint16(f.loca[off:])) * 2
		end = int(binary.BigEndian.Uint16(f.loca[off+2:])) * 2
	} else {
		off := int(gid) * 4
		if off+8 > len(f.loca) {
			return 0, 0, false
		}
		start = int(binary.BigEndian.Uint32(f.loca[off:]))
		end = int(binary.BigEndian.Uint32(f.loca[off+4:]))
	}
	if start < 0 || end < start || end > len(f.glyf) {
		return 0, 0, false
	}
	return start, end, true
}

func (f *ttfFont) glyphContours(gid uint16, depth int) ([]ttfContour, error) {
	if depth > 8 {
		return nil, nil
	}
	start, end, ok := f.glyphRange(gid)
	if !ok || start == end {
		return nil, nil
	}
	g := f.glyf[start:end]
	if len(g) < 10 {
		return nil, nil
	}
	numContours := int16(binary.BigEndian.Uint16(g[0:2]))
	if numContours == 0 {
		return nil, nil
	}
	if numContours > 0 {
		return parseSimpleGlyph(g, int(numContours))
	}
	return f.parseCompositeGlyph(g[10:], depth)
}

func parseSimpleGlyph(g []byte, numContours int) ([]ttfContour, error) {
	if len(g) < 10+numContours*2+2 {
		return nil, nil
	}
	endPts := make([]int, numContours)
	for i := range numContours {
		endPts[i] = int(binary.BigEndian.Uint16(g[10+i*2:]))
	}
	numPts := endPts[numContours-1] + 1
	pos := 10 + numContours*2
	instrLen := int(binary.BigEndian.Uint16(g[pos:]))
	pos += 2 + instrLen
	if pos > len(g) {
		return nil, nil
	}
	flags := make([]byte, numPts)
	for i := 0; i < numPts && pos < len(g); {
		fl := g[pos]
		pos++
		flags[i] = fl
		i++
		if fl&0x08 != 0 && pos < len(g) {
			rep := int(g[pos])
			pos++
			for r := 0; r < rep && i < numPts; r++ {
				flags[i] = fl
				i++
			}
		}
	}
	xs := make([]int, numPts)
	curX := 0
	for i := range numPts {
		fl := flags[i]
		if fl&0x02 != 0 {
			if pos >= len(g) {
				break
			}
			dx := int(g[pos])
			pos++
			if fl&0x10 == 0 {
				dx = -dx
			}
			curX += dx
		} else if fl&0x10 == 0 {
			if pos+2 > len(g) {
				break
			}
			curX += int(int16(binary.BigEndian.Uint16(g[pos:])))
			pos += 2
		}
		xs[i] = curX
	}
	ys := make([]int, numPts)
	curY := 0
	for i := range numPts {
		fl := flags[i]
		if fl&0x04 != 0 {
			if pos >= len(g) {
				break
			}
			dy := int(g[pos])
			pos++
			if fl&0x20 == 0 {
				dy = -dy
			}
			curY += dy
		} else if fl&0x20 == 0 {
			if pos+2 > len(g) {
				break
			}
			curY += int(int16(binary.BigEndian.Uint16(g[pos:])))
			pos += 2
		}
		ys[i] = curY
	}
	contours := make([]ttfContour, 0, numContours)
	cStart := 0
	for _, cEnd := range endPts {
		if cEnd < cStart || cEnd >= numPts {
			break
		}
		raw := make(ttfContour, 0, cEnd-cStart+1)
		for i := cStart; i <= cEnd; i++ {
			raw = append(raw, ttfPoint{x: float64(xs[i]), y: float64(ys[i]), onCurve: flags[i]&0x01 != 0})
		}
		if flat := flattenContour(raw); len(flat) >= 3 {
			contours = append(contours, flat)
		}
		cStart = cEnd + 1
	}
	return contours, nil
}

func (f *ttfFont) parseCompositeGlyph(p []byte, depth int) ([]ttfContour, error) {
	var out []ttfContour
	pos := 0
	for pos+4 <= len(p) {
		fl := binary.BigEndian.Uint16(p[pos:])
		subGID := binary.BigEndian.Uint16(p[pos+2:])
		pos += 4
		var arg1, arg2 int
		if fl&0x0001 != 0 {
			if pos+4 > len(p) {
				break
			}
			if fl&0x0002 != 0 {
				arg1 = int(int16(binary.BigEndian.Uint16(p[pos:])))
				arg2 = int(int16(binary.BigEndian.Uint16(p[pos+2:])))
			} else {
				arg1 = int(binary.BigEndian.Uint16(p[pos:]))
				arg2 = int(binary.BigEndian.Uint16(p[pos+2:]))
			}
			pos += 4
		} else {
			if pos+2 > len(p) {
				break
			}
			if fl&0x0002 != 0 {
				arg1 = int(int8(p[pos]))
				arg2 = int(int8(p[pos+1]))
			} else {
				arg1 = int(p[pos])
				arg2 = int(p[pos+1])
			}
			pos += 2
		}
		a, b, c, d := 1.0, 0.0, 0.0, 1.0
		switch {
		case fl&0x0008 != 0:
			if pos+2 > len(p) {
				break
			}
			s := float64(int16(binary.BigEndian.Uint16(p[pos:]))) / 16384.0
			a, d = s, s
			pos += 2
		case fl&0x0040 != 0:
			if pos+4 > len(p) {
				break
			}
			a = float64(int16(binary.BigEndian.Uint16(p[pos:]))) / 16384.0
			d = float64(int16(binary.BigEndian.Uint16(p[pos+2:]))) / 16384.0
			pos += 4
		case fl&0x0080 != 0:
			if pos+8 > len(p) {
				break
			}
			a = float64(int16(binary.BigEndian.Uint16(p[pos:]))) / 16384.0
			b = float64(int16(binary.BigEndian.Uint16(p[pos+2:]))) / 16384.0
			c = float64(int16(binary.BigEndian.Uint16(p[pos+4:]))) / 16384.0
			d = float64(int16(binary.BigEndian.Uint16(p[pos+6:]))) / 16384.0
			pos += 8
		}
		dx, dy := 0.0, 0.0
		if fl&0x0002 != 0 {
			dx, dy = float64(arg1), float64(arg2)
		}
		sub, err := f.glyphContours(subGID, depth+1)
		if err == nil {
			for _, cont := range sub {
				xformed := make(ttfContour, len(cont))
				for idx, pt := range cont {
					xformed[idx] = ttfPoint{
						x:       pt.x*a + pt.y*c + dx,
						y:       pt.x*b + pt.y*d + dy,
						onCurve: true,
					}
				}
				out = append(out, xformed)
			}
		}
		if fl&0x0020 == 0 {
			break
		}
	}
	return out, nil
}

func flattenContour(raw ttfContour) ttfContour {
	n := len(raw)
	if n < 2 {
		return nil
	}
	// Ensure contour starts at an on-curve point.
	normalized := make(ttfContour, 0, n*2)
	startIdx := -1
	for i, pt := range raw {
		if pt.onCurve {
			startIdx = i
			break
		}
	}
	if startIdx < 0 {
		first := ttfPoint{x: (raw[n-1].x + raw[0].x) * 0.5, y: (raw[n-1].y + raw[0].y) * 0.5, onCurve: true}
		normalized = append(normalized, first)
		for i := range n {
			normalized = append(normalized, raw[i])
			next := raw[(i+1)%n]
			normalized = append(normalized, ttfPoint{x: (raw[i].x + next.x) * 0.5, y: (raw[i].y + next.y) * 0.5, onCurve: true})
		}
	} else {
		for k := range n {
			cur := raw[(startIdx+k)%n]
			next := raw[(startIdx+k+1)%n]
			normalized = append(normalized, cur)
			if !cur.onCurve && !next.onCurve {
				normalized = append(normalized, ttfPoint{
					x:       (cur.x + next.x) * 0.5,
					y:       (cur.y + next.y) * 0.5,
					onCurve: true,
				})
			}
		}
	}

	out := make(ttfContour, 0, len(normalized)*3)
	m := len(normalized)
	for i := 0; i < m; {
		p0 := normalized[i]
		out = append(out, ttfPoint{x: p0.x, y: p0.y, onCurve: true})
		p1 := normalized[(i+1)%m]
		if p1.onCurve {
			i++
			continue
		}
		p2 := normalized[(i+2)%m]
		const steps = 6
		for s := 1; s < steps; s++ {
			t := float64(s) / float64(steps)
			u := 1 - t
			out = append(out, ttfPoint{
				x:       u*u*p0.x + 2*u*t*p1.x + t*t*p2.x,
				y:       u*u*p0.y + 2*u*t*p1.y + t*t*p2.y,
				onCurve: true,
			})
		}
		i += 2
	}
	return out
}

func (f *ttfFont) rasterize(r rune, pxSize float64) (*alphaGlyph, bool) {
	px := max(4, int(math.Round(pxSize)))
	key := glyphKey{r: r, px: px}

	f.cacheMu.RLock()
	if cached, ok := f.cache[key]; ok {
		f.cacheMu.RUnlock()
		return cached, true
	}
	f.cacheMu.RUnlock()

	gid := f.glyphIndex(r)
	if gid == 0 && r != ' ' {
		return nil, false
	}
	adv := float64(f.advanceWidth(gid)) / float64(f.unitsPerEm)
	contours, err := f.glyphContours(gid, 0)
	if err != nil {
		return nil, false
	}
	scale := float64(px) / float64(f.unitsPerEm)
	if len(contours) == 0 {
		empty := &alphaGlyph{advanceUnitRatio: adv}
		f.putCache(key, empty)
		return empty, true
	}

	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	scaled := make([]ttfContour, len(contours))
	for ci, cont := range contours {
		sc := make(ttfContour, len(cont))
		for pi, pt := range cont {
			sx := pt.x * scale
			sy := -pt.y * scale
			sc[pi] = ttfPoint{x: sx, y: sy}
			if sx < minX {
				minX = sx
			}
			if sx > maxX {
				maxX = sx
			}
			if sy < minY {
				minY = sy
			}
			if sy > maxY {
				maxY = sy
			}
		}
		scaled[ci] = sc
	}
	x0 := int(math.Floor(minX))
	y0 := int(math.Floor(minY))
	x1 := int(math.Ceil(maxX))
	y1 := int(math.Ceil(maxY))
	w := max(1, x1-x0+1)
	h := max(1, y1-y0+1)
	if w > 512 || h > 512 {
		return nil, false
	}
	alpha := make([]uint8, w*h)

	// 2x horizontal by 4x vertical supersampling even-odd scanline fill.
	const subX = 2
	const subY = 4
	var xs []float64
	for py := 0; py < h; py++ {
		cov := make([]int, w)
		for sy := 0; sy < subY; sy++ {
			fy := float64(y0+py) + (float64(sy)+0.5)/float64(subY)
			xs = xs[:0]
			for _, cont := range scaled {
				n := len(cont)
				j := n - 1
				for i := 0; i < n; j, i = i, i+1 {
					pi, pj := cont[i], cont[j]
					if (pi.y <= fy && pj.y > fy) || (pj.y <= fy && pi.y > fy) {
						xs = append(xs, pi.x+(fy-pi.y)*(pj.x-pi.x)/(pj.y-pi.y))
					}
				}
			}
			if len(xs) < 2 {
				continue
			}
			sort.Float64s(xs)
			for k := 0; k+1 < len(xs); k += 2 {
				spanL, spanR := xs[k], xs[k+1]
				pxStart := max(0, int(math.Floor(spanL))-x0)
				pxEnd := min(w-1, int(math.Ceil(spanR))-x0)
				for pxIdx := pxStart; pxIdx <= pxEnd; pxIdx++ {
					for sx := 0; sx < subX; sx++ {
						fx := float64(x0+pxIdx) + (float64(sx)+0.5)/float64(subX)
						if fx >= spanL && fx <= spanR {
							cov[pxIdx]++
						}
					}
				}
			}
		}
		rowOff := py * w
		for pxIdx := 0; pxIdx < w; pxIdx++ {
			if cov[pxIdx] > 0 {
				alpha[rowOff+pxIdx] = uint8(min(255, (cov[pxIdx]*255)/(subX*subY)))
			}
		}
	}

	g := &alphaGlyph{
		width:            w,
		height:           h,
		offsetX:          x0,
		offsetY:          y0,
		advanceUnitRatio: adv,
		alpha:            alpha,
	}
	f.putCache(key, g)
	return g, true
}

func (f *ttfFont) putCache(key glyphKey, g *alphaGlyph) {
	f.cacheMu.Lock()
	defer f.cacheMu.Unlock()
	if len(f.cache) >= 1024 {
		clear(f.cache)
	}
	f.cache[key] = g
}

func drawAlphaGlyph(img *image.NRGBA, baseX, baseY int, g *alphaGlyph, c color.NRGBA) {
	if g == nil || g.width == 0 || g.height == 0 {
		return
	}
	for gy := 0; gy < g.height; gy++ {
		dstY := baseY + g.offsetY + gy
		if dstY < 0 || dstY >= img.Bounds().Dy() {
			continue
		}
		rowOff := gy * g.width
		for gx := 0; gx < g.width; gx++ {
			a := g.alpha[rowOff+gx]
			if a == 0 {
				continue
			}
			dstX := baseX + g.offsetX + gx
			col := c
			col.A = uint8((int(c.A) * int(a)) / 255)
			blendPixel(img, dstX, dstY, col)
		}
	}
}
