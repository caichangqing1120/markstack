package exportpdf

import (
	"bytes"
	"errors"
	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"markstack/internal/bundledfont"
	"markstack/internal/cjktype"
	"markstack/internal/docir"
	"markstack/internal/editorcore"
	"markstack/internal/exporthtml"
	"markstack/internal/vectorrender"
	"math"
	"strings"
	"sync"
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
	doc, err := exporthtml.CompileMarkdownForPDF(source, loadImage, options.Proof != nil)
	if err != nil {
		return nil, err
	}
	if options.Proof != nil {
		options.sourceBlocks = make([]exporthtml.PDFBlock, len(doc.PDFBlocks))
		for i, block := range doc.PDFBlocks {
			options.sourceBlocks[i] = exporthtml.PDFBlock{Tag: block.Tag, Start: block.Start}
		}
	}
	return RenderIR(doc, font, options)
}

func RenderRichHTML(source []byte, loadImage func(string) ([]byte, error), font []byte) ([]byte, error) {
	return RenderRichHTMLWithOptions(source, loadImage, font, Options{})
}

func RenderRichHTMLWithOptions(source []byte, loadImage func(string) ([]byte, error), font []byte, options Options) ([]byte, error) {
	doc, err := exporthtml.CompileRichHTMLForPDF(source, loadImage)
	if err != nil {
		return nil, err
	}
	return RenderIR(doc, font, options)
}

type pageRenderer struct {
	pdfLayout
	printStyle
	proof                  *Proof
	repairs                Repairs
	proofBlock             int
	proofHeading           bool
	keepWithFigures        bool
	headingFigure          *htmlnode.Node
	headingImage           preparedImage
	captionSpace           float64
	pdf                    *fpdf.Fpdf
	bodyFont               string
	activeFont             string
	activeFontStyle        string
	activeFontSize         float64
	hasCodeMono            bool
	hasCodeMonoBold        bool
	codeMonoRegRegistered  bool
	codeMonoBoldRegistered bool
	hasUnicodeBold         bool
	unicodeBoldFont        []byte
	unicodeBoldRegistered  bool
	unicodeBoldCov         *fontBMPCoverage
	primaryFont            []byte
	serifFont              []byte
	supp                   supplementaryResolver
	anchors                *pdfAnchors
	images                 pdfImages
	adam7Images            map[string]registeredImage
	vectors                []pdfVector
	outlineLevels          []int
	bookmarks              []headingBookmark
	figureSheets           map[*htmlnode.Node]figureSheet
	toc                    *tableOfContents
	leftInset              float64
	baseColor              [3]uint8
	theme                  *exporthtml.ThemeSnapshot
	hasBaseColor           bool
	cjkVisualSpacing       bool
	punctOpts              cjktype.Options
	docLang                string
	assets                 map[string]docir.ImageAsset
	figureSeq              int
	tableSeq               int
}

func (printer *pageRenderer) bodyFontName() string {
	if printer != nil && printer.bodyFont != "" {
		return printer.bodyFont
	}
	return "Unicode"
}

var (
	bundledMonoRegularValid = sync.OnceValue(func() bool {
		raw := bundledfont.MonoRegular()
		return len(raw) > 0 && validPDFTrueTypeFont(raw)
	})
	bundledMonoBoldValid = sync.OnceValue(func() bool {
		raw := bundledfont.MonoBold()
		return len(raw) > 0 && validPDFTrueTypeFont(raw)
	})
)

func (printer *pageRenderer) ensureCodeMonoFont(styleStr string) bool {
	if !printer.hasCodeMono {
		return false
	}
	if styleStr == "B" {
		if !printer.hasCodeMonoBold {
			return false
		}
		if !printer.codeMonoBoldRegistered {
			if err := callPDF("PDF 等宽粗体载入失败", func() error {
				printer.pdf.AddUTF8FontFromBytes("CodeMono", "B", bytes.Clone(bundledfont.MonoBold()))
				return printer.pdf.Error()
			}); err != nil {
				printer.hasCodeMonoBold = false
				return false
			}
			printer.codeMonoBoldRegistered = true
		}
		return true
	}
	if !printer.codeMonoRegRegistered {
		if err := callPDF("PDF 等宽字体载入失败", func() error {
			printer.pdf.AddUTF8FontFromBytes("CodeMono", "", bytes.Clone(bundledfont.MonoRegular()))
			return printer.pdf.Error()
		}); err != nil {
			printer.hasCodeMono = false
			return false
		}
		printer.codeMonoRegRegistered = true
	}
	return true
}

