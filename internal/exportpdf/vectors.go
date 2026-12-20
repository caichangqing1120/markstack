package exportpdf

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"markstack/internal/bundledfont"
	"markstack/internal/diagramrender"
	"markstack/internal/exporthtml"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
)

const vectorScale = 25.4 / 96

var (
	layoutMathFunc    = mathrender.Layout
	layoutDiagramFunc = diagramrender.Layout
)

type pdfVector struct {
	scene            vectorrender.Scene
	continuation     []vectorrender.Scene
	maxScale         float64
	inline           bool
	body             string
	diagram          bool
	flowchart        bool
	sequence         bool
	deferredSequence bool
	landscape        bool
}

func normalizePDFMathAlnum(value string) string {
	hasMathAlnum := false
	for _, r := range value {
		if r >= 0x1D400 && r <= 0x1D7FF {
			hasMathAlnum = true
			break
		}
	}
	if !hasMathAlnum {
		return value
	}
	var out strings.Builder
	out.Grow(len(value))
	for _, r := range value {
		switch {
		case r >= 0x1D400 && r <= 0x1D6A3:
			off := (r - 0x1D400) % 52
			if off < 26 {
				out.WriteRune('A' + off)
			} else {
				out.WriteRune('a' + (off - 26))
			}
		case r == 0x1D6A4:
			out.WriteByte('i')
		case r == 0x1D6A5:
			out.WriteByte('j')
		case r >= 0x1D7CE && r <= 0x1D7FF:
			out.WriteRune('0' + (r-0x1D7CE)%10)
		case r >= 0x1D6A8 && r <= 0x1D7CB:
			off := (r - 0x1D6A8) % 58
			switch {
			case off < 25:
				if off == 17 {
					out.WriteRune('Θ')
				} else {
					out.WriteRune('Α' + off)
				}
			case off == 25:
				out.WriteRune('∇')
			case off >= 26 && off < 51:
				out.WriteRune('α' + (off - 26))
			default:
				out.WriteRune('∂')
			}
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

// Transform the visible label, never the Mermaid syntax. Brackets in a
// Unicode label would otherwise be parsed as a different node shape.
func (printer *pageRenderer) vectorText(value string) string {
	value = normalizePDFMathAlnum(value)
	if printer.repairs.CodepointLabels {
		return labelPDFCodepoints(value)
	}
	return value
}

func (printer *pageRenderer) prepareVectors(main *htmlnode.Node, vectors []exporthtml.Vector) error {
	printer.vectors = make([]pdfVector, len(vectors))
	printer.ensureFont("Unicode", printer.bodySize)
	measure := func(value string, size float64) float64 {
		safe := printer.vectorText(value)
		if printer.validateText(safe) != nil {
			return float64(len(safe)) * size * 0.5
		}
		printer.ensureFont("Unicode", size*.75)
		return printer.measureTextWidth(safe, size*.75) / vectorScale
	}
	var compactBlocks map[int]bool
	if len(printer.repairs.Blocks) > 0 {
		block := 0
		for node := main.FirstChild; node != nil; node = node.NextSibling {
			if node.Type != htmlnode.ElementNode {
				continue
			}
			block++
			if printer.repairs.Blocks[block].CompactDiagram {
				if idx := vectorIndex(node); idx >= 0 {
					if compactBlocks == nil {
						compactBlocks = make(map[int]bool)
					}
					compactBlocks[idx] = true
				}
			}
		}
	}
	remaining := 32 << 20
	var failed map[int]exporthtml.Vector
	recordFailed := func(idx int, vec exporthtml.Vector) {
		if failed == nil {
			failed = make(map[int]exporthtml.Vector)
		}
		failed[idx] = vec
	}
	for index, vector := range vectors {
		if !vector.Deferred && len(vector.Scene.Ops) == 0 {
			continue
		}
		scene := vector.Scene
		entry := pdfVector{inline: vector.Inline, body: vector.Body, diagram: !vector.Math}
		if vector.Math {
			size := 21 * printer.bodySize / 11
			if vector.Inline {
				size = printer.bodySize / .75
			}
			if vector.Body != "" {
				if layout, err := layoutMathFunc(vector.Body, size, measure); err == nil {
					scene = layout
				} else if vector.Deferred {
					scene = vectorrender.Scene{}
				}
			}
			if len(scene.Ops) == 0 {
				if vector.Deferred {
					recordFailed(index, vector)
				}
				continue
			}
			remaining -= vectorSceneCost(scene, vector.Label, vector.Body)
			if remaining < 0 {
				return ErrTooLarge
			}
		} else {
			entry.flowchart = diagramrender.IsFlowchart(vector.Body)
			entry.sequence = diagramrender.IsSequence(vector.Body)
			if entry.sequence && compactBlocks[index] {
				entry.deferredSequence = true
				printer.vectors[index] = entry
				continue
			}
			if vector.Body != "" {
				if layout, err := layoutDiagramFunc(vector.Body, measure); err == nil {
					scene = layout
				} else if vector.Deferred {
					scene = vectorrender.Scene{}
				}
			}
			if len(scene.Ops) == 0 {
				if vector.Deferred {
					recordFailed(index, vector)
				}
				continue
			}
			remaining -= vectorSceneCost(scene, vector.Label, vector.Body)
			if remaining < 0 {
				return ErrTooLarge
			}
		}
		entry.scene = scene
		printer.vectors[index] = entry
	}
	if err := printer.planFigureSheets(main, measure); err != nil {
		return err
	}
	for index := range printer.vectors {
		entry := &printer.vectors[index]
		if !entry.deferredSequence {
			continue
		}
		entry.deferredSequence = false
		vector := vectors[index]
		if len(entry.scene.Ops) == 0 && vector.Body != "" {
			if layout, err := layoutDiagramFunc(vector.Body, measure); err == nil {
				entry.scene = layout
			}
		}
		if len(entry.scene.Ops) == 0 {
			if vector.Deferred {
				recordFailed(index, vector)
			}
			continue
		}
		remaining -= vectorSceneCost(entry.scene, vector.Label, vector.Body)
		for _, part := range entry.continuation {
			remaining -= vectorSceneCost(part, "", "")
		}
		if remaining < 0 {
			return ErrTooLarge
		}
	}
	if len(failed) > 0 {
		printer.replaceFailedVectors(main, failed)
	}
	for i := range printer.vectors {
		entry := &printer.vectors[i]
		if len(entry.scene.Ops) == 0 {
			continue
		}
		var err error
		entry.scene, err = printer.prepareScene(entry.scene)
		if err != nil {
			return err
		}
		for j, part := range entry.continuation {
			entry.continuation[j], err = printer.prepareScene(part)
			if err != nil {
				return err
			}
		}
	}
	printer.ensureFont(printer.bodyFontName(), printer.bodySize)
	return nil
}

func vectorSceneCost(scene vectorrender.Scene, label, body string) int {
	cost := len(scene.Ops)*128 + len(label) + len(body) + 128
	for _, op := range scene.Ops {
		cost += len(op.Points)*16 + len(op.Text) + len(op.Fill)
	}
	return cost
}

func (printer *pageRenderer) replaceFailedVectors(root *htmlnode.Node, failed map[int]exporthtml.Vector) {
	var visit func(*htmlnode.Node)
	visit = func(parent *htmlnode.Node) {
		for child := parent.FirstChild; child != nil; {
			next := child.NextSibling
			if child.Type == htmlnode.ElementNode {
				if idx := vectorIndex(child); idx >= 0 {
					if vec, ok := failed[idx]; ok {
						replacement := buildFailedVectorNode(vec)
						normalizePDFBundledFontGlyphs(replacement)
						if printer.repairs.CodepointLabels {
							mapPDFText(replacement, labelPDFCodepoints)
						}
						parent.InsertBefore(replacement, child)
						parent.RemoveChild(child)
						child = next
						continue
					}
				}
				visit(child)
			}
			child = next
		}
	}
	visit(root)
}

func buildFailedVectorNode(vec exporthtml.Vector) *htmlnode.Node {
	if vec.Math {
		code := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Code, Data: "code"}
		code.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: vec.Label + " [不支持的公式]"})
		if vec.Inline {
			return code
		}
		pre := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Pre, Data: "pre"}
		pre.AppendChild(code)
		return pre
	}
	code := &htmlnode.Node{
		Type:     htmlnode.ElementNode,
		DataAtom: atom.Code,
		Data:     "code",
		Attr:     []htmlnode.Attribute{{Key: "class", Val: "language-mermaid"}},
	}
	code.AppendChild(&htmlnode.Node{Type: htmlnode.TextNode, Data: vec.Body})
	pre := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Pre, Data: "pre"}
	pre.AppendChild(code)
	return pre
}

