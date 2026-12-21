package exportpdf

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"strings"
	"unicode/utf8"

	htmlnode "golang.org/x/net/html"

	"markstack/internal/exporthtml"
)

type Options struct {
	sourceBlocks       []exporthtml.PDFBlock
	Proof              *Proof
	Repairs            Repairs
	Paper              string
	MarginMM, BodyPt   float64
	Template           PageTemplate
	Title              string
	Header             bool
	FooterPageNumbers  bool
	IncludeTOC         bool
	KeepWithFigures    bool // Keep a heading with the first figure that follows it.
	FallbackEmoji      bool
	Preset             string // "standard", "compact", "tech", "academic", "official"
	CJKVisualSpacing   bool
	PunctCompression   string                    // "", "all", "edges", "off"
	Language           string                    // "", "zh", "en" (auto-detected when empty)
	SerifFont          []byte                    // optional TrueType serif body font for "academic" / "official" presets
	BoldFont           []byte                    // optional TrueType bold sans-serif font for headings and strong text
	AutoCaptionNumbers *bool                     // nil follows preset ("academic" => true, others => false)
	Theme              *exporthtml.ThemeSnapshot // reading colors and metrics; publication fonts remain unchanged
}

type pdfLayout struct {
	paperWidth, paperHeight                                            float64
	margin, topMargin, bottomMargin, bodySize, headingScale, lineScale float64
	firstLineIndentEM                                                  float64
	autoCaptionNumbers                                                 bool
}

func layoutForPreset(preset string) pdfLayout {
	switch preset {
	case "compact":
		return pdfLayout{margin: 13, topMargin: 13, bottomMargin: 13, bodySize: 10, headingScale: .9, lineScale: .85}
	case "tech":
		return pdfLayout{margin: 18, topMargin: 18, bottomMargin: 18, bodySize: 10.5, headingScale: 1.04, lineScale: 1.12}
	case "academic":
		return pdfLayout{margin: 25, topMargin: 25, bottomMargin: 25, bodySize: 12, headingScale: 1.08, lineScale: 1.35, firstLineIndentEM: 2.0, autoCaptionNumbers: true}
	case "official":
		// GB/T 9704 exact A4 text box: 210 - 2*27 = 156 mm wide, 297 - 37 - 35 = 225 mm tall.
		return pdfLayout{margin: 27, topMargin: 37, bottomMargin: 35, bodySize: 14, headingScale: 1.15, lineScale: 1.32, firstLineIndentEM: 2.0}
	default:
		return pdfLayout{margin: 18, topMargin: 18, bottomMargin: 18, bodySize: 11, headingScale: 1, lineScale: 1}
	}
}

func (layout pdfLayout) effectiveTop() float64 {
	if layout.topMargin > 0 {
		return layout.topMargin
	}
	return layout.margin
}

func (layout pdfLayout) effectiveBottom() float64 {
	if layout.bottomMargin > 0 {
		return layout.bottomMargin
	}
	return layout.margin
}

func (layout pdfLayout) sheetWidth() float64 {
	if layout.paperWidth > 0 {
		return layout.paperWidth
	}
	return pageWidth
}

func (layout pdfLayout) sheetHeight() float64 {
	if layout.paperHeight > 0 {
		return layout.paperHeight
	}
	return pageHeight
}

func (layout pdfLayout) width() float64 { return layout.sheetWidth() - 2*layout.margin }
func (layout pdfLayout) height() float64 {
	return layout.bottom() - layout.effectiveTop()
}
func (layout pdfLayout) bottom() float64 { return layout.sheetHeight() - layout.effectiveBottom() }

func (layout pdfLayout) inlineMetrics(size float64) (up, down float64) {
	up = size * 4.05 / 11
	down = max(size*1.95/11, size/layout.bodySize*6*layout.lineScale-up)
	return up, down
}

