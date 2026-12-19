package exportpdf

import (
	"strconv"
	"strings"
	"unicode/utf8"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/bundledfont"
	"markstack/internal/codehighlight"
)

type pdfCodeSegment struct {
	text     string
	color    [3]uint8
	hasColor bool
}

type codeFontRun struct {
	text string
	font string
}

func (printer *pageRenderer) codeFontForRune(r rune) string {
	if printer != nil && printer.hasCodeMono && r <= 0xFFFF && bundledfont.MonoCoversRune(r) {
		return "CodeMono"
	}
	return "Unicode"
}

func (printer *pageRenderer) splitCodeFontRuns(text string) []codeFontRun {
	if text == "" {
		return nil
	}
	if printer == nil || !printer.hasCodeMono {
		return []codeFontRun{{text: text, font: "Unicode"}}
	}
	var runs []codeFontRun
	start := 0
	currentFont := ""
	for i, r := range text {
		f := printer.codeFontForRune(r)
		if currentFont == "" {
			currentFont = f
			continue
		}
		if f != currentFont {
			runs = append(runs, codeFontRun{text: text[start:i], font: currentFont})
			start = i
			currentFont = f
		}
	}
	if start < len(text) {
		runs = append(runs, codeFontRun{text: text[start:], font: currentFont})
	}
	return runs
}

func (printer *pageRenderer) measureCodeWidth(text string, size float64) float64 {
	var total float64
	if !containsSupplementaryRune(text) {
		for _, run := range printer.splitCodeFontRuns(text) {
			printer.ensureFont(run.font, size)
			total += printer.pdf.GetStringWidth(run.text)
		}
		return total
	}
	for _, r := range text {
		if r > 0xFFFF {
			if outline, err := printer.validateOrResolveRune(r); err == nil && outline != nil {
				total += supplementaryGlyphWidthMM(outline, size)
				continue
			}
		}
		printer.ensureFont(printer.codeFontForRune(r), size)
		total += printer.pdf.GetStringWidth(string(r))
	}
	return total
}

func pdfCodeLanguage(pre *htmlnode.Node) string {
	for child := pre.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != htmlnode.ElementNode || child.DataAtom != atom.Code {
			continue
		}
		var class string
		for _, attr := range child.Attr {
			if attr.Key == "class" {
				class = attr.Val
				break
			}
		}
		for _, field := range strings.Fields(class) {
			if strings.HasPrefix(field, "language-") {
				lang := strings.TrimPrefix(field, "language-")
				if lang != "" {
					return lang
				}
			}
		}
	}
	return ""
}