func (printer *pageRenderer) vectorForPlan(node *htmlnode.Node) *pdfVector {
	index := vectorIndex(node)
	if index >= 0 && index < len(printer.vectors) && (len(printer.vectors[index].scene.Ops) > 0 || printer.vectors[index].deferredSequence) {
		return &printer.vectors[index]
	}
	return nil
}

func (printer *pageRenderer) prepareScene(scene vectorrender.Scene) (vectorrender.Scene, error) {
	if len(scene.Ops) > 0 {
		ops := make([]vectorrender.Op, len(scene.Ops))
		copy(ops, scene.Ops)
		for i := range ops {
			if ops[i].Text != "" && len(ops[i].Points) == 0 {
				ops[i].Text = printer.vectorText(ops[i].Text)
				if err := printer.validateText(ops[i].Text); err != nil {
					return vectorrender.Scene{}, err
				}
			}
		}
		scene.Ops = ops
	}
	if printer.theme != nil && printer.theme.DarkPaper() {
		scene = scene.WithBackground("#f8fafc")
	}
	return scene, nil
}

func (printer *pageRenderer) vector(node *htmlnode.Node) *pdfVector {
	index := vectorIndex(node)
	if index >= 0 && index < len(printer.vectors) && len(printer.vectors[index].scene.Ops) > 0 {
		return &printer.vectors[index]
	}
	return nil
}

