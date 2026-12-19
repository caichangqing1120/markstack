package exportpdf

import (
	"bytes"
	"encoding/base64"
	"errors"
	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"image"
	"image/color"
	"image/png"
	"markstack/internal/cjktype"
	"markstack/internal/editorcore"
	"markstack/internal/markdownmedia"
	"net/url"
	"strings"
	"unicode"
)

func (flow *inlineFlow) glyphFont(style inlineStyle) string {
	if style.code {
		return "Unicode"
	}
	if flow.fontFamily != "" {
		return flow.fontFamily
	}
	return flow.printer.bodyFontName()
}

func (flow *inlineFlow) resolveGlyphFont(value rune, style inlineStyle) (fontFamily, fontStyle string, fauxBold bool) {
	if style.code {
		font := flow.printer.codeFontForRune(value)
		if font == "CodeMono" && style.bold && flow.printer.hasCodeMonoBold {
			return "CodeMono", "B", false
		}
		return font, "", style.bold
	}
	base := flow.glyphFont(style)
	if style.bold && base != "SerifBody" && flow.printer.hasUnicodeBold && value <= 0xFFFF && flow.printer.boldCoversRune(value) {
		return "UnicodeBold", "", false
	}
	return base, "", style.bold
}

func (flow *inlineFlow) render(node *htmlnode.Node, prefix string, after float64) error {
	return flow.renderWithStyle(node, prefix, after, inlineStyle{})
}

func (flow *inlineFlow) renderWithStyle(node *htmlnode.Node, prefix string, after float64, baseStyle inlineStyle) error {
	pdf := flow.printer.pdf
	flow.printer.ensureFont(flow.glyphFont(baseStyle), flow.size)
	for _, value := range prefix {
		flow.add(value, baseStyle)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := flow.collect(child, baseStyle); err != nil {
			return err
		}
	}
	flow.flush(false)
	if flow.measureOnly {
		flow.drawBalanced()
	}
	if flow.content {
		pdf.Ln(after)
	}
	return pdf.Error()
}

