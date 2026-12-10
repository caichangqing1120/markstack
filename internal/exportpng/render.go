package exportpng

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/codehighlight"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/vectorrender"
)

func init() {
	vectorrender.SetFallbackFontLoader(exportpdf.BundledFont)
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
	fragment, vectors, err := exporthtml.MarkdownFragmentWithVectors(source)
	if err != nil {
		return RenderResult{}, err
	}
	return renderPNGFragment(fragment, vectors, loadImage, options, true)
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
	column, bodySize, lineHeight, err := snapshotGeometry(options.Theme, contentWidth)
	if err != nil {
		return RenderResult{}, err
	}
	width := column + 2*outerPad + 2*cardPad
	parseCtx := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(bytes.NewReader(fragment), parseCtx)
	if err != nil {
		return RenderResult{}, err
	}
	root := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, n := range nodes {
		root.AppendChild(n)
	}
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

func (r *pngRenderer) renderBlocks(parent *htmlnode.Node, x, w float64, listPrefix string, barColor color.NRGBA, depth int) {
	if parent == nil {
		return
	}
	bodySize, lineHeight := r.bodySize, r.bodyLineHeight
	if bodySize == 0 {
		bodySize = 14.5
	}
	if lineHeight == 0 {
		lineHeight = 23
	}
	for n := parent.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == htmlnode.TextNode {
			text := strings.TrimSpace(n.Data)
			if text != "" {
				r.drawWrappedParagraph(x, w, bodySize, lineHeight, r.pal.ink, text)
				r.y += 10
			}
			continue
		}
		if n.Type != htmlnode.ElementNode {
			continue
		}
		if n.Data == "markstack-vector" {
			if idx, err := strconv.Atoi(attrVal(n, "data-index")); err == nil && idx >= 0 && idx < len(r.vectors) {
				r.drawVector(r.vectors[idx], x, w)
			}
			continue
		}
		switch n.DataAtom {
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			size := headingFontSize(n.DataAtom) * bodySize / 14.5
			text := r.inlineText(n)
			if listPrefix == "\x00task" && n == firstElementChild(parent) {
				text = trimLeadingTaskCheckboxText(text)
			}
			if text != "" {
				if r.y > outerPad+cardPad+4 {
					r.y += 8
				}
				r.drawWrappedParagraph(x, w, size, size*1.45, r.pal.ink, text)
				if n.DataAtom == atom.H1 || n.DataAtom == atom.H2 {
					r.fillRect(x, r.y+2, w, 1, r.pal.cardBorder)
					r.y += 10
				} else {
					r.y += 6
				}
			}
		case atom.P:
			if vNode := singleVectorChild(n); vNode != nil {
				if idx, err := strconv.Atoi(attrVal(vNode, "data-index")); err == nil && idx >= 0 && idx < len(r.vectors) {
					r.drawVector(r.vectors[idx], x, w)
					continue
				}
			}
			if imgNode := singleImageChild(n); imgNode != nil {
				r.drawImageNode(imgNode, x, w)
				continue
			}
			if r.drawMixedMedia(n, x, w, bodySize, lineHeight, r.pal.ink) {
				continue
			}
			text := r.inlineText(n)
			if listPrefix == "\x00task" && n == firstElementChild(parent) {
				text = trimLeadingTaskCheckboxText(text)
			}
			if text != "" {
				titleColor := r.pal.ink
				if barColor.A > 0 && attrVal(n, "class") == "callout-title" {
					titleColor = barColor
				}
				r.drawWrappedParagraph(x, w, bodySize, lineHeight, titleColor, text)
				r.y += 10
			}
		case atom.Blockquote:
			startY := r.y
			r.y += 4
			r.renderBlocks(n, x+18, max(80, w-18), "", r.pal.quoteBar, depth+1)
			r.fillRect(x, startY, 4, max(16, r.y-startY-6), r.pal.quoteBar)
			r.y += 6
		case atom.Div:
			bar := barColor
			if alert, ok := markdownsyntax.AlertClass(attrVal(n, "class")); ok {
				bar = color.NRGBA{R: alert.RGB[0], G: alert.RGB[1], B: alert.RGB[2], A: 0xff}
				startY := r.y
				if r.img != nil {
					vectorrender.FillRoundedRect(r.img, x*pngScale, startY*pngScale, w*pngScale, 28*pngScale, 6*pngScale, r.pal.quoteBg)
				}
				r.y += 6
				r.renderBlocks(n, x+16, max(80, w-24), "", bar, depth+1)
				r.fillRect(x, startY, 4, max(20, r.y-startY-4), bar)
				r.y += 8
			} else {
				r.renderBlocks(n, x, w, "", bar, depth+1)
			}
		case atom.Ul, atom.Ol:
			idx := 1
			for item := n.FirstChild; item != nil; item = item.NextSibling {
				if item.Type == htmlnode.ElementNode && item.DataAtom == atom.Li {
					bullet := "•"
					bulletIndent := 24.0
					isTask := false
					if n.DataAtom == atom.Ol {
						bullet = fmt.Sprintf("%d.", idx)
						idx++
					} else if checked, ok := peekPNGTaskCheckbox(item); ok {
						isTask = true
						if checked {
							bullet = "[x]"
						} else {
							bullet = "[ ]"
						}
						bulletIndent = 30.0
					}
					itemStart := r.y
					r.drawText(x+2, itemStart+15, 14, r.pal.muted, bullet)
					if isSimpleInlineListItem(item) {
						if r.drawMixedMedia(item, x+bulletIndent, max(80, w-bulletIndent), bodySize, lineHeight, r.pal.ink) {
							continue
						}
						text := r.inlineText(item)
						if isTask {
							text = trimLeadingTaskCheckboxText(text)
						}
						if text != "" {
							r.drawWrappedParagraph(x+bulletIndent, max(80, w-bulletIndent), bodySize, lineHeight, r.pal.ink, text)
							r.y += 6
						} else {
							r.y += lineHeight
						}
					} else {
						nextPrefix := bullet
						if isTask {
							nextPrefix = "\x00task"
						}
						r.renderBlocks(item, x+bulletIndent, max(80, w-bulletIndent), nextPrefix, barColor, depth+1)
					}
				}
			}
			r.y += 4
		case atom.Pre:
			r.drawCodeBlock(n, x, w)
		case atom.Table:
			r.drawTable(n, x, w)
		case atom.Hr:
			r.fillRect(x, r.y+6, w, 1, r.pal.rule)
			r.y += 18
		case atom.Details:
			r.renderBlocks(n, x, w, "", barColor, depth+1)
		case atom.Summary:
			if text := r.inlineText(n); text != "" {
				marker := "▶ "
				if n.Parent != nil && n.Parent.DataAtom == atom.Details {
					for _, a := range n.Parent.Attr {
						if strings.EqualFold(a.Key, "open") {
							marker = "▼ "
							break
						}
					}
				}
				r.drawWrappedParagraph(x, w, bodySize, lineHeight, r.pal.ink, marker+text)
				r.y += 6
			}
		case atom.Img:
			r.drawImageNode(n, x, w)
		}
	}
}

