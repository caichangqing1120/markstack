package main

import (
	"os"
	"runtime"
	"strings"
	"unsafe"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/vivaapp"
)

const (
	bundledCodeFamily = "JetBrains Mono"
	openSansFamily    = "Open Sans"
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
	bundledCodeFamily,
	"SF Mono",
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
	if state.aux.fontFamilies == nil && (normalizeBodyFont(state.preferences.BodyFont) != "" || state.preferences.UIFontFamily != "" || state.preferences.BodyFontFamily != "" || state.preferences.CodeFontFamily != "") {
		state.aux.fontFamilies = append([]string{}, enumerateFontFamilies()...)
	}
	family := state.fontFamily(fontUI)
	if family == state.aux.appliedBodyFont {
		return
	}
	state.aux.appliedBodyFont = family
	if os.Getenv("VIVA_HEADLESS") == "1" {
		return
	}
	vivaapp.SetInterfaceFontFamily(family)
}

type fontSlot uint8

const (
	fontUI fontSlot = iota
	fontBody
	fontCode
)

func (state *model) fontFamily(slot fontSlot) string {
	picker := &state.settings.fontPicker
	if state.settingsOpen && picker.open && picker.preview && picker.slot == slot {
		return picker.family
	}
	switch slot {
	case fontBody:
		return state.preferences.BodyFontFamily
	case fontCode:
		return state.preferences.CodeFontFamily
	default:
		return state.preferences.UIFontFamily
	}
}

func (state *model) setFontFamily(slot fontSlot, family string) error {
	next := state.preferences
	family = strings.TrimSpace(family)
	current := next.UIFontFamily
	switch slot {
	case fontBody:
		current = next.BodyFontFamily
		next.BodyFontFamily = family
	case fontCode:
		current = next.CodeFontFamily
		next.CodeFontFamily = family
	default:
		next.UIFontFamily = family
	}
	if strings.EqualFold(current, family) {
		return nil
	}
	return state.applyPreferences(next)
}

// An explicit platform body face keeps a custom interface font from changing
// prose that still uses the default preset. Per-run faces never switch the
// process's font while a document is being measured or painted.
func defaultBodyFontFamily() string {
	switch runtime.GOOS {
	case "darwin":
		return ".AppleSystemUIFont"
	case "windows":
		return "Segoe UI"
	default:
		return "sans"
	}
}

func (state *model) bodyFace() gfx.FontFace {
	family := state.fontFamily(fontBody)
	if family != "" && !state.fontAvailable(family) {
		family = ""
	}
	if family == "" {
		family = resolveBodyFontFamily(state.preferences.BodyFont, state.aux.fontFamilies)
	}
	if family == "" {
		family = defaultBodyFontFamily()
	}
	if strings.EqualFold(family, openSansFamily) {
		return gfx.FontStack(gfx.FontFamily(openSansFamily), cjkFallbacks...)
	}
	return gfx.FontFamily(family)
}

func (state *model) codeFace() gfx.MonoFace {
	if family := state.fontFamily(fontCode); family != "" && state.fontAvailable(family) {
		return platformCodeFace(family)
	}
	return markdownCodeFace
}

func (state *model) fontAvailable(family string) bool {
	if state.aux.fontFamilies == nil {
		return true // A not-yet-started model has no system enumeration snapshot.
	}
	for _, installed := range state.aux.fontFamilies {
		if strings.EqualFold(family, installed) {
			return true
		}
	}
	return false
}

func (state *model) codeSize() float32 {
	if state.preferences.CodeSize != 0 {
		return float32(state.preferences.CodeSize)
	}
	return state.readingSize() - 1
}

func (state *model) markdownStyle(size, lineHeight float32) components.MarkdownStyle {
	return components.MarkdownStyle{
		Size: size, LineHeight: lineHeight, Face: state.bodyFace(),
		MonoFace: state.codeFace(), CodeSize: float32(state.preferences.CodeSize),
		TabWidth: state.codeTabSize(), Highlight: markdownCodeRuns,
	}
}

type fontLayoutIdentity struct {
	body       gfx.FontFace
	code       gfx.MonoFace
	codeSize   float32
	tabWidth   int
	generation uint32
}

func (state *model) fontLayoutIdentity(canvas *gfx.Canvas) fontLayoutIdentity {
	return fontLayoutIdentity{state.bodyFace(), state.codeFace(), float32(state.preferences.CodeSize), state.codeTabSize(), canvas.FontGeneration()}
}
