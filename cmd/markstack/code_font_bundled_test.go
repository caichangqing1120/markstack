//go:build windows || linux

package main

import (
	"runtime"
	"testing"

	"markstack/assets"

	"github.com/vivaui/viva/gfx"
)

func TestBundledCodeFaceUsesJetBrainsMono(t *testing.T) {
	if family := gfx.MonoFamilyName(codeFace(bundledCodeFamily)); family != bundledCodeFamily {
		t.Fatalf("bundled code family = %q, want %q", family, bundledCodeFamily)
	}
	if fonts := assets.BundledCodeFonts(); len(fonts) != 2 || len(fonts[0]) == 0 || len(fonts[1]) == 0 {
		t.Fatalf("bundled code fonts missing: %d files", len(fonts))
	}
	if runtime.GOOS == "windows" {
		if family := gfx.MonoFamilyName(defaultCodeFace()); family != "Consolas" {
			t.Fatalf("Windows pre-registration code family = %q, want Consolas", family)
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
