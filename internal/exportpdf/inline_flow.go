package exportpdf

import (
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"markstack/internal/cjktype"
	"markstack/internal/editorcore"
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
