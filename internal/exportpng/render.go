package exportpng

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/bundledfont"
	"markstack/internal/docir"
	"markstack/internal/exporthtml"
	"markstack/internal/imagecodec"
	"markstack/internal/vectorrender"
)

func init() {
	vectorrender.SetFallbackFontLoader(bundledfont.Load)
}

var (
	ErrTooLarge = errors.New("PNG export exceeds size limit")

	colBackdrop   = color.NRGBA{R: 0xf1, G: 0xf5, B: 0xf9, A: 0xff}
	colCardBg     = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	colCardBorder = color.NRGBA{R: 0xe2, G: 0xe8, B: 0xf0, A: 0xff}
	colInk        = color.NRGBA{R: 0x1e, G: 0x29, B: 0x3b, A: 0xff}
	colMuted      = color.NRGBA{R: 0x64, G: 0x74, B: 0x8b, A: 0xff}
	colQuoteBar   = color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0xff}
	colQuoteBg    = color.NRGBA{R: 0xf8, G: 0xfa, B: 0xfc, A: 0xff}
	colCodeBg     = color.NRGBA{R: 0xf6, G: 0xf8, B: 0xfa, A: 0xff}
	colTableHead  = color.NRGBA{R: 0xf1, G: 0xf5, B: 0xf9, A: 0xff}
	colRule       = color.NRGBA{R: 0xd0, G: 0xd7, B: 0xde, A: 0xff}
	colAccent     = color.NRGBA{R: 0x09, G: 0x69, B: 0xda, A: 0xff}
)

type cardPalette struct {
	backdrop   color.NRGBA
	cardBg     color.NRGBA
	cardBorder color.NRGBA
	ink        color.NRGBA
	muted      color.NRGBA
	quoteBar   color.NRGBA
	quoteBg    color.NRGBA
	codeBg     color.NRGBA
	tableHead  color.NRGBA
	rule       color.NRGBA
	accent     color.NRGBA
	dark       bool
}

func defaultCardPalette() cardPalette {
	return cardPalette{
		backdrop:   colBackdrop,
		cardBg:     colCardBg,
		cardBorder: colCardBorder,
		ink:        colInk,
		muted:      colMuted,
		quoteBar:   colQuoteBar,
		quoteBg:    colQuoteBg,
		codeBg:     colCodeBg,
		tableHead:  colTableHead,
		rule:       colRule,
		accent:     colAccent,
	}
}

const (
	pngScale      = 2.0
	logicalWidth  = 880.0
	outerPad      = 28.0
	cardPad       = 36.0
	contentWidth  = logicalWidth - 2*outerPad - 2*cardPad
	maxPNGHeight  = 16384
	maxImageInput = imagecodec.MaxBytes
	maxOutput     = 32 << 20

	// MaxLogicalHeight is the maximum logical-pixel height (8192px, or 16384px at 2x scale)
	// before long PNG / share-card exports are vertically clamped.
	MaxLogicalHeight = float64(maxPNGHeight) / pngScale
)

// RenderResult holds encoded PNG bytes alongside height metadata so callers can
// warn users when rendered height exceeds MaxLogicalHeight and is truncated.
type RenderResult struct {
	PNG            []byte
	LogicalHeight  float64
	RenderedHeight float64
	Truncated      bool
}

// RenderMarkdown renders Markdown into a crisp 2x Retina long PNG card containing
// formatted text, CJK/ASCII glyphs, syntax-highlighted code blocks, tables,
// Mermaid/math vectors, and local raster images.
func RenderMarkdown(source []byte, loadImage func(string) ([]byte, error)) ([]byte, error) {
	return RenderMarkdownWithOptions(source, loadImage, Options{})
}

func RenderMarkdownWithOptions(source []byte, loadImage func(string) ([]byte, error), options Options) ([]byte, error) {
	res, err := RenderMarkdownResultWithOptions(source, loadImage, options)
	if err != nil {
		return nil, err
	}
	return res.PNG, nil
}

// RenderMarkdownResult behaves like RenderMarkdown and additionally reports
// unclamped/rendered logical heights and whether output was clamped at MaxLogicalHeight.
func RenderMarkdownResult(source []byte, loadImage func(string) ([]byte, error)) (RenderResult, error) {
	return RenderMarkdownResultWithOptions(source, loadImage, Options{})
}

