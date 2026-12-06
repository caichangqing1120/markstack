package exportpdf

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"markstack/internal/cjktype"
	"markstack/internal/editorcore"
	"markstack/internal/exporthtml"
	"markstack/internal/vectorrender"
	"runtime"
	"strconv"
	"strings"
)

var (
	ErrFontRequired = errors.New("PDF export requires a Unicode TrueType font")
	ErrTooLarge     = errors.New("PDF export is too large")
	ErrLayout       = errors.New("PDF content cannot fit on a page")
)

const (
	pageWidth          = 210.0
	pageHeight         = 297.0
	maxPDFBytes        = 64 << 20
	pngInterlaceOffset = 28
)

func RenderMarkdown(source []byte, loadImage func(string) ([]byte, error), font []byte) ([]byte, error) {
	return RenderMarkdownWithOptions(source, loadImage, font, Options{})
}

func RenderMarkdownWithOptions(source []byte, loadImage func(string) ([]byte, error), font []byte, options Options) ([]byte, error) {
	safe, vectors, err := exporthtml.MarkdownForPDF(source, loadImage)
	if err != nil {
		return nil, err
	}
	return renderDocument(safe, font, vectors, options)
}

func RenderRichHTML(source []byte, loadImage func(string) ([]byte, error), font []byte) ([]byte, error) {
	return RenderRichHTMLWithOptions(source, loadImage, font, Options{})
}

func RenderRichHTMLWithOptions(source []byte, loadImage func(string) ([]byte, error), font []byte, options Options) ([]byte, error) {
	safe, err := exporthtml.RenderRichHTML(source, loadImage)
	if err != nil {
		return nil, err
	}
	return renderDocument(safe, font, nil, options)
}

type pageRenderer struct {
	pdfLayout
	pdf              *fpdf.Fpdf
	bodyFont         string
	activeFont       string
	activeFontSize   float64
	images           pdfImages
	adam7Images      map[string]registeredImage
	vectors          []pdfVector
	outlineLevels    []int
	toc              *tableOfContents
	leftInset        float64
	cjkVisualSpacing bool
	punctOpts        cjktype.Options
	docLang          string
	figureSeq        int
	tableSeq         int
}

func (printer *pageRenderer) bodyFontName() string {
	if printer != nil && printer.bodyFont != "" {
		return printer.bodyFont
	}
	return "Unicode"
}

// ensureFont skips redundant fpdf.SetFont calls because go-pdf/fpdf emits a new
// "BT /F.. Tf ET" content-stream operator on every SetFont/SetFontSize call.
func (printer *pageRenderer) ensureFont(family string, size float64) {
	if family == "" {
		family = printer.bodyFontName()
	}
	if printer.activeFont == family && printer.activeFontSize == size {
		return
	}
	printer.pdf.SetFont(family, "", size)
	printer.activeFont = family
	printer.activeFontSize = size
}

func (printer *pageRenderer) contentX() float64 { return printer.margin + printer.leftInset }

func (printer *pageRenderer) contentWidth() float64 { return max(1, printer.width()-printer.leftInset) }

type registeredImage struct {
	name    string
	size    image.Point
	options fpdf.ImageOptions
}

type preparedImage struct {
	name          string
	width, height float64
	options       fpdf.ImageOptions
}

type tableCell struct {
	value      string
	textHeight float64
	images     []preparedImage
	flow       *inlineFlow
}

type inlineStyle struct {
	bold, italic, code           bool
	underline, highlight, strike bool
	vertical                     int
	color                        [3]uint8
	link                         string
}

type inlineGlyph struct {
	value        rune
	style        inlineStyle
	vector       *pdfVector
	width, scale float64
	adjustMM     float64 // negative for CLREQ punctuation trim, positive for 0.12em CJK-Latin gap
}

type inlineFlow struct {
	printer         *pageRenderer
	fontFamily      string
	line            []inlineGlyph
	width           float64
	lastBreak       int
	content         bool
	x, limit, size  float64
	lines           [][]inlineGlyph
	measureOnly     bool
	center          bool
	firstLineIndent float64
	firstLineDone   bool
	onFirstLine     func()
}

func render(safeHTML, font []byte) ([]byte, error) {
	return renderDocument(safeHTML, font, nil, Options{})
}

