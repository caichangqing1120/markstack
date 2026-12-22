package exportpdf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildTestSupplementaryTTF creates a standalone cmap-format-12 TrueType font
// with nested outer+hole contours for U+20BB7 ('𠮷') and U+2000B ('𠀋').
func buildTestSupplementaryTTF(t *testing.T, psName string) []byte {
	t.Helper()
	const unitsPerEm = 1000
	makeNestedGlyph := func() []byte {
		pts := [][2]int{
			{100, 0}, {100, 800}, {900, 800}, {900, 0},
			{300, 200}, {700, 200}, {700, 600}, {300, 600},
		}
		var b []byte
		b = binary.BigEndian.AppendUint16(b, 2)
		b = binary.BigEndian.AppendUint16(b, 100)
		b = binary.BigEndian.AppendUint16(b, 0)
		b = binary.BigEndian.AppendUint16(b, 900)
		b = binary.BigEndian.AppendUint16(b, 800)
		b = binary.BigEndian.AppendUint16(b, 3)
		b = binary.BigEndian.AppendUint16(b, 7)
		b = binary.BigEndian.AppendUint16(b, 0)
		for range pts {
			b = append(b, 0x01)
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

	g := makeNestedGlyph()
	var glyf []byte
	offsets := []uint32{0, 0}
	glyf = append(glyf, g...)
	offsets = append(offsets, uint32(len(glyf)))
	glyf = append(glyf, g...)
	offsets = append(offsets, uint32(len(glyf)))

	var loca []byte
	for _, off := range offsets {
		loca = binary.BigEndian.AppendUint32(loca, off)
	}

	head := make([]byte, 54)
	binary.BigEndian.PutUint32(head[0:4], 0x00010000)
	binary.BigEndian.PutUint32(head[12:16], 0x5F0F3CF5)
	binary.BigEndian.PutUint16(head[18:20], unitsPerEm)
	binary.BigEndian.PutUint16(head[50:52], 1)

	maxp := make([]byte, 6)
	binary.BigEndian.PutUint32(maxp[0:4], 0x00005000)
	binary.BigEndian.PutUint16(maxp[4:6], 3)

	hhea := make([]byte, 36)
	binary.BigEndian.PutUint32(hhea[0:4], 0x00010000)
	binary.BigEndian.PutUint16(hhea[4:6], 800)
	descender := int16(-200)
	binary.BigEndian.PutUint16(hhea[6:8], uint16(descender))
	binary.BigEndian.PutUint16(hhea[34:36], 3)

	var hmtx []byte
	for _, adv := range []uint16{500, 1000, 1000} {
		hmtx = binary.BigEndian.AppendUint16(hmtx, adv)
		hmtx = binary.BigEndian.AppendUint16(hmtx, 0)
	}

	var fmt12 []byte
	fmt12 = binary.BigEndian.AppendUint16(fmt12, 12)
	fmt12 = binary.BigEndian.AppendUint16(fmt12, 0)
	groups := [][3]uint32{
		{0x2000B, 0x2000B, 1},
		{0x20BB7, 0x20BB7, 2},
	}
	fmt12 = binary.BigEndian.AppendUint32(fmt12, uint32(16+len(groups)*12))
	fmt12 = binary.BigEndian.AppendUint32(fmt12, 0)
	fmt12 = binary.BigEndian.AppendUint32(fmt12, uint32(len(groups)))
	for _, gr := range groups {
		fmt12 = binary.BigEndian.AppendUint32(fmt12, gr[0])
		fmt12 = binary.BigEndian.AppendUint32(fmt12, gr[1])
		fmt12 = binary.BigEndian.AppendUint32(fmt12, gr[2])
	}
	var cmap []byte
	cmap = binary.BigEndian.AppendUint16(cmap, 0)
	cmap = binary.BigEndian.AppendUint16(cmap, 1)
	cmap = binary.BigEndian.AppendUint16(cmap, 3)
	cmap = binary.BigEndian.AppendUint16(cmap, 10)
	cmap = binary.BigEndian.AppendUint32(cmap, 12)
	cmap = append(cmap, fmt12...)

	nameTbl := buildMinimalNameTableUTF16(psName)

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
		{"name", nameTbl},
	}
	dirSize := 12 + len(tables)*16
	out := make([]byte, dirSize)
	binary.BigEndian.PutUint32(out[0:4], 0x00010000)
	binary.BigEndian.PutUint16(out[4:6], uint16(len(tables)))
	for i, tb := range tables {
		off := len(out)
		rec := out[12+i*16 : 12+(i+1)*16]
		copy(rec[0:4], tb.tag)
		binary.BigEndian.PutUint32(rec[8:12], uint32(off))
		binary.BigEndian.PutUint32(rec[12:16], uint32(len(tb.data)))
		out = append(out, tb.data...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return out
}

func TestH37SupplementaryPlaneOutlinesCompoundPathAndActualText(t *testing.T) {
	suppTTF := buildTestSupplementaryTTF(t, "TestExtB-Regular")
	suppPath := filepath.Join(t.TempDir(), "TestExtB.ttf")
	if err := os.WriteFile(suppPath, suppTTF, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKSTACK_PDF_SUPPLEMENTARY_FONT", suppPath)

	font := testFont(t)
	src := "# 标题 𠮷\n\n正文生僻字 𠮷 和 𠀋 测试。\n\n| 字 | 值 |\n| --- | --- |\n| 𠮷 | 𠀋 |\n\n```text\ncode 𠮷 𠀋\n```\n"
	var proof Proof
	data, err := RenderMarkdownWithOptions([]byte(src), nil, font, Options{
		Title:             "页眉 𠮷",
		Header:            true,
		FooterPageNumbers: true,
		IncludeTOC:        true,
		Proof:             &proof,
	})
	if err != nil {
		t.Fatalf("supplementary plane rendering failed: %v", err)
	}

	doc := inspectPDF(t, data)
	stream := string(bytes.Join(doc.pages, []byte("\n")))

	// U+20BB7 -> UTF-16BE surrogate pair D842 DFB7
	// U+2000B -> UTF-16BE surrogate pair D840 DC0B
	if !strings.Contains(stream, "/ActualText <FEFFD842DFB7>") {
		t.Fatalf("missing /ActualText <FEFFD842DFB7> for U+20BB7 in PDF page stream")
	}
	if !strings.Contains(stream, "/ActualText <FEFFD840DC0B>") {
		t.Fatalf("missing /ActualText <FEFFD840DC0B> for U+2000B in PDF page stream")
	}

	// Verify compound-path fill: inside one ActualText BDC..EMC block for U+20BB7,
	// there must be TWO closed subpaths ('h') filled by ONE single 'f' (or 'B')
	// operator so the inner hole is preserved instead of painted solid.
	idx := strings.Index(stream, "/ActualText <FEFFD842DFB7>")
	emc := strings.Index(stream[idx:], "EMC")
	if emc <= 0 {
		t.Fatal("unclosed /Span BDC block")
	}
	block := stream[idx : idx+emc]
	// Find a non-bold occurrence (body paragraph) which uses 'f'.
	for _, seg := range strings.Split(stream, "/ActualText <FEFFD842DFB7>") {
		end := strings.Index(seg, "EMC")
		if end <= 0 {
			continue
		}
		candidate := seg[:end]
		if strings.Contains(candidate, "\nf\nQ") {
			block = candidate
			break
		}
	}
	hCount := strings.Count(block, "\nh\n")
	fCount := strings.Count(block, "\nf\n") + strings.Count(block, "\nB\n")
	if hCount != 2 || fCount != 1 {
		t.Fatalf("expected single compound path with 2 closed subpaths and 1 fill operator, got h=%d fill=%d:\n%s", hCount, fCount, block)
	}

	// Verify ProofItem contains vector Scene for supplementary glyphs with empty Text.
	sceneCount := 0
	for _, pg := range proof.Pages {
		for _, item := range pg {
			if item.Scene != nil && item.Text == "" {
				for _, op := range item.Scene.Ops {
					if op.Text == "𠮷" || op.Text == "𠀋" {
						sceneCount++
					}
				}
			}
		}
	}
	if sceneCount < 2 {
		t.Fatalf("expected >= 2 ProofItem vector scenes for supplementary glyphs, got %d", sceneCount)
	}
}

func TestH38UnmappedCharactersCodepointLabelsAndLastResortExclusion(t *testing.T) {
	t.Setenv("MARKSTACK_PDF_SUPPLEMENTARY_FONT", "none")
	font := testFont(t)

	// 1. Unassigned code point U+1E2FF and emoji 🚀 (without FallbackEmoji) must still fail.
	for _, ch := range []rune{0x1E2FF, 0x1F680} {
		_, err := RenderMarkdownWithOptions([]byte("Test "+string(ch)), nil, font, Options{})
		var unsupported UnsupportedCharacter
		if !errors.As(err, &unsupported) || rune(unsupported) != ch {
			t.Fatalf("expected UnsupportedCharacter(U+%04X), got %v", ch, err)
		}
	}

	// 2. CodepointLabels=true takes precedence BEFORE supplementary outline resolution,
	// labeling ALL >U+FFFF characters as [U+XXXX] even when a supplementary font covers them.
	suppTTF := buildTestSupplementaryTTF(t, "TestExtB-Regular")
	suppPath := filepath.Join(t.TempDir(), "TestExtB.ttf")
	if err := os.WriteFile(suppPath, suppTTF, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKSTACK_PDF_SUPPLEMENTARY_FONT", suppPath)

	data, err := RenderMarkdownWithOptions([]byte("兼容 𠮷 和 \U0001E2FF 和 🚀"), nil, font, Options{
		Repairs: Repairs{CodepointLabels: true},
	})
	if err != nil {
		t.Fatalf("CodepointLabels render failed: %v", err)
	}
	text := strings.Join(inspectPDF(t, data).pageTexts[0], "")
	for _, want := range []string{"[U+20BB7]", "[U+1E2FF]", "[U+1F680]"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %s in CodepointLabels output, got %q", want, text)
		}
	}

	// 3. Fonts named or pathed with LastResort or NotDef must be strictly excluded.
	lastResortTTF := buildTestSupplementaryTTF(t, "LastResort-Regular")
	if got := parseOutlineFontsFromBytes(lastResortTTF); len(got) != 0 {
		t.Fatalf("parseOutlineFontsFromBytes must exclude LastResort font, got %d", len(got))
	}
	notDefTTF := buildTestSupplementaryTTF(t, "AdobeNotDef")
	if got := parseOutlineFontsFromBytes(notDefTTF); len(got) != 0 {
		t.Fatalf("parseOutlineFontsFromBytes must exclude NotDef font, got %d", len(got))
	}
	lastResortPath := filepath.Join(t.TempDir(), "LastResort.ttf")
	if err := os.WriteFile(lastResortPath, suppTTF, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := parseOutlineFontsFromFile(lastResortPath); len(got) != 0 {
		t.Fatalf("parseOutlineFontsFromFile must exclude file path containing LastResort, got %d", len(got))
	}
}