func vectorIndex(node *htmlnode.Node) int {
	if node.Data != "markstack-vector" {
		return -1
	}
	for _, attr := range node.Attr {
		if attr.Key == "data-index" {
			index, err := strconv.Atoi(attr.Val)
			if err == nil {
				return index
			}
		}
	}
	return -1
}

func (printer *pageRenderer) hasVector(node *htmlnode.Node) bool {
	if printer.vector(node) != nil {
		return true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if printer.hasVector(child) {
			return true
		}
	}
	return false
}

func (vector *pdfVector) fit(width, height float64) float64 {
	limit := vectorScale
	if vector.maxScale > 0 {
		limit = vector.maxScale
	}
	return min(limit, width/vector.scene.Width, height/vector.scene.Height)
}

func (printer *pageRenderer) vectorBlock(node *htmlnode.Node, vector *pdfVector) {
	var captionFlow *inlineFlow
	var captionH float64
	if vector.diagram && !vector.inline {
		printer.figureSeq++
		if printer.autoCaptionNumbers {
			captionText := printer.formatCaption("figure", printer.figureSeq, "")
			captionFlow, captionH, _ = printer.prepareCaption(captionText)
		}
	}
	captionExtra := 0.0
	if captionFlow != nil && captionH > 0 && len(vector.continuation) == 0 {
		captionExtra = captionH + 1.5
	}
	scale := vector.fit(printer.contentWidth(), max(10.0, printer.figureHeight(node, printer.height()-6-captionExtra, 3)))
	height := vector.scene.Height * scale
	if printer.pdf.GetY()+height+captionExtra > printer.bottom() {
		printer.addSheet(vector.landscape)
	}
	printer.drawVector(vector, printer.contentX()+(printer.contentWidth()-vector.scene.Width*scale)/2, printer.pdf.GetY(), scale)
	if len(vector.continuation) == 0 && captionFlow != nil {
		printer.pdf.Ln(height + 1.5)
		printer.drawCaption(captionFlow, 3)
		return
	}
	printer.pdf.Ln(height + 3)
	for idx, scene := range vector.continuation {
		printer.addSheet(vector.landscape)
		part := *vector
		part.scene = scene
		printer.drawVector(&part, printer.contentX()+(printer.contentWidth()-scene.Width*scale)/2, printer.pdf.GetY(), scale)
		if idx == len(vector.continuation)-1 && captionFlow != nil {
			printer.pdf.Ln(scene.Height*scale + 1.5)
			printer.drawCaption(captionFlow, 3)
		} else {
			printer.pdf.Ln(scene.Height*scale + 3)
		}
	}
}

