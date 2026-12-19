package exportpdf

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"markstack/internal/cjktype"
	"markstack/internal/editorcore"
	"markstack/internal/markdownmedia"
)

var existingCaptionNumberRe = regexp.MustCompile(`(?i)^\s*(图|表|Figure|Fig\.|Table)\s*\d+`)

// computeTableColumnWidths computes content-adaptive column widths for a PDF
// table, replacing mechanical equal division while degrading cleanly to equal
// columns when every column has identical content metrics.
func computeTableColumnWidths(printer *pageRenderer, rows []*htmlnode.Node, columns int, totalW, size float64, bodyFont string, landscape bool) ([]float64, float64, error) {
	if columns <= 0 || totalW <= 0 {
		return nil, 0, ErrLayout
	}
	if columns == 1 {
		if totalW <= 4 {
			return nil, 0, ErrLayout
		}
		return []float64{totalW}, 4.0, nil
	}

	em := size * 25.4 / 72.0
	twoGlyphs := 2 * em
	cellPad := 4.0
	if landscape && (totalW/float64(columns)-cellPad) < twoGlyphs {
		cellPad = 2.0
	}

	colSamples := make([][]float64, columns)
	headerNat := make([]float64, columns)
	colMinToken := make([]float64, columns)
	maxUnbreakableToken := min(24.0, 0.25*totalW)

	for _, row := range rows {
		col := 0
		for cell := row.FirstChild; cell != nil && col < columns; cell = cell.NextSibling {
			if cell.DataAtom != atom.Th && cell.DataAtom != atom.Td {
				continue
			}
			isHeader := cell.DataAtom == atom.Th
			natW, minTokW := measureTableCellMetrics(printer, cell, bodyFont, size, isHeader, maxUnbreakableToken)
			colSamples[col] = append(colSamples[col], natW)
			if isHeader && natW > headerNat[col] {
				headerNat[col] = natW
			}
			if minTokW > colMinToken[col] {
				colMinToken[col] = minTokW
			}
			col++
		}
	}

	minW := make([]float64, columns)
	naturalW := make([]float64, columns)
	weight := make([]float64, columns)
	maxSingleCol := 0.65 * totalW

	for c := range columns {
		rawTextW := percentileOrMax(colSamples[c], 0.90)
		if headerNat[c] > rawTextW {
			rawTextW = headerNat[c]
		}
		var floorW float64
		if rawTextW <= twoGlyphs {
			floorW = max(8.0, rawTextW+cellPad)
		} else {
			floorW = max(10.0, twoGlyphs+cellPad)
		}
		minW[c] = max(floorW, colMinToken[c]+cellPad)
		nat := rawTextW + cellPad
		if nat > maxSingleCol {
			nat = maxSingleCol
		}
		if minW[c] > maxSingleCol {
			minW[c] = maxSingleCol
		}
		if nat < minW[c] {
			nat = minW[c]
		}
		naturalW[c] = nat
		weight[c] = math.Sqrt(max(1.0, naturalW[c]-minW[c]))
	}

	colW := allocateTableColumnWidths(minW, naturalW, weight, totalW)
	for _, w := range colW {
		if w <= 4.0 {
			return nil, 0, ErrLayout
		}
	}
	return colW, cellPad, nil
}

