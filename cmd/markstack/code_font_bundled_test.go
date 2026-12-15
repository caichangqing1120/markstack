//go:build windows || linux

package main

import (
	"runtime"
	"testing"

	"markstack/assets"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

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
	t.Cleanup(registerBundledCodeFonts())
	if family := gfx.MonoFamilyName(markdownCodeFace); family != bundledCodeFamily {
		t.Fatalf("registered code family = %q, want %q", family, bundledCodeFamily)
	}
	// Measure the actual glyphs without the editor's fixed grid, which would
	// otherwise hide a proportional substitute behind identical cell widths.
	const size = 20
	cell := engine.(gfx.MonoCellEngine).MonoCell(size, markdownCodeFace)
	if !typographyNear(cell.Advance, 12) { // JetBrains Mono advances 600 units per 1000 em.
		t.Fatalf("code cell advance = %v at size %d", cell.Advance, size)
	}
	for _, weight := range []float32{gfx.WeightRegular, gfx.WeightBold} {
		style := gfx.TextStyle{Face: gfx.FontFamily(bundledCodeFamily), Size: size, Weight: weight}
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
