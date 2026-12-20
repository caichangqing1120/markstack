package exportpdf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"markstack/internal/bundledfont"
	"markstack/internal/cjktype"
	"markstack/internal/editorcore"
	"markstack/internal/exporthtml"
	"markstack/internal/vectorrender"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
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
	var blocks *[]exporthtml.PDFBlock
	if options.Proof != nil {
		blocks = &options.sourceBlocks
	}
	safe, vectors, err := exporthtml.MarkdownForPDFSourcesOnly(source, loadImage, blocks)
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
	printStyle
	proof            *Proof
	repairs          Repairs
	proofBlock       int
	proofHeading     bool
	keepWithFigures  bool
	headingFigure    *htmlnode.Node
	headingImage     preparedImage
	captionSpace     float64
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
	adam7Images      map[string]registeredImage
	vectors          []pdfVector
	outlineLevels    []int
	bookmarks        []headingBookmark
	figureSheets     map[*htmlnode.Node]figureSheet
	toc              *tableOfContents
	leftInset        float64
	baseColor        [3]uint8
	theme            *exporthtml.ThemeSnapshot
	hasBaseColor     bool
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

func renderDocument(safeHTML, font []byte, vectors []exporthtml.Vector, options Options) ([]byte, error) {
	if err := ValidatePrimaryFont(font); err != nil {
		return nil, err
	}
	document, err := htmlnode.Parse(bytes.NewReader(safeHTML))
	if err != nil {
		return nil, err
	}
	main := findElement(document, atom.Main)
	if main == nil {
		return nil, errors.New("sanitized HTML has no main element")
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
func encodePDFUTF16BE(s string) string {
	units := utf16.Encode([]rune(strings.ToValidUTF8(s, "\uFFFD")))
	buf := make([]byte, 2+len(units)*2)
	buf[0], buf[1] = 0xFE, 0xFF
	for i, u := range units {
		binary.BigEndian.PutUint16(buf[2+i*2:], u)
	}
	return string(buf)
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

type UnsupportedCharacter rune

func (character UnsupportedCharacter) Error() string {
	return fmt.Sprintf("PDF 导出不支持字符 U+%04X", rune(character))
}

func validatePDFText(value string) error {
	for _, character := range value {
		if character > 0xFFFF {
			return UnsupportedCharacter(character)
		}
	}
	return nil
}

func (printer *pageRenderer) validateOrResolveRune(r rune) (*vectorrender.GlyphOutline, error) {
	if r <= 0xFFFF {
		return nil, nil
	}
	if outline, ok := printer.resolveSupplementaryRune(r); ok {
		return outline, nil
	}
	return nil, UnsupportedCharacter(r)
}

func (printer *pageRenderer) validateText(value string) error {
	for _, r := range value {
		if _, err := printer.validateOrResolveRune(r); err != nil {
			return err
		}
	}
	return nil
}

func (printer *pageRenderer) validateTemplateRunningText(tpl PageTemplate, title string) error {
	for _, pattern := range []string{tpl.Header, tpl.Footer} {
		size := int64(len(pattern))
		size += int64(strings.Count(pattern, "{{author}}")) * int64(len(tpl.Author))
		size += int64(strings.Count(pattern, "{{title}}")) * int64(len(title))
		if size > 1<<20 {
			return ErrTooLarge
		}
	}
	return printer.validateText(tpl.Header + tpl.Footer + tpl.Author)
}

// Preserve the exact code point in printable ASCII. Never modify Markdown,
// HTML attributes (including link targets), or the user's font preferences.
func labelPDFCodepoints(value string) string {
	var out strings.Builder
	last := 0
	for pos, character := range value {
		if character > 0xFFFF {
			out.WriteString(value[last:pos])
			fmt.Fprintf(&out, "[U+%04X]", character)
			last = pos + 4 // Supplementary characters use four UTF-8 bytes.
		}
	}
	if last == 0 {
		return value
	}
	out.WriteString(value[last:])
	return out.String()
}

func mapPDFText(node *htmlnode.Node, transform func(string) string) {
	if node == nil {
		return
	}
	if node.Type == htmlnode.TextNode {
		node.Data = transform(node.Data)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		mapPDFText(child, transform)
	}
}

var pdfBundledFontReplacer = strings.NewReplacer(
	"\u25b8", "▶",
	"\u25be", "▼",
	"\u2610", "[ ]",
	"\u2611", "[x]",
)

// normalizePDFBundledFontGlyphs maps disclosure and checkbox glyphs absent from
// bundled NotoSansSC-Regular.ttf (U+25B8, U+25BE, U+2610, U+2611) to glyphs
// present in NotoSansSC so PDF exports never render .notdef tofu boxes.
func normalizePDFBundledFontGlyphs(node *htmlnode.Node) {
	if node == nil {
		return
	}
	if node.Type == htmlnode.TextNode && strings.ContainsAny(node.Data, "\u25b8\u25be\u2610\u2611") {
		node.Data = pdfBundledFontReplacer.Replace(node.Data)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		normalizePDFBundledFontGlyphs(child)
	}
}

func isPDFTaskListItem(li *htmlnode.Node) bool {
	for c := li.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == htmlnode.TextNode {
			trimmed := strings.TrimLeft(c.Data, " \t\r\n")
			if trimmed == "" {
				continue
			}
			return strings.HasPrefix(trimmed, "[ ] ") || strings.HasPrefix(trimmed, "[x] ") || trimmed == "[ ]" || trimmed == "[x]"
		}
		if c.Type == htmlnode.ElementNode && c.DataAtom == atom.P {
			return isPDFTaskListItem(c)
		}
		return false
	}
	return false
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
	if err := printer.validateText(value); err != nil {
		return err
	}
	if containsSupplementaryRune(value) {
		size, _ := printer.pdf.GetFontSize()
		flow := inlineFlow{printer: printer, fontFamily: printer.activeFont, x: printer.pdf.GetX(), limit: max(1, width), size: size}
		for _, r := range value {
			flow.add(r, inlineStyle{})
		}
		flow.flush(false)
		return printer.pdf.Error()
	}
	printer.recordLines(value, width, lineHeight, fill)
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
	r, g, b := printer.baseTextColor()
	printer.pdf.SetTextColor(r, g, b)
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
				parts.WriteString(printer.vectorText(body))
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
	printer.bookmarks = append(printer.bookmarks, headingBookmark{title, bookmarkLevel, printer.pdf.PageNo(), printer.pdf.GetY()})
}

func (printer *pageRenderer) block(node *htmlnode.Node, depth int) error {
	if node.Type != htmlnode.ElementNode {
		return nil
	}
	if vector := printer.vector(node); vector != nil {
		printer.vectorBlock(node, vector)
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
		return printer.list(node, depth)
	case atom.Blockquote:
		return printer.blockquote(node, depth)
	case atom.Details:
		if err := printer.blocks(node, depth); err != nil {
			return err
		}
		printer.pdf.Ln(2)
	case atom.Summary:
		prefix := "▶ "
		if node.Parent != nil && node.Parent.DataAtom == atom.Details {
			for _, attr := range node.Parent.Attr {
				if strings.EqualFold(attr.Key, "open") {
					prefix = "▼ "
					break
				}
			}
		}
		var children []*htmlnode.Node
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			children = append(children, c)
		}
		return printer.renderInlineNodes(children, printer.contentX(), printer.contentWidth(), printer.bodySize, prefix, 1.5, inlineStyle{bold: true})
	case atom.Pre:
		return printer.renderPreBlock(node)
	case atom.Table:
		return printer.table(node)
	case atom.Div:
		if handled, err := printer.callout(node); handled {
			return err
		}
		return printer.blocks(node, depth)
	case atom.Img:
		return printer.standaloneImage(node)
	case atom.Hr:
		if printer.pdf.GetY()+8 > printer.bottom() {
			printer.pdf.AddPage()
		}
		printer.pdf.Ln(3)
		y := printer.pdf.GetY()
		printer.pdf.SetDrawColor(printer.outputColor("rule", 0xdce2e6))
		printer.pdf.SetLineWidth(0.2)
		printer.rule(printer.contentX(), y, printer.sheetWidth()-printer.margin, y)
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

func (printer *pageRenderer) paragraphIndent() float64 {
	if printer.leftInset == 0 && printer.firstLineIndentEM > 0 {
		return printer.firstLineIndentEM * printer.bodySize * 0.352778
	}
	return 0
}

func (printer *pageRenderer) paragraph(node *htmlnode.Node) error {
	if img := standaloneImageChild(node); img != nil {
		return printer.standaloneImage(img)
	}
	plain := true
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != htmlnode.TextNode && child.DataAtom != atom.Br {
			plain = false
			break
		}
	}
	indentMM := printer.paragraphIndent()
	bodyText := visible(node)
	hasNonASCII := false
	for i := 0; i < len(bodyText); i++ {
		if bodyText[i] >= 0x80 {
			hasNonASCII = true
			break
		}
	}
	useCJKFlow := indentMM > 0 || (hasNonASCII && (printer.cjkVisualSpacing || printer.punctOpts.Mode != cjktype.ModeOff))
	balance := (printer.repairs.BalanceParagraphs || printer.repairs.Blocks[printer.proofBlock].Balance) && len(bodyText) < 128<<10 && findElement(node, atom.Img) == nil && !printer.hasVector(node)
	if plain && !useCJKFlow && !balance && !containsSupplementaryRune(bodyText) {
		return printer.text(bodyText, printer.bodySize, 6*printer.lineScale, 3)
	}
	flow := inlineFlow{
		printer:         printer,
		x:               printer.contentX(),
		limit:           printer.contentWidth(),
		size:            printer.bodySize,
		firstLineIndent: indentMM,
		measureOnly:     balance,
	}
	return flow.render(node, "", 3)
}

func (printer *pageRenderer) formatted(node *htmlnode.Node, x, width, size float64, prefix string, after float64) error {
	return printer.formattedWithFirstLine(node, x, width, size, prefix, after, nil)
}

func (printer *pageRenderer) formattedWithFirstLine(node *htmlnode.Node, x, width, size float64, prefix string, after float64, onFirstLine func()) error {
	flow := inlineFlow{printer: printer, x: x, limit: width, size: size, onFirstLine: onFirstLine}
	return flow.render(node, prefix, after)
}

func (printer *pageRenderer) isBlockNode(node *htmlnode.Node) bool {
	if node == nil || node.Type != htmlnode.ElementNode {
		return false
	}
	if node.Data == "markstack-toc" {
		return true
	}
	if vector := printer.vector(node); vector != nil {
		return !vector.inline
	}
	switch node.DataAtom {
	case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
		atom.Ul, atom.Ol, atom.Blockquote, atom.Pre, atom.Table,
		atom.Div, atom.Hr, atom.Section, atom.Article, atom.Details,
		atom.Summary, atom.Figure, atom.Figcaption:
		return true
	}
	return false
}

func (printer *pageRenderer) renderInlineNodes(nodes []*htmlnode.Node, x, width, size float64, prefix string, after float64, baseStyle inlineStyle) error {
	return printer.renderInlineNodesWithFirstLine(nodes, x, width, size, prefix, after, baseStyle, nil)
}

func (printer *pageRenderer) renderInlineNodesWithFirstLine(nodes []*htmlnode.Node, x, width, size float64, prefix string, after float64, baseStyle inlineStyle, onFirstLine func()) error {
	// Trim trailing whitespace-only text nodes so tight lists/quotes don't emit blank lines before nested blocks.
	for len(nodes) > 0 && nodes[len(nodes)-1].Type == htmlnode.TextNode && strings.TrimSpace(nodes[len(nodes)-1].Data) == "" {
		nodes = nodes[:len(nodes)-1]
	}
	flow := inlineFlow{printer: printer, x: x, limit: max(1, width), size: size, onFirstLine: onFirstLine}
	printer.ensureFont(flow.glyphFont(baseStyle), size)
	for _, value := range prefix {
		flow.add(value, baseStyle)
	}
	for i, child := range nodes {
		if i == len(nodes)-1 && child.Type == htmlnode.TextNode {
			trimmed := strings.TrimRight(child.Data, "\r\n")
			if err := printer.validateText(trimmed); err != nil {
				return err
			}
			for _, value := range trimmed {
				flow.add(value, baseStyle)
			}
			continue
		}
		if err := flow.collect(child, baseStyle); err != nil {
			return err
		}
	}
	flow.flush(false)
	if flow.content {
		printer.pdf.Ln(after)
	}
	return printer.pdf.Error()
}

func (printer *pageRenderer) list(node *htmlnode.Node, depth int) error {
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
		} else if isPDFTaskListItem(child) {
			prefix = ""
		}
		if err := printer.listItem(child, prefix, depth); err != nil {
			return err
		}
	}
	if depth == 0 {
		printer.pdf.Ln(3)
	}
	return printer.pdf.Error()
}

