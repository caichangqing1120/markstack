package exportpng

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/codehighlight"
	"markstack/internal/exporthtml"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/vectorrender"
)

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
	if r.loadImage == nil {
		if alt != "" {
			r.drawWrappedParagraph(x, w, 13.5, 21, r.pal.muted, "[图片: "+alt+"]")
			r.y += 8
		}
		return
	}
	decoded, ok := r.images[src]
	if !ok {
		data, _, err := markdownmedia.ReadLocalImage(src, r.loadImage)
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
