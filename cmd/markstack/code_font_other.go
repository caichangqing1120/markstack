//go:build !darwin && !windows && !linux

package main

import "github.com/vivaui/viva/gfx"

var cjkFallbacks []string

func platformCodeFace(base string) gfx.MonoFace { return gfx.MonoFamily(base) }

func defaultCodeFace() gfx.MonoFace {
	return gfx.MonoStack(gfx.MonoFamily("Courier"), "Courier New", "Liberation Mono")
}

func registerBundledFonts() func() { return func() {} }