func (flow *inlineFlow) collect(node *htmlnode.Node, style inlineStyle) error {
	if vector := flow.printer.vector(node); vector != nil {
		if !vector.inline {
			if flow.measureOnly {
				return nil
			}
			flow.flush(false)
			flow.content = true
			flow.printer.vectorBlock(node, vector)
			return nil
		}
		scale := vector.fit(flow.limit, flow.printer.height()-8)
		flow.append(inlineGlyph{vector: vector, width: vector.scene.Width * scale, scale: scale})
		return nil
	}
	if node.Type == htmlnode.TextNode {
		if err := flow.printer.validateText(node.Data); err != nil {
			return err
		}
		for _, value := range node.Data {
			flow.add(value, style)
		}
		return nil
	}
	if node.DataAtom == atom.Br {
		flow.flush(true)
		return nil
	}
	if node.DataAtom == atom.Img {
		if flow.measureOnly {
			return nil
		}
		flow.flush(false)
		flow.content = true
		return flow.printer.image(node)
	}
	if node.DataAtom == atom.P && len(flow.line) > 0 && flow.line[len(flow.line)-1].value != ' ' {
		flow.flush(false)
	}
	if anchorID := flow.printer.nodeAnchorID(node); anchorID > 0 {
		flow.pendingAnchorID = anchorID
	}
	switch node.DataAtom {
	case atom.Strong, atom.B:
		style.bold = true
	case atom.Em, atom.I:
		style.italic = true
	case atom.Code, atom.Kbd:
		style.code = true
	case atom.U:
		style.underline = true
	case atom.Mark:
		style.highlight = true
	case atom.Sub:
		style.vertical = -1
	case atom.Sup:
		style.vertical = 1
	case atom.Del, atom.S:
		style.strike = true
	case atom.Span:
		applySpanInlineColors(node, &style)
	case atom.A:
		for _, attribute := range node.Attr {
			if attribute.Key != "href" {
				continue
			}
			href := strings.TrimSpace(attribute.Val)
			if strings.HasPrefix(href, "#") {
				if id := flow.printer.resolveInternalLink(href); id > 0 {
					style.internalLink = id
					style.link = ""
				}
			} else if safePDFLink(href) {
				style.link = href
				style.internalLink = 0
			}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := flow.collect(child, style); err != nil {
			return err
		}
	}
	return nil
}

func (flow *inlineFlow) add(value rune, style inlineStyle) {
	if value == '\n' {
		flow.flush(true)
		return
	}
	if unicode.IsSpace(value) && len(flow.line) == 0 {
		return
	}
	size := inlineSize(flow.size, style)
	anchorID := flow.pendingAnchorID
	flow.pendingAnchorID = 0
	if value > 0xFFFF {
		if outline, err := flow.printer.validateOrResolveRune(value); err == nil && outline != nil {
			flow.append(inlineGlyph{
				value:    value,
				style:    style,
				anchorID: anchorID,
				outline:  outline,
				width:    supplementaryGlyphWidthMM(outline, size),
			})
			return
		}
	}
	fontFamily, fontStyle, fauxBold := flow.resolveGlyphFont(value, style)
	flow.printer.ensureFontStyle(fontFamily, fontStyle, size)
	flow.append(inlineGlyph{
		value:      value,
		style:      style,
		fontFamily: fontFamily,
		fontStyle:  fontStyle,
		fauxBold:   fauxBold,
		anchorID:   anchorID,
		width:      flow.printer.pdf.GetStringWidth(string(value)),
	})
}

func (flow *inlineFlow) effectiveLimit() float64 {
	if !flow.firstLineDone && flow.firstLineIndent > 0 && flow.limit > flow.firstLineIndent+10 {
		return flow.limit - flow.firstLineIndent
	}
	return flow.limit
}

func (flow *inlineFlow) append(glyph inlineGlyph) {
	// Inject zero-disk-mutation 0.12em visual micro-spacing at CJK <-> Latin/digit boundaries.
	if flow.printer != nil && flow.printer.cjkVisualSpacing && glyph.vector == nil && !glyph.style.code && len(flow.line) > 0 {
		prev := flow.line[len(flow.line)-1]
		if prev.vector == nil && !prev.style.code && editorcore.NeedsCJKLatinGap(prev.value, glyph.value) {
			gapMM := editorcore.MicroGapEM * inlineSize(flow.size, glyph.style) * 0.352778
			flow.line[len(flow.line)-1].adjustMM += gapMM
			flow.width += gapMM
		}
	}
	isCJK := isCJKBreakRune(glyph.value)
	markNonCJKToCJKBreak := func() {
		if len(flow.line) > 0 && isCJK && !cjktype.IsLineStartForbidden(glyph.value) {
			prev := flow.line[len(flow.line)-1].value
			if !unicode.IsSpace(prev) && !isCJKBreakRune(prev) {
				flow.lastBreak = len(flow.line)
			}
		}
	}
	exceedsLimit := func() bool {
		limit := flow.effectiveLimit()
		if flow.width+glyph.width <= limit {
			return false
		}
		if flow.printer == nil || flow.printer.punctOpts.Mode == cjktype.ModeOff {
			return true
		}
		candidate := make([]inlineGlyph, len(flow.line)+1)
		copy(candidate, flow.line)
		candidate[len(flow.line)] = glyph
		return flow.lineVisualWidth(candidate) > limit
	}
	markNonCJKToCJKBreak()
	for len(flow.line) > 0 && exceedsLimit() {
		split := flow.lastBreak
		if split == 0 {
			split = len(flow.line)
		}
		// Apply CLREQ kinsoku (避头尾) prohibition across the boundary between line[:split] and line[split:]+glyph.
		runes := make([]rune, len(flow.line)+1)
		for i, g := range flow.line {
			runes[i] = g.value
		}
		runes[len(flow.line)] = glyph.value
		adjusted := cjktype.ChooseBreak(runes, split)
		if adjusted > 0 && adjusted <= len(flow.line) {
			split = adjusted
		}
		flow.draw(flow.line[:split])
		flow.line = flow.line[split:]
		for len(flow.line) > 0 && unicode.IsSpace(flow.line[0].value) {
			flow.line = flow.line[1:]
		}
		flow.remeasure()
		markNonCJKToCJKBreak()
	}
	flow.line = append(flow.line, glyph)
	flow.width += glyph.width
	if unicode.IsSpace(glyph.value) || editorcore.IsCJKLetter(glyph.value) || (cjktype.IsCJKPunct(glyph.value) && !cjktype.IsLineEndForbidden(glyph.value)) {
		flow.lastBreak = len(flow.line)
	}
	flow.content = true
}

func isCJKBreakRune(r rune) bool {
	return editorcore.IsCJKLetter(r) || cjktype.IsCJKPunct(r)
}

func (flow *inlineFlow) remeasure() {
	flow.width, flow.lastBreak = 0, 0
	for index, glyph := range flow.line {
		if index > 0 && isCJKBreakRune(glyph.value) && !cjktype.IsLineStartForbidden(glyph.value) {
			prev := flow.line[index-1].value
			if !unicode.IsSpace(prev) && !isCJKBreakRune(prev) {
				flow.lastBreak = index
			}
		}
		flow.width += glyph.width + glyph.adjustMM
		if unicode.IsSpace(glyph.value) || editorcore.IsCJKLetter(glyph.value) || (cjktype.IsCJKPunct(glyph.value) && !cjktype.IsLineEndForbidden(glyph.value)) {
			flow.lastBreak = index + 1
		}
	}
}

func (flow *inlineFlow) flush(force bool) {
	if len(flow.line) > 0 {
		flow.draw(flow.line)
		flow.line = flow.line[:0]
		flow.width, flow.lastBreak = 0, 0
	} else if force {
		flow.draw(nil)
	}
	if force {
		flow.content = true
	}
}

func (flow *inlineFlow) draw(line []inlineGlyph) {
	for len(line) > 0 && unicode.IsSpace(line[len(line)-1].value) {
		line = line[:len(line)-1]
	}
	if flow.measureOnly {
		flow.lines = append(flow.lines, append([]inlineGlyph(nil), line...))
		flow.firstLineDone = true
		return
	}
	up, down := flow.lineMetrics(line)
	if flow.printer.pdf.GetY()+up+down > flow.printer.bottom() {
		flow.printer.addSheet(flow.printer.onLandscapeSheet())
	}
	if flow.onFirstLine != nil {
		flow.onFirstLine()
		flow.onFirstLine = nil
	}
	y := flow.printer.pdf.GetY()
	x := flow.x
	if !flow.firstLineDone && flow.firstLineIndent > 0 && !flow.center {
		x += flow.firstLineIndent
	}
	flow.firstLineDone = true
	if flow.center {
		width := flow.lineVisualWidth(line)
		x += max(0, (flow.limit-width)/2)
	}
	flow.drawAt(line, x, y, up)
	flow.printer.pdf.SetXY(flow.x, y+up+down)
}

func (flow *inlineFlow) lineMetrics(line []inlineGlyph) (up, down float64) {
	up, down = flow.printer.inlineMetrics(flow.size)
	for _, glyph := range line {
		if glyph.vector != nil {
			scene := glyph.vector.scene
			up = max(up, scene.Baseline*glyph.scale)
			down = max(down, (scene.Height-scene.Baseline)*glyph.scale)
		}
	}
	return up, down
}

func (flow *inlineFlow) computePunctDeltas(line []inlineGlyph) []float32 {
	if flow.printer == nil || flow.printer.punctOpts.Mode == cjktype.ModeOff || len(line) == 0 {
		return nil
	}
	hasPunct := false
	for _, g := range line {
		if g.vector == nil && !g.style.code && cjktype.IsCJKPunct(g.value) {
			hasPunct = true
			break
		}
	}
	if !hasPunct {
		return nil
	}
	runes := make([]rune, len(line))
	for i, g := range line {
		runes[i] = g.value
	}
	return cjktype.Adjust(runes, flow.printer.punctOpts)
}

func (flow *inlineFlow) punctDeltaMM(line []inlineGlyph, deltas []float32, idx int) float64 {
	if idx >= len(deltas) || deltas[idx] == 0 {
		return 0
	}
	g := line[idx]
	if g.vector != nil || g.style.code {
		return 0
	}
	emMM := inlineSize(flow.size, g.style) * 0.352778
	// Only compress glyphs occupying full-width advance in the active font so
	// proportional quotes (if any font provides ~0.5em glyphs) never over-shift.
	spare := g.width - 0.5*emMM
	if spare <= 0 {
		return 0
	}
	d := float64(deltas[idx]) * emMM
	if -d > spare {
		return -spare
	}
	return d
}

func (flow *inlineFlow) glyphAdjust(line []inlineGlyph, deltas []float32, idx int) (pre, post float64) {
	if idx+1 < len(line) {
		post = line[idx].adjustMM
	}
	d := flow.punctDeltaMM(line, deltas, idx)
	if d == 0 {
		return 0, post
	}
	switch cjktype.Classify(line[idx].value) {
	case cjktype.PunctOpen:
		// Opening punctuation has blank advance on its LEFT half: shift left BEFORE drawing.
		pre = d
	case cjktype.PunctMiddle:
		// Centered middle dot has blank advance on both halves: split trim evenly.
		pre = d * 0.5
		post += d - pre
	default:
		// Closing / stop / comma / colon / excl punctuation has blank advance on its RIGHT half: shift left AFTER drawing.
		post += d
	}
	return pre, post
}

func (flow *inlineFlow) lineVisualWidth(line []inlineGlyph) float64 {
	deltas := flow.computePunctDeltas(line)
	width := 0.0
	for i, g := range line {
		width += g.width + flow.punctDeltaMM(line, deltas, i)
		if i+1 < len(line) {
			width += g.adjustMM
		}
	}
	return width
}

func (flow *inlineFlow) drawAt(line []inlineGlyph, x, y, up float64) {
	pdf := flow.printer.pdf
	baseline := y + up
	textUp, textDown := flow.printer.inlineMetrics(flow.size)
	pdf.SetXY(x, baseline-textUp)
	punctDeltas := flow.computePunctDeltas(line)
	for start := 0; start < len(line); {
		if glyph := line[start]; glyph.vector != nil {
			if glyph.anchorID > 0 {
				flow.printer.markAnchorID(glyph.anchorID, y, pdf.PageNo())
			}
			gx, textY := pdf.GetXY()
			flow.printer.drawVector(glyph.vector, gx, baseline-glyph.vector.scene.Baseline*glyph.scale, glyph.scale)
			pdf.SetXY(gx+glyph.width, textY)
			start++
			continue
		}
		if glyph := line[start]; glyph.outline != nil {
			if glyph.anchorID > 0 {
				flow.printer.markAnchorID(glyph.anchorID, y, pdf.PageNo())
			}
			gx, textY := pdf.GetXY()
			flow.printer.drawSupplementaryGlyph(glyph.value, glyph.outline, glyph.style, flow.size, gx, textY, textUp+textDown, baseline)
			pdf.SetXY(gx+glyph.width, textY)
			start++
			continue
		}
		pre, post := flow.glyphAdjust(line, punctDeltas, start)
		end := start + 1
		if pre == 0 && post == 0 {
			for end < len(line) && line[end].vector == nil && line[end].outline == nil &&
				line[end].style == line[start].style &&
				line[end].fontFamily == line[start].fontFamily &&
				line[end].fontStyle == line[start].fontStyle &&
				line[end].fauxBold == line[start].fauxBold {
				ep, eo := flow.glyphAdjust(line, punctDeltas, end)
				if ep != 0 || eo != 0 {
					break
				}
				end++
			}
		}
		for _, glyph := range line[start:end] {
			if glyph.anchorID > 0 {
				flow.printer.markAnchorID(glyph.anchorID, y, pdf.PageNo())
			}
		}
		if pre != 0 {
			cx, cy := pdf.GetXY()
			pdf.SetXY(max(0, cx+pre), cy)
		}
		var value strings.Builder
		for _, glyph := range line[start:end] {
			value.WriteRune(glyph.value)
		}
		first := line[start]
		fontFamily := first.fontFamily
		if fontFamily == "" {
			fontFamily = flow.glyphFont(first.style)
		}
		flow.printer.segmentWithFontStyle(fontFamily, first.fontStyle, first.fauxBold, value.String(), first.style, flow.size)
		if post != 0 {
			cx, cy := pdf.GetXY()
			pdf.SetXY(max(0, cx+post), cy)
		}
		start = end
	}
}

func (printer *pageRenderer) segment(value string, style inlineStyle, size float64) {
	printer.segmentWithFont(printer.bodyFontName(), value, style, size)
}

func (printer *pageRenderer) segmentWithFont(fontFamily, value string, style inlineStyle, size float64) {
	printer.segmentWithFontStyle(fontFamily, "", style.bold, value, style, size)
}

func (printer *pageRenderer) segmentWithFontStyle(fontFamily, fontStyle string, fauxBold bool, value string, style inlineStyle, size float64) {
	originalX, originalY := printer.pdf.GetXY()
	fontSize := inlineSize(size, style)
	shift := 0.0
	if style.vertical != 0 {
		shift = size * .352778 * .17 * float64(style.vertical)
	}
	printer.pdf.SetXY(originalX, originalY-shift+(size-fontSize)*.13)
	printer.ensureFontStyle(fontFamily, fontStyle, fontSize)
	r, g, b := printer.baseTextColor()
	width := printer.pdf.GetStringWidth(value)
	up, down := printer.inlineMetrics(size)
	height := up + down
	if style.highlight {
		printer.pdf.SetFillColor(255, 235, 170)
		printer.rectangle(printer.pdf.GetX(), printer.pdf.GetY(), width, height, "F")
	} else if style.hasBgColor {
		printer.pdf.SetFillColor(int(style.bgColor[0]), int(style.bgColor[1]), int(style.bgColor[2]))
		printer.rectangle(printer.pdf.GetX(), printer.pdf.GetY(), width, height, "F")
	} else if style.code {
		r, g, b = 80, 90, 97
		if printer.theme != nil {
			r, g, b = rgb(printer.theme.Text)
		}
		printer.pdf.SetFillColor(printer.outputColor("code", 0xf3f5f6))
		printer.rectangle(printer.pdf.GetX(), printer.pdf.GetY(), width, height, "F")
	}
	if style.link != "" || style.internalLink > 0 {
		r, g, b = printer.outputColor("accent", 0x20779a)
	}
	if style.highlight && printer.theme != nil {
		r, g, b = 41, 50, 56
	}
	if style.hasColor || style.color != ([3]uint8{}) {
		r, g, b = int(style.color[0]), int(style.color[1]), int(style.color[2])
	}
	printer.pdf.SetTextColor(r, g, b)
	if fauxBold {
		printer.pdf.SetDrawColor(r, g, b)
		printer.pdf.SetLineWidth(0.1)
		printer.pdf.SetTextRenderingMode(2)
	}
	if style.italic {
		x, y := printer.pdf.GetXY()
		printer.pdf.TransformBegin()
		printer.pdf.TransformSkewX(10, x, y)
	}
	printer.cell(width, height, value, style)
	if style.italic {
		printer.pdf.TransformEnd()
	}
	if fauxBold {
		printer.pdf.SetTextRenderingMode(0)
	}
	if style.underline || style.strike {
		printer.pdf.SetDrawColor(r, g, b)
		printer.pdf.SetLineWidth(.22)
		underlineY := originalY - shift + height*.80
		if style.underline {
			printer.rule(originalX, underlineY, originalX+width, underlineY)
		}
		if style.strike {
			strikeY := originalY - shift + height*.57
			printer.rule(originalX, strikeY, originalX+width, strikeY)
		}
	}
	printer.pdf.SetXY(originalX+width, originalY)
}

func inlineSize(size float64, style inlineStyle) float64 {
	if style.vertical != 0 {
		return size * .78
	}
	return size
}

func applySpanInlineColors(node *htmlnode.Node, style *inlineStyle) {
	var raw string
	for _, attr := range node.Attr {
		if attr.Key == "style" {
			raw = attr.Val
			break
		}
	}
	if raw == "" {
		return
	}
	for decl := range strings.SplitSeq(raw, ";") {
		key, val, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) != 7 || val[0] != '#' {
			continue
		}
		rgb := parseHexRGB(val[1:])
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "color":
			style.color = rgb
			style.hasColor = true
		case "background-color":
			style.bgColor = rgb
			style.hasBgColor = true
		}
	}
}

