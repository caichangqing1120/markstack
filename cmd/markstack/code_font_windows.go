//go:build windows

package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
)

// Windows' "Courier" is a bitmap font DirectWrite cannot open, so the code cell
// was measured in a proportional stand-in and every character took the width
// of an "M".

var cjkFallbacks = []string{
	"PingFang SC", "HarmonyOS Sans SC", "MiSans", "Source Han Sans SC",
	"Noto Sans CJK SC", "Microsoft YaHei", "Microsoft YaHei UI",
}
var codeFallbacks = append(cjkFallbacks, "Consolas")

// installedCodeFamilies are tried, in order, when the bundled font cannot be
// registered.
var installedCodeFamilies = []string{session.BundledCodeFamily, "Cascadia Mono", "Cascadia Code"}

// defaultCodeFace is the face before the bundled font is registered, and the
// face kept if nothing better is found: Consolas ships with every Windows.
func defaultCodeFace() gfx.MonoFace {
	return platformCodeFace("Consolas")
}