func (printer *pageRenderer) listItem(item *htmlnode.Node, prefix string, depth int) error {
	pendingPrefix := prefix
	var onFirstLine func()
	if anchorID := printer.nodeAnchorID(item); anchorID > 0 {
		onFirstLine = func() {
			printer.markAnchorID(anchorID, printer.pdf.GetY(), printer.pdf.PageNo())
		}
	}
	takeFirstLine := func() func() {
		fn := onFirstLine
		onFirstLine = nil
		return fn
	}
	var inlineRun []*htmlnode.Node
	flushInline := func(after float64) error {
		if len(inlineRun) == 0 {
			return nil
		}
		err := printer.renderInlineNodesWithFirstLine(inlineRun, printer.contentX(), printer.contentWidth(), printer.bodySize, pendingPrefix, after, inlineStyle{}, takeFirstLine())
		pendingPrefix = ""
		inlineRun = inlineRun[:0]
		return err
	}
	hasMoreContent := func(from *htmlnode.Node) bool {
		for s := from; s != nil; s = s.NextSibling {
			if s.Type == htmlnode.TextNode && strings.TrimSpace(s.Data) == "" {
				continue
			}
			return true
		}
		return false
	}
	for child := item.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == htmlnode.TextNode && len(inlineRun) == 0 && strings.TrimSpace(child.Data) == "" {
			continue
		}
		if printer.isBlockNode(child) {
			if err := flushInline(0); err != nil {
				return err
			}
			if child.DataAtom == atom.P && pendingPrefix != "" {
				after := 0.0
				if hasMoreContent(child.NextSibling) {
					after = 1.5
				}
				if err := printer.formattedWithFirstLine(child, printer.contentX(), printer.contentWidth(), printer.bodySize, pendingPrefix, after, takeFirstLine()); err != nil {
					return err
				}
				pendingPrefix = ""
				continue
			}
			if pendingPrefix != "" {
				if err := printer.renderInlineNodesWithFirstLine(nil, printer.contentX(), printer.contentWidth(), printer.bodySize, strings.TrimRight(pendingPrefix, " "), 0, inlineStyle{}, takeFirstLine()); err != nil {
					return err
				}
				pendingPrefix = ""
			}
			if fn := takeFirstLine(); fn != nil {
				fn()
			}
			prevInset := printer.leftInset
			printer.leftInset = min(prevInset+6, printer.width()/2)
			err := printer.block(child, depth+1)
			printer.leftInset = prevInset
			if err != nil {
				return err
			}
			continue
		}
		inlineRun = append(inlineRun, child)
	}
	if err := flushInline(0); err != nil {
		return err
	}
	if pendingPrefix != "" {
		return printer.renderInlineNodesWithFirstLine(nil, printer.contentX(), printer.contentWidth(), printer.bodySize, strings.TrimRight(pendingPrefix, " "), 0, inlineStyle{}, takeFirstLine())
	}
	if fn := takeFirstLine(); fn != nil {
		fn()
	}
	return nil
}

