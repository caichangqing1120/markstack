package exportpdf

import (
	"strconv"
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type tocHeading struct {
	title           string
	level, id, page int
}

type headingBookmark struct {
	title       string
	level, page int
	y           float64
}

// fpdf encodes all bookmark destinations against the final sheet height.
// Offset each Y by the difference to the page it actually targets.
func (printer *pageRenderer) finishBookmarks() {
	if len(printer.bookmarks) == 0 {
		return
	}
	pdf := printer.pdf
	last := pdf.PageNo()
	defer pdf.SetPage(last)
	printer.ensureFont("Unicode", printer.bodySize)
	_, lastHeight := pdf.GetPageSize()
	for _, entry := range printer.bookmarks {
		_, height, _ := pdf.PageSize(entry.page)
		pdf.SetPage(entry.page)
		y := entry.y + lastHeight - height
		// -1 is fpdf's sentinel for the current cursor position.
		if y == -1 {
			y = -1.00001
		}
		pdf.Bookmark(entry.title, entry.level, y)
	}
}

type tocNumber struct {
	heading *tocHeading
	page    int
	y       float64
}

type tableOfContents struct {
	auto     bool
	headings []*tocHeading
	byNode   map[*htmlnode.Node]*tocHeading
	numbers  []tocNumber
}

func headingLevel(node *htmlnode.Node) int {
	switch node.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return int(node.Data[1] - '0')
	}
	return 0
}

func (printer *pageRenderer) headingSize(level int) float64 {
	if size := printer.headingSizes[level-1]; size > 0 {
		return size
	}
	return [...]float64{24, 19, 16, 14, 12, 11}[level-1] * printer.headingScale
}

func (printer *pageRenderer) headingHeight(level int) float64 {
	return printer.headingSize(level) * .48 * printer.lineScale
}

func (printer *pageRenderer) heading(node *htmlnode.Node) error {
	level := headingLevel(node)
	if level == 1 && printer.breakH1 && printer.pdf.GetY() > printer.effectiveTop()+.1 {
		printer.addSheet(printer.onLandscapeSheet())
	}
	if color := printer.headingColors[level-1]; color != nil {
		old, active := printer.baseColor, printer.hasBaseColor
		printer.baseColor, printer.hasBaseColor = *color, true
		defer func() { printer.baseColor, printer.hasBaseColor = old, active }()
	}
	centered := false
	for _, attribute := range node.Attr {
		centered = centered || attribute.Key == "class" && attribute.Val == "markstack-centered-heading"
	}
	title := printer.headingOutlineTitle(node)
	if err := printer.validateText(title); err != nil {
		return err
	}
	size := printer.headingSize(level)
	printer.pdf.Ln(3)
	mark := func() {
		printer.addHeadingBookmark(level, title)
		if printer.toc != nil {
			if entry := printer.toc.byNode[node]; entry != nil {
				entry.page = printer.pdf.PageNo()
				printer.pdf.SetLink(entry.id, printer.pdf.GetY(), entry.page)
				if printer.anchors != nil {
					printer.anchors.marked[entry.id] = true
				}
			}
		}
		printer.markAnchorNode(node)
	}
	if title == "" && !printer.hasVector(node) {
		return printer.pdf.Error()
	}
	headingH, err := printer.measureHeading(node, printer.contentWidth())
	if err != nil {
		return err
	}
	// Keep-with-next orphan protection: avoid stranding a heading alone at the bottom of a page.
	needed := headingH
	if next := nextElementSibling(node); title != "" && next != nil {
		following := 6 * printer.lineScale
		if next.DataAtom == atom.P && (printer.repairs.BalanceParagraphs || printer.repairs.Blocks[printer.proofBlock+1].Balance) {
			// A balanced three-line paragraph cannot split without a lone line.
			up, down := printer.inlineMetrics(printer.bodySize)
			following = 3 * (up + down)
		}
		if printer.keepWithFigures || printer.repairs.Blocks[printer.proofBlock].BreakBefore || printer.repairs.Blocks[printer.proofBlock+1].BreakBefore {
			figure, err := printer.followingFigureHeight(next)
			if err != nil {
				return err
			}
			following = max(following, figure)
		}
		needed += 2 + following
	}
	if printer.pdf.GetY() > printer.effectiveTop()+4 && printer.pdf.GetY()+needed > printer.bottom() {
		printer.addSheet(printer.onLandscapeSheet())
	}
	flow := inlineFlow{printer: printer, fontFamily: "Unicode", x: printer.contentX(), limit: printer.contentWidth(), size: size, onFirstLine: mark, center: centered}
	return flow.renderWithStyle(node, "", 2, inlineStyle{bold: true})
}

