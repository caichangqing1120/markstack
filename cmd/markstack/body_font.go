package main

import (
	"os"
	"strings"
	"unsafe"

	"github.com/vivaui/viva/app"
)

var editorialSerifFamilies = []string{
	"Songti SC",
	"STSong",
	"Source Han Serif SC",
	"Source Han Serif CN",
	"Noto Serif CJK SC",
	"Noto Serif SC",
	"SimSun",
	"NSimSun",
	"Charter",
	"Georgia",
	"Iowan Old Style",
	"Times New Roman",
	"Liberation Serif",
	"DejaVu Serif",
}

var editorialMonoFamilies = []string{
	"SF Mono",
	"JetBrains Mono",
	"Menlo",
	"Cascadia Mono",
	"Consolas",
	"Monaco",
	"Liberation Mono",
	"DejaVu Sans Mono",
	"Courier New",
}

// bytesEqualString compares a byte slice and string without allocating on the heap.
func bytesEqualString(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	if len(b) == 0 {
		return true
	}
	return unsafe.String(unsafe.SliceData(b), len(b)) == s
}

func normalizeBodyFont(value string) string {
	switch value {
	case "serif", "mono":
		return value
	default:
		return ""
	}
}

func resolveBodyFontFamily(bodyFont string, installed []string) string {
	norm := normalizeBodyFont(bodyFont)
	if norm == "" {
		return ""
	}
	byLower := make(map[string]string, len(installed))
	for _, fam := range installed {
		trimmed := strings.TrimSpace(fam)
		if trimmed != "" {
			key := strings.ToLower(trimmed)
			if _, exists := byLower[key]; !exists {
				byLower[key] = trimmed
			}
		}
	}
	var candidates []string
	var fallback string
	if norm == "serif" {
		candidates = editorialSerifFamilies
		fallback = "Georgia"
	} else {
		candidates = editorialMonoFamilies
		fallback = "Courier New"
	}
	for _, want := range candidates {
		if match, ok := byLower[strings.ToLower(want)]; ok {
			return match
		}
	}
	return fallback
}

func (state *model) syncNativeBodyFont() {
	norm := normalizeBodyFont(state.preferences.BodyFont)
	if norm == state.aux.appliedBodyFont {
		return
	}
	state.aux.appliedBodyFont = norm
	if os.Getenv("VIVA_HEADLESS") == "1" {
		return
	}
	family := resolveBodyFontFamily(norm, app.FontFamilies())
	app.SetInterfaceFontFamily(family)
}
