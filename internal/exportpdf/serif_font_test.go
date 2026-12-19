package exportpdf

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"
)

func buildMinimalNameTableUTF16(psName string) []byte {
	u16 := utf16.Encode([]rune(psName))
	strBytes := make([]byte, len(u16)*2)
	for i, v := range u16 {
		binary.BigEndian.PutUint16(strBytes[2*i:2*i+2], v)
	}
	// Header (6 bytes) + 1 NameRecord (12 bytes) + string storage.
	out := make([]byte, 18+len(strBytes))
	binary.BigEndian.PutUint16(out[0:2], 0)  // format 0
	binary.BigEndian.PutUint16(out[2:4], 1)  // count 1
	binary.BigEndian.PutUint16(out[4:6], 18) // stringOffset
	rec := out[6:18]
	binary.BigEndian.PutUint16(rec[0:2], 3)      // platformID Windows
	binary.BigEndian.PutUint16(rec[2:4], 1)      // encodingID Unicode BMP
	binary.BigEndian.PutUint16(rec[4:6], 0x0409) // languageID en-US
	binary.BigEndian.PutUint16(rec[6:8], 6)      // nameID PostScript name
	binary.BigEndian.PutUint16(rec[8:10], uint16(len(strBytes)))
	binary.BigEndian.PutUint16(rec[10:12], 0)
	copy(out[18:], strBytes)
	return out
}

func buildSyntheticTTCFromTTF(t *testing.T, baseTTF []byte, psNames []string) []byte {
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
		baseTables = append(baseTables, rawTable{
			tag:      tag,
			checksum: cs,
			bytes:    baseTTF[off : off+sz],
		})
	}

	numFaces := len(psNames)
	ttcHeaderSize := 12 + 4*numFaces
	faceDirSize := 12 + 16*numTables
	dataCursor := ttcHeaderSize + numFaces*faceDirSize

	var payload bytes.Buffer
	sharedOffsets := make([]uint32, numTables)
	sharedSizes := make([]uint32, numTables)
	for ti, tbl := range baseTables {
		if tbl.tag == "name" {
			continue
		}
		sharedOffsets[ti] = uint32(dataCursor + payload.Len())
		sharedSizes[ti] = uint32(len(tbl.bytes))
		payload.Write(tbl.bytes)
		for payload.Len()%4 != 0 {
			payload.WriteByte(0)
		}
	}

	faceNameOffsets := make([]uint32, numFaces)
	faceNameSizes := make([]uint32, numFaces)
	for fi, ps := range psNames {
		nb := buildMinimalNameTableUTF16(ps)
		faceNameOffsets[fi] = uint32(dataCursor + payload.Len())
		faceNameSizes[fi] = uint32(len(nb))
		payload.Write(nb)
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
			if tbl.tag == "name" {
				binary.BigEndian.PutUint32(rec[8:12], faceNameOffsets[fi])
				binary.BigEndian.PutUint32(rec[12:16], faceNameSizes[fi])
			} else {
				binary.BigEndian.PutUint32(rec[8:12], sharedOffsets[ti])
				binary.BigEndian.PutUint32(rec[12:16], sharedSizes[ti])
			}
		}
	}
	copy(out[dataCursor:], payload.Bytes())
	return out
}

func cloneTTFWithFSType(t *testing.T, baseTTF []byte, fsType uint16) []byte {
	t.Helper()
	out := append([]byte(nil), baseTTF...)
	n := int(binary.BigEndian.Uint16(out[4:6]))
	for i := range n {
		entry := out[12+16*i : 12+16*(i+1)]
		if string(entry[:4]) == "OS/2" {
			off := binary.BigEndian.Uint32(entry[8:12])
			binary.BigEndian.PutUint16(out[off+8:off+10], fsType)
			return out
		}
	}
	t.Fatal("base TTF missing OS/2 table")
	return nil
}

