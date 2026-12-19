package vectorrender

import (
	"encoding/binary"
	"sort"
)

const maxOutlinePoints = 4096

// GlyphOutline holds flattened TrueType contours for a single glyph in font
// design units (Y pointing upward from the baseline).
type GlyphOutline struct {
	UnitsPerEm uint16
	Advance    uint16
	Contours   [][]Point
}

// OutlineFont wraps a parsed TrueType font for direct glyph outline extraction,
// supporting full Unicode cmap format 12 (including supplementary planes > U+FFFF).
type OutlineFont struct {
	font *ttfFont
}

// ParseOutlineFont parses a standalone TrueType (.ttf) font buffer for glyph
// outline extraction.
func ParseOutlineFont(ttfData []byte) (*OutlineFont, error) {
	f, err := parseTTF(ttfData)
	if err != nil {
		return nil, err
	}
	return &OutlineFont{font: f}, nil
}

// exactGlyphIndex resolves rune r directly from cmap format 12 (or format 4
// for BMP) without invoking fallbackMathRune. Returns 0 when absent.
func (f *ttfFont) exactGlyphIndex(r rune) uint16 {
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
	return 0
}

// GlyphOutline returns the flattened TrueType outline for rune r if the font
// directly maps r to a non-.notdef glyph with non-empty contours whose total
// flattened point count does not exceed 4096.
func (f *OutlineFont) GlyphOutline(r rune) (GlyphOutline, bool) {
	if f == nil || f.font == nil {
		return GlyphOutline{}, false
	}
	gid := f.font.exactGlyphIndex(r)
	if gid == 0 {
		return GlyphOutline{}, false
	}
	rawContours, err := f.font.glyphContours(gid, 0)
	if err != nil || len(rawContours) == 0 {
		return GlyphOutline{}, false
	}
	totalPoints := 0
	contours := make([][]Point, 0, len(rawContours))
	for _, rc := range rawContours {
		if len(rc) < 3 {
			continue
		}
		totalPoints += len(rc)
		if totalPoints > maxOutlinePoints {
			return GlyphOutline{}, false
		}
		pts := make([]Point, len(rc))
		for i, p := range rc {
			pts[i] = Point{X: p.x, Y: p.y}
		}
		contours = append(contours, pts)
	}
	if len(contours) == 0 {
		return GlyphOutline{}, false
	}
	return GlyphOutline{
		UnitsPerEm: f.font.unitsPerEm,
		Advance:    f.font.advanceWidth(gid),
		Contours:   contours,
	}, true
}
