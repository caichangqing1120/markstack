package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"

	"markstack/internal/themepack"
)

var themeDirectoryID = controlTree.ID(page, "theme-directory")

// CustomThemePalette defines light or dark hex colors inside .markstack/themes/<slug>.json.
type CustomThemePalette = themepack.Palette

// CustomThemePack represents a user-defined theme pack in .markstack/themes/<slug>.json.
type CustomThemePack = themepack.Pack

func loadWorkspaceCustomThemes(root string) []CustomThemePack {
	return themepack.LoadWorkspace(root)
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

func (state *model) workspaceCustomThemes() []CustomThemePack {
	globalRoot := ""
	if state.settingsStore != nil {
		globalRoot, _ = state.settingsStore.Directory()
	}
	prev := themepack.CacheState{
		RootKey:   state.chrome.customThemesRoot,
		DirExists: state.chrome.customThemesDirExists,
		Stamp:     state.chrome.customThemesMtimeNano,
		Loaded:    state.chrome.customThemesLoaded,
		Packs:     state.chrome.customThemesCache,
	}
	next, packs := themepack.Resolve(prev, state.session.Root, globalRoot)
	state.chrome.customThemesRoot = next.RootKey
	state.chrome.customThemesDirExists = next.DirExists
	state.chrome.customThemesMtimeNano = next.Stamp
	state.chrome.customThemesLoaded = next.Loaded
	state.chrome.customThemesCache = next.Packs
	return packs
}

func (state *model) openThemeDirectory() {
	if state.settingsStore == nil {
		state.settings.feedback = state.local("请先保存设置后打开主题目录", "Save settings before opening the theme directory")
		return
	}
	directory, err := state.settingsStore.Directory()
	if err == nil {
		var themesDir string
		themesDir, err = themepack.EnsureUserThemeDir(directory)
		if err == nil {
			err = app.RevealPath(themesDir)
		}
	}
	state.settings.feedback = ""
	if err != nil {
		state.settings.feedback = state.local("无法打开主题目录：", "Couldn't open theme directory: ") + err.Error()
	}
}

func findWorkspaceCustomTheme(state *model, themeKey string) (CustomThemePack, bool) {
	if state == nil || !strings.HasPrefix(themeKey, "custom:") {
		return CustomThemePack{}, false
	}
	return themepack.Find(state.workspaceCustomThemes(), themeKey)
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

func applyCustomThemeAppearanceForPack(pack CustomThemePack, dark bool, base markdownAppearance) markdownAppearance {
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
	return applyCustomThemeAppearanceForPack(pack, dark, base), true
}
