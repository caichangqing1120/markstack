package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

var themeDirectoryID = controlTree.ID(page, "theme-directory")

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
	if info, err := os.Lstat(filepath.Join(root, ".markstack")); err != nil || !info.IsDir() {
		return nil
	}
	return loadCustomThemeDirectory(root, filepath.Join(".markstack", "themes"))
}

func loadCustomThemeDirectory(root, themesRel string) []CustomThemePack {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		return nil
	}
	defer rootHandle.Close()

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
	if root == "" {
		return false, 0
	}
	dotInfo, err := os.Lstat(filepath.Join(root, ".markstack"))
	if err != nil || !dotInfo.IsDir() {
		return false, 0
	}
	return customThemeDirectoryStamp(filepath.Join(root, ".markstack", "themes"))
}

func customThemeDirectoryStamp(directory string) (exists bool, stamp int64) {
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() {
		return false, 0
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return true, info.ModTime().UnixNano()
	}
	hash := fnv.New64a()
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		if file, err := entry.Info(); err == nil {
			fmt.Fprintf(hash, "%s\x00%d\x00%d\x00%d\n", entry.Name(), file.Size(), file.ModTime().UnixNano(), file.Mode())
		}
	}
	return true, int64(hash.Sum64())
}

func (state *model) workspaceCustomThemes() []CustomThemePack {
	root := strings.TrimSpace(state.session.Root)
	globalRoot := ""
	if state.settingsStore != nil {
		globalRoot, _ = state.settingsStore.Directory()
	}
	exists, mtime := customThemesDirStamp(root)
	globalExists, globalStamp := false, int64(0)
	if globalRoot != "" {
		globalExists, globalStamp = customThemeDirectoryStamp(filepath.Join(globalRoot, "themes"))
	}
	stamp := int64(uint64(mtime) ^ (uint64(globalStamp)<<1 | uint64(globalStamp)>>63))
	key := root + "\x00" + globalRoot
	if state.chrome.customThemesLoaded &&
		state.chrome.customThemesRoot == key &&
		state.chrome.customThemesDirExists == (exists || globalExists) &&
		state.chrome.customThemesMtimeNano == stamp {
		return state.chrome.customThemesCache
	}
	bySlug := make(map[string]CustomThemePack)
	if globalExists {
		for _, pack := range loadCustomThemeDirectory(globalRoot, "themes") {
			bySlug[pack.Slug] = pack
		}
	}
	if exists {
		for _, pack := range loadWorkspaceCustomThemes(root) {
			bySlug[pack.Slug] = pack
		}
	}
	packs := make([]CustomThemePack, 0, len(bySlug))
	for _, pack := range bySlug {
		packs = append(packs, pack)
	}
	slices.SortFunc(packs, func(first, second CustomThemePack) int {
		if order := strings.Compare(strings.ToLower(first.Name), strings.ToLower(second.Name)); order != 0 {
			return order
		}
		return strings.Compare(first.Slug, second.Slug)
	})
	state.chrome.customThemesRoot = key
	state.chrome.customThemesDirExists = exists || globalExists
	state.chrome.customThemesMtimeNano = stamp
	state.chrome.customThemesLoaded = true
	state.chrome.customThemesCache = packs
	return packs
}

func (state *model) openThemeDirectory() {
	if state.settingsStore == nil {
		state.settings.feedback = state.local("请先保存设置后打开主题目录", "Save settings before opening the theme directory")
		return
	}
	directory, err := state.settingsStore.Directory()
	if err == nil {
		root, openErr := os.OpenRoot(directory)
		if openErr != nil {
			err = openErr
		} else {
			err = root.Mkdir("themes", 0700)
			if os.IsExist(err) {
				info, statErr := root.Lstat("themes")
				err = statErr
				if err == nil && !info.IsDir() {
					err = fmt.Errorf("theme path is not a directory")
				}
			}
			_ = root.Close()
		}
		if err == nil {
			err = app.RevealPath(filepath.Join(directory, "themes"))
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
