package vectorrender

import (
	"encoding/binary"
	"testing"
)

// buildSyntheticFormat12TTF creates a valid standalone TrueType font with cmap
// format 12 covering U+0041 ('A'), U+2000B ('𠀋'), and U+20BB7 ('𠮷'), where
// each supplementary ideograph contains two nested contours (outer square +
// inner counter hole) to exercise compound-path outline extraction.
func buildSyntheticFormat12TTF(t *testing.T, hugePointCount bool) []byte {
	t.Helper()

	const unitsPerEm = 1000

	// Build a simple glyph with 2 contours (outer square + inner hole).
	makeTwoContourGlyph := func() []byte {
		// Contour 0 (CW outer): (100,0)->(100,800)->(900,800)->(900,0)
		// Contour 1 (CCW hole): (300,200)->(700,200)->(700,600)->(300,600)
		pts := [][2]int{
			{100, 0}, {100, 800}, {900, 800}, {900, 0},
			{300, 200}, {700, 200}, {700, 600}, {300, 600},
		}
		var b []byte
		b = binary.BigEndian.AppendUint16(b, 2) // numberOfContours
		b = binary.BigEndian.AppendUint16(b, 100)
		b = binary.BigEndian.AppendUint16(b, 0)
		b = binary.BigEndian.AppendUint16(b, 900)
		b = binary.BigEndian.AppendUint16(b, 800)
		b = binary.BigEndian.AppendUint16(b, 3) // endPtsOfContours[0]
		b = binary.BigEndian.AppendUint16(b, 7) // endPtsOfContours[1]
		b = binary.BigEndian.AppendUint16(b, 0) // instructionLength
		for range pts {
			b = append(b, 0x01) // on-curve, 16-bit signed dx/dy
		}
		prevX := 0
		for _, p := range pts {
			b = binary.BigEndian.AppendUint16(b, uint16(int16(p[0]-prevX)))
			prevX = p[0]
		}
		prevY := 0
		for _, p := range pts {
			b = binary.BigEndian.AppendUint16(b, uint16(int16(p[1]-prevY)))
			prevY = p[1]
		}
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		return b
	}

	makeHugeGlyph := func(n int) []byte {
		var b []byte
		b = binary.BigEndian.AppendUint16(b, 1) // 1 contour
		b = binary.BigEndian.AppendUint16(b, 0)
		b = binary.BigEndian.AppendUint16(b, 0)
		b = binary.BigEndian.AppendUint16(b, 500)
		b = binary.BigEndian.AppendUint16(b, 500)
		b = binary.BigEndian.AppendUint16(b, uint16(n-1))
		b = binary.BigEndian.AppendUint16(b, 0) // instructionLength
		for range n {
			b = append(b, 0x01)
		}
		for range n {
			b = binary.BigEndian.AppendUint16(b, 0)
		}
		for range n {
			b = binary.BigEndian.AppendUint16(b, 0)
		}
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		return b
	}

	gSimple := makeTwoContourGlyph()
	gExtra := gSimple
	if hugePointCount {
		gExtra = makeHugeGlyph(4200)
	}

	// Glyphs: 0 (.notdef empty), 1 ('A'), 2 (U+2000B), 3 (U+20BB7)
	var glyf []byte
	offsets := make([]uint32, 5)
	offsets[0] = 0
	offsets[1] = 0 // empty .notdef
	glyf = append(glyf, gSimple...)
	offsets[2] = uint32(len(glyf))
	glyf = append(glyf, gExtra...)
	offsets[3] = uint32(len(glyf))
	glyf = append(glyf, gSimple...)
	offsets[4] = uint32(len(glyf))

	// loca (indexToLocFormat = 1 => 32-bit offsets)
	var loca []byte
	for _, off := range offsets {
		loca = binary.BigEndian.AppendUint32(loca, off)
	}

	// head (54 bytes)
	head := make([]byte, 54)
	binary.BigEndian.PutUint32(head[0:4], 0x00010000)
	binary.BigEndian.PutUint32(head[12:16], 0x5F0F3CF5)
	binary.BigEndian.PutUint16(head[18:20], unitsPerEm)
	binary.BigEndian.PutUint16(head[50:52], 1) // long loca

	// maxp (6 bytes)
	maxp := make([]byte, 6)
	binary.BigEndian.PutUint32(maxp[0:4], 0x00005000)
	binary.BigEndian.PutUint16(maxp[4:6], 4) // numGlyphs

	// hhea (36 bytes)
	hhea := make([]byte, 36)
	binary.BigEndian.PutUint32(hhea[0:4], 0x00010000)
	binary.BigEndian.PutUint16(hhea[4:6], 800)
	descender := int16(-200)
	binary.BigEndian.PutUint16(hhea[6:8], uint16(descender))
	binary.BigEndian.PutUint16(hhea[34:36], 4) // numberOfHMetrics

	// hmtx (4 * 4 bytes)
	var hmtx []byte
	for _, adv := range []uint16{500, 600, 1000, 1000} {
		hmtx = binary.BigEndian.AppendUint16(hmtx, adv)
		hmtx = binary.BigEndian.AppendUint16(hmtx, 0)
	}

	// cmap with format 12 subtable (platform 3, encoding 10)
	var fmt12 []byte
	fmt12 = binary.BigEndian.AppendUint16(fmt12, 12) // format
	fmt12 = binary.BigEndian.AppendUint16(fmt12, 0)  // reserved
	groups := [][3]uint32{
		{0x0041, 0x0041, 1},
		{0x2000B, 0x2000B, 2},
		{0x20BB7, 0x20BB7, 3},
	}
	fmt12 = binary.BigEndian.AppendUint32(fmt12, uint32(16+len(groups)*12))
	fmt12 = binary.BigEndian.AppendUint32(fmt12, 0) // language
	fmt12 = binary.BigEndian.AppendUint32(fmt12, uint32(len(groups)))
	for _, g := range groups {
		fmt12 = binary.BigEndian.AppendUint32(fmt12, g[0])
		fmt12 = binary.BigEndian.AppendUint32(fmt12, g[1])
		fmt12 = binary.BigEndian.AppendUint32(fmt12, g[2])
	}
	var cmap []byte
	cmap = binary.BigEndian.AppendUint16(cmap, 0) // version
	cmap = binary.BigEndian.AppendUint16(cmap, 1) // numTables
	cmap = binary.BigEndian.AppendUint16(cmap, 3) // platformID
	cmap = binary.BigEndian.AppendUint16(cmap, 10)
	cmap = binary.BigEndian.AppendUint32(cmap, 12) // offset
	cmap = append(cmap, fmt12...)

	type tbl struct {
		tag  string
		data []byte
	}
	tables := []tbl{
		{"cmap", cmap},
		{"glyf", glyf},
		{"head", head},
		{"hhea", hhea},
		{"hmtx", hmtx},
		{"loca", loca},
		{"maxp", maxp},
	}
	numTables := len(tables)
	dirSize := 12 + numTables*16
	out := make([]byte, dirSize)
	binary.BigEndian.PutUint32(out[0:4], 0x00010000)
	binary.BigEndian.PutUint16(out[4:6], uint16(numTables))
	for i, tbl := range tables {
		off := len(out)
		rec := out[12+i*16 : 12+(i+1)*16]
		copy(rec[0:4], tbl.tag)
		binary.BigEndian.PutUint32(rec[8:12], uint32(off))
		binary.BigEndian.PutUint32(rec[12:16], uint32(len(tbl.data)))
		out = append(out, tbl.data...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return out
}

func TestOutlineFontFormat12ExtractionAndGuards(t *testing.T) {
	ttf := buildSyntheticFormat12TTF(t, false)
	font, err := ParseOutlineFont(ttf)
	if err != nil {
		t.Fatalf("ParseOutlineFont failed: %v", err)
	}

	for _, r := range []rune{0x2000B, 0x20BB7} {
		outline, ok := font.GlyphOutline(r)
		if !ok {
			t.Fatalf("expected outline for U+%04X", r)
		}
		if outline.UnitsPerEm != 1000 || outline.Advance != 1000 {
			t.Fatalf("U+%04X metrics = (%d, %d), want (1000, 1000)", r, outline.UnitsPerEm, outline.Advance)
		}
		if len(outline.Contours) != 2 {
			t.Fatalf("U+%04X contours = %d, want 2 (outer + hole)", r, len(outline.Contours))
		}
	}

	// Must NOT fall back via fallbackMathRune: U+1D400 ('𝐀') maps to 'A' in
	// fallbackMathRune, but GlyphOutline must report missing because it is not in cmap.
	if _, ok := font.GlyphOutline(0x1D400); ok {
		t.Fatal("GlyphOutline must not use fallbackMathRune for unmapped mathematical alphanumeric rune")
	}

	// Unmapped supplementary code point must return ok == false.
	if _, ok := font.GlyphOutline(0x1E2FF); ok {
		t.Fatal("GlyphOutline must return false for unmapped rune U+1E2FF")
	}

	// Oversized glyph (> 4096 flattened points) must be rejected.
	hugeTTF := buildSyntheticFormat12TTF(t, true)
	hugeFont, err := ParseOutlineFont(hugeTTF)
	if err != nil {
		t.Fatalf("ParseOutlineFont(huge) failed: %v", err)
	}
	if _, ok := hugeFont.GlyphOutline(0x2000B); ok {
		t.Fatal("GlyphOutline must reject glyphs exceeding 4096 flattened points")
	}
}
