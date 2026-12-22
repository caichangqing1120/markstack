package main

import (
	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
)

var cjkFallbacks = []string{"PingFang SC", "Hiragino Sans GB", "Source Han Sans SC", "Noto Sans CJK SC"}
var codeFallbacks = append(cjkFallbacks, "Menlo")
var installedCodeFamilies = []string{session.BundledCodeFamily, "SF Mono", "Menlo", "Monaco"}

func defaultCodeFace() gfx.MonoFace {
	return platformCodeFace("Menlo")
}