func vectorFillRGB(hex string) (int, int, int, bool) {
	if len(hex) != 7 || hex[0] != '#' {
		return 0, 0, 0, false
	}
	nibble := func(b byte) (int, bool) {
		switch {
		case b >= '0' && b <= '9':
			return int(b - '0'), true
		case b >= 'a' && b <= 'f':
			return int(b-'a') + 10, true
		case b >= 'A' && b <= 'F':
			return int(b-'A') + 10, true
		default:
			return 0, false
		}
	}
	pair := func(hi, lo byte) (int, bool) {
		a, ok1 := nibble(hi)
		b, ok2 := nibble(lo)
		return a*16 + b, ok1 && ok2
	}
	r, ok1 := pair(hex[1], hex[2])
	g, ok2 := pair(hex[3], hex[4])
	b, ok3 := pair(hex[5], hex[6])
	if !ok1 || !ok2 || !ok3 {
		return 0, 0, 0, false
	}
	return r, g, b, true
}

func (printer *pageRenderer) drawVector(vector *pdfVector, x, y, scale float64) {
	scene := vector.scene
	pdf := printer.pdf
	if printer.proof != nil {
		item := ProofItem{X: x, Y: y, W: scene.Width * scale, H: scene.Height * scale, Scene: &scene, Block: printer.proofBlock}
		if vector.diagram {
			smallest := smallestDiagramText(scene, scale)
			printer.proof.recordDiagram(pdf.PageNo(), printer.proofBlock, smallest, vector.flowchart)
			if smallest > 0 && printer.proofBlock > 0 {
				metrics := printer.proof.Diagrams
				metrics[len(metrics)-1].Sequence = vector.sequence
				metrics[len(metrics)-1].Landscape = vector.landscape
			}
		}
		printer.proof.add(pdf.PageNo(), item)
	}
	printer.ensureFont("Unicode", printer.bodySize)
	for _, op := range scene.Ops {
		left, top := x+op.At.X*scale, y+op.At.Y*scale
		width, height := op.Width*scale, op.Height*scale
		pdf.SetDrawColor(87, 109, 132)
		pdf.SetFillColor(234, 242, 250)
		switch op.Kind {
		case vectorrender.Text:
			if op.Label {
				pdf.SetFillColor(255, 255, 255)
				pdf.RoundedRect(left-3*scale, top-op.Size*scale, width+6*scale, (op.Size+4)*scale, 2*scale, "1234", "F")
			}
			inkR, inkG, inkB := 36, 41, 47
			pdf.SetTextColor(inkR, inkG, inkB)
			family := "Unicode"
			fontStyle := ""
			fauxBold := op.Bold
			// Use bundled JetBrains Mono (CodeMono) when every rune is covered;
			// otherwise fall back to the embedded Unicode face.
			if len(op.Points) == 0 && op.Mono && printer.hasCodeMono && allRunesCoveredByMono(op.Text) {
				family = "CodeMono"
				if op.Bold && printer.hasCodeMonoBold {
					fontStyle = "B"
					fauxBold = false
				}
			}
			// Set font state outside q/Q so the renderer's font cache remains
			// consistent after an italic transform restores graphics state.
			printer.ensureFontStyle(family, fontStyle, op.Size*scale*72/25.4)
			if op.Italic {
				pdf.TransformBegin()
				pdf.TransformSkewX(10, left, top)
			}
			if len(op.Points) > 0 {
				var encoded strings.Builder
				for _, unit := range utf16.Encode([]rune(op.Text)) {
					fmt.Fprintf(&encoded, "%04X", unit)
				}
				pdf.RawWriteStr("/Span << /ActualText <FEFF" + encoded.String() + "> >> BDC")
				pdf.SetTextRenderingMode(3)
				// fpdf's text encoder only handles BMP UTF-8. The existing
				// Identity-H font accepts UTF-16, including script-letter pairs.
				_, pageHeight := pdf.GetPageSize()
				pdf.RawWriteStr(fmt.Sprintf("BT %.4f %.4f Td <%s> Tj ET", left*72/25.4, (pageHeight-top)*72/25.4, encoded.String()))
				pdf.SetTextRenderingMode(0)
				points := make([]fpdf.PointType, len(op.Points))
				for i, point := range op.Points {
					points[i] = fpdf.PointType{X: x + point.X*scale, Y: y + point.Y*scale}
				}
				pdf.SetFillColor(inkR, inkG, inkB)
				style := "F"
				if op.Bold {
					pdf.SetDrawColor(inkR, inkG, inkB)
					pdf.SetLineWidth(0.1)
					style = "DF"
				}
				pdf.Polygon(points, style)
				pdf.RawWriteStr("EMC")
				if op.Italic {
					pdf.TransformEnd()
				}
				continue
			}
			if containsSupplementaryRune(op.Text) {
				sizePt := op.Size * scale * 72 / 25.4
				sizeMM := op.Size * scale
				curX := left
				var plain strings.Builder
				flushPlain := func() {
					if plain.Len() == 0 {
						return
					}
					txt := plain.String()
					plain.Reset()
					printer.ensureFontStyle(family, fontStyle, sizePt)
					pdf.SetTextColor(inkR, inkG, inkB)
					if fauxBold {
						pdf.SetDrawColor(inkR, inkG, inkB)
						pdf.SetLineWidth(0.1)
						pdf.SetTextRenderingMode(2)
					}
					pdf.Text(curX, top, txt)
					if fauxBold {
						pdf.SetTextRenderingMode(0)
					}
					curX += pdf.GetStringWidth(txt)
				}
				for _, r := range op.Text {
					if r > 0xFFFF {
						flushPlain()
						if outline, ok := printer.resolveSupplementaryRune(r); ok && outline.UnitsPerEm > 0 {
							mmPerUnit := sizeMM / float64(outline.UnitsPerEm)
							printer.emitSupplementaryGlyphPDF(r, outline, op.Bold, false, mmPerUnit, curX, top, inkR, inkG, inkB)
							curX += float64(outline.Advance) * mmPerUnit
						}
						continue
					}
					plain.WriteRune(r)
				}
				flushPlain()
				if op.Italic {
					pdf.TransformEnd()
				}
				continue
			}
			if fauxBold {
				pdf.SetDrawColor(inkR, inkG, inkB)
				pdf.SetLineWidth(0.1)
				pdf.SetTextRenderingMode(2)
			}
			pdf.Text(left, top, op.Text)
			if fauxBold {
				pdf.SetTextRenderingMode(0)
			}
			if op.Italic {
				pdf.TransformEnd()
			}
		case vectorrender.Rect:
			if r, g, b, ok := vectorFillRGB(op.Fill); ok {
				pdf.SetFillColor(r, g, b)
			}
			pdf.SetLineWidth(op.Size * scale)
			if op.Radius > 0 {
				pdf.RoundedRect(left, top, width, height, op.Radius*scale, "1234", "DF")
			} else {
				pdf.Rect(left, top, width, height, "DF")
			}
		case vectorrender.Polygon:
			style := "F"
			if op.Size > 0 {
				pdf.SetLineWidth(op.Size * scale)
				style = "DF"
			} else {
				pdf.SetFillColor(87, 109, 132)
			}
			if r, g, b, ok := vectorFillRGB(op.Fill); ok {
				pdf.SetFillColor(r, g, b)
			}
			var points []fpdf.PointType
			for _, point := range op.Points {
				points = append(points, fpdf.PointType{X: x + point.X*scale, Y: y + point.Y*scale})
			}
			pdf.Polygon(points, style)
		case vectorrender.Line:
			pdf.SetLineWidth(op.Size * scale)
			if op.Dashed {
				pdf.SetDashPattern([]float64{5 * scale, 4 * scale}, 0)
			}
			for index := 1; index < len(op.Points); index++ {
				from, to := op.Points[index-1], op.Points[index]
				pdf.Line(x+from.X*scale, y+from.Y*scale, x+to.X*scale, y+to.Y*scale)
			}
			if op.Dashed {
				pdf.SetDashPattern(nil, 0)
			}
		}
	}
	printer.ensureFont(printer.bodyFontName(), printer.bodySize)
}

func allRunesCoveredByMono(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r > 0xFFFF || !bundledfont.MonoCoversRune(r) {
			return false
		}
	}
	return true
}