func isPDFDelimiter(b byte) bool {
	switch b {
	case 0, '\t', '\n', '\f', '\r', ' ', '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func countTFInContentStream(buf []byte) int {
	count := 0
	for i := 0; i+2 <= len(buf); i++ {
		if buf[i] == 'T' && buf[i+1] == 'f' {
			prevOK := i > 0 && (buf[i-1] == ' ' || buf[i-1] == '\t' || buf[i-1] == '\n' || buf[i-1] == '\r')
			nextOK := i+2 == len(buf) || isPDFDelimiter(buf[i+2])
			if prevOK && nextOK {
				count++
			}
		}
	}
	return count
}

func countPDFFontOperators(pdfBytes []byte) int {
	total := 0
	cursor := 0
	for cursor < len(pdfBytes) {
		marker := bytes.Index(pdfBytes[cursor:], []byte("stream"))
		if marker < 0 {
			break
		}
		streamKeyword := cursor + marker
		if streamKeyword > 0 && !isPDFDelimiter(pdfBytes[streamKeyword-1]) {
			cursor = streamKeyword + len("stream")
			continue
		}
		streamStart := streamKeyword + len("stream")
		if streamStart+1 < len(pdfBytes) && pdfBytes[streamStart] == '\r' && pdfBytes[streamStart+1] == '\n' {
			streamStart += 2
		} else if streamStart < len(pdfBytes) && pdfBytes[streamStart] == '\n' {
			streamStart++
		} else {
			cursor = streamStart
			continue
		}
		end := bytes.Index(pdfBytes[streamStart:], []byte("endstream"))
		if end < 0 {
			break
		}
		raw := pdfBytes[streamStart : streamStart+end]
		if len(raw) > 0 && raw[len(raw)-1] == '\n' {
			raw = raw[:len(raw)-1]
			if len(raw) > 0 && raw[len(raw)-1] == '\r' {
				raw = raw[:len(raw)-1]
			}
		}
		dictStart := bytes.LastIndex(pdfBytes[:streamKeyword], []byte("<<"))
		var dict []byte
		if dictStart >= 0 {
			dict = pdfBytes[dictStart:streamKeyword]
		}
		// Skip embedded font programs (/Length1) and raster images (/Subtype /Image).
		if !bytes.Contains(dict, []byte("/Length1")) && !bytes.Contains(dict, []byte("/Subtype /Image")) {
			if bytes.Contains(dict, []byte("/FlateDecode")) {
				if zr, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
					if decoded, readErr := io.ReadAll(zr); readErr == nil {
						total += countTFInContentStream(decoded)
					}
					_ = zr.Close()
				}
			} else if !bytes.Contains(dict, []byte("/Filter")) {
				total += countTFInContentStream(raw)
			}
		}
		cursor = streamStart + end + len("endstream")
	}
	return total
}

