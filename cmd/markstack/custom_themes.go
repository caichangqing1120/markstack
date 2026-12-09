package main

import (
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"
)

// CustomThemePalette defines light or dark hex colors inside .markstack/themes/<slug>.json.
type CustomThemePalette struct {
	Paper    string `json:"paper"`
	Ink      string `json:"ink"`
	Muted    string `json:"muted"`
	Accent   string `json:"accent"`
	Quote    string `json:"quote,omitempty"`
	QuoteBar string `json:"quoteBar,omitempty"`
	Table    string `json:"table,omitempty"`
	Stripe   string `json:"stripe,omitempty"`
	Border   string `json:"border,omitempty"`
	Code     string `json:"code,omitempty"`
}

// CustomThemePack represents a user-defined theme pack in .markstack/themes/<slug>.json.
type CustomThemePack struct {
	Key   string             `json:"-"` // "custom:<slug>"
	Slug  string             `json:"-"`
	Name  string             `json:"name"`
	Light CustomThemePalette `json:"light"`
	Dark  CustomThemePalette `json:"dark"`
}

const (
	maxCustomThemeBytes = 128 << 10
	maxCustomThemeCount = 32
)

func loadWorkspaceCustomThemes(root string) []CustomThemePack {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		return nil
	}
	defer rootHandle.Close()

	dotInfo, err := rootHandle.Lstat(".markstack")
	if err != nil || !dotInfo.IsDir() {
		return nil
	}
	themesRel := filepath.Join(".markstack", "themes")
	dirInfo, err := rootHandle.Lstat(themesRel)
	if err != nil || !dirInfo.IsDir() {
		return nil
	}
	dirFile, err := rootHandle.Open(themesRel)
	if err != nil {
		return nil
	}
	entries, readDirErr := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if readDirErr != nil {
		return nil
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int {
		return strings.Compare(a.Name(), b.Name())
	})

	seenSlug := make(map[string]bool)
	var out []CustomThemePack
	for _, entry := range entries {
		if len(out) >= maxCustomThemeCount {
			break
		}
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".json") {
			continue
		}
		slug := sanitizeThemeSlug(strings.TrimSuffix(name, filepath.Ext(name)))
		if slug == "" || seenSlug[slug] {
			continue
		}
		relPath := filepath.Join(themesRel, name)
		info, statErr := rootHandle.Lstat(relPath)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > maxCustomThemeBytes {
			continue
		}
		f, openErr := rootHandle.Open(relPath)
		if openErr != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, maxCustomThemeBytes+1))
		_ = f.Close()
		if readErr != nil || len(raw) > maxCustomThemeBytes {
			continue
		}
		var pack CustomThemePack
		if json.Unmarshal(raw, &pack) != nil {
			continue
		}
		if strings.TrimSpace(pack.Name) == "" {
			pack.Name = slug
		}
		pack.Slug = slug
		pack.Key = "custom:" + slug
		seenSlug[slug] = true
		out = append(out, pack)
	}
	slices.SortFunc(out, func(a, b CustomThemePack) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

func sanitizeThemeSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

func parseHexUIColor(hex string, fallback ui.Color) ui.Color {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(hex), "#"))
	if len(s) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return fallback
	}
	return ui.RGB(uint8(v>>16), uint8(v>>8), uint8(v))
}

