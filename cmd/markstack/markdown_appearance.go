package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/themepack"
)

type markdownAppearance struct {
	palette                          colors
	link, headingRule, codeFill      ui.Color
	codeInk                          ui.Color
	codeBorder, inlineCodeBackground ui.Color
	quoteFill, quoteBar              ui.Color
	tableHeader, tableStripe         ui.Color
	tableBorder                      ui.Color
	curated                          bool
	fontFace                         gfx.FontFace
	codeFace                         gfx.MonoFace
}

func markdownAppearanceFor(dark bool, palette colors) markdownAppearance {
	return readingAppearance("paper", dark, palette)
}

func (state *model) markdownAppearance(palette colors) markdownAppearance {
	dark := effectiveDarkMode(state)
	base := readingAppearance(state.preferences.ReadingTheme, dark, palette)
	base.fontFace, base.codeFace = state.bodyFace(), state.codeFace()
	if pack, ok := themepack.Find(state.chrome.workspaceThemes(state.session.Root, state.settingsStore), state.preferences.ReadingTheme); ok {
		return applyCustomThemeAppearanceForPack(pack, dark, base)
	}
	return base
}

func readingAppearance(theme string, dark bool, palette colors) markdownAppearance {
	uiScale := palette.uiScale
	spec, _ := themepack.LookupFamily(theme)
	wb := workbenchPaletteForSpec(spec, dark)
	wb.uiScale = uiScale
	v := spec.Variant(dark)
	docBorder := hexRGB(v.DocBorder)
	wb.border = docBorder

	appearance := markdownAppearance{
		palette:              wb,
		link:                 wb.accent,
		headingRule:          docBorder,
		codeFill:             hexRGB(v.CodeFill),
		codeBorder:           docBorder,
		inlineCodeBackground: hexRGB(v.CodeFill),
		quoteFill:            hexRGB(v.QuoteFill),
		quoteBar:             hexRGB(v.QuoteBar),
		tableHeader:          hexRGB(v.TableHeader),
		tableStripe:          hexRGB(v.TableStripe),
		tableBorder:          docBorder,
		curated:              spec.Key != "paper",
		fontFace:             gfx.FontFamily(defaultBodyFontFamily()),
		codeFace:             markdownCodeFace,
	}
	if spec.Key == "paper" {
		if dark {
			appearance.inlineCodeBackground = ui.RGBA(255, 255, 255, 0.08)
		} else {
			appearance.inlineCodeBackground = ui.RGB(241, 243, 246)
		}
	}
	return appearance
}

func (appearance markdownAppearance) headingColor(level int, dark bool) ui.Color {
	if appearance.curated {
		return appearance.palette.ink
	}
	return markdownHeadingColor(level, dark, appearance.palette.ink)
}