func TestExtractTTCFontAndDualFontAcademicPDF(t *testing.T) {
	baseFont, err := BundledFont()
	if err != nil {
		t.Fatal(err)
	}

	// Standalone .ttf passes through cleanly; invalid data fails closed.
	if got, ok := ExtractTTCFont(baseFont); !ok || len(got) != len(baseFont) {
		t.Fatalf("expected standalone TTF passthrough, ok=%v len=%d", ok, len(got))
	}
	if _, ok := ExtractTTCFont([]byte("ttcf\x00\x01\x00\x00\x00\x00\x00\x05short")); ok {
		t.Fatal("expected truncated ttcf to fail closed")
	}

	// Build a multi-face .ttc where face[0] is TC-Black and face[1] is STSongti-SC-Regular.
	ttc := buildSyntheticTTCFromTTF(t, baseFont, []string{"STSongti-TC-Black", "STSongti-SC-Regular", "STSongti-HK-Regular"})
	extracted, ok := ExtractTTCFont(ttc)
	if !ok {
		t.Fatal("ExtractTTCFont failed on synthetic multi-face TTC")
	}
	if !completeTrueTypeFont(extracted) {
		t.Fatal("repacked TTF failed completeTrueTypeFont validation")
	}
	if gotPS := FontPostScriptName(extracted); gotPS != "STSongti-SC-Regular" {
		t.Fatalf("selected face PostScript name = %q, want STSongti-SC-Regular", gotPS)
	}

	// Probe override path and "off" disable switch.
	ttcPath := filepath.Join(t.TempDir(), "custom-serif.ttc")
	if err := os.WriteFile(ttcPath, ttc, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := probeSystemSerifFont("linux", "", "off"); ok {
		t.Fatal("expected MARKSTACK_PDF_SERIF_FONT=off to disable probing")
	}
	if probed, ok := probeSystemSerifFont("linux", "", ttcPath); !ok || FontPostScriptName(probed) != "STSongti-SC-Regular" {
		t.Fatalf("expected custom TTC override to extract STSongti-SC-Regular, ok=%v", ok)
	}

	const sample = "# 学术论文黑体标题\n\n正文采用衬线宋体排版，行内代码 `go test` 与公式 $E = mc^2$ 保持无衬线与数学度量一致。\n\n- 列表条目一\n- 列表条目二\n\n> 引用段落同样使用正文衬线字体。\n\n| 指标 | 结果 |\n| :--- | ---: |\n| 吞吐 | 1200 |\n"

	// Academic preset with SerifFont registers Unicode (headings/math), SerifBody (prose/tables), and CodeMono (inline code).
	academicPDF, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
		Title:      "学术双字体实测",
		IncludeTOC: true,
		Preset:     "academic",
		SerifFont:  extracted,
	})
	if err != nil {
		t.Fatalf("academic dual-font PDF failed: %v", err)
	}
	if got := bytes.Count(academicPDF, []byte("/Subtype /Type0")); got != 3 {
		t.Fatalf("expected 3 Type0 fonts (Unicode + SerifBody + CodeMono) in academic PDF, got %d", got)
	}

	// Standard preset ignores SerifFont and keeps Unicode + CodeMono for inline code.
	standardPDF, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
		Preset:    "standard",
		SerifFont: extracted,
	})
	if err != nil {
		t.Fatalf("standard PDF failed: %v", err)
	}
	if got := bytes.Count(standardPDF, []byte("/Subtype /Type0")); got != 2 {
		t.Fatalf("expected 2 Type0 fonts (Unicode + CodeMono) in standard preset, got %d", got)
	}

	// Corrupt SerifFont in official preset gracefully falls back to bundled Unicode + CodeMono fonts.
	fallbackPDF, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
		Preset:    "official",
		SerifFont: []byte("corrupt-font-bytes"),
	})
	if err != nil || !bytes.HasPrefix(fallbackPDF, []byte("%PDF-")) || bytes.Count(fallbackPDF, []byte("/Subtype /Type0")) != 2 {
		t.Fatalf("expected graceful fallback to 2 Type0 fonts on corrupt SerifFont, err=%v", err)
	}

	// Verify real macOS Songti.ttc extraction when present on host.
	if runtime.GOOS == "darwin" {
		if _, statErr := os.Stat("/System/Library/Fonts/Supplemental/Songti.ttc"); statErr == nil {
			sysSerif, ps, ok := SystemSerifFontInfo()
			if !ok {
				t.Fatal("SystemSerifFontInfo failed to extract macOS Songti.ttc")
			}
			if !strings.Contains(ps, "Songti") {
				t.Fatalf("unexpected macOS serif PostScript name: %q", ps)
			}
			if !isCachedSystemSerif(sysSerif) {
				t.Fatal("expected cached system serif fast-path check to match")
			}
			realPDF, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
				Preset:    "official",
				SerifFont: sysSerif,
			})
			if err != nil || bytes.Count(realPDF, []byte("/Subtype /Type0")) != 3 {
				t.Fatalf("official PDF with real macOS Songti failed: err=%v fonts=%d", err, bytes.Count(realPDF, []byte("/Subtype /Type0")))
			}
		}
	}

	// OS/2 fsType license / subsetting restrictions must be rejected explicitly
	// before calling fpdf (which only prints to stdout without setting pdf.Error).
	for _, blocked := range []uint16{0x0002, 0x0100, 0x0200, 0x0108} {
		restricted := cloneTTFWithFSType(t, baseFont, blocked)
		if _, ok := ExtractTTCFont(restricted); ok {
			t.Fatalf("expected fsType=0x%04x to be rejected", blocked)
		}
		if err := ValidatePrimaryFont(restricted); err == nil {
			t.Fatalf("expected ValidatePrimaryFont to reject fsType=0x%04x", blocked)
		}
		if _, err := RenderMarkdownWithOptions([]byte(sample), nil, restricted, Options{}); err == nil {
			t.Fatalf("expected RenderMarkdownWithOptions to reject primary font with fsType=0x%04x", blocked)
		}
		fb, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
			Preset:    "academic",
			SerifFont: restricted,
		})
		if err != nil || bytes.Count(fb, []byte("/Subtype /Type0")) != 2 || bytes.Contains(fb, []byte("/BaseFont /utf8serifbody")) {
			t.Fatalf("expected fallback to Unicode+CodeMono (no SerifBody) for fsType=0x%04x, err=%v", blocked, err)
		}
	}
	for _, allowed := range []uint16{0x0000, 0x0004, 0x0008} {
		candidate := cloneTTFWithFSType(t, baseFont, allowed)
		if _, ok := ExtractTTCFont(candidate); !ok {
			t.Fatalf("expected fsType=0x%04x to be accepted", allowed)
		}
		if err := ValidatePrimaryFont(candidate); err != nil {
			t.Fatalf("expected ValidatePrimaryFont to accept fsType=0x%04x, got %v", allowed, err)
		}
	}
	for _, p := range systemSerifFontPaths("linux", "") {
		if !strings.HasSuffix(p, "uming.ttc") {
			t.Fatalf("unexpected unverified Linux serif font path: %q", p)
		}
	}

	// ensureFont must deduplicate fpdf.SetFont so inlineFlow.add does not emit one
	// "BT /F.. Tf ET" content-stream operator per character.
	longPara := "# 标题\n\n" + strings.Repeat("中文排版测试段落不含样式切换，", 25) + "\n"
	longPDF, err := RenderMarkdownWithOptions([]byte(longPara), nil, baseFont, Options{
		Preset:           "academic",
		CJKVisualSpacing: true,
		PunctCompression: "all",
		SerifFont:        extracted,
	})
	if err != nil {
		t.Fatalf("long academic PDF failed: %v", err)
	}
	if tfCount := countPDFFontOperators(longPDF); tfCount == 0 || tfCount > 25 {
		t.Fatalf("unexpected decoded PDF Tf font operator count for single-style 350-rune paragraph: got %d, want 1..25", tfCount)
	}
}