func (printer *pageRenderer) followingFigureHeight(next *htmlnode.Node) (float64, error) {
	paragraph := next.DataAtom == atom.P
	if paragraph && next.FirstChild != nil {
		next = next.FirstChild
	}
	if vector := printer.vector(next); vector != nil {
		if vector.inline {
			return 0, nil
		}
		printer.headingFigure = next
		return vector.scene.Height * vector.fit(printer.contentWidth(), printer.height()-6), nil
	}
	if next.DataAtom == atom.Img {
		image, err := printer.prepareImage(next, printer.contentWidth(), printer.height()-4)
		if err != nil {
			return 0, err
		}
		printer.headingFigure, printer.headingImage = next, image
		printer.captionSpace = 0
		if paragraph && next.NextSibling != nil {
			printer.captionSpace, err = printer.measureCaption(next.NextSibling)
			if err != nil {
				return 0, err
			}
		}
		return image.height + 4 + printer.captionSpace, nil
	}
	return 0, nil
}

// Use the paragraph's actual wrapping for short captions. Long prose can
// flow onto the next sheet without making the figure arbitrarily small.
func (printer *pageRenderer) measureCaption(first *htmlnode.Node) (float64, error) {
	const maxLines = 3
	flow := inlineFlow{printer: printer, limit: printer.contentWidth(), size: printer.bodySize,
		firstLineIndent: printer.paragraphIndent(), measureOnly: true}
	for n := first; n != nil && len(flow.lines) < maxLines; n = n.NextSibling {
		if n.DataAtom == atom.Img {
			break
		}
		if n.Type == htmlnode.TextNode && len(n.Data) > 4096 {
			up, down := printer.inlineMetrics(printer.bodySize)
			return maxLines * (up + down), nil
		}
		if err := flow.collect(n, inlineStyle{}); err != nil {
			return 0, err
		}
	}
	flow.flush(false)
	var height float64
	for _, line := range flow.lines[:min(len(flow.lines), maxLines)] {
		up, down := flow.lineMetrics(line)
		height += up + down
	}
	return height, nil
}

func (printer *pageRenderer) indexTOC(main *htmlnode.Node, auto bool) error {
	explicit := false
	for node := main.FirstChild; node != nil; node = node.NextSibling {
		if node.Type == htmlnode.ElementNode && node.Data == "markstack-toc" {
			explicit = true
			break
		}
	}
	if !explicit && !auto {
		return nil
	}
	toc := &tableOfContents{auto: !explicit, byNode: make(map[*htmlnode.Node]*tocHeading)}
	for node := main.FirstChild; node != nil; node = node.NextSibling {
		if level := headingLevel(node); level != 0 {
			title := printer.headingOutlineTitle(node)
			if title == "" {
				continue
			}
			if err := printer.validateText(title); err != nil {
				return err
			}
			entry := &tocHeading{title: title, level: level, id: printer.pdf.AddLink()}
			toc.headings = append(toc.headings, entry)
			toc.byNode[node] = entry
		}
	}
	if !explicit && len(toc.headings) == 0 {
		return nil
	}
	printer.toc = toc
	return nil
}