func (r *pngRenderer) drawCodeBlock(pre *htmlnode.Node, x, w float64) {
	var codeNode *htmlnode.Node
	for c := pre.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == htmlnode.ElementNode && c.DataAtom == atom.Code {
			codeNode = c
			break
		}
	}
	var lang, raw string
	if codeNode != nil {
		raw = plainTextOf(codeNode)
		for _, cls := range strings.Fields(attrVal(codeNode, "class")) {
			if strings.HasPrefix(cls, "language-") {
				lang = strings.TrimPrefix(cls, "language-")
				break
			}
		}
	} else {
		raw = plainTextOf(pre)
	}
	raw = strings.TrimRight(raw, "\r\n")
	if raw == "" {
		raw = " "
	}
	spans := codehighlight.Highlight(raw, lang)
	type coloredPart struct {
		text string
		c    color.NRGBA
	}
	lines := [][]coloredPart{{}}
	for _, sp := range spans {
		hex := sp.Hex
		if r.pal.dark {
			hex = darkSyntaxHex(hex)
		}
		c := hexNRGBA(hex, r.pal.ink)
		segs := strings.Split(sp.Text, "\n")
		for i, seg := range segs {
			if seg != "" {
				lines[len(lines)-1] = append(lines[len(lines)-1], coloredPart{seg, c})
			}
			if i+1 < len(segs) {
				lines = append(lines, nil)
			}
		}
	}
	lineH := 20.0
	boxH := float64(len(lines))*lineH + 22
	if r.img != nil {
		vectorrender.FillRoundedRect(r.img, x*pngScale, r.y*pngScale, w*pngScale, boxH*pngScale, 8*pngScale, r.pal.cardBorder)
		vectorrender.FillRoundedRect(r.img, (x+1)*pngScale, (r.y+1)*pngScale, (w-2)*pngScale, (boxH-2)*pngScale, 7*pngScale, r.pal.codeBg)
		curY := r.y + 11 + 14
		for _, lineParts := range lines {
			curX := x + 14
			for _, part := range lineParts {
				if curX >= x+w-14 {
					break
				}
				adv := r.drawText(curX, curY, 12.5, part.c, part.text)
				curX += adv
			}
			curY += lineH
		}
	}
	r.y += boxH + 12
}

