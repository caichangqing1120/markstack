package exportpdf

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/bundledfont"
)

func buildSyntheticTTCWithFSTypes(t *testing.T, baseTTF []byte, faces []struct {
	psName string
	fsType uint16
}) []byte {
	t.Helper()
	numTables := int(binary.BigEndian.Uint16(baseTTF[4:6]))
	type rawTable struct {
		tag      string
		checksum uint32
		bytes    []byte
	}
	baseTables := make([]rawTable, 0, numTables)
	for i := range numTables {
		entry := baseTTF[12+16*i : 12+16*(i+1)]
		tag := string(entry[:4])
		cs := binary.BigEndian.Uint32(entry[4:8])
		off := binary.BigEndian.Uint32(entry[8:12])
		sz := binary.BigEndian.Uint32(entry[12:16])
		baseTables = append(baseTables, rawTable{tag: tag, checksum: cs, bytes: baseTTF[off : off+sz]})
	}
	numFaces := len(faces)
	ttcHeaderSize := 12 + 4*numFaces
	faceDirSize := 12 + 16*numTables
	dataCursor := ttcHeaderSize + numFaces*faceDirSize

	var payload bytes.Buffer
	sharedOffsets := make([]uint32, numTables)
	sharedSizes := make([]uint32, numTables)
	for ti, tbl := range baseTables {
		if tbl.tag == "name" || tbl.tag == "OS/2" {
			continue
		}
		sharedOffsets[ti] = uint32(dataCursor + payload.Len())
		sharedSizes[ti] = uint32(len(tbl.bytes))
		payload.Write(tbl.bytes)
		for payload.Len()%4 != 0 {
			payload.WriteByte(0)
		}
	}

	faceNameOff := make([]uint32, numFaces)
	faceNameSz := make([]uint32, numFaces)
	faceOS2Off := make([]uint32, numFaces)
	faceOS2Sz := make([]uint32, numFaces)
	var baseOS2 []byte
	for _, tbl := range baseTables {
		if tbl.tag == "OS/2" {
			baseOS2 = tbl.bytes
			break
		}
	}
	for fi, f := range faces {
		nb := buildMinimalNameTableUTF16(f.psName)
		faceNameOff[fi] = uint32(dataCursor + payload.Len())
		faceNameSz[fi] = uint32(len(nb))
		payload.Write(nb)
		for payload.Len()%4 != 0 {
			payload.WriteByte(0)
		}
		os2 := append([]byte(nil), baseOS2...)
		if len(os2) >= 10 {
			binary.BigEndian.PutUint16(os2[8:10], f.fsType)
		}
		faceOS2Off[fi] = uint32(dataCursor + payload.Len())
		faceOS2Sz[fi] = uint32(len(os2))
		payload.Write(os2)
		for payload.Len()%4 != 0 {
			payload.WriteByte(0)
		}
	}

	out := make([]byte, dataCursor+payload.Len())
	copy(out[0:4], "ttcf")
	binary.BigEndian.PutUint32(out[4:8], 0x00010000)
	binary.BigEndian.PutUint32(out[8:12], uint32(numFaces))
	for fi := range numFaces {
		faceOff := ttcHeaderSize + fi*faceDirSize
		binary.BigEndian.PutUint32(out[12+4*fi:16+4*fi], uint32(faceOff))
		copy(out[faceOff:faceOff+12], baseTTF[:12])
		for ti, tbl := range baseTables {
			rec := out[faceOff+12+16*ti : faceOff+12+16*(ti+1)]
			copy(rec[0:4], tbl.tag)
			binary.BigEndian.PutUint32(rec[4:8], tbl.checksum)
			switch tbl.tag {
			case "name":
				binary.BigEndian.PutUint32(rec[8:12], faceNameOff[fi])
				binary.BigEndian.PutUint32(rec[12:16], faceNameSz[fi])
			case "OS/2":
				binary.BigEndian.PutUint32(rec[8:12], faceOS2Off[fi])
				binary.BigEndian.PutUint32(rec[12:16], faceOS2Sz[fi])
			default:
				binary.BigEndian.PutUint32(rec[8:12], sharedOffsets[ti])
				binary.BigEndian.PutUint32(rec[12:16], sharedSizes[ti])
			}
		}
	}
	copy(out[dataCursor:], payload.Bytes())
	return out
}

func TestH32MixedCodeFallbackAndProofMonoFlags(t *testing.T) {
	font := testFont(t)
	source := "# 代码混排\n\n行内代码 `foo中文bar` 与正文。\n\n```go\n// 中文注释说明\nfunc demo() { println(\"ok\") }\n```\n\n```\nplain ascii + 中文标点，测试\n```\n"
	var proof Proof
	data, err := RenderMarkdownWithOptions([]byte(source), nil, font, Options{Proof: &proof})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions failed: %v", err)
	}
	if !bytes.Contains(data, []byte("/BaseFont /utf8codemono\n")) {
		t.Fatal("expected CodeMono Type0 font in PDF")
	}
	var sawASCIIMono, sawCJKFallback bool
	for _, page := range proof.Pages {
		for _, item := range page {
			if item.Text == "" || item.Running {
				continue
			}
			if item.X < 0 || item.X+item.W > proof.Width+0.5 {
				t.Fatalf("item out of bounds: %+v (page width %v)", item, proof.Width)
			}
			if strings.Contains(item.Text, "foo") || strings.Contains(item.Text, "func") || strings.Contains(item.Text, "plain") {
				if !item.Mono {
					t.Errorf("expected ASCII code item %q to have Mono=true", item.Text)
				}
				sawASCIIMono = true
			}
			if strings.Contains(item.Text, "中文") {
				if item.Mono {
					t.Errorf("expected CJK fallback item %q to have Mono=false", item.Text)
				}
				sawCJKFallback = true
			}
		}
	}
	if !sawASCIIMono || !sawCJKFallback {
		t.Fatalf("expected both ASCII mono (%v) and CJK fallback (%v) proof items", sawASCIIMono, sawCJKFallback)
	}
}

