package exportpdf

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/image/font/sfnt"
)

var defaultPreferredBoldPostScriptNames = []string{
	"PingFangSC-Semibold",
	"PingFangSC-Medium",
	"STHeitiSC-Medium",
	"HiraginoSansGB-W6",
	"MicrosoftYaHei-Bold",
	"SimHei",
	"NotoSansCJKsc-Bold",
	"NotoSansSC-Bold",
	"SourceHanSansSC-Bold",
	"SourceHanSansCN-Bold",
	"WenQuanYiZenHei",
}

type fontBMPCoverage struct {
	bits [1024]uint64
	ok   bool
}

func buildFontBMPCoverage(ttf []byte) *fontBMPCoverage {
	cov := &fontBMPCoverage{}
	face, err := sfnt.Parse(ttf)
	if err != nil {
		return cov
	}
	var buf sfnt.Buffer
	for r := rune(0); r <= 0xFFFF; r++ {
		gid, err := face.GlyphIndex(&buf, r)
		if err == nil && gid != 0 {
			cov.bits[r>>6] |= 1 << (uint(r) & 63)
		}
	}
	cov.ok = true
	return cov
}

func (c *fontBMPCoverage) covers(r rune) bool {
	if c == nil || !c.ok || r < 0 || r > 0xFFFF {
		return false
	}
	return (c.bits[r>>6] & (1 << (uint(r) & 63))) != 0
}

type validatedBoldRecord struct {
	data   []byte
	psName string
	cov    *fontBMPCoverage
}

var (
	cachedBoldOnce   sync.Once
	cachedBoldRecord atomic.Pointer[validatedBoldRecord]
)

// SystemBoldFontInfo probes standard OS font directories once per process and
// returns a validated, embeddable standalone TrueType (.ttf) CJK sans-serif bold
// face alongside its PostScript name. Callers must treat the returned slice as
// read-only.
func SystemBoldFontInfo() ([]byte, string, bool) {
	cachedBoldOnce.Do(func() {
		if ttf, ok := probeSystemBoldFont(runtime.GOOS, os.Getenv("WINDIR"), os.Getenv("MARKSTACK_PDF_BOLD_FONT")); ok {
			cachedBoldRecord.Store(&validatedBoldRecord{
				data:   ttf,
				psName: FontPostScriptName(ttf),
				cov:    buildFontBMPCoverage(ttf),
			})
		}
	})
	rec := cachedBoldRecord.Load()
	if rec == nil || len(rec.data) == 0 {
		return nil, "", false
	}
	return rec.data, rec.psName, true
}

// SystemBoldFont returns the cached OS TrueType CJK bold font when available.
func SystemBoldFont() ([]byte, bool) {
	data, _, ok := SystemBoldFontInfo()
	return data, ok
}

func isCachedSystemBold(font []byte) bool {
	rec := cachedBoldRecord.Load()
	if rec == nil || len(font) == 0 || len(font) != len(rec.data) {
		return false
	}
	return &font[0] == &rec.data[0]
}

func cachedBoldCoverageFor(font []byte) *fontBMPCoverage {
	if isCachedSystemBold(font) {
		if rec := cachedBoldRecord.Load(); rec != nil && rec.cov != nil {
			return rec.cov
		}
	}
	return buildFontBMPCoverage(font)
}

// ExtractBoldTTCFont accepts either a standalone TrueType (.ttf) buffer or a
// TrueType Collection (.ttc / "ttcf") buffer, excludes Regular/Light/Thin faces,
// selects the best matching bold/semibold CJK TrueType face whose OS/2 fsType
// permits PDF embedding and subsetting, repacks it as a standalone .ttf, and
// validates it with fpdf.
func ExtractBoldTTCFont(data []byte, preferredPostScriptNames ...string) ([]byte, bool) {
	if len(preferredPostScriptNames) == 0 {
		preferredPostScriptNames = defaultPreferredBoldPostScriptNames
	}
	return extractTTCFace(data, preferredPostScriptNames, true)
}

func probeSystemBoldFont(goos, windir, envOverride string) ([]byte, bool) {
	override := strings.TrimSpace(envOverride)
	if strings.EqualFold(override, "none") || strings.EqualFold(override, "off") {
		return nil, false
	}
	var candidates []string
	if override != "" {
		candidates = append(candidates, override)
	}
	candidates = append(candidates, systemBoldFontPaths(goos, windir)...)
	for _, path := range candidates {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSystemFontReadBytes {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if ttf, ok := ExtractBoldTTCFont(raw); ok {
			return ttf, true
		}
	}
	return nil, false
}

func systemBoldFontPaths(goos, windir string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/STHeiti Medium.ttc",
			"/System/Library/Fonts/Supplemental/STHeiti Medium.ttc",
			"/System/Library/Fonts/Hiragino Sans GB.ttc",
			"/Library/Fonts/PingFang.ttc",
		}
	case "windows":
		if strings.TrimSpace(windir) == "" {
			windir = `C:\Windows`
		}
		fontsDir := filepath.Join(windir, "Fonts")
		return []string{
			filepath.Join(fontsDir, "msyhbd.ttc"),
			filepath.Join(fontsDir, "msyhbd.ttf"),
			filepath.Join(fontsDir, "simhei.ttf"),
		}
	default:
		return []string{
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Bold.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/wenquanyi/wqy-zenhei/wqy-zenhei.ttc",
		}
	}
}
