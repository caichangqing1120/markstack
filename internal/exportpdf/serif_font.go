package exportpdf

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/go-pdf/fpdf"
)

const (
	maxSystemFontReadBytes = 128 << 20
	maxExtractedTTFBytes   = 48 << 20
)

var defaultPreferredSerifPostScriptNames = []string{
	"STSongti-SC-Regular",
	"SimSun",
	"NSimSun",
	"FangSong",
	"STFangsong",
	"NotoSerifCJKsc-Regular",
	"SourceHanSerifSC-Regular",
	"SourceHanSerifCN-Regular",
	"UMingCN",
}

var cachedSystemSerifFont = sync.OnceValues(func() ([]byte, bool) {
	return probeSystemSerifFont(runtime.GOOS, os.Getenv("WINDIR"), os.Getenv("MARKSTACK_PDF_SERIF_FONT"))
})

// SystemSerifFont probes standard OS font directories once per process and returns
// a validated standalone TrueType (.ttf) CJK serif body font (such as Songti SC,
// SimSun, or Noto Serif CJK SC) without increasing the MarkStack binary size.
func SystemSerifFont() ([]byte, bool) {
	return cachedSystemSerifFont()
}

func probeSystemSerifFont(goos, windir, envOverride string) ([]byte, bool) {
	override := strings.TrimSpace(envOverride)
	if strings.EqualFold(override, "none") || strings.EqualFold(override, "off") {
		return nil, false
	}
	var candidates []string
	if override != "" {
		candidates = append(candidates, override)
	}
	candidates = append(candidates, systemSerifFontPaths(goos, windir)...)
	for _, path := range candidates {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSystemFontReadBytes {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if ttf, ok := ExtractTTCFont(raw); ok {
			return ttf, true
		}
	}
	return nil, false
}

func systemSerifFontPaths(goos, windir string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/System/Library/Fonts/Supplemental/Songti.ttc",
			"/System/Library/Fonts/Songti.ttc",
			"/Library/Fonts/Songti.ttc",
		}
	case "windows":
		if strings.TrimSpace(windir) == "" {
			windir = `C:\Windows`
		}
		fontsDir := filepath.Join(windir, "Fonts")
		return []string{
			filepath.Join(fontsDir, "simsun.ttc"),
			filepath.Join(fontsDir, "simfang.ttf"),
			filepath.Join(fontsDir, "STSONG.TTF"),
		}
	default:
		return []string{
			"/usr/share/fonts/opentype/noto/NotoSerifCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSerifCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSerifCJK-Regular.ttc",
			"/usr/share/fonts/truetype/arphic/uming.ttc",
			"/usr/share/fonts/arphic-uming/uming.ttc",
		}
	}
}

// ExtractTTCFont accepts either a standalone TrueType (.ttf) buffer or a TrueType
// Collection (.ttc / "ttcf") buffer, selects the best matching Regular Simplified
// Chinese TrueType face, repacks it as a standalone 4-byte-aligned .ttf, and
// verifies compatibility with fpdf.
func ExtractTTCFont(data []byte, preferredPostScriptNames ...string) ([]byte, bool) {
	if len(data) < 12 {
		return nil, false
	}
	magic := binary.BigEndian.Uint32(data[:4])
	if magic == 0x00010000 || magic == 0x74727565 {
		if len(data) <= maxExtractedTTFBytes && validPDFTrueTypeFont(data) {
			return data, true
		}
		return nil, false
	}
	if string(data[:4]) != "ttcf" {
		return nil, false
	}
	numFonts := int(binary.BigEndian.Uint32(data[8:12]))
	if numFonts <= 0 || numFonts > 128 || 12+4*numFonts > len(data) {
		return nil, false
	}
	if len(preferredPostScriptNames) == 0 {
		preferredPostScriptNames = defaultPreferredSerifPostScriptNames
	}

	type candidateFace struct {
		index  int
		offset int
		score  int
	}
	var candidates []candidateFace
	for i := range numFonts {
		offset := int(binary.BigEndian.Uint32(data[12+4*i : 16+4*i]))
		psName, hasGlyf, ok := inspectTTCFace(data, offset)
		if !ok || !hasGlyf {
			continue
		}
		candidates = append(candidates, candidateFace{
			index:  i,
			offset: offset,
			score:  scoreSerifPostScriptName(psName, preferredPostScriptNames),
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].index < candidates[j].index
	})
	for _, cand := range candidates {
		ttf, ok := repackTTCFace(data, cand.offset)
		if ok && validPDFTrueTypeFont(ttf) {
			return ttf, true
		}
	}
	return nil, false
}

func scoreSerifPostScriptName(psName string, preferred []string) int {
	for idx, want := range preferred {
		if strings.EqualFold(psName, want) {
			return 1000 - idx*10
		}
	}
	lower := strings.ToLower(psName)
	isNonSCRegional := strings.Contains(lower, "tc-") ||
		strings.Contains(lower, "hk-") ||
		strings.Contains(lower, "mo-") ||
		strings.Contains(lower, "jp-") ||
		strings.Contains(lower, "kr-")
	if (strings.Contains(lower, "sc-regular") || strings.Contains(lower, "simsun")) && !isNonSCRegional {
		return 500
	}
	if strings.Contains(lower, "regular") && !isNonSCRegional {
		return 300
	}
	if strings.Contains(lower, "regular") {
		return 200
	}
	return 100
}

