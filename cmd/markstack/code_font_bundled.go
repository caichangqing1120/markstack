//go:build darwin || windows || linux

package main

import (
	"log"
	"runtime"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"

	"markstack/assets"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/session"
)

func platformCodeFace(base string) gfx.MonoFace {
	return gfx.MonoStack(gfx.MonoFamily(base), codeFallbacks...)
}

// Register both families for this process before resolving saved preferences.
// Each family's first file is regular. A missing style must not disable the
// other family or promote a bold face to the default.
func registerBundledFonts() func() {
	// Pango's default font map belongs to the calling OS thread. Keep the
	// engine, registration and event loop on that thread through shutdown.
	if runtime.GOOS == "linux" {
		runtime.LockOSThread()
	}
	previous := markdownCodeFace
	releases := registerFontFamily(session.BundledCodeFamily, assets.BundledCodeFonts())
	if len(releases) > 0 {
		markdownCodeFace = platformCodeFace(session.BundledCodeFamily)
	} else if family := firstInstalledFamily(vivaapp.FontFamilies(), installedCodeFamilies...); family != "" {
		markdownCodeFace = platformCodeFace(family)
	}
	releases = append(releases, registerFontFamily(session.OpenSansFamily, assets.BundledOpenSansFonts())...)
	return func() {
		markdownCodeFace = previous
		for _, release := range slices.Backward(releases) {
			release()
		}
		if runtime.GOOS == "linux" {
			runtime.UnlockOSThread()
		}
	}
}

func registerFontFamily(name string, files [][]byte) []func() {
	var releases []func()
	for i, data := range files {
		family, release, err := vivaapp.RegisterFont(data)
		if err != nil {
			log.Printf("register %s: %v", name, err)
		} else if !strings.EqualFold(family, name) {
			release()
			log.Printf("expected %s, got %s", name, family)
		} else {
			releases = append(releases, release)
			continue
		}
		if i == 0 {
			break
		}
	}
	return releases
}

func firstInstalledFamily(installed []string, candidates ...string) string {
	for _, want := range candidates {
		if index := slices.IndexFunc(installed, func(name string) bool { return strings.EqualFold(name, want) }); index >= 0 {
			return installed[index]
		}
	}
	return ""
}
