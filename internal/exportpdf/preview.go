package exportpdf

import (
	"errors"
	"math"
	"strconv"
	"strings"

	htmlnode "golang.org/x/net/html"
	"markstack/internal/exporthtml"
	"markstack/internal/vectorrender"
)

// Proof is the display list from the PDF writer's layout pass. Coordinates are
// millimeters from the top left. Text size is in points, Y is its baseline.
type Proof struct {
	KeyLabelBlocks map[rune]int // First replaceable occurrence in regular text.
	BlockTags      []string
	Width, Height  float64
	landscape      map[int]bool // zero-based sheet index
	Paper          uint32
	Starts         []int
	Truncated      bool
	TotalPages     int // Full PDF count even when only a prefix is available for preview.
	Pages          [][]ProofItem
	Diagrams       []DiagramMetric // Lightweight measurements also cover pages outside the display list.
	Tables         map[int]TableMetric
	Images         map[string][]byte
	WrappedCode    map[int]bool // Blocks actually wrapped by the selected code layout.
	pageAlias      string
	itemCount      int
}

// Fail closed if sanitizing, expanding or dropping HTML changed the block
// structure. Template appendices and generated footnotes have no click target.
func (p *Proof) mapBlocks(main *htmlnode.Node, blocks []exporthtml.PDFBlock, hasExtra bool) {
	if len(blocks) == 0 {
		return
	}
	starts := make([]int, 0, len(blocks))
	tags := make([]string, 0, len(blocks))
	for node := main.FirstChild; node != nil; node = node.NextSibling {
		if node.Type != htmlnode.ElementNode || (hasExtra && node == main.LastChild) {
			continue
		}
		if len(starts) >= len(blocks) {
			return
		}
		block := blocks[len(starts)]
		if node.Data != block.Tag && !(node.Data == "markstack-vector" && block.Tag == "pre") && !(node.Data == "pre" && block.Tag == "markstack-vector") {
			return
		}
		starts = append(starts, block.Start)
		tags = append(tags, node.Data)
	}
	if len(starts) == len(blocks) {
		p.Starts = starts
		p.BlockTags = tags
	}
}

func (p *pageRenderer) paintPaper() {
	if p.proof != nil {
		p.proof.Paper = proofColor(p.pdf.GetFillColor())
	}
	p.pdf.Rect(0, 0, p.sheetWidth(), p.sheetHeight(), "F")
}

type ProofItem struct {
	X, Y, W, H, Size                    float64
	Text, Image                         string
	Bold, Italic, Serif, Mono, TrueBold bool
	Ink, Fill                           uint32 // RRGGBB, with a nonzero high byte for opaque paint
	Scene                               *vectorrender.Scene
	Block                               int
	Heading                             bool
	Running                             bool
}