func TestH33BoldFontTTCExtractionFallbackAndRareGlyphFallback(t *testing.T) {
	baseFont := testFont(t)

	// 1. Synthetic TTC with Regular, restricted Bold (fsType=0x0100), and embeddable Semibold.
	ttc := buildSyntheticTTCWithFSTypes(t, baseFont, []struct {
		psName string
		fsType uint16
	}{
		{psName: "PingFangSC-Regular", fsType: 0x0000},
		{psName: "PingFangSC-Light", fsType: 0x0000},
		{psName: "PingFangSC-Semibold", fsType: 0x0100}, // No Subsetting -> must reject
		{psName: "PingFangSC-Medium", fsType: 0x0000},   // Embeddable bold/medium -> must pick
	})
	extracted, ok := ExtractBoldTTCFont(ttc)
	if !ok {
		t.Fatal("ExtractBoldTTCFont failed to select embeddable bold face")
	}
	if ps := FontPostScriptName(extracted); ps != "PingFangSC-Medium" {
		t.Fatalf("ExtractBoldTTCFont selected %q, want PingFangSC-Medium", ps)
	}

	// Regular-only TTC must be rejected by ExtractBoldTTCFont.
	regOnly := buildSyntheticTTCFromTTF(t, baseFont, []string{"PingFangSC-Regular", "PingFangSC-Thin"})
	if _, ok := ExtractBoldTTCFont(regOnly); ok {
		t.Fatal("ExtractBoldTTCFont must reject TTC containing only Regular/Thin faces")
	}

	// 2. MARKSTACK_PDF_BOLD_FONT=none / off disables probing; override path extracts bold face.
	ttcPath := filepath.Join(t.TempDir(), "custom-bold.ttc")
	if err := os.WriteFile(ttcPath, ttc, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := probeSystemBoldFont("linux", "", "none"); ok {
		t.Fatal("expected MARKSTACK_PDF_BOLD_FONT=none to disable bold probing")
	}
	if _, ok := probeSystemBoldFont("linux", "", "off"); ok {
		t.Fatal("expected MARKSTACK_PDF_BOLD_FONT=off to disable bold probing")
	}
	if probed, ok := probeSystemBoldFont("linux", "", ttcPath); !ok || FontPostScriptName(probed) != "PingFangSC-Medium" {
		t.Fatalf("expected override bold TTC extraction, ok=%v ps=%q", ok, FontPostScriptName(probed))
	}

	// Empty BoldFont falls back cleanly to Unicode + faux bold (2 Tr) without error.
	var noBoldProof Proof
	noBoldPDF, err := RenderMarkdownWithOptions([]byte("# 标题\n\n**加粗正文**\n"), nil, baseFont, Options{Proof: &noBoldProof})
	if err != nil {
		t.Fatalf("render without BoldFont failed: %v", err)
	}
	inspNoBold := inspectPDF(t, noBoldPDF)
	if !bytes.Contains(bytes.Join(inspNoBold.pages, nil), []byte("2 Tr")) {
		t.Fatal("expected faux bold (2 Tr) when BoldFont is absent")
	}
	if bytes.Contains(noBoldPDF, []byte("/BaseFont /utf8unicodebold")) {
		t.Fatal("unexpected UnicodeBold font when BoldFont is empty")
	}

	// 3. Per-rune fallback when BoldFont lacks CJK glyphs (using JetBrainsMono-Bold.ttf
	// which covers ASCII but has zero CJK glyphs): ASCII uses UnicodeBold (TrueBold=true,
	// no faux-bold stroke), while CJK falls back per-rune to Unicode + faux bold (no tofu).
	latinOnlyBold := bundledfont.MonoBold()
	var mixedProof Proof
	mixedPDF, err := RenderMarkdownWithOptions([]byte("# Heading 标题\n\n**Bold 汉字**\n"), nil, baseFont, Options{
		BoldFont: latinOnlyBold,
		Proof:    &mixedProof,
	})
	if err != nil {
		t.Fatalf("render with partial-coverage BoldFont failed: %v", err)
	}
	if !bytes.Contains(mixedPDF, []byte("/BaseFont /utf8unicodebold")) {
		t.Fatal("expected UnicodeBold font for ASCII bold glyphs")
	}
	var sawTrueBoldASCII, sawFallbackCJK bool
	for _, page := range mixedProof.Pages {
		for _, item := range page {
			if item.Text == "" || item.Running {
				continue
			}
			if strings.Contains(item.Text, "Heading") || strings.Contains(item.Text, "Bold") {
				if !item.TrueBold || !item.Bold {
					t.Errorf("expected ASCII bold item %q to have TrueBold=true Bold=true, got %+v", item.Text, item)
				}
				sawTrueBoldASCII = true
			}
			if strings.Contains(item.Text, "标题") || strings.Contains(item.Text, "汉字") {
				if item.TrueBold || !item.Bold {
					t.Errorf("expected CJK fallback item %q to have TrueBold=false Bold=true, got %+v", item.Text, item)
				}
				sawFallbackCJK = true
			}
		}
	}
	if !sawTrueBoldASCII || !sawFallbackCJK {
		t.Fatalf("expected both TrueBold ASCII (%v) and fallback CJK (%v)", sawTrueBoldASCII, sawFallbackCJK)
	}
}