func hasExtendedStyle(node *htmlnode.Node) bool {
	switch node.DataAtom {
	case atom.U, atom.Mark, atom.Sub, atom.Sup,
		atom.Strong, atom.B, atom.Em, atom.I,
		atom.Code, atom.Kbd, atom.A, atom.Del, atom.S, atom.Span:
		return true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if hasExtendedStyle(child) {
			return true
		}
	}
	return false
}

func tableCellAlign(cell *htmlnode.Node) string {
	normalize := func(v string) string {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "left", "center", "right":
			return strings.ToLower(strings.TrimSpace(v))
		default:
			return ""
		}
	}
	for _, attr := range cell.Attr {
		if attr.Key == "style" {
			for decl := range strings.SplitSeq(attr.Val, ";") {
				k, v, ok := strings.Cut(decl, ":")
				if ok && strings.EqualFold(strings.TrimSpace(k), "text-align") {
					if align := normalize(v); align != "" {
						return align
					}
				}
			}
		}
	}
	for _, attr := range cell.Attr {
		if attr.Key == "align" {
			if align := normalize(attr.Val); align != "" {
				return align
			}
		}
	}
	return ""
}

func safePDFLink(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https", "http":
		return parsed.Host != ""
	case "mailto":
		return parsed.Opaque != "" || parsed.Path != ""
	default:
		return false
	}
}

