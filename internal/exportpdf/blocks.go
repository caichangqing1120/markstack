package exportpdf

import (
	"strconv"
	"strings"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/cjktype"
)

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