func (printer *pageRenderer) blockquote(node *htmlnode.Node, depth int) error {
	pdf := printer.pdf
	if pdf.GetY()+6*printer.lineScale > printer.bottom() {
		pdf.AddPage()
	}
	firstPage, firstY := pdf.PageNo(), pdf.GetY()
	barX := printer.contentX() + 1
	prevInset := printer.leftInset
	prevColor, prevHasColor := printer.baseColor, printer.hasBaseColor
	printer.leftInset = min(prevInset+7, printer.width()/2)
	printer.baseColor, printer.hasBaseColor = [3]uint8{88, 100, 106}, true
	if printer.theme != nil {
		value := printer.theme.Muted
		printer.baseColor = [3]uint8{uint8(value >> 16), uint8(value >> 8), uint8(value)}
	}
	defer func() {
		printer.leftInset = prevInset
		printer.baseColor, printer.hasBaseColor = prevColor, prevHasColor
	}()

	var inlineRun []*htmlnode.Node
	flushInline := func(after float64) error {
		if len(inlineRun) == 0 {
			return nil
		}
		err := printer.renderInlineNodes(inlineRun, printer.contentX(), printer.contentWidth(), printer.bodySize, "", after, inlineStyle{})
		inlineRun = inlineRun[:0]
		return err
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == htmlnode.TextNode && len(inlineRun) == 0 && strings.TrimSpace(child.Data) == "" {
			continue
		}
		if printer.isBlockNode(child) {
			if err := flushInline(2); err != nil {
				return err
			}
			if err := printer.block(child, depth+1); err != nil {
				return err
			}
			continue
		}
		inlineRun = append(inlineRun, child)
	}
	if err := flushInline(0); err != nil {
		return err
	}

	lastPage, lastY := pdf.PageNo(), pdf.GetY()
	barBottom := lastY
	if last := lastElementChild(node); last != nil && last.DataAtom == atom.P {
		if lastPage == firstPage {
			barBottom = max(firstY, lastY-3)
		} else {
			barBottom = max(printer.effectiveTop(), lastY-3)
		}
	}
	pdf.SetDrawColor(printer.outputColor("quoteBar", 0x76a2b6))
	pdf.SetLineWidth(0.7)
	for page := firstPage; page <= lastPage; page++ {
		pdf.SetPage(page)
		top, bottom := printer.effectiveTop(), printer.bottom()
		if page == firstPage {
			top = firstY
		}
		if page == lastPage {
			bottom = barBottom
		}
		if bottom > top {
			printer.rule(barX, top, barX, bottom)
		}
	}
	pdf.SetPage(lastPage)
	printer.activeFont = ""
	pdf.SetXY(barX-1, barBottom)
	pdf.Ln(3)
	return pdf.Error()
}

func lastElementChild(node *htmlnode.Node) *htmlnode.Node {
	for c := node.LastChild; c != nil; c = c.PrevSibling {
		if c.Type == htmlnode.ElementNode {
			return c
		}
	}
	return nil
}

func nextElementSibling(node *htmlnode.Node) *htmlnode.Node {
	for s := node.NextSibling; s != nil; s = s.NextSibling {
		if s.Type == htmlnode.ElementNode {
			return s
		}
	}
	return nil
}