func (printer *pageRenderer) table(node *htmlnode.Node) error {
	var rows []*htmlnode.Node
	var collect func(*htmlnode.Node)
	collect = func(current *htmlnode.Node) {
		if current.DataAtom == atom.Tr {
			rows = append(rows, current)
			return
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	collect(node)
	columns := 0
	for _, row := range rows {
		count := 0
		for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.DataAtom == atom.Th || cell.DataAtom == atom.Td {
				count++
			}
		}
		columns = max(columns, count)
	}
	if columns == 0 {
		return nil
	}
	size := printer.bodySize - 1
	bodyFont := printer.bodyFontName()
	colWidths, cellPad, err := computeTableColumnWidths(printer, rows, columns, printer.contentWidth(), size, bodyFont, printer.onLandscapeSheet())
	if err != nil {
		return err
	}
	minColWidth := colWidths[0]
	for _, w := range colWidths[1:] {
		minColWidth = min(minColWidth, w)
	}
	metric := TableMetric{Columns: columns, ColumnWidth: minColWidth, Landscape: printer.onLandscapeSheet()}
	twoGlyphs := 2 * size * 25.4 / 72

	printer.tableSeq++
	var captionFlow *inlineFlow
	var captionH float64
	if printer.autoCaptionNumbers {
		captionText := printer.formatCaption("table", printer.tableSeq, tableCaptionText(node))
		captionFlow, captionH, err = printer.prepareCaption(captionText)
		if err != nil {
			return err
		}
	}
	captionDrawn := false

	printer.ensureFont(bodyFont, size)
	maxImgH := min(80.0, max(1.0, printer.height()-6))
	var header []tableCell
	var headerHeight float64
	missedHeader := false
	// Repeat the measured header only when the next row can make progress.
	nextPage := func(need float64) {
		printer.addSheet(metric.Landscape)
		printer.activeFont = ""
		printer.ensureFont(bodyFont, size)
		if len(header) > 0 && headerHeight+need <= printer.height() {
			printer.drawTableRow(header, colWidths, cellPad, headerHeight, printer.pdf.GetY())
			metric.RepeatedHeader = !missedHeader
		} else if metric.FirstPage > 0 {
			missedHeader = true
			metric.RepeatedHeader = false
		}
	}
	for _, row := range rows {
		var cells []tableCell
		height := 8.0
		colIdx := 0
		for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.DataAtom != atom.Th && cell.DataAtom != atom.Td {
				continue
			}
			colW := colWidths[min(colIdx, len(colWidths)-1)]
			colIdx++
			textWidth := max(1.0, colW-cellPad)
			isHeader := cell.DataAtom == atom.Th
			entry := tableCell{
				header: isHeader,
				align:  tableCellAlign(cell),
			}
			printer.ensureFont(bodyFont, size)
			flow := &inlineFlow{printer: printer, fontFamily: bodyFont, limit: textWidth, size: size, measureOnly: true}
			baseStyle := inlineStyle{bold: isHeader}
			for child := cell.FirstChild; child != nil; child = child.NextSibling {
				if err := flow.collect(child, baseStyle); err != nil {
					return err
				}
			}
			flow.flush(false)
			// Wrapping at less than two full-width characters per line can
			// technically fit but still make prose unreadable. Numeric cells
			// that fit on a single line don't need this much space.
			if len(flow.lines) > 1 && flow.limit < twoGlyphs {
				metric.Narrow = true
			}
			for _, line := range flow.lines {
				up, down := flow.lineMetrics(line)
				if flow.lineVisualWidth(line) > textWidth+.01 {
					metric.Overflow = true
				}
				if up+down+4 > printer.height() {
					return ErrLayout
				}
				entry.textHeight += up + down
			}
			entry.flow = flow

			var imageNodes []*htmlnode.Node
			collectImages(cell, &imageNodes)
			if len(imageNodes) > 8 {
				return ErrLayout
			}
			for _, imageNode := range imageNodes {
				prepared, err := printer.prepareImage(imageNode, max(1.0, colW-cellPad), maxImgH)
				if err != nil {
					return err
				}
				entry.images = append(entry.images, prepared)
			}
			cellHeight := entry.textHeight + 4
			for _, image := range entry.images {
				cellHeight += image.height + 2
			}
			cells = append(cells, entry)
			height = max(height, cellHeight)
		}
		if len(cells) == 0 {
			continue
		}
		if captionFlow != nil && !captionDrawn {
			captionDrawn = true
			keepH := captionH + 1.5 + min(height, printer.height())
			if printer.pdf.GetY() > printer.effectiveTop()+0.5 && printer.pdf.GetY()+keepH > printer.bottom() {
				printer.addSheet(metric.Landscape)
				printer.activeFont = ""
			}
			printer.drawCaption(captionFlow, 1.5)
			printer.ensureFont(bodyFont, size)
		}
		if height <= printer.height() {
			if printer.pdf.GetY()+height > printer.bottom() {
				nextPage(height)
			}
			y := printer.pdf.GetY()
			if metric.FirstPage == 0 {
				metric.FirstPage = printer.pdf.PageNo()
			}
			printer.drawTableRow(cells, colWidths, cellPad, height, y)
			if metric.Landscape && len(cells) == columns && cells[0].header && height <= printer.height()/3 {
				header = cells
				headerHeight = height
			}
			continue
		}
		// Tall row exceeds a single page height: split gracefully across pages line-by-line.
		if metric.FirstPage == 0 {
			metric.FirstPage = printer.pdf.PageNo()
		}
		if err := printer.drawSplitTableRow(cells, colWidths, cellPad, bodyFont, size, nextPage); err != nil {
			return err
		}
	}
	if proof := printer.proof; proof != nil && printer.proofBlock > 0 && metric.FirstPage > 0 {
		if proof.Tables == nil {
			proof.Tables = make(map[int]TableMetric)
		}
		metric.LastPage = printer.pdf.PageNo()
		metric.Previewed = !proof.Truncated
		// Lists and blockquotes can contain several tables under one proof
		// block. Keep the worst measurement instead of replacing it.
		if previous, ok := proof.Tables[printer.proofBlock]; ok {
			metric.FirstPage = min(metric.FirstPage, previous.FirstPage)
			metric.Columns = max(metric.Columns, previous.Columns)
			metric.ColumnWidth = min(metric.ColumnWidth, previous.ColumnWidth)
			metric.Previewed = metric.Previewed && previous.Previewed
			metric.Landscape = metric.Landscape && previous.Landscape
			metric.Overflow = metric.Overflow || previous.Overflow
			metric.Narrow = metric.Narrow || previous.Narrow
			metric.RepeatedHeader = false
		}
		proof.Tables[printer.proofBlock] = metric
	}
	printer.pdf.Ln(4)
	return printer.pdf.Error()
}

