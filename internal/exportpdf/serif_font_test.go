package exportpdf

import (
	"bytes"
	"encoding/binary"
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

func extractedTTFPostScriptName(ttf []byte) string {
	if len(ttf) < 12 {
		return ""
	}
	n := int(binary.BigEndian.Uint16(ttf[4:6]))
	for i := range n {
		entry := ttf[12+16*i : 12+16*(i+1)]
		if string(entry[:4]) == "name" {
			off := binary.BigEndian.Uint32(entry[8:12])
			sz := binary.BigEndian.Uint32(entry[12:16])
			return readTTFPostScriptName(ttf[off : off+sz])
		}
	}
	return ""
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
	if gotPS := extractedTTFPostScriptName(extracted); gotPS != "STSongti-SC-Regular" {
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
	if probed, ok := probeSystemSerifFont("linux", "", ttcPath); !ok || extractedTTFPostScriptName(probed) != "STSongti-SC-Regular" {
		t.Fatalf("expected custom TTC override to extract STSongti-SC-Regular, ok=%v", ok)
	}

	const sample = "# 学术论文黑体标题\n\n正文采用衬线宋体排版，行内代码 `go test` 与公式 $E = mc^2$ 保持无衬线与数学度量一致。\n\n- 列表条目一\n- 列表条目二\n\n> 引用段落同样使用正文衬线字体。\n\n| 指标 | 结果 |\n| :--- | ---: |\n| 吞吐 | 1200 |\n"

	// Academic preset with SerifFont registers both Unicode (headings/code/math) and SerifBody (prose/tables).
	academicPDF, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
		Title:      "学术双字体实测",
		IncludeTOC: true,
		Preset:     "academic",
		SerifFont:  extracted,
	})
	if err != nil {
		t.Fatalf("academic dual-font PDF failed: %v", err)
	}
	if got := bytes.Count(academicPDF, []byte("/Subtype /Type0")); got != 2 {
		t.Fatalf("expected 2 Type0 fonts (Unicode + SerifBody) in academic PDF, got %d", got)
	}

	// Standard preset ignores SerifFont and keeps single sans-serif font.
	standardPDF, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
		Preset:    "standard",
		SerifFont: extracted,
	})
	if err != nil {
		t.Fatalf("standard PDF failed: %v", err)
	}
	if got := bytes.Count(standardPDF, []byte("/Subtype /Type0")); got != 1 {
		t.Fatalf("expected 1 Type0 font in standard preset, got %d", got)
	}

	// Corrupt SerifFont in official preset gracefully falls back to bundled Unicode font.
	fallbackPDF, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
		Preset:    "official",
		SerifFont: []byte("corrupt-font-bytes"),
	})
	if err != nil || !bytes.HasPrefix(fallbackPDF, []byte("%PDF-")) || bytes.Count(fallbackPDF, []byte("/Subtype /Type0")) != 1 {
		t.Fatalf("expected graceful fallback to 1 Type0 font on corrupt SerifFont, err=%v", err)
	}

	// Verify real macOS Songti.ttc extraction when present on host.
	if runtime.GOOS == "darwin" {
		if _, statErr := os.Stat("/System/Library/Fonts/Supplemental/Songti.ttc"); statErr == nil {
			sysSerif, ok := SystemSerifFont()
			if !ok {
				t.Fatal("SystemSerifFont failed to extract macOS Songti.ttc")
			}
			if ps := extractedTTFPostScriptName(sysSerif); !strings.Contains(ps, "Songti") {
				t.Fatalf("unexpected macOS serif PostScript name: %q", ps)
			}
			realPDF, err := RenderMarkdownWithOptions([]byte(sample), nil, baseFont, Options{
				Preset:    "official",
				SerifFont: sysSerif,
			})
			if err != nil || bytes.Count(realPDF, []byte("/Subtype /Type0")) != 2 {
				t.Fatalf("official PDF with real macOS Songti failed: err=%v fonts=%d", err, bytes.Count(realPDF, []byte("/Subtype /Type0")))
			}
		}
	}
}
