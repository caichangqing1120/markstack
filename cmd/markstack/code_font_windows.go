//go:build windows

package main

import "github.com/vivaui/viva/gfx"

// Windows' "Courier" is a bitmap font DirectWrite cannot open, so the code cell
// was measured in a proportional stand-in and every character took the width
// of an "M".

// codeFallbacks draw the characters the base face lacks (CJK above all) on the
// base face's grid.
var codeFallbacks = []string{"Consolas", "Microsoft YaHei UI", "Microsoft YaHei"}

// installedCodeFamilies are tried, in order, when the bundled font cannot be
// registered.
var installedCodeFamilies = []string{"Cascadia Mono", "Cascadia Code"}

// defaultCodeFace is the face before the bundled font is registered, and the
// face kept if nothing better is found: Consolas ships with every Windows.
func defaultCodeFace() gfx.MonoFace {
	return codeFace("Consolas")
}