func allocateTableColumnWidths(minW, naturalW, weight []float64, totalW float64) []float64 {
	n := len(minW)
	colW := make([]float64, n)
	var sumMin, sumNat float64
	for i := range n {
		sumMin += minW[i]
		sumNat += naturalW[i]
	}

	switch {
	case sumNat <= totalW:
		if sumNat <= 0 {
			each := totalW / float64(n)
			for i := range n {
				colW[i] = each
			}
		} else {
			scale := totalW / sumNat
			for i := range n {
				colW[i] = naturalW[i] * scale
			}
		}
	case sumMin <= totalW:
		copy(colW, minW)
		rem := totalW - sumMin
		for iter := 0; iter < n+2 && rem > 1e-9; iter++ {
			var activeWeight float64
			for i := range n {
				if colW[i] < naturalW[i]-1e-9 {
					activeWeight += weight[i]
				}
			}
			if activeWeight <= 0 {
				break
			}
			overflow := 0.0
			for i := range n {
				if colW[i] >= naturalW[i]-1e-9 {
					continue
				}
				share := rem * (weight[i] / activeWeight)
				if colW[i]+share > naturalW[i] {
					overflow += (colW[i] + share) - naturalW[i]
					colW[i] = naturalW[i]
				} else {
					colW[i] += share
				}
			}
			rem = overflow
		}
		if rem > 1e-9 {
			for i := range n {
				colW[i] += rem / float64(n)
			}
		}
	default:
		scale := totalW / sumMin
		for i := range n {
			colW[i] = minW[i] * scale
		}
	}

	// Correct any floating-point rounding drift so sum(colW) == totalW.
	var sum float64
	widest := 0
	for i, w := range colW {
		sum += w
		if w > colW[widest] {
			widest = i
		}
	}
	colW[widest] += totalW - sum
	return colW
}

func percentileOrMax(samples []float64, pct float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	cp := append([]float64(nil), samples...)
	sort.Float64s(cp)
	if len(cp) <= 5 {
		return cp[len(cp)-1]
	}
	idx := int(math.Ceil(pct*float64(len(cp)))) - 1
	idx = max(0, min(len(cp)-1, idx))
	return cp[idx]
}

func measureTableCellMetrics(printer *pageRenderer, cell *htmlnode.Node, bodyFont string, size float64, isHeader bool, maxUnbreakable float64) (naturalW, minTokenW float64) {
	flow := inlineFlow{printer: printer, fontFamily: bodyFont, size: size}
	var lineW, wordW float64
	flushWord := func() {
		if wordW > minTokenW {
			minTokenW = wordW
		}
		wordW = 0
	}
	flushLine := func() {
		flushWord()
		if lineW > naturalW {
			naturalW = lineW
		}
		lineW = 0
	}

	var walk func(n *htmlnode.Node, style inlineStyle)
	walk = func(n *htmlnode.Node, style inlineStyle) {
		if n == nil {
			return
		}
		if vector := printer.vector(n); vector != nil {
			vw := vector.scene.Width * vectorScale
			if vw > maxUnbreakable {
				vw = maxUnbreakable
			}
			flushWord()
			lineW += vw
			if vw > minTokenW {
				minTokenW = vw
			}
			return
		}
		if n.Type == htmlnode.TextNode {
			for _, r := range n.Data {
				if r == '\n' || r == '\r' {
					flushLine()
					continue
				}
				glyphSize := inlineSize(size, style)
				var rw float64
				if r > 0xFFFF {
					if outline, err := printer.validateOrResolveRune(r); err == nil && outline != nil && outline.UnitsPerEm > 0 {
						rw = float64(outline.Advance) / float64(outline.UnitsPerEm) * glyphSize * 25.4 / 72.0
					} else {
						rw = glyphSize * 25.4 / 72.0
					}
				} else {
					ff, fs, _ := flow.resolveGlyphFont(r, style)
					printer.ensureFontStyle(ff, fs, glyphSize)
					rw = printer.pdf.GetStringWidth(string(r))
				}
				lineW += rw
				switch {
				case unicode.IsSpace(r):
					flushWord()
				case editorcore.IsCJKLetter(r) || cjktype.IsCJKPunct(r):
					flushWord()
					if rw > minTokenW {
						minTokenW = rw
					}
				default:
					wordW += rw
				}
			}
			return
		}
		if n.DataAtom == atom.Br {
			flushLine()
			return
		}
		if n.DataAtom == atom.Img {
			flushWord()
			// Reserve modest natural width for inline/cell images without dominating prose columns.
			lineW += 16.0
			if 10.0 > minTokenW {
				minTokenW = 10.0
			}
			return
		}
		switch n.DataAtom {
		case atom.Strong, atom.B:
			style.bold = true
		case atom.Em, atom.I:
			style.italic = true
		case atom.Code, atom.Kbd:
			style.code = true
		case atom.Sub:
			style.vertical = -1
		case atom.Sup:
			style.vertical = 1
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, style)
		}
	}

	baseStyle := inlineStyle{bold: isHeader}
	for child := cell.FirstChild; child != nil; child = child.NextSibling {
		walk(child, baseStyle)
	}
	flushLine()
	if minTokenW > maxUnbreakable {
		minTokenW = maxUnbreakable
	}
	return naturalW, minTokenW
}

