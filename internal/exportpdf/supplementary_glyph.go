package exportpdf

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"

	"markstack/internal/vectorrender"
)

type suppSystemCacheKey struct {
	goos, windir, envOverride string
}

var (
	suppSystemMu    sync.Mutex
	suppSystemCache = make(map[suppSystemCacheKey][]*vectorrender.OutlineFont)
)

func isBlockedPlaceholderFont(pathOrName string) bool {
	lower := strings.ToLower(pathOrName)
	return strings.Contains(lower, "lastresort") || strings.Contains(lower, "notdef")
}

func systemSupplementaryFontPaths(goos, windir string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/System/Library/Fonts/Supplemental/Songti.ttc",
			"/System/Library/Fonts/STHeiti Medium.ttc",
			"/System/Library/Fonts/Supplemental/STHeiti Medium.ttc",
			"/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/Apple Symbols.ttf",
			"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
		}
	case "windows":
		if strings.TrimSpace(windir) == "" {
			windir = `C:\Windows`
		}
		fontsDir := filepath.Join(windir, "Fonts")
		return []string{
			filepath.Join(fontsDir, "simsunb.ttf"),
			filepath.Join(fontsDir, "seguisym.ttf"),
			filepath.Join(fontsDir, "simsun.ttc"),
		}
	default:
		return []string{
			"/usr/share/fonts/truetype/babelstone/BabelStoneHan.ttf",
			"/usr/share/fonts/truetype/noto/NotoSansSymbols2-Regular.ttf",
			"/usr/share/fonts/truetype/arphic/uming.ttc",
			"/usr/share/fonts/arphic-uming/uming.ttc",
		}
	}
}

