package exportpdf

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"markstack/internal/diagramrender"
	"markstack/internal/exporthtml"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
)

const vectorScale = 25.4 / 96

type pdfVector struct {
	scene     vectorrender.Scene
	inline    bool
	body      string
	diagram   bool
	flowchart bool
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

func (printer *pageRenderer) prepareVectors(main *htmlnode.Node, vectors []exporthtml.Vector) error {
	printer.vectors = make([]pdfVector, len(vectors))
	// Choose the final scene before the preceding heading measures its figure.
	compact := map[int]bool{}
	block := 0
	for node := main.FirstChild; node != nil; node = node.NextSibling {
		if node.Type != htmlnode.ElementNode {
			continue
		}
		block++
		if printer.repairs.Blocks[block].CompactDiagram {
			if i := vectorIndex(node); i >= 0 {
				compact[i] = true
			}
		}
	}
	printer.ensureFont("Unicode", printer.bodySize)
	measure := func(value string, size float64) float64 {
		safe := normalizePDFMathAlnum(value)
		if validatePDFText(safe) != nil {
			return float64(len(safe)) * size * 0.5
		}
		printer.ensureFont("Unicode", size*.75)
		return printer.pdf.GetStringWidth(safe) / vectorScale
	}
	for index, vector := range vectors {
		if len(vector.Scene.Ops) == 0 {
			continue
		}
		scene := vector.Scene
		if vector.Math {
			size := 21 * printer.bodySize / 11
			if vector.Inline {
				size = printer.bodySize / .75
			}
			if layout, err := mathrender.Layout(vector.Body, size, measure); err == nil {
				scene = layout
			}
		} else {
			render := diagramrender.Layout
			if compact[index] {
				render = diagramrender.CompactFlowchart
			}
			if layout, err := render(vector.Body, measure); err == nil {
				scene = layout
			}
		}
		if len(scene.Ops) > 0 {
			ops := make([]vectorrender.Op, len(scene.Ops))
			copy(ops, scene.Ops)
			for i := range ops {
				if ops[i].Text != "" && len(ops[i].Points) == 0 {
					ops[i].Text = normalizePDFMathAlnum(ops[i].Text)
					if err := validatePDFText(ops[i].Text); err != nil {
						return err
					}
				}
			}
			scene.Ops = ops
		}
		if printer.theme != nil && printer.theme.DarkPaper() {
			scene = scene.WithBackground("#f8fafc")
		}
		printer.vectors[index] = pdfVector{scene: scene, inline: vector.Inline, body: vector.Body, diagram: !vector.Math, flowchart: !vector.Math && diagramrender.IsFlowchart(vector.Body)}
	}
	printer.ensureFont(printer.bodyFontName(), printer.bodySize)
	return nil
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
	return min(vectorScale, width/vector.scene.Width, height/vector.scene.Height)
}

func (printer *pageRenderer) vectorBlock(node *htmlnode.Node, vector *pdfVector) {
	scale := vector.fit(printer.contentWidth(), printer.figureHeight(node, printer.height()-6, 3))
	height := vector.scene.Height * scale
	if printer.pdf.GetY()+height > printer.bottom() {
		printer.pdf.AddPage()
	}
	printer.drawVector(vector, printer.contentX()+(printer.contentWidth()-vector.scene.Width*scale)/2, printer.pdf.GetY(), scale)
	printer.pdf.Ln(height + 3)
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
			var smallest float64
			for _, op := range scene.Ops {
				if op.Kind == vectorrender.Text && op.Size > 0 && strings.TrimSpace(op.Text) != "" {
					pt := op.Size * scale * 72 / 25.4
					if smallest == 0 || pt < smallest {
						smallest = pt
					}
				}
			}
			printer.proof.recordDiagram(pdf.PageNo(), printer.proofBlock, smallest, vector.flowchart)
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
			// Core Courier covers ASCII; other scripts retain the embedded
			// Unicode face rather than losing glyphs to an 8-bit font.
			if len(op.Points) == 0 && op.Mono && strings.IndexFunc(op.Text, func(r rune) bool { return r > 0x7f }) < 0 {
				family = "Courier"
			}
			// Set font state outside q/Q so the renderer's font cache remains
			// consistent after an italic transform restores graphics state.
			printer.ensureFont(family, op.Size*scale*72/25.4)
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
			if op.Bold {
				pdf.SetDrawColor(inkR, inkG, inkB)
				pdf.SetLineWidth(0.1)
				pdf.SetTextRenderingMode(2)
			}
			pdf.Text(left, top, op.Text)
			if op.Bold {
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