func (r *pngRenderer) drawTable(tbl *htmlnode.Node, x, w float64) {
	type tableRow struct {
		header bool
		cells  []string
	}
	var rows []tableRow
	var collectRows func(*htmlnode.Node)
	collectRows = func(parent *htmlnode.Node) {
		for n := parent.FirstChild; n != nil; n = n.NextSibling {
			if n.Type != htmlnode.ElementNode {
				continue
			}
			if n.DataAtom == atom.Tr {
				var row tableRow
				for cell := n.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.DataAtom == atom.Th || cell.DataAtom == atom.Td {
						if cell.DataAtom == atom.Th {
							row.header = true
						}
						row.cells = append(row.cells, r.inlineText(cell))
					}
				}
				if len(row.cells) > 0 {
					rows = append(rows, row)
				}
				continue
			}
			collectRows(n)
		}
	}
	collectRows(tbl)
	if len(rows) == 0 {
		return
	}
	cols := 0
	for _, row := range rows {
		cols = max(cols, len(row.cells))
	}
	if cols == 0 {
		return
	}
	colW := w / float64(cols)
	for rowIdx, row := range rows {
		rowH := 32.0
		if r.img != nil {
			if row.header {
				r.fillRect(x, r.y, w, rowH, r.pal.tableHead)
			}
			r.fillRect(x, r.y+rowH-1, w, 1, r.pal.cardBorder)
			if rowIdx == 0 {
				r.fillRect(x, r.y, w, 1, r.pal.cardBorder)
			}
			for colIdx := range cols {
				cellX := x + float64(colIdx)*colW
				r.fillRect(cellX, r.y, 1, rowH, r.pal.cardBorder)
				if colIdx < len(row.cells) {
					r.drawText(cellX+10, r.y+21, 13, r.pal.ink, row.cells[colIdx])
				}
			}
			r.fillRect(x+w-1, r.y, 1, rowH, r.pal.cardBorder)
		}
		r.y += rowH
	}
	r.y += 12
}

func (r *pngRenderer) drawVector(vec exporthtml.Vector, x, w float64) {
	if vec.Scene.Width <= 0 || vec.Scene.Height <= 0 {
		if vec.Label != "" {
			r.drawWrappedParagraph(x, w, 13.5, 21, r.pal.muted, "["+vec.Label+"]")
			r.y += 8
		}
		return
	}
	fit := min(1.0, w/vec.Scene.Width)
	drawW := vec.Scene.Width * fit
	drawH := vec.Scene.Height * fit
	drawX := x + max(0, (w-drawW)/2)
	// DrawOn scales its origin too; remove fit from the page translation.
	if r.pal.dark {
		if r.img != nil {
			plateX := max(x, drawX-12)
			plateW := min(w, drawW+24)
			vectorrender.FillRoundedRect(r.img, plateX*pngScale, r.y*pngScale, plateW*pngScale, (drawH+16)*pngScale, 8*pngScale, color.NRGBA{R: 0xf8, G: 0xfa, B: 0xfc, A: 0xff})
		}
		if r.img != nil {
			vec.Scene.DrawOn(r.img, drawX/fit, (r.y+8)/fit, pngScale*fit)
		}
		r.y += drawH + 28
		return
	}
	if r.img != nil {
		vec.Scene.DrawOn(r.img, drawX/fit, r.y/fit, pngScale*fit)
	}
	r.y += drawH + 12
}