func RenderMarkdownResultWithOptions(source []byte, loadImage func(string) ([]byte, error), options Options) (RenderResult, error) {
	doc, err := exporthtml.CompileFragmentIR(source, true)
	if err != nil {
		return RenderResult{}, err
	}
	return RenderIRResult(doc, loadImage, options)
}

// RenderIR renders a shared docir fragment document directly to PNG.
func RenderIR(doc *docir.Document, loadImage func(string) ([]byte, error), options Options) ([]byte, error) {
	result, err := RenderIRResult(doc, loadImage, options)
	return result.PNG, err
}

// RenderIRResult is RenderIR with height metadata.
func RenderIRResult(doc *docir.Document, loadImage func(string) ([]byte, error), options Options) (RenderResult, error) {
	if doc == nil || doc.Main == nil {
		return RenderResult{}, errors.New("PNG document IR has no main element")
	}
	clone := doc.CloneDOM()
	return renderPNGDOM(clone.Main, pngVectors(doc.Vectors), loadImage, options, doc.IsMarkdown)
}

func pngVectors(items []docir.VectorItem) []exporthtml.Vector {
	if len(items) == 0 {
		return nil
	}
	vectors := make([]exporthtml.Vector, len(items))
	for i, item := range items {
		vectors[i] = exporthtml.Vector{Scene: item.Scene, Label: item.Label, Inline: item.Inline, Body: item.Body, Math: item.Math, Deferred: item.Deferred}
	}
	return vectors
}

func RenderRichHTML(source []byte, loadImage func(string) ([]byte, error)) ([]byte, error) {
	return RenderRichHTMLWithOptions(source, loadImage, Options{})
}

func RenderRichHTMLWithOptions(source []byte, loadImage func(string) ([]byte, error), options Options) ([]byte, error) {
	result, err := RenderRichHTMLResultWithOptions(source, loadImage, options)
	return result.PNG, err
}

func RenderRichHTMLResult(source []byte, loadImage func(string) ([]byte, error)) (RenderResult, error) {
	return RenderRichHTMLResultWithOptions(source, loadImage, Options{})
}

func RenderRichHTMLResultWithOptions(source []byte, loadImage func(string) ([]byte, error), options Options) (RenderResult, error) {
	if len(source) > 16<<20 {
		return RenderResult{}, ErrTooLarge
	}
	if !utf8.Valid(source) {
		return RenderResult{}, errors.New("PNG export requires UTF-8")
	}
	return renderPNGFragment(source, nil, loadImage, options, false)
}

func renderPNGFragment(fragment []byte, vectors []exporthtml.Vector, loadImage func(string) ([]byte, error), options Options, markdown bool) (RenderResult, error) {
	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(fragment), parseCtx)
	if err != nil {
		return RenderResult{}, err
	}
	root := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	return renderPNGDOM(root, vectors, loadImage, options, markdown)
}

func renderPNGDOM(root *htmlnode.Node, vectors []exporthtml.Vector, loadImage func(string) ([]byte, error), options Options, markdown bool) (RenderResult, error) {
	column, bodySize, lineHeight, err := snapshotGeometry(options.Theme, contentWidth)
	if err != nil {
		return RenderResult{}, err
	}
	width := column + 2*outerPad + 2*cardPad
	if markdown {
		exporthtml.NormalizePublicationFootnoteBacklinks(root)
	}

	r := &pngRenderer{
		vectors:   vectors,
		loadImage: loadImage,
		images:    make(map[string]image.Image),
		pal:       snapshotPalette(options.Theme, defaultCardPalette()),
		bodySize:  bodySize, bodyLineHeight: lineHeight,
		y: outerPad + cardPad,
	}
	// Pass 1: measure height
	r.renderBlocks(root, outerPad+cardPad, column, "", color.NRGBA{}, 0)
	cardBottom := max(r.y+cardPad, outerPad+cardPad*2+40)
	unclampedLogicalH := cardBottom + outerPad
	truncated := unclampedLogicalH > MaxLogicalHeight
	totalLogicalH := min(unclampedLogicalH, MaxLogicalHeight)

	pxW := int(math.Ceil(width * pngScale))
	pxH := min(maxPNGHeight, max(120, int(math.Ceil(totalLogicalH*pngScale))))
	img := image.NewNRGBA(image.Rect(0, 0, pxW, pxH))
	fillSolid(img, r.pal.backdrop)

	cardX := outerPad * pngScale
	cardY := outerPad * pngScale
	cardW := (width - 2*outerPad) * pngScale
	cardH := float64(pxH) - 2*outerPad*pngScale
	vectorrender.FillRoundedRect(img, cardX-1, cardY-1, cardW+2, cardH+2, 15*pngScale, r.pal.cardBorder)
	vectorrender.FillRoundedRect(img, cardX, cardY, cardW, cardH, 14*pngScale, r.pal.cardBg)

	// Pass 2: draw onto img
	r.img = img
	r.y = outerPad + cardPad
	r.renderBlocks(root, outerPad+cardPad, column, "", color.NRGBA{}, 0)

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return RenderResult{}, err
	}
	if out.Len() > maxOutput {
		return RenderResult{}, ErrTooLarge
	}
	return RenderResult{
		PNG:            out.Bytes(),
		LogicalHeight:  unclampedLogicalH,
		RenderedHeight: totalLogicalH,
		Truncated:      truncated,
	}, nil
}

