package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/exporthtml"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/themepack"
)

// The desktop reading surface interprets only these presentation properties.
// The browser receives the full validated stylesheet when exporting HTML.
type articleStyle struct {
	appearance                      markdownAppearance
	width, left, right, top, bottom float32
	size, leading                   float32
	family                          string
}

func (p *publicationPanel) articleStyle(s *model, available float32) articleStyle {
	spec, _ := themepack.LookupFamily("paper")
	pal := workbenchPaletteForSpec(spec, false)
	a := markdownAppearanceFor(false, pal)
	a.curated = true
	a.palette.ink, a.palette.background = hexRGB(0x293238), hexRGB(0xffffff)
	a.palette.muted, a.link = hexRGB(0x58646a), hexRGB(0x176ca0)
	a.headingRule, a.tableBorder, a.codeBorder = hexRGB(0xe5e8eb), hexRGB(0xe5e8eb), hexRGB(0xe5e8eb)
	a.codeFill, a.inlineCodeBackground = hexRGB(0xf3f5f6), hexRGB(0xf3f5f6)
	a.quoteFill, a.quoteBar = hexRGB(0xfafafa), hexRGB(0x76a2b6)
	a.tableHeader, a.tableStripe = hexRGB(0xf3f5f6), hexRGB(0xffffff)
	st := articleStyle{appearance: a, width: 840, size: 16, leading: 1.65, family: defaultBodyFontFamily()}
	if p.options.Channel() {
		st.width = float32(p.options.Width)
		st.channel(p.options)
	} else if t := p.request.HTML.Theme; t != nil {
		a := &st.appearance
		a.palette.ink, a.palette.background, a.palette.muted = hexRGB(t.Text), hexRGB(t.Paper), hexRGB(t.Muted)
		a.link, a.codeFill, a.inlineCodeBackground = hexRGB(t.Accent), hexRGB(t.Code), hexRGB(t.Code)
		a.tableHeader, a.tableStripe = hexRGB(t.TableHead), hexRGB(t.Paper)
		a.headingRule, a.tableBorder, a.codeBorder = hexRGB(t.Rule), hexRGB(t.Rule), hexRGB(t.Rule)
		a.quoteFill, a.quoteBar = hexRGB(t.Quote), hexRGB(t.QuoteBar)
		if t.BodySize > 0 {
			st.size = float32(t.BodySize)
		}
		if t.LineHeight > 0 {
			st.leading = float32(t.LineHeight)
		}
		if t.ColumnWidth > 0 {
			st.width = float32(t.ColumnWidth) + 56
		}
	}
	if p.options.Target == publication.HTML {
		st.family = session.ResolveBodyFontFamily(p.options.BodyFont, s.aux.fontFamilies)
		if f := p.request.HTML.BodyFontFamily; f != "" && p.options.BodyFont == p.request.Prefs.BodyFont && session.FontAvailable(s.aux.fontFamilies, f) {
			st.family = f
		}
		st.applyCSS(p.result.HTMLCSS)
	}
	if word := p.result.Word; p.options.Target == publication.DOCX && word.PageWidth > 0 {
		st.width = float32(word.PageWidth) / 15
		st.size = float32(word.BodySize) * 2 / 3
		st.leading = float32(word.LineSpacing) / 240
		st.left, st.right = float32(word.Left)/15, float32(word.Right)/15
		st.top, st.bottom = float32(word.Top)/15, float32(word.Bottom)/15
		if word.Font != "" && session.FontAvailable(s.aux.fontFamilies, word.Font) {
			st.family = word.Font
		}
		st.appearance.palette.ink = parseHexUIColor(word.Ink, st.appearance.palette.ink)
	} else {
		padding := min(float32(28), min(available, st.width)*.06)
		st.left, st.right, st.top, st.bottom = padding, padding, padding, padding
	}
	scale := min(float32(1), max(1, available)/max(1, st.width))
	st.width = min(st.width, available)
	if p.options.Target == publication.DOCX {
		st.left *= scale
		st.right *= scale
		st.top *= scale
		st.bottom *= scale
	}
	if p.options.Channel() || p.options.Target == publication.DOCX {
		st.size *= max(.65, scale)
	}
	st.size = min(48, max(9, st.size))
	st.leading = min(3, max(1.1, st.leading))
	st.appearance.palette.accent = st.appearance.link
	return st
}