func (printer *pageRenderer) drawTableRow(cells []tableCell, colWidths []float64, cellPad, height, y float64) {
	x := printer.contentX()
	halfPad := cellPad / 2
	for column, entry := range cells {
		width := colWidths[min(column, len(colWidths)-1)]
		printer.drawTableCellFrame(x, y, width, height, entry.header)
		lineY := y + 2
		for _, line := range entry.flow.lines {
			up, down := entry.flow.lineMetrics(line)
			drawTableCellLine(entry, line, x, width, lineY, up)
			lineY += up + down
		}
		imageY := y + 2 + entry.textHeight
		for _, image := range entry.images {
			printer.placeImage(image, image.alignedX(x+halfPad, max(1.0, width-cellPad)), imageY)
			imageY += image.height + 2
		}
		x += width
	}
	printer.pdf.SetY(y + height)
}

func (printer *pageRenderer) drawTableCellFrame(x, y, width, height float64, header bool) {
	printer.pdf.SetDrawColor(printer.outputColor("rule", 0xdce2e6))
	printer.pdf.SetLineWidth(0.2)
	if header {
		printer.pdf.SetFillColor(printer.outputColor("tableHead", 0xf3f5f6))
		printer.rectangle(x, y, width, height, "FD")
		return
	}
	printer.rectangle(x, y, width, height, "D")
}