func renderDocument(safeHTML, font []byte, vectors []exporthtml.Vector, options Options) ([]byte, error) {
	if len(font) == 0 {
		return nil, ErrFontRequired
	}
	if !completeTrueTypeFont(font) {
		return nil, errors.New("PDF 字体不是完整的 TrueType 文件")
	}
	document, err := htmlnode.Parse(bytes.NewReader(safeHTML))
	if err != nil {
		return nil, err
	}
	main := findElement(document, atom.Main)
	if main == nil {
		return nil, errors.New("sanitized HTML has no main element")
	}
	if options.FallbackEmoji {
		options.Title = replacePDFEmojis(options.Title)
		sanitizePDFEmojiDOM(document)
		vectors = sanitizePDFEmojiVectors(vectors)
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	layout := layoutForPreset(options.Preset)
	docLang := options.Language
	if docLang == "" {
		docLang = editorcore.DetectDocumentLanguage(visible(main))
	}
	if docLang == "en" && options.Preset == "official" {
		layout.firstLineIndentEM = 0
	} else if docLang == "en" && options.Preset == "academic" {
		layout.firstLineIndentEM = 1.5
	}
	useSerif := (options.Preset == "academic" || options.Preset == "official") &&
		len(options.SerifFont) > 0 &&
		validPDFTrueTypeFont(options.SerifFont)
	bodyFont := "Unicode"
	if useSerif {
		bodyFont = "SerifBody"
	}
	printer := pageRenderer{
		pdf:              pdf,
		pdfLayout:        layout,
		bodyFont:         bodyFont,
		cjkVisualSpacing: options.CJKVisualSpacing,
		punctOpts:        cjktype.OptionsForMode(options.PunctCompression),
		docLang:          docLang,
	}
	pdf.SetMargins(printer.margin, printer.effectiveTop(), printer.margin)
	pdf.SetAutoPageBreak(true, printer.effectiveBottom())
	pdfTitle := "墨栈导出"
	if docLang == "en" {
		pdfTitle = "MarkStack Export"
	}
	pdf.SetTitle(pdfTitle, true)
	pdf.SetCreator("MarkStack", true)
	if err := callPDF("PDF TrueType 字体载入失败", func() error {
		pdf.AddUTF8FontFromBytes("Unicode", "", font)
		if useSerif {
			pdf.AddUTF8FontFromBytes("SerifBody", "", options.SerifFont)
		}
		printer.ensureFont(printer.bodyFontName(), printer.bodySize)
		return pdf.Error()
	}); err != nil {
		return nil, err
	}
	printer.runningText(options, safeHTML, main, vectors)
	pdf.AddPage()
	if err := printer.prepareVectors(vectors); err != nil {
		return nil, err
	}
	if err := printer.indexTOC(main, options.IncludeTOC); err != nil {
		return nil, err
	}
	if printer.toc != nil && printer.toc.auto {
		if err := printer.drawTOC(); err != nil {
			return nil, err
		}
	}
	for child := main.FirstChild; child != nil; child = child.NextSibling {
		if err := printer.block(child, 0); err != nil {
			return nil, err
		}
	}
	for sibling := main.NextSibling; sibling != nil; sibling = sibling.NextSibling {
		if sibling.Type == htmlnode.ElementNode && sibling.DataAtom == atom.Section {
			printer.keepRawHTMLHeading(sibling)
			if err := printer.block(sibling, 0); err != nil {
				return nil, err
			}
		}
	}
	if err := printer.finishTOC(); err != nil {
		return nil, err
	}
	var output bytes.Buffer
	if err := callPDF("PDF 写出失败", func() error { return pdf.Output(&output) }); err != nil {
		return nil, err
	}
	if output.Len() > maxPDFBytes {
		return nil, ErrTooLarge
	}
	return output.Bytes(), nil
}

func callPDF(stage string, operation func() error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			if runtimeErr, ok := value.(runtime.Error); ok {
				err = fmt.Errorf("%s: %w", stage, runtimeErr)
				return
			}
			panic(value)
		}
	}()
	if err := operation(); err != nil {
		return fmt.Errorf("%s: %w", stage, err)
	}
	return nil
}

func findElement(node *htmlnode.Node, kind atom.Atom) *htmlnode.Node {
	if node.Type == htmlnode.ElementNode && node.DataAtom == kind {
		return node
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if found := findElement(child, kind); found != nil {
			return found
		}
	}
	return nil
}