func (printer *pageRenderer) formatCaption(kind string, seq int, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" && existingCaptionNumberRe.MatchString(trimmed) {
		return trimmed
	}
	if printer.docLang == "en" {
		prefix := "Figure"
		if kind == "table" {
			prefix = "Table"
		}
		if trimmed == "" {
			return fmt.Sprintf("%s %d", prefix, seq)
		}
		return fmt.Sprintf("%s %d: %s", prefix, seq, trimmed)
	}
	prefix := "图"
	if kind == "table" {
		prefix = "表"
	}
	if trimmed == "" {
		return fmt.Sprintf("%s %d", prefix, seq)
	}
	return fmt.Sprintf("%s %d %s", prefix, seq, trimmed)
}

func (printer *pageRenderer) prepareCaption(text string) (*inlineFlow, float64, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, 0, nil
	}
	if err := printer.validateText(text); err != nil {
		return nil, 0, err
	}
	size := max(8.0, printer.bodySize-1)
	r, g, b := printer.outputColor("muted", 0x636e75)
	style := inlineStyle{color: [3]uint8{uint8(r), uint8(g), uint8(b)}, hasColor: true}
	flow := &inlineFlow{
		printer:     printer,
		x:           printer.contentX(),
		limit:       printer.contentWidth(),
		size:        size,
		center:      true,
		measureOnly: true,
	}
	for _, ch := range text {
		flow.add(ch, style)
	}
	flow.flush(false)
	var height float64
	for _, line := range flow.lines {
		up, down := flow.lineMetrics(line)
		height += up + down
	}
	return flow, height, nil
}

func (printer *pageRenderer) drawCaption(flow *inlineFlow, after float64) {
	if flow == nil || len(flow.lines) == 0 {
		return
	}
	flow.measureOnly = false
	flow.x = printer.contentX()
	flow.limit = printer.contentWidth()
	for _, line := range flow.lines {
		flow.draw(line)
	}
	if after > 0 {
		printer.pdf.Ln(after)
	}
}

func tableCaptionText(table *htmlnode.Node) string {
	for child := table.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == htmlnode.ElementNode && child.DataAtom == atom.Caption {
			return strings.TrimSpace(visible(child))
		}
	}
	return ""
}

func imageCaptionText(img *htmlnode.Node) string {
	if alt := strings.TrimSpace(nodeAttr(img, "alt")); alt != "" {
		return alt
	}
	if title := strings.TrimSpace(nodeAttr(img, "title")); title != "" {
		if markdownmedia.WidthPercent(title) == 100 {
			return title
		}
	}
	return ""
}

func standaloneImageChild(p *htmlnode.Node) *htmlnode.Node {
	if p == nil || p.DataAtom != atom.P {
		return nil
	}
	var img *htmlnode.Node
	for child := p.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == htmlnode.TextNode {
			if strings.TrimSpace(child.Data) == "" {
				continue
			}
			return nil
		}
		if child.Type == htmlnode.ElementNode && child.DataAtom == atom.Img && img == nil {
			img = child
			continue
		}
		return nil
	}
	return img
}