func drawTableCellLine(entry tableCell, line []inlineGlyph, cellX, cellW, lineY, up float64) {
	innerW := entry.flow.limit
	drawX := cellX + (cellW-innerW)/2
	if entry.align == "center" || entry.align == "right" {
		lineW := entry.flow.lineVisualWidth(line)
		if entry.align == "center" {
			drawX += max(0, (innerW-lineW)/2)
		} else {
			drawX += max(0, innerW-lineW)
		}
	}
	entry.flow.x = drawX
	entry.flow.drawAt(line, drawX, lineY, up)
}

func (printer *pageRenderer) drawSplitTableRow(cells []tableCell, colWidths []float64, cellPad float64, bodyFont string, size float64, nextPage func(float64)) error {
	halfPad := cellPad / 2
	lineIdx := make([]int, len(cells))
	imgIdx := make([]int, len(cells))
	hasRemaining := func() bool {
		for c, entry := range cells {
			if lineIdx[c] < len(entry.flow.lines) || imgIdx[c] < len(entry.images) {
				return true
			}
		}
		return false
	}
	for hasRemaining() {
		avail := printer.bottom() - printer.pdf.GetY() - 4
		nextLine := make([]int, len(cells))
		nextImg := make([]int, len(cells))
		copy(nextLine, lineIdx)
		copy(nextImg, imgIdx)
		sliceContentH := 0.0
		progressed := false
		for c, entry := range cells {
			used := 0.0
			for nextLine[c] < len(entry.flow.lines) {
				up, down := entry.flow.lineMetrics(entry.flow.lines[nextLine[c]])
				lh := up + down
				if used+lh > avail {
					break
				}
				used += lh
				nextLine[c]++
				progressed = true
			}
			if nextLine[c] == len(entry.flow.lines) {
				for nextImg[c] < len(entry.images) {
					ih := entry.images[nextImg[c]].height + 2
					if used+ih > avail {
						break
					}
					used += ih
					nextImg[c]++
					progressed = true
				}
			}
			sliceContentH = max(sliceContentH, used)
		}
		if !progressed {
			if printer.pdf.GetY() > printer.effectiveTop()+0.5 {
				nextPage(printer.height())
				continue
			}
			return ErrLayout
		}
		sliceH := max(8.0, sliceContentH+4)
		y := printer.pdf.GetY()
		x := printer.contentX()
		for c, entry := range cells {
			width := colWidths[min(c, len(colWidths)-1)]
			printer.ensureFont(bodyFont, size)
			printer.drawTableCellFrame(x, y, width, sliceH, entry.header)
			curY := y + 2
			for i := lineIdx[c]; i < nextLine[c]; i++ {
				line := entry.flow.lines[i]
				up, down := entry.flow.lineMetrics(line)
				drawTableCellLine(entry, line, x, width, curY, up)
				curY += up + down
			}
			for i := imgIdx[c]; i < nextImg[c]; i++ {
				img := entry.images[i]
				printer.placeImage(img, img.alignedX(x+halfPad, max(1.0, width-cellPad)), curY)
				curY += img.height + 2
			}
			lineIdx[c] = nextLine[c]
			imgIdx[c] = nextImg[c]
			x += width
		}
		printer.pdf.SetY(y + sliceH)
		if hasRemaining() {
			need := 8.0
			for i, entry := range cells {
				if lineIdx[i] < len(entry.flow.lines) {
					up, down := entry.flow.lineMetrics(entry.flow.lines[lineIdx[i]])
					need = max(need, up+down+4)
				} else if imgIdx[i] < len(entry.images) {
					need = max(need, entry.images[imgIdx[i]].height+6)
				}
			}
			nextPage(need)
		}
	}
	return printer.pdf.Error()
}

