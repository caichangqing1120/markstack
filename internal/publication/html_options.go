package publication

import (
	"markstack/internal/exporthtml"
	"markstack/internal/session"
)

func HTMLOptions(prefs *session.Preferences, theme *exporthtml.ThemeSnapshot) exporthtml.Options {
	options := exporthtml.Options{
		BodyFont: prefs.BodyFont, CJKVisualSpacing: prefs.CJKVisualSpacing,
		PunctCompression: prefs.EffectivePunctCompression(), Theme: theme,
	}
	if prefs.HTMLExportFollowFonts {
		options.BodyFontFamily, options.CodeFontFamily = prefs.BodyFontFamily, prefs.CodeFontFamily
	}
	return options
}