func proofColor(r, g, b int) uint32 {
	return 0xff000000 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

func (options Options) paperName() (string, error) {
	if options.MarginMM != 0 && !(options.MarginMM >= 6 && options.MarginMM <= 50) ||
		options.BodyPt != 0 && !(options.BodyPt >= 8 && options.BodyPt <= 24) {
		return "", ErrLayout
	}
	switch options.Paper {
	case "", "A4":
		return "A4", nil
	case "A5", "Letter":
		return options.Paper, nil
	default:
		return "", errors.New("unsupported paper size")
	}
}

func (p *Proof) PageSize(index int) (width, height float64) {
	if p.landscape[index] {
		return p.Height, p.Width
	}
	return p.Width, p.Height
}

const maxProofItems = 300000

type DiagramMetric struct {
	Page, Block          int
	FirstPage, LastPage  int
	Pt                   float64
	Flowchart, Previewed bool
	Sequence, Landscape  bool
}

type TableMetric struct {
	FirstPage, LastPage            int
	Columns                        int
	ColumnWidth                    float64
	Previewed, Landscape, Overflow bool
	Narrow, RepeatedHeader         bool
}

func (m TableMetric) Fits() bool {
	return m.Previewed && m.Columns > 0 && !m.Overflow && !m.Narrow
}

func (m TableMetric) FitsLandscape() bool {
	return m.Landscape && m.Fits()
}

func (p *Proof) recordDiagram(page, block int, pt float64, flowchart bool) {
	if block < 1 || pt <= 0 {
		return
	}
	metric := DiagramMetric{Page: page, FirstPage: page, LastPage: page, Block: block, Pt: pt, Flowchart: flowchart, Previewed: p.itemCount < maxProofItems}
	// A container may hold several diagrams. Report its smallest label once.
	if n := len(p.Diagrams); n > 0 && p.Diagrams[n-1].Block == block {
		prev := &p.Diagrams[n-1]
		prev.LastPage = page
		prev.Previewed = prev.Previewed && metric.Previewed
		if prev.Pt > pt {
			prev.Pt, prev.Page = pt, page
		}
		return
	}
	p.Diagrams = append(p.Diagrams, metric)
}

func (p *Proof) add(page int, item ProofItem) {
	if p == nil || page < 1 {
		return
	}
	// Bound the extra memory used by a proof independently of PDF compression.
	if p.itemCount >= maxProofItems {
		p.Truncated = true
		return
	}
	for len(p.Pages) < page {
		p.Pages = append(p.Pages, nil)
	}
	p.Pages[page-1] = append(p.Pages[page-1], item)
	p.itemCount++
}

func (p *Proof) finish(pages int) {
	if p == nil {
		return
	}
	p.TotalPages = pages
	for !p.Truncated && len(p.Pages) < pages {
		p.Pages = append(p.Pages, nil)
	}
	if p.pageAlias != "" {
		for _, page := range p.Pages {
			for i := range page {
				if page[i].Running {
					page[i].Text = strings.ReplaceAll(page[i].Text, p.pageAlias, strconv.Itoa(pages))
				}
			}
		}
	}
}

func (p *pageRenderer) measureTextWidth(value string, sizePt float64) float64 {
	if !containsSupplementaryRune(value) {
		return p.pdf.GetStringWidth(value)
	}
	var total float64
	var plain strings.Builder
	flush := func() {
		if plain.Len() == 0 {
			return
		}
		total += p.pdf.GetStringWidth(plain.String())
		plain.Reset()
	}
	for _, r := range value {
		if r > 0xFFFF {
			flush()
			if outline, ok := p.resolveSupplementaryRune(r); ok {
				total += supplementaryGlyphWidthMM(outline, sizePt)
			} else {
				total += sizePt * 25.4 / 72.0
			}
			continue
		}
		plain.WriteRune(r)
	}
	flush()
	return total
}

func (p *pageRenderer) textAt(x, y float64, value string) {
	// SetPage changes the output stream, but not fpdf's current height.
	// TOC numbers may be backfilled after a landscape sheet.
	_, height, _ := p.pdf.PageSize(p.pdf.PageNo())
	_, current := p.pdf.GetPageSize()
	if !containsSupplementaryRune(value) {
		if p.proof != nil {
			size, _ := p.pdf.GetFontSize()
			p.proof.add(p.pdf.PageNo(), ProofItem{X: x, Y: y, W: p.pdf.GetStringWidth(value), Text: value, Size: size, Ink: proofColor(p.pdf.GetTextColor()), Running: true})
		}
		p.pdf.Text(x, y+current-height, value)
		return
	}
	sizePt, sizeMM := p.pdf.GetFontSize()
	inkR, inkG, inkB := p.pdf.GetTextColor()
	savedFont, savedStyle, savedSize := p.activeFont, p.activeFontStyle, p.activeFontSize
	curX := x
	var plain strings.Builder
	flushPlain := func() {
		if plain.Len() == 0 {
			return
		}
		txt := plain.String()
		plain.Reset()
		if savedFont != "" {
			p.ensureFontStyle(savedFont, savedStyle, savedSize)
		}
		p.pdf.SetTextColor(inkR, inkG, inkB)
		w := p.pdf.GetStringWidth(txt)
		if p.proof != nil {
			p.proof.add(p.pdf.PageNo(), ProofItem{X: curX, Y: y, W: w, Text: txt, Size: sizePt, Ink: proofColor(inkR, inkG, inkB), Running: true})
		}
		p.pdf.Text(curX, y+current-height, txt)
		curX += w
	}
	for _, r := range value {
		if r > 0xFFFF {
			flushPlain()
			if outline, ok := p.resolveSupplementaryRune(r); ok && outline.UnitsPerEm > 0 {
				mmPerUnit := sizeMM / float64(outline.UnitsPerEm)
				w := float64(outline.Advance) * mmPerUnit
				p.emitSupplementaryGlyphPDF(r, outline, false, false, mmPerUnit, curX, y+current-height, inkR, inkG, inkB)
				if p.proof != nil {
					scene := buildSupplementaryProofScene(r, outline, mmPerUnit, w, sizeMM*1.2, sizeMM, inkR, inkG, inkB)
					p.proof.add(p.pdf.PageNo(), ProofItem{X: curX, Y: y - sizeMM, W: w, H: sizeMM * 1.2, Scene: &scene, Running: true})
				}
				curX += w
			}
			continue
		}
		plain.WriteRune(r)
	}
	flushPlain()
	if savedFont != "" {
		p.ensureFontStyle(savedFont, savedStyle, savedSize)
	}
	p.pdf.SetTextColor(inkR, inkG, inkB)
}

func (p *pageRenderer) cell(w, h float64, value string, style inlineStyle) {
	x := p.pdf.GetX()
	p.pdf.CellFormat(w, h, value, "", 0, "", false, style.internalLink, style.link)
	if p.proof != nil {
		pt, mm := p.pdf.GetFontSize()
		p.proof.add(p.pdf.PageNo(), ProofItem{X: x + p.pdf.GetCellMargin(), Y: p.pdf.GetY() + h/2 + mm*.3, W: w, H: h, Size: pt, Text: value, Ink: proofColor(p.pdf.GetTextColor()), Bold: style.bold, Italic: style.italic, Serif: p.activeFont == "SerifBody", Mono: p.activeFont == "CodeMono", TrueBold: p.activeFont == "UnicodeBold", Block: p.proofBlock, Heading: p.proofHeading})
	}
}

func (p *pageRenderer) recordLines(value string, width, h float64, fill bool) {
	if p.proof == nil || p.pdf.Error() != nil {
		return
	}
	pt, mm := p.pdf.GetFontSize()
	page := p.pdf.PageNo()
	x, y := p.pdf.GetXY()
	// Use the writer's own UTF-8 splitter before MultiCell moves the cursor.
	for _, line := range p.pdf.SplitText(strings.ReplaceAll(value, "\r", ""), width) {
		if y+h > p.bottom() {
			page++
			y = p.effectiveTop()
		}
		if fill {
			p.proof.add(page, ProofItem{X: x, Y: y, W: width, H: h, Fill: proofColor(p.pdf.GetFillColor()), Block: p.proofBlock})
		}
		p.proof.add(page, ProofItem{X: x + p.pdf.GetCellMargin(), Y: y + h/2 + mm*.3, Size: pt, W: p.pdf.GetStringWidth(line), H: h, Text: line, Ink: proofColor(p.pdf.GetTextColor()), Serif: p.activeFont == "SerifBody", Mono: p.activeFont == "CodeMono", TrueBold: p.activeFont == "UnicodeBold", Block: p.proofBlock})
		y += h
	}
}

func (p *pageRenderer) rectangle(x, y, w, h float64, style string) {
	if p.proof != nil {
		item := ProofItem{X: x, Y: y, W: w, H: h, Size: p.pdf.GetLineWidth(), Block: p.proofBlock}
		if strings.Contains(style, "F") {
			item.Fill = proofColor(p.pdf.GetFillColor())
		}
		if strings.Contains(style, "D") {
			item.Ink = proofColor(p.pdf.GetDrawColor())
		}
		p.proof.add(p.pdf.PageNo(), item)
	}
	p.pdf.Rect(x, y, w, h, style)
}

func (p *pageRenderer) rule(x, y, x2, y2 float64) {
	if p.proof != nil {
		w := p.pdf.GetLineWidth()
		p.proof.add(p.pdf.PageNo(), ProofItem{X: min(x, x2), Y: min(y, y2), W: max(w, math.Abs(x-x2)), H: max(w, math.Abs(y-y2)), Fill: proofColor(p.pdf.GetDrawColor()), Block: p.proofBlock})
	}
	p.pdf.Line(x, y, x2, y2)
}

func (p *pageRenderer) placeImage(img preparedImage, x, y float64) {
	if p.proof != nil {
		p.proof.add(p.pdf.PageNo(), ProofItem{X: x, Y: y, W: img.width, H: img.height, Image: img.name, Block: p.proofBlock})
	}
	p.pdf.ImageOptions(img.name, x, y, img.width, img.height, false, img.options, 0, "")
}
