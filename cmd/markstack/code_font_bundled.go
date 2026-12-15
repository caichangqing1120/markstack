//go:build windows || linux

package main

import (
	"log"
	"slices"
	"strings"

	"markstack/assets"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// bundledCodeFamily is the family the files in assets/fonts name.
const bundledCodeFamily = "JetBrains Mono"

func codeFace(base string) gfx.MonoFace {
	return gfx.MonoStack(gfx.MonoFamily(base), codeFallbacks...)
}

// registerBundledCodeFonts registers JetBrains Mono for this process only (it
// is not installed system-wide) and makes it the default code face. It runs
// once, before the first window. When registration fails it picks the first
// installed family of installedCodeFamilies, else keeps defaultCodeFace.
func registerBundledCodeFonts() {
	registered := false
	for _, data := range assets.BundledCodeFonts() {
		family, _, err := app.RegisterFont(data)
		if err != nil {
			log.Printf("bundled code font: %v", err)
			continue
		}
		registered = registered || strings.EqualFold(family, bundledCodeFamily)
	}
	if registered {
		markdownCodeFace = codeFace(bundledCodeFamily)
		return
	}
	if family := firstInstalledFamily(app.FontFamilies(), installedCodeFamilies...); family != "" {
		markdownCodeFace = codeFace(family)
	}
}

func firstInstalledFamily(installed []string, candidates ...string) string {
	for _, want := range candidates {
		if index := slices.IndexFunc(installed, func(name string) bool { return strings.EqualFold(name, want) }); index >= 0 {
			return installed[index]
		}
	}
	return ""
}