func wcagContrastRatio(front, back ui.Color) float64 {
	linear := func(channel float32) float64 {
		v := float64(channel)
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	lum := func(c ui.Color) float64 {
		return 0.2126*linear(c.Red) + 0.7152*linear(c.Green) + 0.0722*linear(c.Blue)
	}
	l1, l2 := lum(front), lum(back)
	return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
}

func ensureWCAGContrast(fg, bg, fallback ui.Color, minRatio float64) ui.Color {
	if wcagContrastRatio(fg, bg) >= minRatio {
		return fg
	}
	if wcagContrastRatio(fallback, bg) >= minRatio {
		return fallback
	}
	target := ui.RGB(18, 20, 24)
	if wcagContrastRatio(ui.RGB(245, 247, 250), bg) > wcagContrastRatio(target, bg) {
		target = ui.RGB(245, 247, 250)
	}
	for step := 1; step <= 10; step++ {
		mixed := fg.Mix(target, float32(step)*0.1)
		if wcagContrastRatio(mixed, bg) >= minRatio {
			return mixed
		}
	}
	return target
}

func customThemesDirStamp(root string) (exists bool, mtimeNano int64) {
	dotInfo, err := os.Lstat(filepath.Join(root, ".markstack"))
	if err != nil || !dotInfo.IsDir() {
		return false, 0
	}
	info, err := os.Lstat(filepath.Join(root, ".markstack", "themes"))
	if err != nil || !info.IsDir() {
		return false, 0
	}
	return true, info.ModTime().UnixNano()
}

func (state *model) workspaceCustomThemes() []CustomThemePack {
	root := strings.TrimSpace(state.session.Root)
	if root == "" {
		state.chrome.customThemesRoot = ""
		state.chrome.customThemesDirExists = false
		state.chrome.customThemesMtimeNano = 0
		state.chrome.customThemesLoaded = true
		state.chrome.customThemesCache = nil
		return nil
	}
	exists, mtime := customThemesDirStamp(root)
	if state.chrome.customThemesLoaded &&
		state.chrome.customThemesRoot == root &&
		state.chrome.customThemesDirExists == exists &&
		state.chrome.customThemesMtimeNano == mtime {
		return state.chrome.customThemesCache
	}
	var packs []CustomThemePack
	if exists {
		packs = loadWorkspaceCustomThemes(root)
	}
	state.chrome.customThemesRoot = root
	state.chrome.customThemesDirExists = exists
	state.chrome.customThemesMtimeNano = mtime
	state.chrome.customThemesLoaded = true
	state.chrome.customThemesCache = packs
	return packs
}

func findWorkspaceCustomTheme(state *model, themeKey string) (CustomThemePack, bool) {
	if state == nil || !strings.HasPrefix(themeKey, "custom:") {
		return CustomThemePack{}, false
	}
	for _, pack := range state.workspaceCustomThemes() {
		if pack.Key == themeKey {
			return pack, true
		}
	}
	return CustomThemePack{}, false
}

func applyCustomWorkbenchPaletteForPack(pack CustomThemePack, dark bool, base colors) colors {
	pal := pack.Light
	if dark && (pack.Dark.Paper != "" || pack.Dark.Ink != "") {
		pal = pack.Dark
	}
	out := base
	out.background = parseHexUIColor(pal.Paper, out.background)
	isDarkSurface := wcagContrastRatio(ui.RGB(245, 247, 250), out.background) > wcagContrastRatio(ui.RGB(20, 22, 26), out.background)
	out.ink = ensureWCAGContrast(parseHexUIColor(pal.Ink, out.ink), out.background, out.ink, 7.0)
	out.muted = ensureWCAGContrast(parseHexUIColor(pal.Muted, out.muted), out.background, out.muted, 4.5)
	out.accent = ensureWCAGContrast(parseHexUIColor(pal.Accent, out.accent), out.background, out.accent, 4.5)
	out.inkSecondary = ensureWCAGContrast(out.ink.Mix(out.muted, 0.52), out.background, out.ink, 4.6)

	if pal.Table != "" {
		out.sidebar = parseHexUIColor(pal.Table, out.sidebar)
	} else if isDarkSurface {
		out.sidebar = out.background.Mix(ui.RGB(0, 0, 0), 0.22)
	} else {
		out.sidebar = out.background.Mix(out.ink, 0.045)
	}
	out.bar = out.background.Mix(out.sidebar, 0.62)
	if isDarkSurface {
		out.elevated = out.background.Mix(ui.RGB(255, 255, 255), 0.055)
		out.well = out.sidebar.Mix(ui.RGB(0, 0, 0), 0.20)
		out.hover = out.ink.WithAlpha(0.07)
		out.pressed = out.ink.WithAlpha(0.115)
		out.selected = out.accent.WithAlpha(0.20)
		out.border = out.ink.WithAlpha(0.09)
		out.borderControl = out.ink.WithAlpha(0.155)
	} else {
		out.elevated = out.background.Mix(ui.RGB(255, 255, 255), 0.65)
		out.well = out.sidebar.Mix(out.ink, 0.055)
		out.hover = out.ink.WithAlpha(0.048)
		out.pressed = out.ink.WithAlpha(0.085)
		out.selected = out.accent.WithAlpha(0.13)
		out.border = out.ink.WithAlpha(0.085)
		out.borderControl = out.ink.WithAlpha(0.145)
	}
	if pal.Border != "" {
		out.border = parseHexUIColor(pal.Border, out.border)
		out.borderControl = out.border.Mix(out.ink, 0.18)
	}
	out.accentFill = out.accent
	if wcagContrastRatio(ui.RGB(255, 255, 255), out.accentFill) >= 4.5 {
		out.accentInk = ui.RGB(255, 255, 255)
	} else {
		out.accentInk = ui.RGB(18, 20, 24)
	}
	out.accentHover = out.accentFill.Mix(out.ink, 0.12)
	out.switchOn = out.accentFill
	return out
}

func applyCustomWorkbenchPalette(state *model, themeKey string, dark bool, base colors) (colors, bool) {
	pack, ok := findWorkspaceCustomTheme(state, themeKey)
	if !ok {
		return base, false
	}
	return applyCustomWorkbenchPaletteForPack(pack, dark, base), true
}

func applyCustomThemeAppearance(state *model, themeKey string, dark bool, base markdownAppearance) (markdownAppearance, bool) {
	pack, ok := findWorkspaceCustomTheme(state, themeKey)
	if !ok {
		return base, false
	}
	pal := pack.Light
	if dark && (pack.Dark.Paper != "" || pack.Dark.Ink != "") {
		pal = pack.Dark
	}
	out := base
	out.curated = true
	out.palette = applyCustomWorkbenchPaletteForPack(pack, dark, out.palette)
	if pal.Border != "" {
		out.palette.border = parseHexUIColor(pal.Border, out.palette.border)
	}
	if pal.Table != "" {
		out.palette.sidebar = parseHexUIColor(pal.Table, out.palette.sidebar)
	}
	out.link = out.palette.accent
	out.headingRule = out.palette.border
	out.quoteFill = parseHexUIColor(pal.Quote, out.quoteFill)
	out.quoteBar = parseHexUIColor(pal.QuoteBar, out.palette.accent)
	out.tableHeader = parseHexUIColor(pal.Table, out.palette.sidebar)
	out.tableStripe = parseHexUIColor(pal.Stripe, out.palette.bar)
	out.tableBorder = out.palette.border
	out.codeFill = parseHexUIColor(pal.Code, out.codeFill)
	out.codeBorder = out.palette.border
	out.inlineCodeBackground = out.codeFill
	// Guarantee WCAG >= 4.5:1 text contrast on custom block surfaces
	out.palette.muted = ensureWCAGContrast(out.palette.muted, out.quoteFill, out.palette.inkSecondary, 4.5)
	out.link = ensureWCAGContrast(out.link, out.palette.background, out.palette.ink, 4.5)
	return out, true
}