func (printer *pageRenderer) ensureUnicodeBoldFont() bool {
	if !printer.hasUnicodeBold || len(printer.unicodeBoldFont) == 0 {
		return false
	}
	if !printer.unicodeBoldRegistered {
		if err := callPDF("PDF 粗体字体载入失败", func() error {
			printer.pdf.AddUTF8FontFromBytes("UnicodeBold", "", bytes.Clone(printer.unicodeBoldFont))
			return printer.pdf.Error()
		}); err != nil {
			printer.hasUnicodeBold = false
			return false
		}
		printer.unicodeBoldRegistered = true
	}
	return true
}

func (printer *pageRenderer) boldCoversRune(r rune) bool {
	if printer == nil || !printer.hasUnicodeBold || printer.unicodeBoldCov == nil {
		return false
	}
	return printer.unicodeBoldCov.covers(r)
}

// ensureFont skips redundant fpdf.SetFont calls because go-pdf/fpdf emits a new
// "BT /F.. Tf ET" content-stream operator on every SetFont/SetFontSize call.
func (printer *pageRenderer) ensureFont(family string, size float64) {
	printer.ensureFontStyle(family, "", size)
}

func (printer *pageRenderer) ensureFontStyle(family, styleStr string, size float64) {
	if family == "" {
		family = printer.bodyFontName()
	}
	if family == "CodeMono" {
		if styleStr == "B" {
			if !printer.ensureCodeMonoFont("B") {
				styleStr = ""
				if !printer.ensureCodeMonoFont("") {
					family = "Unicode"
				}
			}
		} else if !printer.ensureCodeMonoFont("") {
			family = "Unicode"
		}
	} else if family == "UnicodeBold" {
		styleStr = ""
		if !printer.ensureUnicodeBoldFont() {
			family = "Unicode"
		}
	}
	if printer.activeFont == family && printer.activeFontStyle == styleStr && printer.activeFontSize == size {
		return
	}
	printer.pdf.SetFont(family, styleStr, size)
	printer.activeFont = family
	printer.activeFontStyle = styleStr
	printer.activeFontSize = size
}

func (printer *pageRenderer) contentX() float64 { return printer.margin + printer.leftInset }

func (printer *pageRenderer) contentWidth() float64 { return max(1, printer.width()-printer.leftInset) }

func (printer *pageRenderer) baseTextColor() (int, int, int) {
	if printer != nil && printer.hasBaseColor {
		return int(printer.baseColor[0]), int(printer.baseColor[1]), int(printer.baseColor[2])
	}
	return 41, 50, 56
}

func rgb(value uint32) (int, int, int) {
	return int(value >> 16 & 255), int(value >> 8 & 255), int(value & 255)
}

func (printer *pageRenderer) outputColor(role string, fallback uint32) (int, int, int) {
	if theme := printer.theme; theme != nil {
		switch role {
		case "code":
			fallback = theme.Code
		case "rule":
			fallback = theme.Rule
		case "muted":
			fallback = theme.Muted
		case "accent":
			fallback = theme.Accent
		case "quoteBar":
			fallback = theme.QuoteBar
		case "tableHead":
			fallback = theme.TableHead
		}
	}
	return rgb(fallback)
}

type registeredImage struct {
	name    string
	size    image.Point
	options fpdf.ImageOptions
}

type preparedImage struct {
	name          string
	width, height float64
	options       fpdf.ImageOptions
	align         string
}

func (prepared preparedImage) alignedX(left, available float64) float64 {
	switch prepared.align {
	case "center":
		return left + max(0, (available-prepared.width)/2)
	case "right":
		return left + max(0, available-prepared.width)
	}
	return left
}

type tableCell struct {
	header     bool
	align      string
	textHeight float64
	images     []preparedImage
	flow       *inlineFlow
}

type inlineStyle struct {
	bold, italic, code           bool
	underline, highlight, strike bool
	vertical                     int
	color                        [3]uint8
	hasColor                     bool
	bgColor                      [3]uint8
	hasBgColor                   bool
	link                         string
	internalLink                 int
}