func (r *pngRenderer) drawImageNode(node *htmlnode.Node, x, w float64) {
	src := attrVal(node, "src")
	alt := attrVal(node, "alt")
	if r.loadImage == nil || src == "" || strings.HasPrefix(src, "/") || strings.ContainsAny(src, "\\:\x00\r\n\t") || path.Clean(src) != src {
		if alt != "" {
			r.drawWrappedParagraph(x, w, 13.5, 21, r.pal.muted, "[图片: "+alt+"]")
			r.y += 8
		}
		return
	}
	decoded, ok := r.images[src]
	if !ok {
		data, err := r.loadImage(src)
		if err != nil || len(data) == 0 || len(data) > maxImageInput {
			r.images[src] = nil
		} else {
			img, _, err := imagecodec.Decode(data)
			if err == nil {
				r.images[src] = img
				decoded = img
			} else {
				r.images[src] = nil
			}
		}
	}
	if decoded == nil || decoded.Bounds().Dx() <= 0 || decoded.Bounds().Dy() <= 0 {
		if alt != "" {
			r.drawWrappedParagraph(x, w, 13.5, 21, r.pal.muted, "[图片: "+alt+"]")
			r.y += 8
		}
		return
	}
	sw, sh := float64(decoded.Bounds().Dx()), float64(decoded.Bounds().Dy())
	attrs := markdownmedia.ReadAttributes(attrVal(node, "title"), attrVal(node, "width"), attrVal(node, "align"))
	drawW := attrs.DisplayWidth(sw, w)
	drawH := sh * drawW / sw
	drawX := x + max(0, (w-drawW)/2)
	if attrs.Align == "left" {
		drawX = x
	} else if attrs.Align == "right" {
		drawX = x + max(0, w-drawW)
	}
	if r.img != nil {
		dstX0 := int(math.Round(drawX * pngScale))
		dstY0 := int(math.Round(r.y * pngScale))
		dstW := max(1, int(math.Round(drawW*pngScale)))
		dstH := max(1, int(math.Round(drawH*pngScale)))
		b := decoded.Bounds()
		for dy := range dstH {
			sy := b.Min.Y + (dy*b.Dy())/dstH
			py := dstY0 + dy
			if py < 0 || py >= r.img.Bounds().Dy() {
				continue
			}
			for dx := range dstW {
				sx := b.Min.X + (dx*b.Dx())/dstW
				px := dstX0 + dx
				if px < 0 || px >= r.img.Bounds().Dx() {
					continue
				}
				pixel := decoded.At(sx, sy)
				red, green, blue, alpha := pixel.RGBA()
				if alpha == 0xffff {
					r.img.Set(px, py, pixel)
				} else if alpha > 0 {
					background := r.img.NRGBAAt(px, py)
					remain := uint32(0xffff) - alpha
					r.img.SetNRGBA(px, py, color.NRGBA{R: uint8((red + uint32(background.R)*257*remain/0xffff) >> 8), G: uint8((green + uint32(background.G)*257*remain/0xffff) >> 8), B: uint8((blue + uint32(background.B)*257*remain/0xffff) >> 8), A: 255})
				}
			}
		}
	}
	r.y += drawH + 12
}

var pngBundledFontReplacer = strings.NewReplacer(
	"\u25b8", "▶",
	"\u25be", "▼",
	"\u2610", "[ ]",
	"\u2611", "[x]",
)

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