func inspectTTCFace(data []byte, faceOffset int) (postScriptName string, hasGlyf bool, ok bool) {
	if faceOffset < 12 || faceOffset+12 > len(data) {
		return "", false, false
	}
	sfnt := binary.BigEndian.Uint32(data[faceOffset : faceOffset+4])
	if sfnt != 0x00010000 && sfnt != 0x74727565 {
		return "", false, false
	}
	numTables := int(binary.BigEndian.Uint16(data[faceOffset+4 : faceOffset+6]))
	if numTables <= 0 || numTables > 128 || faceOffset+12+16*numTables > len(data) {
		return "", false, false
	}
	var nameTable []byte
	for i := range numTables {
		entry := data[faceOffset+12+16*i : faceOffset+12+16*(i+1)]
		tag := string(entry[:4])
		offset := uint64(binary.BigEndian.Uint32(entry[8:12]))
		size := uint64(binary.BigEndian.Uint32(entry[12:16]))
		if offset+size > uint64(len(data)) {
			return "", false, false
		}
		switch tag {
		case "glyf":
			hasGlyf = size > 0
		case "name":
			nameTable = data[offset : offset+size]
		}
	}
	return readTTFPostScriptName(nameTable), hasGlyf, true
}

func readTTFPostScriptName(table []byte) string {
	if len(table) < 6 {
		return ""
	}
	count := int(binary.BigEndian.Uint16(table[2:4]))
	storageOffset := int(binary.BigEndian.Uint16(table[4:6]))
	if count <= 0 || 6+12*count > len(table) || storageOffset > len(table) {
		return ""
	}
	var fallbackASCII string
	for i := range count {
		rec := table[6+12*i : 6+12*(i+1)]
		platformID := binary.BigEndian.Uint16(rec[0:2])
		nameID := binary.BigEndian.Uint16(rec[6:8])
		length := int(binary.BigEndian.Uint16(rec[8:10]))
		offset := storageOffset + int(binary.BigEndian.Uint16(rec[10:12]))
		if nameID != 6 || length <= 0 || offset < storageOffset || offset+length > len(table) {
			continue
		}
		raw := table[offset : offset+length]
		switch platformID {
		case 0, 3:
			if length%2 != 0 {
				continue
			}
			units := make([]uint16, length/2)
			for j := range units {
				units[j] = binary.BigEndian.Uint16(raw[2*j : 2*j+2])
			}
			if decoded := strings.TrimSpace(string(utf16.Decode(units))); decoded != "" {
				return decoded
			}
		case 1:
			if fallbackASCII == "" {
				fallbackASCII = strings.TrimSpace(string(raw))
			}
		}
	}
	return fallbackASCII
}

func repackTTCFace(data []byte, faceOffset int) ([]byte, bool) {
	if faceOffset < 12 || faceOffset+12 > len(data) {
		return nil, false
	}
	numTables := int(binary.BigEndian.Uint16(data[faceOffset+4 : faceOffset+6]))
	if numTables <= 0 || numTables > 128 || faceOffset+12+16*numTables > len(data) {
		return nil, false
	}
	dirSize := 12 + 16*numTables
	totalSize := uint64(dirSize)
	type tableSlice struct {
		tag      [4]byte
		checksum uint32
		bytes    []byte
	}
	tables := make([]tableSlice, 0, numTables)
	for i := range numTables {
		entry := data[faceOffset+12+16*i : faceOffset+12+16*(i+1)]
		offset := uint64(binary.BigEndian.Uint32(entry[8:12]))
		size := uint64(binary.BigEndian.Uint32(entry[12:16]))
		if offset+size > uint64(len(data)) {
			return nil, false
		}
		padded := (size + 3) &^ 3
		totalSize += padded
		if totalSize > maxExtractedTTFBytes {
			return nil, false
		}
		var tag [4]byte
		copy(tag[:], entry[:4])
		tables = append(tables, tableSlice{
			tag:      tag,
			checksum: binary.BigEndian.Uint32(entry[4:8]),
			bytes:    data[offset : offset+size],
		})
	}

	out := make([]byte, int(totalSize))
	copy(out[:12], data[faceOffset:faceOffset+12])
	cursor := uint32(dirSize)
	for i, tbl := range tables {
		rec := out[12+16*i : 12+16*(i+1)]
		copy(rec[0:4], tbl.tag[:])
		binary.BigEndian.PutUint32(rec[4:8], tbl.checksum)
		binary.BigEndian.PutUint32(rec[8:12], cursor)
		binary.BigEndian.PutUint32(rec[12:16], uint32(len(tbl.bytes)))
		copy(out[cursor:], tbl.bytes)
		cursor += uint32((len(tbl.bytes) + 3) &^ 3)
	}
	return out, true
}

func validPDFTrueTypeFont(font []byte) bool {
	if !completeTrueTypeFont(font) {
		return false
	}
	probe := fpdf.New("P", "mm", "A4", "")
	err := callPDF("PDF 衬线字体校验失败", func() error {
		probe.AddUTF8FontFromBytes("SerifBody", "", font)
		return probe.Error()
	})
	return err == nil
}
