package main

import (
	"os"
	"runtime"
	"unsafe"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/i18n"
	"markstack/internal/session"
)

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

func (state *model) syncNativeBodyFont() {
	if state.aux.fontFamilies == nil && (session.NormalizeBodyFont(state.preferences.BodyFont) != "" || state.preferences.UIFontFamily != "" || state.preferences.BodyFontFamily != "" || state.preferences.CodeFontFamily != "") {
		state.aux.fontFamilies = append([]string{}, enumerateFontFamilies()...)
	}
	if os.Getenv("VIVA_HEADLESS") == "1" {
		return
	}
	family := state.fontFamily(session.FontUI)
	language := state.chrome.locale.Resolve(i18n.Locale(state.preferences.Language))
	vivaapp.SetTextLanguage(string(language))
	if family != state.aux.appliedBodyFont {
		state.aux.appliedBodyFont = family
		vivaapp.SetInterfaceFontFamily(family)
	}
	if family != "" && language == i18n.ZhCN {
		vivaapp.SetInterfaceFontFallbacks(cjkFallbacks...)
	} else {
		vivaapp.SetInterfaceFontFallbacks()
	}
}

func (state *model) fontFamily(slot session.FontSlot) string {
	picker := &state.settings.fontPicker
	if state.settingsOpen && picker.open && picker.preview && picker.slot == slot {
		return picker.family
	}
	return state.preferences.FontFamily(slot)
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
	family := state.fontFamily(session.FontBody)
	if family != "" && session.FontAvailable(state.aux.fontFamilies, family) {
		face := gfx.FontFamily(family)
		if state.chrome.locale.Resolve(i18n.Locale(state.preferences.Language)) == i18n.ZhCN {
			return gfx.FontStack(face, cjkFallbacks...)
		}
		return face
	}
	family = session.ResolveBodyFontFamily(state.preferences.BodyFont, state.aux.fontFamilies)
	if family == "" {
		family = defaultBodyFontFamily()
	}
	return gfx.FontFamily(family)
}

func (state *model) codeFace() gfx.MonoFace {
	if family := state.fontFamily(session.FontCode); family != "" && session.FontAvailable(state.aux.fontFamilies, family) {
		return platformCodeFace(family)
	}
	return markdownCodeFace
}

func (state *model) markdownStyle(size, lineHeight float32) components.MarkdownStyle {
	return components.MarkdownStyle{
		Size: size, LineHeight: lineHeight, Face: state.bodyFace(),
		MonoFace: state.codeFace(), CodeSize: float32(state.preferences.CodeSize),
		TabWidth: state.preferences.TabWidth(), Highlight: markdownCodeRuns,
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
	return fontLayoutIdentity{state.bodyFace(), state.codeFace(), float32(state.preferences.CodeSize), state.preferences.TabWidth(), canvas.FontGeneration()}
}

func (state *model) setFontFamily(slot session.FontSlot, family string) error {
	next := state.preferences
	if !next.SetFontFamily(slot, family) {
		return nil
	}
	return state.applyPreferences(next)
}