type pngRenderer struct {
	bodySize, bodyLineHeight float64
	img                      *image.NRGBA
	vectors                  []exporthtml.Vector
	loadImage                func(string) ([]byte, error)
	images                   map[string]image.Image
	pal                      cardPalette
	y                        float64
}

func normalizePNGBundledGlyphs(text string) string {
	if !strings.ContainsAny(text, "\u25b8\u25be\u2610\u2611") {
		return text
	}
	return pngBundledFontReplacer.Replace(text)
}

func peekPNGTaskCheckbox(li *htmlnode.Node) (checked bool, ok bool) {
	for c := li.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == htmlnode.TextNode && strings.TrimSpace(c.Data) == "" {
			continue
		}
		if c.Type == htmlnode.ElementNode && c.DataAtom == atom.Input && strings.EqualFold(attrVal(c, "type"), "checkbox") {
			return hasAttr(c, "checked"), true
		}
		if c.Type == htmlnode.ElementNode && c.DataAtom == atom.P {
			return peekPNGTaskCheckbox(c)
		}
		return false, false
	}
	return false, false
}

func trimLeadingTaskCheckboxText(text string) string {
	for _, p := range []string{"[x] ", "[ ] ", "[x]", "[ ]"} {
		if strings.HasPrefix(text, p) {
			return strings.TrimLeft(text[len(p):], " ")
		}
	}
	return text
}

func firstElementChild(parent *htmlnode.Node) *htmlnode.Node {
	if parent == nil {
		return nil
	}
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == htmlnode.ElementNode {
			return c
		}
	}
	return nil
}

func isSimpleInlineListItem(li *htmlnode.Node) bool {
	for c := li.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != htmlnode.ElementNode {
			continue
		}
		switch c.DataAtom {
		case atom.P, atom.Ul, atom.Ol, atom.Pre, atom.Blockquote, atom.Table, atom.Div, atom.Details, atom.Summary, atom.Hr, atom.Img:
			return false
		}
		if c.Data == "markstack-vector" {
			return false
		}
	}
	return true
}

func hasAttr(n *htmlnode.Node, key string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
}

func (r *pngRenderer) drawWrappedParagraph(x, maxW, size, lineH float64, c color.NRGBA, text string) {
	text = normalizePNGBundledGlyphs(text)
	lines := wrapTextLines(text, size, maxW)
	for _, line := range lines {
		if r.img != nil && line != "" {
			r.drawText(x, r.y+size, size, c, line)
		}
		r.y += lineH
	}
}

func (r *pngRenderer) drawText(x, baselineY, size float64, c color.NRGBA, text string) float64 {
	text = normalizePNGBundledGlyphs(text)
	if r.img == nil {
		return vectorrender.MeasureTextWidth(text, size*pngScale) / pngScale
	}
	return vectorrender.DrawTextOnImage(r.img, text, x*pngScale, baselineY*pngScale, size*pngScale, c) / pngScale
}

func (r *pngRenderer) fillRect(x, y, w, h float64, c color.NRGBA) {
	if r.img == nil || w <= 0 || h <= 0 {
		return
	}
	x0 := max(0, int(math.Round(x*pngScale)))
	y0 := max(0, int(math.Round(y*pngScale)))
	x1 := min(r.img.Bounds().Dx(), int(math.Round((x+w)*pngScale)))
	y1 := min(r.img.Bounds().Dy(), int(math.Round((y+h)*pngScale)))
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			r.img.SetNRGBA(px, py, c)
		}
	}
}

