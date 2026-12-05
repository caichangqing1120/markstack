package main

import (
	"encoding/json"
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

func loadWorkspaceCustomThemes(root string) []CustomThemePack {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	dir := filepath.Join(root, ".markstack", "themes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []CustomThemePack
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		slug := sanitizeThemeSlug(strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name())))
		if slug == "" {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		info, statErr := os.Stat(full)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 128<<10 {
			continue
		}
		raw, readErr := os.ReadFile(full)
		if readErr != nil {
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

func (state *model) workspaceCustomThemes() []CustomThemePack {
	return loadWorkspaceCustomThemes(state.session.Root)
}

func (state *model) applyCustomThemeAppearance(themeKey string, dark bool, base markdownAppearance) (markdownAppearance, bool) {
	if !strings.HasPrefix(themeKey, "custom:") {
		return base, false
	}
	for _, pack := range state.workspaceCustomThemes() {
		if pack.Key != themeKey {
			continue
		}
		pal := pack.Light
		if dark && (pack.Dark.Paper != "" || pack.Dark.Ink != "") {
			pal = pack.Dark
		}
		out := base
		out.curated = true
		out.palette.background = parseHexUIColor(pal.Paper, out.palette.background)
		out.palette.ink = parseHexUIColor(pal.Ink, out.palette.ink)
		out.palette.muted = parseHexUIColor(pal.Muted, out.palette.muted)
		out.palette.accent = parseHexUIColor(pal.Accent, out.palette.accent)
		out.palette.border = parseHexUIColor(pal.Border, out.palette.border)
		out.palette.sidebar = parseHexUIColor(pal.Table, out.palette.sidebar)
		out.link = out.palette.accent
		out.headingRule = out.palette.border
		out.quoteFill = parseHexUIColor(pal.Quote, out.quoteFill)
		out.quoteBar = parseHexUIColor(pal.QuoteBar, out.palette.accent)
		out.tableHeader = parseHexUIColor(pal.Table, out.tableHeader)
		out.tableStripe = parseHexUIColor(pal.Stripe, out.tableStripe)
		out.tableBorder = out.palette.border
		out.codeFill = parseHexUIColor(pal.Code, out.codeFill)
		out.codeBorder = out.palette.border
		out.inlineCodeBackground = out.codeFill
		return out, true
	}
	return base, false
}