func (printer *pageRenderer) drawTOC() error {
	pdf := printer.pdf
	rowHeight := 6 * printer.lineScale
	titleHeight := rowHeight + 3
	if pdf.GetY()+titleHeight+rowHeight > printer.bottom() {
		pdf.AddPage()
	}
	printer.ensureFont("Unicode", printer.bodySize+3)
	pdf.SetTextColor(printer.baseTextColor())
	const title = "目录 / Table of Contents"
	printer.textAt(printer.margin, pdf.GetY()+titleHeight-3, title)
	pdf.SetDrawColor(printer.outputColor("rule", 0xd6dce0))
	pdf.SetLineWidth(.25)
	printer.rule(printer.margin, pdf.GetY()+titleHeight-1.2, printer.sheetWidth()-printer.margin, pdf.GetY()+titleHeight-1.2)
	pdf.Ln(titleHeight + 1.5)
	if len(printer.toc.headings) == 0 {
		return printer.text("无标题 / No headings", printer.bodySize, rowHeight, 3)
	}
	size := printer.bodySize - 1
	bodyFont := printer.bodyFontName()
	printer.ensureFont(bodyFont, size)
	pdf.SetDrawColor(printer.outputColor("rule", 0xa3aeb4))
	pdf.SetLineWidth(.18)
	right := printer.sheetWidth() - printer.margin
	const numberWidth = 18.0
	for _, heading := range printer.toc.headings {
		x := printer.margin + float64(heading.level-1)*4
		flow := inlineFlow{printer: printer, fontFamily: bodyFont, limit: right - x - numberWidth, size: size, measureOnly: true}
		for _, value := range heading.title {
			flow.add(value, inlineStyle{})
		}
		flow.flush(false)
		for index, line := range flow.lines {
			if pdf.GetY()+rowHeight > printer.bottom() {
				pdf.AddPage()
			}
			top := pdf.GetY()
			y := top + rowHeight*.73
			var label strings.Builder
			for _, glyph := range line {
				label.WriteRune(glyph.value)
			}
			value := label.String()
			printer.ensureFont(bodyFont, size)
			pdf.SetTextColor(printer.outputColor("accent", 0x294453))
			printer.textAt(x, y, value)
			if index == len(flow.lines)-1 {
				pdf.SetDashPattern([]float64{.35, 1}, 0)
				printer.rule(x+printer.measureTextWidth(value, size)+2, y-.55, right-numberWidth+2, y-.55)
				pdf.SetDashPattern(nil, 0)
				printer.toc.numbers = append(printer.toc.numbers, tocNumber{heading: heading, page: pdf.PageNo(), y: y})
			}
			pdf.Link(x, top, right-x, rowHeight, heading.id)
			pdf.Ln(rowHeight)
		}
	}
	pdf.SetDrawColor(printer.outputColor("rule", 0xdce2e6))
	pdf.SetLineWidth(.2)
	printer.rule(printer.margin, pdf.GetY()+1.5, printer.sheetWidth()-printer.margin, pdf.GetY()+1.5)
	pdf.Ln(5)
	return pdf.Error()
}

func (printer *pageRenderer) finishTOC() error {
	if printer.toc == nil || len(printer.toc.numbers) == 0 {
		return nil
	}
	pdf := printer.pdf
	lastPage := pdf.PageNo()
	defer pdf.SetPage(lastPage)
	width, _, _ := pdf.PageSize(printer.toc.numbers[0].page)
	right, size := width-printer.margin, printer.bodySize-1
	lastNumberPage := 0
	for _, number := range printer.toc.numbers {
		if number.heading.page == 0 {
			return ErrLayout
		}
		if lastNumberPage != number.page {
			lastNumberPage = number.page
			pdf.SetPage(number.page)
			printer.activeFont = ""
			printer.ensureFont(printer.bodyFontName(), size)
		}
		pdf.SetTextColor(printer.outputColor("muted", 0x636e75))
		value := strconv.Itoa(number.heading.page)
		printer.textAt(right-pdf.GetStringWidth(value), number.y, value)
	}
	return pdf.Error()
}

// Use the same text flow for planning a figure and printing its heading.
func (printer *pageRenderer) measureHeading(node *htmlnode.Node, width float64) (float64, error) {
	level := headingLevel(node)
	size := printer.headingSize(level)
	measure := inlineFlow{printer: printer, fontFamily: "Unicode", limit: width, size: size, measureOnly: true}
	printer.ensureFont("Unicode", size)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := measure.collect(child, inlineStyle{bold: true}); err != nil {
			return 0, err
		}
	}
	measure.flush(false)
	var height float64
	for _, line := range measure.lines {
		up, down := measure.lineMetrics(line)
		height += up + down
	}
	if height == 0 {
		height = printer.headingHeight(level)
	}
	return height, nil
}