func parseHexRGB(hex string) [3]uint8 {
	if len(hex) != 6 {
		return [3]uint8{41, 50, 56}
	}
	r, err1 := strconv.ParseUint(hex[0:2], 16, 8)
	g, err2 := strconv.ParseUint(hex[2:4], 16, 8)
	b, err3 := strconv.ParseUint(hex[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return [3]uint8{41, 50, 56}
	}
	return [3]uint8{uint8(r), uint8(g), uint8(b)}
}

func (printer *pageRenderer) renderPreBlock(node *htmlnode.Node) error {
	lang := pdfCodeLanguage(node)
	columns := printer.repairs.Blocks[printer.proofBlock].CodeColumns
	raw := strings.TrimRight(strings.ReplaceAll(visible(node), "\t", "    "), "\n")
	if raw == "" {
		return printer.pdf.Error()
	}
	if err := printer.validateText(raw); err != nil {
		return err
	}
	var spans []codehighlight.Span
	if lang != "" {
		spans = codehighlight.Highlight(raw, lang)
	} else {
		spans = []codehighlight.Span{{Text: raw}}
	}

	codeSize := printer.bodySize - 2
	lineH := 5 * printer.lineScale
	padX, padY := 2.0, 2.0
	maxW := max(10.0, printer.contentWidth()-padX*2)

	lines := splitHighlightedLines(spans)
	wrapped := make([][]pdfCodeSegment, 0, len(lines))
	for _, line := range lines {
		wrapped = append(wrapped, printer.wrapCodeLine(line, maxW, codeSize, columns)...)
	}
	if columns > 0 && len(wrapped) > len(lines) && printer.proof != nil {
		if printer.proof.WrappedCode == nil {
			printer.proof.WrappedCode = make(map[int]bool)
		}
		printer.proof.WrappedCode[printer.proofBlock] = true
	}
	if len(wrapped) == 0 {
		wrapped = append(wrapped, nil)
	}

	index := 0
	for index < len(wrapped) {
		if printer.pdf.GetY()+lineH+padY*2 > printer.bottom() {
			printer.pdf.AddPage()
			printer.activeFont = ""
		}
		startY := printer.pdf.GetY()
		availH := printer.bottom() - startY - padY*2
		fit := max(1, int(availH/lineH))
		end := min(len(wrapped), index+fit)
		chunk := wrapped[index:end]

		boxH := float64(len(chunk))*lineH + padY*2
		printer.pdf.SetFillColor(printer.outputColor("code", 0xf3f5f6))
		printer.rectangle(printer.contentX(), startY, printer.contentWidth(), boxH, "F")

		curY := startY + padY
		for _, segs := range chunk {
			curX := printer.contentX() + padX
			for _, seg := range segs {
				if seg.text == "" {
					continue
				}
				var inkR, inkG, inkB int
				if !seg.hasColor || (printer.theme != nil && printer.theme.DarkPaper()) {
					// Highlight spans use a light-paper palette. Preserve readable code
					// ink on an explicitly captured dark reading surface or plain code blocks.
					inkR, inkG, inkB = printer.baseTextColor()
				} else {
					inkR, inkG, inkB = int(seg.color[0]), int(seg.color[1]), int(seg.color[2])
				}
				printer.pdf.SetTextColor(inkR, inkG, inkB)
				for _, run := range printer.splitCodeFontRuns(seg.text) {
					if !containsSupplementaryRune(run.text) {
						printer.ensureFont(run.font, codeSize)
						w := printer.pdf.GetStringWidth(run.text)
						printer.pdf.SetXY(curX, curY)
						printer.cell(w, lineH, run.text, inlineStyle{code: true})
						curX += w
						continue
					}
					var plain strings.Builder
					flushPlain := func() {
						if plain.Len() == 0 {
							return
						}
						txt := plain.String()
						plain.Reset()
						printer.ensureFont(run.font, codeSize)
						printer.pdf.SetTextColor(inkR, inkG, inkB)
						w := printer.pdf.GetStringWidth(txt)
						printer.pdf.SetXY(curX, curY)
						printer.cell(w, lineH, txt, inlineStyle{code: true})
						curX += w
					}
					for _, r := range run.text {
						if r > 0xFFFF {
							flushPlain()
							if outline, err := printer.validateOrResolveRune(r); err == nil && outline != nil {
								w := supplementaryGlyphWidthMM(outline, codeSize)
								baselineY := curY + lineH/2 + (codeSize*25.4/72.0)*.3
								printer.drawSupplementaryGlyph(r, outline, inlineStyle{color: [3]uint8{uint8(inkR), uint8(inkG), uint8(inkB)}, hasColor: true}, codeSize, curX, curY, lineH, baselineY)
								curX += w
							}
							continue
						}
						plain.WriteRune(r)
					}
					flushPlain()
				}
			}
			curY += lineH
		}
		printer.pdf.SetXY(printer.contentX(), startY+boxH)
		index = end
	}

	printer.pdf.SetTextColor(printer.baseTextColor())
	printer.pdf.Ln(3)
	return printer.pdf.Error()
}

func splitHighlightedLines(spans []codehighlight.Span) [][]pdfCodeSegment {
	lines := [][]pdfCodeSegment{{}}
	for _, sp := range spans {
		hasColor := sp.Hex != ""
		color := parseHexRGB(sp.Hex)
		parts := strings.Split(sp.Text, "\n")
		for idx, part := range parts {
			if idx > 0 {
				lines = append(lines, nil)
			}
			if part == "" {
				continue
			}
			last := len(lines) - 1
			lines[last] = append(lines[last], pdfCodeSegment{text: part, color: color, hasColor: hasColor})
		}
	}
	return lines
}

func (printer *pageRenderer) wrapCodeLine(segs []pdfCodeSegment, maxW, codeSize float64, columns int) [][]pdfCodeSegment {
	if len(segs) == 0 {
		return [][]pdfCodeSegment{{}}
	}
	var out [][]pdfCodeSegment
	var cur []pdfCodeSegment
	var curW float64
	var used int
	flush := func() {
		out = append(out, cur)
		cur = nil
		curW = 0
		used = 0
	}
	for _, seg := range segs {
		w := printer.measureCodeWidth(seg.text, codeSize)
		size := utf8.RuneCountInString(seg.text)
		if curW+w <= maxW && (columns == 0 || used+size <= columns) {
			cur = append(cur, seg)
			curW += w
			used += size
			continue
		}
		var chunk strings.Builder
		for _, r := range seg.text {
			var rw float64
			if r > 0xFFFF {
				if outline, err := printer.validateOrResolveRune(r); err == nil && outline != nil {
					rw = supplementaryGlyphWidthMM(outline, codeSize)
				}
			}
			if rw == 0 {
				rs := string(r)
				printer.ensureFont(printer.codeFontForRune(r), codeSize)
				rw = printer.pdf.GetStringWidth(rs)
			}
			if (curW+rw > maxW || columns > 0 && used >= columns) && used > 0 {
				if chunk.Len() > 0 {
					cur = append(cur, pdfCodeSegment{text: chunk.String(), color: seg.color, hasColor: seg.hasColor})
					chunk.Reset()
				}
				flush()
			}
			chunk.WriteRune(r)
			curW += rw
			used++
		}
		if chunk.Len() > 0 {
			cur = append(cur, pdfCodeSegment{text: chunk.String(), color: seg.color, hasColor: seg.hasColor})
		}
	}
	if len(cur) > 0 || len(out) == 0 {
		out = append(out, cur)
	}
	return out
}
