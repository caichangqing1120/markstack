package main

import (
	"github.com/vivaui/viva/ui"

	"markstack/internal/exporthtml"
)

func exportThemeSnapshot(state *model) *exporthtml.ThemeSnapshot {
	if state.preferences.ExportTheme != "reading" {
		return nil
	}
	_, palette := state.look()
	appearance := state.markdownAppearance(palette)
	palette = appearance.palette
	column := state.previewRect
	if column.Width <= 0 {
		column = ui.Rect{Width: 900}
	}
	_, width := state.markdownColumn(column)
	size := float32(state.preferences.ReadingSize)
	return &exporthtml.ThemeSnapshot{
		Paper: colorToHex24(palette.background), Text: colorToHex24(palette.ink),
		Muted: colorToHex24(palette.muted), Accent: colorToHex24(appearance.link),
		Code: colorToHex24(appearance.codeFill), Rule: colorToHex24(appearance.tableBorder),
		Quote: colorToHex24(appearance.quoteFill), QuoteBar: colorToHex24(appearance.quoteBar),
		TableHead: colorToHex24(appearance.tableHeader), BodySize: float64(size),
		LineHeight: float64(state.preferences.BodyLineHeight(size)) / float64(size), ColumnWidth: float64(width),
	}
}

func htmlOutputOptions(state *model) exporthtml.Options {
	prefs := state.preferences
	options := exporthtml.Options{
		BodyFont: prefs.BodyFont, CJKVisualSpacing: prefs.CJKVisualSpacing,
		PunctCompression: prefs.EffectivePunctCompression(), Theme: exportThemeSnapshot(state),
	}
	if prefs.HTMLExportFollowFonts {
		options.BodyFontFamily, options.CodeFontFamily = prefs.BodyFontFamily, prefs.CodeFontFamily
	}
	return options
}