type inlineGlyph struct {
	value        rune
	style        inlineStyle
	fontFamily   string
	fontStyle    string
	fauxBold     bool
	anchorID     int
	outline      *vectorrender.GlyphOutline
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
	pendingAnchorID int
}

func render(safeHTML, font []byte) ([]byte, error) {
	return renderDocument(safeHTML, font, nil, Options{})
}

func RenderIR(doc *docir.Document, font []byte, options Options) ([]byte, error) {
	if doc == nil || doc.Main == nil {
		return nil, errors.New("document IR has no main element")
	}
	clone := doc.CloneDOM()
	if clone.DocRoot == nil {
		clone.DocRoot = clone.Main
	}
	if len(doc.PDFBlocks) > 0 {
		options.sourceBlocks = make([]exporthtml.PDFBlock, len(doc.PDFBlocks))
		for i, block := range doc.PDFBlocks {
			options.sourceBlocks[i] = exporthtml.PDFBlock{Tag: block.Tag, Start: block.Start}
		}
	}
	var source []byte
	if doc.ContainsPageAlias {
		source = []byte("{nb}")
	}
	return renderDocumentNode(clone.DocRoot, clone.Main, source, font, exporthtmlVectors(doc.Vectors), doc.Images, options)
}

func exporthtmlVectors(items []docir.VectorItem) []exporthtml.Vector {
	if len(items) == 0 {
		return nil
	}
	vectors := make([]exporthtml.Vector, len(items))
	for i, item := range items {
		vectors[i] = exporthtml.Vector{Scene: item.Scene, Label: item.Label, Inline: item.Inline, Body: item.Body, Math: item.Math, Deferred: item.Deferred}
	}
	return vectors
}

// testHTMLParseHook, when non-nil, counts full-document HTML parses in the
// legacy render path.
var testHTMLParseHook func()

func renderDocument(safeHTML, font []byte, vectors []exporthtml.Vector, options Options) ([]byte, error) {
	if err := ValidatePrimaryFont(font); err != nil {
		return nil, err
	}
	if testHTMLParseHook != nil {
		testHTMLParseHook()
	}
	document, err := htmlnode.Parse(bytes.NewReader(safeHTML))
	if err != nil {
		return nil, err
	}
	main := findElement(document, atom.Main)
	if main == nil {
		return nil, errors.New("sanitized HTML has no main element")
	}
	return renderDocumentNode(document, main, safeHTML, font, vectors, nil, options)
}