func collectImages(node *htmlnode.Node, images *[]*htmlnode.Node) {
	if node.DataAtom == atom.Img {
		*images = append(*images, node)
		return
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		collectImages(child, images)
	}
}

func (printer *pageRenderer) prepareImage(node *htmlnode.Node, maxWidth, maxHeight float64) (preparedImage, error) {
	if maxWidth <= 0 || maxHeight <= 0 {
		return preparedImage{}, ErrLayout
	}
	var source, title, width, align string
	for _, attribute := range node.Attr {
		switch attribute.Key {
		case "src":
			source = attribute.Val
		case "title":
			title = attribute.Val
		case "width":
			width = attribute.Val
		case "align":
			align = attribute.Val
		}
	}
	var attrs markdownmedia.ImageAttrs
	if title != "" || width != "" || align != "" {
		attrs = markdownmedia.ReadAttributes(title, width, align)
	}
	if registered, ok := printer.adam7Images[source]; ok {
		return registered.fitAttrs(maxWidth, maxHeight, attrs), nil
	}
	parts := strings.SplitN(source, ",", 2)
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "data:image/") || !strings.HasSuffix(parts[0], ";base64") || len(parts[1]) > 12<<20 {
		return preparedImage{}, errors.New("invalid sanitized PDF image")
	}
	data, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil || len(data) > 8<<20 {
		return preparedImage{}, errors.New("invalid sanitized PDF image")
	}
	configuration, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || configuration.Width <= 0 || configuration.Height <= 0 || configuration.Width > 8192 || configuration.Height > 8192 || configuration.Width > (24<<20)/configuration.Height || kind != "png" && kind != "jpeg" && kind != "gif" {
		return preparedImage{}, errors.New("invalid sanitized PDF image")
	}
	size := image.Pt(configuration.Width, configuration.Height)
	resourceSize := size
	adam7 := kind == "png" && len(data) > pngInterlaceOffset && data[pngInterlaceOffset] == 1
	if kind == "gif" || adam7 {
		decoded, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return preparedImage{}, err
		}
		if adam7 {
			decoded, err = prepareAdam7Pixels(decoded)
			if err != nil {
				return preparedImage{}, err
			}
		}
		var converted bytes.Buffer
		if err := png.Encode(&converted, decoded); err != nil {
			return preparedImage{}, err
		}
		data, kind = converted.Bytes(), "png"
		resourceSize = decoded.Bounds().Size()
	}
	options := fpdf.ImageOptions{ImageType: strings.ToUpper(kind), ReadDpi: false}
	name, err := printer.images.register(printer.pdf, data, options, resourceSize)
	if err != nil {
		return preparedImage{}, err
	}
	registered := registeredImage{name: name, size: size, options: options}
	if printer.proof != nil {
		printer.proof.Images[name] = data
	}
	if adam7 {
		if printer.adam7Images == nil {
			printer.adam7Images = make(map[string]registeredImage)
		}
		printer.adam7Images[source] = registered
	}
	return registered.fitAttrs(maxWidth, maxHeight, attrs), nil
}

