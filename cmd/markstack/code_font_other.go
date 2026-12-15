//go:build !windows && !linux

package main

import "github.com/vivaui/viva/gfx"

// macOS ships a TrueType Courier, so code keeps it.
func defaultCodeFace() gfx.MonoFace {
	return gfx.MonoStack(gfx.MonoFamily("Courier"), "Courier New", "Liberation Mono")
}

// registerBundledCodeFonts is a no-op where no code font is bundled.
func registerBundledCodeFonts() func() { return func() {} }
