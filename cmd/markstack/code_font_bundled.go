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
// once, before the first window. The regular face sets the cell width, so a
// bold face alone cannot replace the installed fallback.
func registerBundledCodeFonts() func() {
	previous := markdownCodeFace
	var releases []func()
	for _, data := range assets.BundledCodeFonts() {
		family, release, err := app.RegisterFont(data)
		if err != nil {
			log.Printf("bundled code font: %v", err)
			break
		}
		if !strings.EqualFold(family, bundledCodeFamily) {
			release()
			break
		}
		releases = append(releases, release)
	}
	if len(releases) > 0 {
		markdownCodeFace = codeFace(bundledCodeFamily)
	} else if family := firstInstalledFamily(app.FontFamilies(), installedCodeFamilies...); family != "" {
		markdownCodeFace = codeFace(family)
	}
	return func() {
		markdownCodeFace = previous
		for _, release := range slices.Backward(releases) {
			release()
		}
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