func (registered registeredImage) fit(maxWidth, maxHeight float64) preparedImage {
	return registered.fitAttrs(maxWidth, maxHeight, markdownmedia.ImageAttrs{})
}

func (registered registeredImage) fitAttrs(maxWidth, maxHeight float64, attrs markdownmedia.ImageAttrs) preparedImage {
	width := attrs.DisplayWidth(float64(registered.size.X), maxWidth/.2646) * .2646
	height := width * float64(registered.size.Y) / float64(registered.size.X)
	if height > maxHeight {
		height = maxHeight
		width = height * float64(registered.size.X) / float64(registered.size.Y)
	}
	return preparedImage{name: registered.name, width: width, height: height, options: registered.options, align: attrs.Align}
}

func prepareAdam7Pixels(decoded image.Image) (image.Image, error) {
	switch bitmap := decoded.(type) {
	case *image.NRGBA64:
		if !bitmap.Opaque() {
			return nil, errors.New("Adam7 PNG with 16-bit transparency is not supported in PDF export")
		}
	case *image.Paletted:
		if !bitmap.Opaque() {
			straight := image.NewNRGBA(bitmap.Bounds())
			var palette [256]color.NRGBA
			for index, entry := range bitmap.Palette {
				palette[index] = color.NRGBAModel.Convert(entry).(color.NRGBA)
			}
			for row := bitmap.Rect.Min.Y; row < bitmap.Rect.Max.Y; row++ {
				for column := bitmap.Rect.Min.X; column < bitmap.Rect.Max.X; column++ {
					straight.SetNRGBA(column, row, palette[bitmap.ColorIndexAt(column, row)])
				}
			}
			return straight, nil
		}
	}
	return decoded, nil
}

func (printer *pageRenderer) standaloneImage(node *htmlnode.Node) error {
	printer.figureSeq++
	var captionFlow *inlineFlow
	var captionH float64
	if printer.autoCaptionNumbers {
		var err error
		captionText := printer.formatCaption("figure", printer.figureSeq, imageCaptionText(node))
		captionFlow, captionH, err = printer.prepareCaption(captionText)
		if err != nil {
			return err
		}
	}
	return printer.renderImage(node, captionFlow, captionH)
}

func (printer *pageRenderer) image(node *htmlnode.Node) error {
	return printer.renderImage(node, nil, 0)
}

func (printer *pageRenderer) renderImage(node *htmlnode.Node, captionFlow *inlineFlow, captionH float64) error {
	captionExtra := 0.0
	if captionFlow != nil && captionH > 0 {
		captionExtra = captionH + 1.5
	}
	prepared := printer.headingImage
	if node == printer.headingFigure {
		// Reuse the measured image, preserving its aspect ratio and alignment.
		height := printer.figureHeight(node, prepared.height, 4+printer.captionSpace+captionExtra)
		if height < prepared.height {
			prepared.width *= height / prepared.height
			prepared.height = height
		}
	} else {
		var err error
		prepared, err = printer.prepareImage(node, printer.contentWidth(), max(10.0, printer.height()-4-captionExtra))
		if err != nil {
			return err
		}
	}
	if prepared.height+captionExtra > printer.bottom()-printer.pdf.GetY()-4 {
		printer.pdf.AddPage()
	}
	printer.placeImage(prepared, prepared.alignedX(printer.contentX(), printer.contentWidth()), printer.pdf.GetY())
	if captionFlow != nil {
		printer.pdf.SetY(printer.pdf.GetY() + prepared.height + 1.5)
		printer.drawCaption(captionFlow, 3)
		return printer.pdf.Error()
	}
	printer.pdf.SetY(printer.pdf.GetY() + prepared.height + 4)
	return printer.pdf.Error()
}