func renderDocumentNode(document, main *htmlnode.Node, safeHTML, font []byte, vectors []exporthtml.Vector, assets map[string]docir.ImageAsset, options Options) ([]byte, error) {
	if err := ValidatePrimaryFont(font); err != nil {
		return nil, err
	}
	if options.Template.ExtraHTML != "" {
		extra, err := exporthtml.ExtraContent(options.Template.ExtraHTML, options.Title)
		if err != nil {
			return nil, err
		}
		main.AppendChild(extra)
	}
	normalizePDFBundledFontGlyphs(document)
	if options.FallbackEmoji {
		options.Title = replacePDFEmojis(options.Title)
		mapPDFText(document, replacePDFEmojis)
		vectors = sanitizePDFEmojiVectors(vectors)
	}
	if options.Repairs.CodepointLabels {
		options.Title = labelPDFCodepoints(options.Title)
		options.Template.Header = labelPDFCodepoints(options.Template.Header)
		options.Template.Footer = labelPDFCodepoints(options.Template.Footer)
		options.Template.Author = labelPDFCodepoints(options.Template.Author)
		mapPDFText(document, labelPDFCodepoints)
	}
	paper, err := options.paperName()
	if err != nil {
		return nil, err
	}
	pdf := fpdf.New("P", "mm", paper, "")
	layout := layoutForPreset(options.Preset)
	if paper != "A4" {
		layout.paperWidth, layout.paperHeight = pdf.GetPageSize()
	}
	if options.Proof != nil {
		*options.Proof = Proof{Width: layout.sheetWidth(), Height: layout.sheetHeight(), Images: make(map[string][]byte)}
		options.Proof.mapBlocks(main, options.sourceBlocks, options.Template.ExtraHTML != "")
	}
	if options.Proof != nil || len(options.Repairs.KeyLabels) > 0 {
		block := 0
		for n := main.FirstChild; n != nil; n = n.NextSibling {
			if n.Type != htmlnode.ElementNode || n == main.LastChild && options.Template.ExtraHTML != "" {
				continue
			}
			block++
			applyKeyLabels(n, options.Repairs.KeyLabels, options.Proof, block)
		}
	}
	docLang := options.Language
	if docLang == "" {
		docLang = editorcore.DetectDocumentLanguage(visible(main))
	}
	if docLang == "en" && options.Preset == "official" {
		layout.firstLineIndentEM = 0
	} else if docLang == "en" && options.Preset == "academic" {
		layout.firstLineIndentEM = 1.5
	}
	if options.AutoCaptionNumbers != nil {
		layout.autoCaptionNumbers = *options.AutoCaptionNumbers
	}
	useSerif := (options.Preset == "academic" || options.Preset == "official") &&
		len(options.SerifFont) > 0 &&
		validPDFTrueTypeFont(options.SerifFont)
	bodyFont := "Unicode"
	if useSerif {
		bodyFont = "SerifBody"
	}
	hasCodeMono := bundledMonoRegularValid()
	hasCodeMonoBold := hasCodeMono && bundledMonoBoldValid()
	hasUnicodeBold := len(options.BoldFont) > 0 && validPDFTrueTypeFont(options.BoldFont)
	var unicodeBoldCov *fontBMPCoverage
	if hasUnicodeBold {
		unicodeBoldCov = cachedBoldCoverageFor(options.BoldFont)
	}
	printer := pageRenderer{
		pdf:              pdf,
		proof:            options.Proof,
		repairs:          options.Repairs,
		keepWithFigures:  options.KeepWithFigures,
		pdfLayout:        layout,
		bodyFont:         bodyFont,
		hasCodeMono:      hasCodeMono,
		hasCodeMonoBold:  hasCodeMonoBold,
		hasUnicodeBold:   hasUnicodeBold,
		unicodeBoldFont:  options.BoldFont,
		unicodeBoldCov:   unicodeBoldCov,
		primaryFont:      font,
		serifFont:        options.SerifFont,
		cjkVisualSpacing: options.CJKVisualSpacing,
		punctOpts:        cjktype.OptionsForMode(options.PunctCompression),
		docLang:          docLang,
		assets:           assets,
	}
	if options.Theme != nil {
		theme := *options.Theme
		printer.theme = &theme
		printer.baseColor = [3]uint8{uint8(theme.Text >> 16), uint8(theme.Text >> 8), uint8(theme.Text)}
		printer.hasBaseColor = true
		if !math.IsNaN(theme.BodySize) && !math.IsInf(theme.BodySize, 0) && theme.BodySize > 0 {
			theme.BodySize = max(8, min(72, theme.BodySize))
			printer.bodySize = theme.BodySize * .75
		}
		if !math.IsNaN(theme.LineHeight) && !math.IsInf(theme.LineHeight, 0) && theme.LineHeight > 0 {
			printer.lineScale = printer.bodySize / .75 * .2646 * max(1, min(3, theme.LineHeight)) / 6
		}
		if !math.IsNaN(theme.ColumnWidth) && !math.IsInf(theme.ColumnWidth, 0) && theme.ColumnWidth > 0 {
			column := max(160, min(1920, theme.ColumnWidth))
			printer.margin = max(printer.margin, (printer.sheetWidth()-column*.2646)/2)
		}
	}
	if err := printer.applyCSS(options.Template.CSS); err != nil {
		return nil, err
	}
	if options.MarginMM > 0 {
		printer.margin, printer.topMargin, printer.bottomMargin = options.MarginMM, options.MarginMM, options.MarginMM
	}
	if options.BodyPt > 0 {
		printer.lineScale *= options.BodyPt / printer.bodySize
		printer.bodySize = options.BodyPt
	}
	if printer.width() < 30 || printer.height() < 40 {
		return nil, ErrLayout
	}
	printer.breakH1 = printer.breakH1 || options.Template.BreakH1
	if err := printer.validateTemplateRunningText(options.Template, options.Title); err != nil {
		return nil, err
	}
	pdf.SetMargins(printer.margin, printer.effectiveTop(), printer.margin)
	pdf.SetAutoPageBreak(true, printer.effectiveBottom())
	pdfTitle := strings.Join(strings.Fields(strings.ToValidUTF8(options.Title, "\uFFFD")), " ")
	if pdfTitle == "" {
		pdfTitle = "墨栈导出"
		if docLang == "en" {
			pdfTitle = "MarkStack Export"
		}
	}
	pdf.SetTitle(encodePDFUTF16BE(pdfTitle), false)
	pdf.SetCreator("MarkStack", true)
	if options.Template.Author != "" {
		pdf.SetAuthor(encodePDFUTF16BE(options.Template.Author), false)
	}
	if err := callPDF("PDF TrueType 字体载入失败", func() error {
		// fpdf v0.9.0's utf8FontFile.getMetrics appends onto a sub-slice of the
		// input font buffer when gid >= metricCount, which mutates the backing
		// array in place. Clone at the fpdf boundary so shared read-only font
		// caches (bundledfont.Load / SystemSerifFont) remain immutable and race-free.
		pdf.AddUTF8FontFromBytes("Unicode", "", bytes.Clone(font))
		if useSerif {
			pdf.AddUTF8FontFromBytes("SerifBody", "", bytes.Clone(options.SerifFont))
		}
		printer.ensureFont(printer.bodyFontName(), printer.bodySize)
		return pdf.Error()
	}); err != nil {
		return nil, err
	}
	printer.runningText(options, safeHTML, main, vectors)
	if err := printer.prepareVectors(main, vectors); err != nil {
		return nil, err
	}
	if err := printer.indexTOC(main, options.IncludeTOC); err != nil {
		return nil, err
	}
	printer.indexAnchors(main)
	autoContents := printer.toc != nil && printer.toc.auto
	var first *htmlnode.Node
	for first = main.FirstChild; first != nil && first.Type != htmlnode.ElementNode; first = first.NextSibling {
	}
	printer.addSheet(!autoContents && printer.figureSheets[first].landscape)
	if autoContents {
		if err := printer.drawTOC(); err != nil {
			return nil, err
		}
	}
	for child := main.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == htmlnode.ElementNode {
			sheet := printer.figureSheets[child]
			if sheet.landscape != printer.onLandscapeSheet() || sheet.reserve > 0 && pdf.GetY() > printer.effectiveTop()+.1 && pdf.GetY()+sheet.reserve > printer.bottom() {
				printer.addSheet(sheet.landscape)
			}
			// A request to move the body must take its heading with it. Apply
			// the break once, at the start of the pair.
			precededByHeading := printer.proofHeading
			printer.proofBlock++
			printer.proofHeading = headingLevel(child) > 0
			breakBefore := printer.repairs.Blocks[printer.proofBlock].BreakBefore
			movePair := printer.proofHeading && printer.repairs.Blocks[printer.proofBlock+1].BreakBefore
			if (breakBefore && !precededByHeading || movePair) && pdf.GetY() > printer.effectiveTop()+.1 {
				printer.addSheet(printer.onLandscapeSheet())
			}
		}
		if err := printer.block(child, 0); err != nil {
			return nil, err
		}
	}
	printer.proofBlock, printer.proofHeading = 0, false
	for sibling := main.NextSibling; sibling != nil; sibling = sibling.NextSibling {
		if sibling.Type == htmlnode.ElementNode && sibling.DataAtom == atom.Section {
			if printer.onLandscapeSheet() {
				printer.addSheet(false)
			}
			printer.keepRawHTMLHeading(sibling)
			if err := printer.block(sibling, 0); err != nil {
				return nil, err
			}
		}
	}
	if err := printer.finishTOC(); err != nil {
		return nil, err
	}
	printer.finishBookmarks()
	var output bytes.Buffer
	if err := callPDF("PDF 写出失败", func() error { return pdf.Output(&output) }); err != nil {
		return nil, err
	}
	if output.Len() > maxPDFBytes {
		return nil, ErrTooLarge
	}
	printer.proof.finish(pdf.PageCount())
	return output.Bytes(), nil
}

// encodePDFUTF16BE encodes s as a PDF UTF-16BE string with BOM (0xFE 0xFF),
// supporting non-BMP surrogate pairs and replacing invalid UTF-8 with U+FFFD
// (avoiding go-pdf/fpdf v0.9.0's 3-byte-only unchecked utf8toutf16 helper).