func (st *articleStyle) channel(opts publication.Settings) {
	a := &st.appearance
	a.palette.ink, a.link = hexRGB(0x1f2329), hexRGB(0x0969da)
	a.codeFill, a.tableHeader = hexRGB(0xf6f8fa), hexRGB(0xf6f8fa)
	a.codeBorder, a.tableBorder = hexRGB(0xe5e7eb), hexRGB(0xe5e7eb)
	a.quoteBar, a.quoteFill = hexRGB(0xd0d7de), ui.Color{}
	a.headingRule = ui.Color{}
	if opts.Target == publication.Zhihu {
		a.link = hexRGB(0x175199)
		return
	}
	st.size, st.leading = 15, 1.7
	switch opts.Theme {
	case exporthtml.ClipboardThemeWechatBlue:
		st.leading = 1.75
		a.link, a.quoteBar, a.tableHeader = hexRGB(0x1d4ed8), hexRGB(0x3b82f6), hexRGB(0xeff6ff)
	case exporthtml.ClipboardThemeEditorial:
		st.size, st.leading = 16, 1.8
		st.family = "serif"
		a.palette.ink, a.link, a.quoteBar = hexRGB(0x222222), hexRGB(0xb91c1c), hexRGB(0xdc2626)
		a.headingRule, a.tableHeader = hexRGB(0xe5e7eb), hexRGB(0xfef2f2)
	case exporthtml.ClipboardThemeDarkCode:
		a.link = hexRGB(0x2563eb)
		a.codeFill, a.codeBorder, a.codeInk = hexRGB(0x0d1117), hexRGB(0x30363d), hexRGB(0xe6edf3)
	}
}

func (st *articleStyle) applyCSS(css string) {
	for rule := range strings.SplitSeq(css, "}") {
		selectors, body, ok := strings.Cut(rule, "{")
		if !ok {
			continue
		}
		for selector := range strings.SplitSeq(selectors, ",") {
			switch strings.TrimSpace(strings.ToLower(selector)) {
			case "html", "body", "main", "article":
			default:
				continue
			}
			for declaration := range strings.SplitSeq(body, ";") {
				key, value, ok := strings.Cut(declaration, ":")
				if !ok {
					continue
				}
				value = strings.TrimSpace(strings.ToLower(value))
				switch strings.TrimSpace(strings.ToLower(key)) {
				case "color":
					st.appearance.palette.ink = parseHexUIColor(value, st.appearance.palette.ink)
				case "background", "background-color":
					st.appearance.palette.background = parseHexUIColor(value, st.appearance.palette.background)
				case "font-size":
					if n, valid := strings.CutSuffix(value, "px"); valid {
						if v, err := strconv.ParseFloat(n, 32); err == nil && v >= 8 && v <= 48 {
							st.size = float32(v)
						}
					}
				case "line-height":
					if v, err := strconv.ParseFloat(value, 32); err == nil && v >= 1 && v <= 3 {
						st.leading = float32(v)
					}
				}
			}
		}
	}
}

func (st articleStyle) textStyle(s *model) components.MarkdownStyle {
	style := s.markdownStyle(st.size, float32(math.Round(float64(st.size*st.leading))))
	family := st.family
	if family == "serif" || family == "" {
		family = session.ResolveBodyFontFamily(family, s.aux.fontFamilies)
	}
	if family != "" {
		style.Face = gfx.FontFamily(family)
	}
	style.CodeSize = max(9, st.size*13/15)
	return style
}