func (r *pngRenderer) inlineText(n *htmlnode.Node) string {
	var out strings.Builder
	var walk func(*htmlnode.Node)
	walk = func(cur *htmlnode.Node) {
		if cur.Type == htmlnode.TextNode {
			out.WriteString(cur.Data)
			return
		}
		if cur.Type == htmlnode.ElementNode && cur.DataAtom == atom.Input && strings.EqualFold(attrVal(cur, "type"), "checkbox") {
			if hasAttr(cur, "checked") {
				out.WriteString("[x] ")
			} else {
				out.WriteString("[ ] ")
			}
			return
		}
		if cur.Data == "markstack-vector" {
			if idx, err := strconv.Atoi(attrVal(cur, "data-index")); err == nil && idx >= 0 && idx < len(r.vectors) {
				if label := r.vectors[idx].Body; label != "" {
					out.WriteString(label)
				}
			}
			return
		}
		for ch := cur.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return strings.TrimSpace(strings.Join(strings.Fields(out.String()), " "))
}

func wrapTextLines(text string, size, maxW float64) []string {
	var out []string
	var cur strings.Builder
	curW := 0.0
	for _, ch := range text {
		if ch == '\n' {
			out = append(out, cur.String())
			cur.Reset()
			curW = 0
			continue
		}
		adv := vectorrender.MeasureTextWidth(string(ch), size*pngScale) / pngScale
		if cur.Len() > 0 && curW+adv > maxW {
			out = append(out, cur.String())
			cur.Reset()
			curW = 0
		}
		cur.WriteRune(ch)
		curW += adv
	}
	if cur.Len() > 0 || len(out) == 0 {
		out = append(out, cur.String())
	}
	return out
}

func headingFontSize(tag atom.Atom) float64 {
	switch tag {
	case atom.H1:
		return 25
	case atom.H2:
		return 20.5
	case atom.H3:
		return 17.5
	case atom.H4:
		return 15.5
	case atom.H5:
		return 14.5
	default:
		return 13.5
	}
}

func plainTextOf(n *htmlnode.Node) string {
	var out strings.Builder
	var walk func(*htmlnode.Node)
	walk = func(cur *htmlnode.Node) {
		if cur.Type == htmlnode.TextNode {
			out.WriteString(cur.Data)
			return
		}
		if cur.DataAtom == atom.Br {
			out.WriteByte('\n')
			return
		}
		for ch := cur.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return out.String()
}

func singleVectorChild(p *htmlnode.Node) *htmlnode.Node {
	var found *htmlnode.Node
	for c := p.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == htmlnode.TextNode && strings.TrimSpace(c.Data) == "" {
			continue
		}
		if found != nil || c.Type != htmlnode.ElementNode || c.Data != "markstack-vector" {
			return nil
		}
		found = c
	}
	return found
}

func singleImageChild(p *htmlnode.Node) *htmlnode.Node {
	var found *htmlnode.Node
	for c := p.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == htmlnode.TextNode && strings.TrimSpace(c.Data) == "" {
			continue
		}
		if found != nil || c.Type != htmlnode.ElementNode || c.DataAtom != atom.Img {
			return nil
		}
		found = c
	}
	return found
}

func attrVal(n *htmlnode.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hexNRGBA(hex string, fallback color.NRGBA) color.NRGBA {
	if len(hex) != 6 {
		return fallback
	}
	nibble := func(b byte) (uint8, bool) {
		switch {
		case b >= '0' && b <= '9':
			return b - '0', true
		case b >= 'a' && b <= 'f':
			return b - 'a' + 10, true
		case b >= 'A' && b <= 'F':
			return b - 'A' + 10, true
		default:
			return 0, false
		}
	}
	pair := func(hi, lo byte) (uint8, bool) {
		a, ok1 := nibble(hi)
		b, ok2 := nibble(lo)
		return a*16 + b, ok1 && ok2
	}
	r, ok1 := pair(hex[0], hex[1])
	g, ok2 := pair(hex[2], hex[3])
	b, ok3 := pair(hex[4], hex[5])
	if !ok1 || !ok2 || !ok3 {
		return fallback
	}
	return color.NRGBA{R: r, G: g, B: b, A: 0xff}
}

func fillSolid(img *image.NRGBA, c color.NRGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}