func visible(node *htmlnode.Node) string {
	if node.Type == htmlnode.TextNode {
		return node.Data
	}
	if node.DataAtom == atom.Br {
		return "\n"
	}
	var text strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		text.WriteString(visible(child))
	}
	return text.String()
}

func validatePDFText(value string) error {
	for _, character := range value {
		if character > 0xFFFF {
			return fmt.Errorf("PDF 导出不支持字符 U+%04X", character)
		}
	}
	return nil
}

func sanitizePDFEmojiDOM(node *htmlnode.Node) {
	if node == nil {
		return
	}
	if node.Type == htmlnode.TextNode {
		node.Data = replacePDFEmojis(node.Data)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		sanitizePDFEmojiDOM(child)
	}
}

func sanitizePDFEmojiVectors(vectors []exporthtml.Vector) []exporthtml.Vector {
	if len(vectors) == 0 {
		return nil
	}
	cloned := make([]exporthtml.Vector, len(vectors))
	for i, vec := range vectors {
		vec.Label = replacePDFEmojis(vec.Label)
		vec.Body = replacePDFEmojis(vec.Body)
		if len(vec.Scene.Ops) > 0 {
			ops := make([]vectorrender.Op, len(vec.Scene.Ops))
			copy(ops, vec.Scene.Ops)
			for j := range ops {
				if ops[j].Text != "" {
					ops[j].Text = replacePDFEmojis(ops[j].Text)
				}
			}
			vec.Scene.Ops = ops
		}
		cloned[i] = vec
	}
	return cloned
}