func (printer *pageRenderer) runningText(options Options, source []byte, main *htmlnode.Node, vectors []exporthtml.Vector) {
	pdf := printer.pdf
	title := strings.Join(strings.Fields(strings.Map(func(value rune) rune {
		if value > 0xFFFF {
			if _, ok := printer.resolveSupplementaryRune(value); ok {
				return value
			}
			return '\uFFFD'
		}
		return value
	}, options.Title)), " ")
	tpl := options.Template
	alias := "{nb}"
	if options.FooterPageNumbers || tpl.Header != "" || tpl.Footer != "" {
		// fpdf replaces aliases throughout every page stream, not just in the footer.
		if bytes.Contains(source, []byte(alias)) || strings.Contains(options.Title+tpl.Header+tpl.Footer+tpl.Author, alias) || strings.Contains(visible(main), alias) {
			alias = "{nb:" + rand.Text() + "}"
		} else {
			for _, vector := range vectors {
				if strings.Contains(vector.Body, alias) {
					alias = "{nb:" + rand.Text() + "}"
					break
				}
			}
		}
		pdf.AliasNbPages(alias)
		if printer.proof != nil {
			printer.proof.pageAlias = alias
		}
	}
	pdf.SetHeaderFunc(func() {
		// Header runs after the previous footer, with the new page size active.
		printer.paperWidth, printer.paperHeight = pdf.GetPageSize()
		if proof := printer.proof; proof != nil && printer.onLandscapeSheet() {
			if proof.landscape == nil {
				proof.landscape = map[int]bool{}
			}
			proof.landscape[pdf.PageNo()-1] = true
		}
		if paper := printer.paper; paper != nil {
			pdf.SetFillColor(int(paper[0]), int(paper[1]), int(paper[2]))
			printer.paintPaper()
		} else if printer.theme != nil {
			pdf.SetFillColor(rgb(printer.theme.Paper))
			printer.paintPaper()
		}
		running := title
		if tpl.Header != "" {
			running = tpl.expand(tpl.Header, title, pdf.PageNo(), alias)
		} else if !options.Header || title == "" || pdf.PageNo() == 1 {
			return
		}
		pdf.SetFont("Unicode", "", 9)
		printer.activeFont = ""
		pdf.SetTextColor(printer.outputColor("muted", 0x636e75))
		printer.textAt(printer.margin, printer.margin/2, printer.fitHeader(running, alias))
	})
	if options.FooterPageNumbers || tpl.Footer != "" {
		pdf.SetFooterFunc(func() {
			pdf.SetFont("Unicode", "", 9)
			printer.activeFont = ""
			pdf.SetTextColor(printer.outputColor("muted", 0x636e75))
			footer := fmt.Sprintf("%d / %s", pdf.PageNo(), alias)
			if tpl.Footer != "" {
				footer = printer.fitHeader(tpl.expand(tpl.Footer, title, pdf.PageNo(), alias), alias)
			}
			x := (printer.sheetWidth() - printer.measureTextWidth(strings.ReplaceAll(footer, alias, "99"), 9)) / 2
			printer.textAt(x, printer.sheetHeight()-printer.margin/2, footer)
		})
	}
}

func (printer *pageRenderer) fitHeader(title, alias string) string {
	// fpdf replaces the full alias at output time. Measure it as a page
	// count and keep it atomic even when the line needs an ellipsis.
	if printer.measureTextWidth(strings.ReplaceAll(title, alias, "99"), 9) <= printer.width() {
		return title
	}
	const ellipsis = "…"
	remaining := printer.width() - printer.pdf.GetStringWidth(ellipsis)
	for index := 0; index < len(title); {
		value, size := utf8.DecodeRuneInString(title[index:])
		part := string(value)
		if strings.HasPrefix(title[index:], alias) {
			part, size = "99", len(alias)
		}
		remaining -= printer.measureTextWidth(part, 9)
		if remaining < 0 {
			return title[:index] + ellipsis
		}
		index += size
	}
	return title
}
