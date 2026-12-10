package exportpdf

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"strings"

	htmlnode "golang.org/x/net/html"

	"markstack/internal/exporthtml"
)

type Options struct {
	Title             string
	Header            bool
	FooterPageNumbers bool
	IncludeTOC        bool
	FallbackEmoji     bool
	Preset            string // "standard", "compact", "tech", "academic", "official"
	CJKVisualSpacing  bool
	PunctCompression  string                    // "", "all", "edges", "off"
	Language          string                    // "", "zh", "en" (auto-detected when empty)
	SerifFont         []byte                    // optional TrueType serif body font for "academic" / "official" presets
	Theme             *exporthtml.ThemeSnapshot // reading colors and metrics; publication fonts remain unchanged
}

type pdfLayout struct {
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

func (layout pdfLayout) width() float64 { return pageWidth - 2*layout.margin }
func (layout pdfLayout) height() float64 {
	return pageHeight - layout.effectiveTop() - layout.effectiveBottom()
}
func (layout pdfLayout) bottom() float64 { return pageHeight - layout.effectiveBottom() }

func (layout pdfLayout) inlineMetrics(size float64) (up, down float64) {
	up = size * 4.05 / 11
	down = max(size*1.95/11, size/layout.bodySize*6*layout.lineScale-up)
	return up, down
}

func (printer *pageRenderer) runningText(options Options, source []byte, main *htmlnode.Node, vectors []exporthtml.Vector) {
	pdf := printer.pdf
	title := strings.Join(strings.Fields(strings.Map(func(value rune) rune {
		if value > 0xFFFF {
			return '\uFFFD'
		}
		return value
	}, options.Title)), " ")
	pdf.SetHeaderFunc(func() {
		if printer.theme != nil {
			pdf.SetFillColor(rgb(printer.theme.Paper))
			pdf.Rect(0, 0, pageWidth, pageHeight, "F")
		}
		if !options.Header || title == "" || pdf.PageNo() == 1 {
			return
		}
		pdf.SetFont("Unicode", "", 9)
		printer.activeFont = ""
		pdf.SetTextColor(printer.outputColor("muted", 0x636e75))
		pdf.Text(printer.margin, printer.margin/2, printer.fitHeader(title))
	})
	if options.FooterPageNumbers {
		alias := "{nb}"
		// fpdf replaces aliases throughout every page stream, not just in the footer.
		if bytes.Contains(source, []byte(alias)) || strings.Contains(options.Title, alias) || strings.Contains(visible(main), alias) {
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
		pdf.SetFooterFunc(func() {
			pdf.SetFont("Unicode", "", 9)
			printer.activeFont = ""
			pdf.SetTextColor(printer.outputColor("muted", 0x636e75))
			prefix := fmt.Sprintf("%d / ", pdf.PageNo())
			x := (pageWidth - pdf.GetStringWidth(prefix+"99")) / 2
			pdf.Text(x, pageHeight-printer.margin/2, prefix+alias)
		})
	}
}

func (printer *pageRenderer) fitHeader(title string) string {
	if printer.pdf.GetStringWidth(title) <= printer.width() {
		return title
	}
	const ellipsis = "…"
	remaining := printer.width() - printer.pdf.GetStringWidth(ellipsis)
	for index, value := range title {
		remaining -= printer.pdf.GetStringWidth(string(value))
		if remaining < 0 {
			return title[:index] + ellipsis
		}
	}
	return title
}
