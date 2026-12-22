//go:build linux

package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
)

// Linux resolves "Courier" through fontconfig. Without Liberation Mono or
// Nimbus Mono installed it can land on a proportional face, which spreads the
// code cell the same way Windows did.

var cjkFallbacks = []string{"Noto Sans CJK SC", "Source Han Sans SC", "WenQuanYi Micro Hei"}

var codeFallbacks = []string{
	"Noto Sans Mono CJK SC",
	"Noto Sans CJK SC",
	"Source Han Sans SC",
	"WenQuanYi Micro Hei Mono",
	"WenQuanYi Micro Hei",
	"DejaVu Sans Mono",
}

// installedCodeFamilies are tried, in order, when the bundled font cannot be
// registered (no fontconfig/Pango at run time).
var installedCodeFamilies = []string{session.BundledCodeFamily, "Fira Code", "Noto Sans Mono", "DejaVu Sans Mono", "Liberation Mono", "Ubuntu Mono"}

// defaultCodeFace is the face before the bundled font is registered, and the
// face kept if nothing better is found. It is the previous Linux default, so
// headless tests and machines without a usable font registry see no change.
func defaultCodeFace() gfx.MonoFace {
	return gfx.MonoStack(gfx.MonoFamily("Courier"), "Courier New", "Liberation Mono")
}