func parseOutlineFontsFromFile(path string) []*vectorrender.OutlineFont {
	if isBlockedPlaceholderFont(path) {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSystemFontReadBytes {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return parseOutlineFontsFromBytes(raw)
}

func parseOutlineFontsFromBytes(data []byte) []*vectorrender.OutlineFont {
	if len(data) < 12 {
		return nil
	}
	magic := binary.BigEndian.Uint32(data[:4])
	if magic == 0x00010000 || magic == 0x74727565 {
		psName := FontPostScriptName(data)
		if isBlockedPlaceholderFont(psName) {
			return nil
		}
		parsed, err := vectorrender.ParseOutlineFont(data)
		if err != nil {
			return nil
		}
		return []*vectorrender.OutlineFont{parsed}
	}
	if string(data[:4]) != "ttcf" {
		return nil
	}
	numFonts := int(binary.BigEndian.Uint32(data[8:12]))
	if numFonts <= 0 || numFonts > 128 || 12+4*numFonts > len(data) {
		return nil
	}
	var fonts []*vectorrender.OutlineFont
	seen := make(map[string]bool)
	for i := range numFonts {
		if len(fonts) >= 16 {
			break
		}
		offset := int(binary.BigEndian.Uint32(data[12+4*i : 16+4*i]))
		psName, hasGlyf, _, ok := inspectTTCFace(data, offset)
		if !ok || !hasGlyf || isBlockedPlaceholderFont(psName) {
			continue
		}
		if psName != "" && seen[psName] {
			continue
		}
		ttf, ok := repackTTCFace(data, offset)
		if !ok {
			continue
		}
		parsed, err := vectorrender.ParseOutlineFont(ttf)
		if err != nil {
			continue
		}
		if psName != "" {
			seen[psName] = true
		}
		fonts = append(fonts, parsed)
	}
	return fonts
}

func loadSystemSupplementaryFonts(goos, windir, envOverride string) []*vectorrender.OutlineFont {
	override := strings.TrimSpace(envOverride)
	if strings.EqualFold(override, "none") || strings.EqualFold(override, "off") {
		return nil
	}
	key := suppSystemCacheKey{goos: goos, windir: windir, envOverride: override}
	suppSystemMu.Lock()
	if cached, ok := suppSystemCache[key]; ok {
		suppSystemMu.Unlock()
		return cached
	}
	suppSystemMu.Unlock()

	var candidates []string
	if override != "" {
		for _, p := range filepath.SplitList(override) {
			p = strings.TrimSpace(p)
			if p != "" {
				candidates = append(candidates, p)
			}
		}
	}
	candidates = append(candidates, systemSupplementaryFontPaths(goos, windir)...)

	var loaded []*vectorrender.OutlineFont
	seenPath := make(map[string]bool)
	for _, path := range candidates {
		if seenPath[path] {
			continue
		}
		seenPath[path] = true
		loaded = append(loaded, parseOutlineFontsFromFile(path)...)
	}

	suppSystemMu.Lock()
	if existing, ok := suppSystemCache[key]; ok {
		suppSystemMu.Unlock()
		return existing
	}
	if len(suppSystemCache) >= 16 {
		clear(suppSystemCache)
	}
	suppSystemCache[key] = loaded
	suppSystemMu.Unlock()
	return loaded
}

type supplementaryResolver struct {
	initialized bool
	fonts       []*vectorrender.OutlineFont
	cache       map[rune]*vectorrender.GlyphOutline
}

func (printer *pageRenderer) initSupplementaryResolver() {
	if printer.supp.initialized {
		return
	}
	printer.supp.initialized = true
	printer.supp.cache = make(map[rune]*vectorrender.GlyphOutline)

	// 1. Primary font
	if len(printer.primaryFont) > 0 {
		printer.supp.fonts = append(printer.supp.fonts, parseOutlineFontsFromBytes(printer.primaryFont)...)
	}
	// 2. Serif font (when active)
	if printer.bodyFont == "SerifBody" && len(printer.serifFont) > 0 {
		printer.supp.fonts = append(printer.supp.fonts, parseOutlineFontsFromBytes(printer.serifFont)...)
	}
	// 3. OS supplementary Ext B-F / symbol TrueType fonts (excluding LastResort / NotDef)
	sysFonts := loadSystemSupplementaryFonts(runtime.GOOS, os.Getenv("WINDIR"), os.Getenv("MARKSTACK_PDF_SUPPLEMENTARY_FONT"))
	printer.supp.fonts = append(printer.supp.fonts, sysFonts...)
}

func (printer *pageRenderer) resolveSupplementaryRune(r rune) (*vectorrender.GlyphOutline, bool) {
	if r <= 0xFFFF {
		return nil, false
	}
	printer.initSupplementaryResolver()
	if cached, seen := printer.supp.cache[r]; seen {
		return cached, cached != nil
	}
	for _, font := range printer.supp.fonts {
		if outline, ok := font.GlyphOutline(r); ok {
			cp := outline
			printer.supp.cache[r] = &cp
			return &cp, true
		}
	}
	printer.supp.cache[r] = nil
	return nil, false
}

func containsSupplementaryRune(s string) bool {
	for _, r := range s {
		if r > 0xFFFF {
			return true
		}
	}
	return false
}

func encodeRuneUTF16Hex(r rune) string {
	var encoded strings.Builder
	for _, unit := range utf16.Encode([]rune{r}) {
		fmt.Fprintf(&encoded, "%04X", unit)
	}
	return encoded.String()
}

func supplementaryGlyphWidthMM(outline *vectorrender.GlyphOutline, fontSizePt float64) float64 {
	if outline == nil || outline.UnitsPerEm == 0 {
		return fontSizePt * 25.4 / 72.0
	}
	return float64(outline.Advance) / float64(outline.UnitsPerEm) * (fontSizePt * 25.4 / 72.0)
}

func (printer *pageRenderer) drawSupplementaryGlyph(r rune, outline *vectorrender.GlyphOutline, style inlineStyle, sizePt, x, topY, heightMM, baselineY float64) {
	if outline == nil || outline.UnitsPerEm == 0 {
		return
	}
	pdf := printer.pdf
	fontSizePt := inlineSize(sizePt, style)
	shift := 0.0
	if style.vertical != 0 {
		shift = sizePt * .352778 * .17 * float64(style.vertical)
	}
	drawTopY := topY - shift + (sizePt-fontSizePt)*.13
	drawBaselineY := baselineY - shift + (sizePt-fontSizePt)*.13
	mmPerUnit := (fontSizePt * 25.4 / 72.0) / float64(outline.UnitsPerEm)
	widthMM := float64(outline.Advance) * mmPerUnit

	inkR, inkG, inkB := printer.baseTextColor()
	if style.highlight {
		pdf.SetFillColor(255, 235, 170)
		printer.rectangle(x, drawTopY, widthMM, heightMM, "F")
	} else if style.hasBgColor {
		pdf.SetFillColor(int(style.bgColor[0]), int(style.bgColor[1]), int(style.bgColor[2]))
		printer.rectangle(x, drawTopY, widthMM, heightMM, "F")
	} else if style.code {
		inkR, inkG, inkB = 80, 90, 97
		if printer.theme != nil {
			inkR, inkG, inkB = rgb(printer.theme.Text)
		}
		pdf.SetFillColor(printer.outputColor("code", 0xf3f5f6))
		printer.rectangle(x, drawTopY, widthMM, heightMM, "F")
	}
	if style.link != "" || style.internalLink > 0 {
		inkR, inkG, inkB = printer.outputColor("accent", 0x20779a)
	}
	if style.highlight && printer.theme != nil {
		inkR, inkG, inkB = 41, 50, 56
	}
	if style.hasColor || style.color != ([3]uint8{}) {
		inkR, inkG, inkB = int(style.color[0]), int(style.color[1]), int(style.color[2])
	}

	printer.emitSupplementaryGlyphPDF(r, outline, style.bold, style.italic, mmPerUnit, x, drawBaselineY, inkR, inkG, inkB)

	if style.internalLink > 0 {
		pdf.Link(x, drawTopY, widthMM, heightMM, style.internalLink)
	} else if style.link != "" {
		pdf.LinkString(x, drawTopY, widthMM, heightMM, style.link)
	}
	if style.underline || style.strike {
		pdf.SetDrawColor(inkR, inkG, inkB)
		pdf.SetLineWidth(.22)
		if style.underline {
			printer.rule(x, drawTopY+heightMM*.80, x+widthMM, drawTopY+heightMM*.80)
		}
		if style.strike {
			printer.rule(x, drawTopY+heightMM*.57, x+widthMM, drawTopY+heightMM*.57)
		}
	}

	if printer.proof != nil {
		scene := buildSupplementaryProofScene(r, outline, mmPerUnit, widthMM, heightMM, drawBaselineY-drawTopY, inkR, inkG, inkB)
		printer.proof.add(pdf.PageNo(), ProofItem{
			X:       x,
			Y:       drawTopY,
			W:       widthMM,
			H:       heightMM,
			Scene:   &scene,
			Block:   printer.proofBlock,
			Heading: printer.proofHeading,
		})
	}
}

func (printer *pageRenderer) emitSupplementaryGlyphPDF(r rune, outline *vectorrender.GlyphOutline, bold, italic bool, mmPerUnit, x, baselineY float64, inkR, inkG, inkB int) {
	pdf := printer.pdf
	const k = 72.0 / 25.4
	_, pageH := pdf.GetPageSize()
	encoded := encodeRuneUTF16Hex(r)

	// Ensure a valid Identity-H Unicode font is active for the invisible ActualText layer.
	printer.ensureFont("Unicode", max(6.0, float64(outline.UnitsPerEm)*mmPerUnit*k))
	pdf.RawWriteStr("/Span << /ActualText <FEFF" + encoded + "> >> BDC")
	pdf.SetTextRenderingMode(3)
	pdf.RawWriteStr(fmt.Sprintf("BT %.4f %.4f Td <%s> Tj ET", x*k, (pageH-baselineY)*k, encoded))
	pdf.SetTextRenderingMode(0)

	if italic {
		pdf.TransformBegin()
		pdf.TransformSkewX(10, x, baselineY)
	}

	// Emit ALL contours into ONE compound path followed by a single non-zero
	// winding fill ('f' or 'B') so CJK inner counter holes remain hollow.
	var pathBuf strings.Builder
	pathBuf.WriteString("q\n")
	fmt.Fprintf(&pathBuf, "%.4f %.4f %.4f rg\n", float64(inkR)/255.0, float64(inkG)/255.0, float64(inkB)/255.0)
	if bold {
		fmt.Fprintf(&pathBuf, "%.4f %.4f %.4f RG 0.28 w\n", float64(inkR)/255.0, float64(inkG)/255.0, float64(inkB)/255.0)
	}
	for _, contour := range outline.Contours {
		if len(contour) < 3 {
			continue
		}
		for idx, pt := range contour {
			px := (x + pt.X*mmPerUnit) * k
			py := (pageH - (baselineY - pt.Y*mmPerUnit)) * k
			if idx == 0 {
				fmt.Fprintf(&pathBuf, "%.4f %.4f m\n", px, py)
			} else {
				fmt.Fprintf(&pathBuf, "%.4f %.4f l\n", px, py)
			}
		}
		pathBuf.WriteString("h\n")
	}
	if bold {
		pathBuf.WriteString("B\nQ")
	} else {
		pathBuf.WriteString("f\nQ")
	}
	pdf.RawWriteStr(pathBuf.String())

	if italic {
		pdf.TransformEnd()
	}
	pdf.RawWriteStr("EMC")
}

// buildSupplementaryProofScene creates a vectorrender.Scene whose multi-contour
// Polygon op follows the closed-subpath convention used by paintVector.
func buildSupplementaryProofScene(r rune, outline *vectorrender.GlyphOutline, mmPerUnit, widthMM, heightMM, baselineOffsetMM float64, inkR, inkG, inkB int) vectorrender.Scene {
	total := 0
	for _, c := range outline.Contours {
		if len(c) >= 3 {
			total += len(c) + 1
		}
	}
	pts := make([]vectorrender.Point, 0, total)
	for _, contour := range outline.Contours {
		if len(contour) < 3 {
			continue
		}
		first := vectorrender.Point{
			X: contour[0].X * mmPerUnit,
			Y: baselineOffsetMM - contour[0].Y*mmPerUnit,
		}
		pts = append(pts, first)
		for _, pt := range contour[1:] {
			pts = append(pts, vectorrender.Point{
				X: pt.X * mmPerUnit,
				Y: baselineOffsetMM - pt.Y*mmPerUnit,
			})
		}
		pts = append(pts, first)
	}
	return vectorrender.Scene{
		Width:    max(0.1, widthMM),
		Height:   max(0.1, heightMM),
		Baseline: baselineOffsetMM,
		Ops: []vectorrender.Op{
			{
				Kind:   vectorrender.Polygon,
				Text:   string(r),
				Fill:   fmt.Sprintf("#%02x%02x%02x", inkR, inkG, inkB),
				Points: pts,
			},
		},
	}
}
