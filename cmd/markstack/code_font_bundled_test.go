//go:build darwin || windows || linux

package main

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/assets"
	"markstack/internal/session"
)

// Match the desktop lifecycle. A previous driver's Pango context may outlive
// its test, so install the fonts once before any driver creates that context.
func TestMain(m *testing.M) {
	release := registerBundledFonts()
	defer release()
	m.Run()
}

func TestBundledCodeFaceUsesJetBrainsMono(t *testing.T) {
	if fonts := assets.BundledCodeFonts(); len(fonts) != 2 || len(fonts[0]) == 0 || len(fonts[1]) == 0 {
		t.Fatalf("bundled code fonts missing: %d files", len(fonts))
	}
	if runtime.GOOS == "windows" {
		if family := gfx.MonoFamilyName(defaultCodeFace()); family != "Consolas" {
			t.Fatalf("Windows pre-registration code family = %q, want Consolas", family)
		}
	}
	engine := app.PlatformTextEngine()
	if engine == nil && runtime.GOOS == "linux" {
		t.Skip("Pango text engine unavailable")
	}
	if engine == nil {
		t.Fatal("missing native text engine")
	}
	if family := gfx.MonoFamilyName(markdownCodeFace); family != session.BundledCodeFamily {
		t.Fatalf("registered code family = %q, want %q", family, session.BundledCodeFamily)
	}
	state := newModel()
	if !strings.Contains(defaultFontLabel(state.effectiveLocale(), session.FontCode), session.BundledCodeFamily) || state.codeFace() != markdownCodeFace {
		t.Fatal("default code font and settings disagree")
	}
	state.aux.fontFamilies = enumerateFontFamilies()
	if !session.FontAvailable(state.aux.fontFamilies, session.OpenSansFamily) || !session.FontAvailable(state.aux.fontFamilies, session.BundledCodeFamily) {
		t.Fatal("bundled families are missing from the native font list")
	}
	state.preferences.BodyFontFamily = session.OpenSansFamily
	if face := state.bodyFace(); gfx.FontFamilyName(face) != session.OpenSansFamily || !slices.Equal(gfx.FontFallbacks(face), cjkFallbacks) {
		t.Fatalf("Open Sans body font or CJK fallback missing: %v", face)
	}
	if !slices.Equal(gfx.MonoFallbacks(state.codeFace()), codeFallbacks) {
		t.Fatal("default code font lost its CJK fallback")
	}
	state.preferences.CodeFontFamily = session.BundledCodeFamily
	if state.codeFace() != markdownCodeFace {
		t.Fatal("explicit JetBrains Mono differs from the default code font")
	}
	// Measure the actual glyphs without the editor's fixed grid, which would
	// otherwise hide a proportional substitute behind identical cell widths.
	const size = 20
	cell := engine.(gfx.MonoCellEngine).MonoCell(size, markdownCodeFace)
	if !typographyNear(cell.Advance, 12) { // JetBrains Mono advances 600 units per 1000 em.
		t.Fatalf("code cell advance = %v at size %d", cell.Advance, size)
	}
	for _, weight := range []float32{gfx.WeightRegular, gfx.WeightBold} {
		style := gfx.TextStyle{Face: gfx.FontFamily(session.BundledCodeFamily), Size: size, Weight: weight}
		for _, value := range []string{"iiii", "WWWW"} {
			width := engine.(gfx.FaceTextEngine).WidthFace(value, style)
			if !typographyNear(width, 4*cell.Advance) {
				t.Errorf("%q weight %v width = %v, want %v", value, weight, width, 4*cell.Advance)
			}
		}
	}
}

func TestFirstInstalledFamilyMatchesCaseInsensitively(t *testing.T) {
	if got := firstInstalledFamily([]string{"Arial", "cascadia code"}, "Cascadia Mono", "Cascadia Code"); got != "cascadia code" {
		t.Fatalf("firstInstalledFamily = %q", got)
	}
	if got := firstInstalledFamily([]string{"Arial"}, "Cascadia Mono"); got != "" {
		t.Fatalf("firstInstalledFamily = %q, want empty", got)
	}
}