// replacePDFEmojis maps supplementary-plane emoji pictographs (U+1F000..U+1FAFF)
// and common unmapped BMP dingbat emojis to crisp BMP glyphs present in NotoSansSC,
// while preserving supplementary CJK ideographs (U+20000+) so rare characters never silently vanish.
func replacePDFEmojis(value string) string {
	if value == "" {
		return ""
	}
	var out strings.Builder
	out.Grow(len(value))
	for _, r := range value {
		switch {
		case r == 0xFE0E || r == 0xFE0F || r == 0x200D || r == 0x20E3 ||
			(r >= 0x1F3FB && r <= 0x1F3FF) || (r >= 0xE0020 && r <= 0xE007F):
			continue
		case r >= 0x1F1E6 && r <= 0x1F1FF:
			out.WriteRune('A' + (r - 0x1F1E6))
		case r == 0x2705 || r == 0x2611 || r == 0x2714:
			out.WriteString("✓")
		case r == 0x274C || r == 0x274E || r == 0x2716 || r == 0x2717 || r == 0x2718:
			out.WriteString("×")
		case r == 0x26A1 || r == 0x2728 || r == 0x2B50 || r == 0x1F31F || r == 0x1F3C6 || r == 0x1F3C5 ||
			r == 0x1F947 || r == 0x1F525 || r == 0x1F389 || r == 0x1F38A || r == 0x1F4AF || r == 0x1F48E:
			out.WriteString("★")
		case r == 0x2764 || (r >= 0x1F499 && r <= 0x1F49F) || r == 0x1F9E1 || r == 0x1F5A4 || (r >= 0x1FA75 && r <= 0x1FA77):
			out.WriteString("♥")
		case r == 0x1F680 || r == 0x1F517 || r == 0x1F449 || r == 0x27A1:
			out.WriteString("→")
		case r == 0x1F4A1 || r == 0x2139 || r == 0x1F4CC || r == 0x1F4CD || r == 0x1F514 || r == 0x1F4E2 || r == 0x1F4E3:
			out.WriteString("※")
		case r == 0x1F4DD || r == 0x1F4DA || r == 0x1F4D6 || r == 0x1F4C4 || r == 0x1F4CB || r == 0x1F4E6 || r == 0x1F4C1 || r == 0x1F4C2:
			out.WriteString("§")
		case r == 0x1F6A8 || r == 0x1F6AB || r == 0x1F6D1 || r == 0x26D4 || r == 0x2757 || r == 0x2755:
			out.WriteString("⚠")
		case r >= 0x1F000 && r <= 0x1FAFF:
			out.WriteString("•")
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

func (printer *pageRenderer) multiCell(width, lineHeight float64, value string, fill bool) error {
	if err := validatePDFText(value); err != nil {
		return err
	}
	printer.pdf.MultiCell(width, lineHeight, value, "", "L", fill)
	return printer.pdf.Error()
}

func (printer *pageRenderer) text(value string, size, lineHeight, after float64) error {
	return printer.textWithFont(printer.bodyFontName(), value, size, lineHeight, after)
}

func (printer *pageRenderer) textWithFont(fontFamily, value string, size, lineHeight, after float64) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return printer.pdf.Error()
	}
	printer.ensureFont(fontFamily, size)
	printer.pdf.SetTextColor(41, 50, 56)
	printer.pdf.SetX(printer.contentX())
	if err := printer.multiCell(printer.contentWidth(), lineHeight, value, false); err != nil {
		return err
	}
	printer.pdf.Ln(after)
	return printer.pdf.Error()
}

func (printer *pageRenderer) keepRawHTMLHeading(section *htmlnode.Node) {
	for _, attribute := range section.Attr {
		if attribute.Key != "class" || attribute.Val != "unsupported" {
			continue
		}
		heading := section.FirstChild
		if heading == nil || heading.DataAtom != atom.H2 || strings.TrimSpace(visible(heading)) == "" {
			return
		}
		body := heading.NextSibling
		if body != nil && body.DataAtom == atom.Pre && body.FirstChild != nil && printer.pdf.GetY()+3+printer.headingHeight(2)+2+5*printer.lineScale > printer.bottom() {
			printer.pdf.AddPage()
		}
		return
	}
}

func (printer *pageRenderer) headingOutlineTitle(node *htmlnode.Node) string {
	var parts strings.Builder
	var collect func(*htmlnode.Node)
	collect = func(current *htmlnode.Node) {
		if current == nil {
			return
		}
		if vector := printer.vector(current); vector != nil {
			if body := strings.TrimSpace(vector.body); body != "" {
				if parts.Len() > 0 {
					parts.WriteByte(' ')
				}
				parts.WriteString(body)
				parts.WriteByte(' ')
			}
			return
		}
		if current.Type == htmlnode.TextNode {
			parts.WriteString(current.Data)
			return
		}
		if current.DataAtom == atom.Br {
			parts.WriteByte(' ')
			return
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	collect(node)
	return strings.Join(strings.Fields(parts.String()), " ")
}

func (printer *pageRenderer) addHeadingBookmark(headingLevel int, title string) {
	if title == "" {
		return
	}
	for len(printer.outlineLevels) > 0 && printer.outlineLevels[len(printer.outlineLevels)-1] >= headingLevel {
		printer.outlineLevels = printer.outlineLevels[:len(printer.outlineLevels)-1]
	}
	bookmarkLevel := len(printer.outlineLevels)
	printer.outlineLevels = append(printer.outlineLevels, headingLevel)
	printer.pdf.Bookmark(title, bookmarkLevel, -1)
}

func (printer *pageRenderer) block(node *htmlnode.Node, depth int) error {
	if node.Type != htmlnode.ElementNode {
		return nil
	}
	if vector := printer.vector(node); vector != nil {
		printer.vectorBlock(vector)
		return printer.pdf.Error()
	}
	if node.Data == "markstack-toc" && printer.toc != nil {
		return printer.drawTOC()
	}
	switch node.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return printer.heading(node)
	case atom.P:
		if err := printer.paragraph(node); err != nil {
			return err
		}
	case atom.Ul, atom.Ol:
		number := 1
		if node.DataAtom == atom.Ol {
			for _, attribute := range node.Attr {
				if attribute.Key == "start" {
					if start, err := strconv.Atoi(attribute.Val); err == nil && start > 0 {
						number = start
					}
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.DataAtom != atom.Li {
				continue
			}
			prefix := "• "
			if node.DataAtom == atom.Ol {
				prefix = strconv.Itoa(number) + ". "
				number++
			}
			if printer.hasVector(child) || hasExtendedStyle(child) {
				inset := float64(depth) * 6
				if err := printer.formatted(child, printer.contentX()+inset, max(1, printer.contentWidth()-inset), printer.bodySize, prefix, 0); err != nil {
					return err
				}
				continue
			}
			printer.ensureFont(printer.bodyFontName(), printer.bodySize)
			printer.pdf.SetX(printer.contentX() + float64(depth)*6)
			if err := printer.multiCell(max(1, printer.contentWidth()-float64(depth)*6), 6*printer.lineScale, prefix+strings.TrimSpace(visible(child)), false); err != nil {
				return err
			}
		}
		printer.pdf.Ln(3)
	case atom.Blockquote:
		printer.ensureFont(printer.bodyFontName(), printer.bodySize)
		printer.pdf.SetTextColor(88, 100, 106)
		firstPage, firstY := printer.pdf.PageNo(), printer.pdf.GetY()
		printer.pdf.SetX(printer.contentX() + 7)
		var err error
		if printer.hasVector(node) || hasExtendedStyle(node) {
			err = printer.formatted(node, printer.contentX()+7, max(1, printer.contentWidth()-7), printer.bodySize, "", 0)
		} else {
			err = printer.multiCell(max(1, printer.contentWidth()-7), 6*printer.lineScale, strings.TrimSpace(visible(node)), false)
		}
		if err != nil {
			return err
		}
		lastPage, lastY := printer.pdf.PageNo(), printer.pdf.GetY()
		printer.pdf.SetDrawColor(118, 162, 182)
		printer.pdf.SetLineWidth(0.7)
		for page := firstPage; page <= lastPage; page++ {
			printer.pdf.SetPage(page)
			top, bottom := printer.margin, printer.bottom()
			if page == firstPage {
				top = firstY
			}
			if page == lastPage {
				bottom = lastY
			}
			if bottom > top {
				printer.pdf.Line(printer.contentX()+1, top, printer.contentX()+1, bottom)
			}
		}
		printer.pdf.SetPage(lastPage)
		printer.activeFont = ""
		printer.pdf.SetXY(printer.contentX(), lastY)
		printer.pdf.Ln(3)
	case atom.Pre:
		if handled, err := printer.highlightedPre(node); handled {
			return err
		}
		printer.ensureFont("Unicode", printer.bodySize-2)
		printer.pdf.SetFillColor(243, 245, 246)
		printer.pdf.SetX(printer.contentX())
		if err := printer.multiCell(printer.contentWidth(), 5*printer.lineScale, strings.TrimRight(visible(node), "\n"), true); err != nil {
			return err
		}
		printer.pdf.Ln(3)
	case atom.Table:
		return printer.table(node)
	case atom.Div:
		if handled, err := printer.callout(node); handled {
			return err
		}
		return printer.blocks(node, depth)
	case atom.Img:
		return printer.image(node)
	case atom.Hr:
		if printer.pdf.GetY()+8 > printer.bottom() {
			printer.pdf.AddPage()
		}
		printer.pdf.Ln(3)
		y := printer.pdf.GetY()
		printer.pdf.SetDrawColor(220, 226, 230)
		printer.pdf.SetLineWidth(0.2)
		printer.pdf.Line(printer.contentX(), y, pageWidth-printer.margin, y)
		printer.pdf.Ln(5)
	default:
		return printer.blocks(node, depth)
	}
	return printer.pdf.Error()
}

func (printer *pageRenderer) blocks(parent *htmlnode.Node, depth int) error {
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if err := printer.block(child, depth); err != nil {
			return err
		}
	}
	return printer.pdf.Error()
}

func (printer *pageRenderer) paragraph(node *htmlnode.Node) error {
	plain := true
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != htmlnode.TextNode && child.DataAtom != atom.Br {
			plain = false
			break
		}
	}
	indentMM := 0.0
	if printer.leftInset == 0 && printer.firstLineIndentEM > 0 {
		indentMM = printer.firstLineIndentEM * printer.bodySize * 0.352778
	}
	bodyText := visible(node)
	hasNonASCII := false
	for i := 0; i < len(bodyText); i++ {
		if bodyText[i] >= 0x80 {
			hasNonASCII = true
			break
		}
	}
	useCJKFlow := indentMM > 0 || (hasNonASCII && (printer.cjkVisualSpacing || printer.punctOpts.Mode != cjktype.ModeOff))
	if plain && !useCJKFlow {
		return printer.text(bodyText, printer.bodySize, 6*printer.lineScale, 3)
	}
	flow := inlineFlow{
		printer:         printer,
		x:               printer.contentX(),
		limit:           printer.contentWidth(),
		size:            printer.bodySize,
		firstLineIndent: indentMM,
	}
	return flow.render(node, "", 3)
}

func (printer *pageRenderer) formatted(node *htmlnode.Node, x, width, size float64, prefix string, after float64) error {
	flow := inlineFlow{printer: printer, x: x, limit: width, size: size}
	return flow.render(node, prefix, after)
}
