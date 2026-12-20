package exportpdf

import (
	"strings"

	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"markstack/internal/diagramrender"
	"markstack/internal/vectorrender"
)

const MinimumDiagramPt = 8.0

func smallestDiagramText(scene vectorrender.Scene, scale float64) float64 {
	var smallest float64
	for _, op := range scene.Ops {
		if op.Kind == vectorrender.Text && op.Size > 0 && strings.TrimSpace(op.Text) != "" {
			pt := op.Size * scale * 72 / 25.4
			if smallest == 0 || pt < smallest {
				smallest = pt
			}
		}
	}
	return smallest
}

// Compare actual vector layouts, never a text rewrite. Keep a portrait sheet
// when equally readable, and use landscape only for this figure and its title.
func (v *pdfVector) fitDiagram(original vectorrender.Scene, measure vectorrender.Measure, layout pdfLayout, headings [2]float64, orientation DiagramOrientation) vectorrender.Scene {
	var compact vectorrender.Scene
	compactComputed := false
	for _, wide := range []bool{false, true} {
		if wide && orientation == DiagramPortrait || !wide && orientation == DiagramLandscape {
			continue
		}
		heading := headings[0]
		width, height := layout.width(), layout.height()-6
		if wide {
			heading = headings[1]
			width = layout.sheetHeight() - 2*layout.margin
			height = layout.sheetWidth() - layout.effectiveTop() - layout.effectiveBottom() - 6
		}
		if width <= 0 || height <= heading {
			continue
		}
		if v.sequence {
			parts, scale := fitSequence(v.body, measure, width, height-heading, height)
			if len(parts) > 0 {
				v.landscape, v.maxScale, v.continuation = wide, scale, parts[1:]
				return parts[0]
			}
			continue
		}
		if !compactComputed {
			compactComputed = true
			if v.flowchart {
				compact, _ = diagramrender.CompactFlowchart(v.body, measure)
			} else if isXYChartBody(v.body) {
				compact, _ = diagramrender.CompactXYChart(v.body, measure)
			}
		}
		for _, scene := range []vectorrender.Scene{compact, original} {
			if scene.Width <= 0 || scene.Height <= 0 {
				continue
			}
			// Some charts use small axis labels even at their intrinsic size.
			// Enlarge only a selected vector, up to 9 pt for the smallest label.
			limit := vectorScale
			if pt := smallestDiagramText(scene, vectorScale); pt > 0 && pt < MinimumDiagramPt {
				limit *= 9 / pt
			}
			scale := min(limit, width/scene.Width, (height-heading)/scene.Height)
			if smallestDiagramText(scene, scale) >= MinimumDiagramPt {
				v.landscape, v.maxScale = wide, scale
				return scene
			}
		}
	}
	return original
}

type figureSheet struct {
	landscape bool
	reserve   float64
}

// Consecutive headings travel with their target. Measure both orientations
// after parsing inline math, before adding the first sheet or drawing the TOC.
func (p *pageRenderer) planFigureSheets(main *htmlnode.Node, measure vectorrender.Measure) error {
	if len(p.repairs.Blocks) == 0 {
		return nil
	}
	p.figureSheets = make(map[*htmlnode.Node]figureSheet)
	var titles []*htmlnode.Node
	block := 0
	for node := main.FirstChild; node != nil; node = node.NextSibling {
		if node.Type != htmlnode.ElementNode {
			continue
		}
		block++
		if headingLevel(node) > 0 {
			titles = append(titles, node)
			continue
		}
		rule := p.repairs.Blocks[block]
		vector := p.vectorForPlan(node)
		table := node.Data == "table" && rule.LandscapeTable
		if !table && !(rule.CompactDiagram && vector != nil && vector.diagram) {
			titles = titles[:0]
			continue
		}
		var headings [2]float64
		for _, title := range titles {
			for axis, width := range []float64{p.width(), p.sheetHeight() - 2*p.margin} {
				h, err := p.measureHeading(title, width)
				if err != nil {
					return err
				}
				headings[axis] += h + 5
			}
		}
		wide := false
		firstHeight := float64(0)
		if table {
			wide = p.sheetWidth()-p.effectiveTop()-p.effectiveBottom() > 40
			firstHeight = 2 * (p.bodySize + 4)
		} else {
			vector.scene = vector.fitDiagram(vector.scene, measure, p.pdfLayout, headings, rule.Orientation)
			wide = vector.landscape
			firstHeight = vector.scene.Height * vector.maxScale
		}
		p.figureSheets[node] = figureSheet{landscape: wide}
		for _, title := range titles {
			p.figureSheets[title] = figureSheet{landscape: wide}
		}
		if len(titles) > 0 && firstHeight > 0 {
			reserve := headings[0]
			if wide {
				reserve = headings[1]
			}
			p.figureSheets[titles[0]] = figureSheet{landscape: wide, reserve: reserve + firstHeight + 3}
		}
		titles = titles[:0]
	}
	return nil
}

func (p *pageRenderer) addSheet(landscape bool) {
	if !landscape {
		p.pdf.AddPage()
		return
	}
	w, h, _ := p.pdf.PageSize(0)
	p.pdf.AddPageFormat("L", fpdf.SizeType{Wd: w, Ht: h})
}

// Layout and print use a single scale across all parts. A small cushion keeps
// the actual typeset point size above the threshold after PDF rounding.
func fitSequence(source string, measure vectorrender.Measure, width, first, height float64) ([]vectorrender.Scene, float64) {
	const floor = (MinimumDiagramPt + .02) * 25.4 / 72 / diagramrender.SequenceLabelSize
	parts := diagramrender.SequencePages(source, measure, width/floor, first/floor, height/floor)
	scale := vectorScale
	for _, part := range parts {
		scale = min(scale, width/part.Width, first/part.Height)
		first = height
	}
	return parts, scale
}

func (p *pageRenderer) onLandscapeSheet() bool { return p.sheetWidth() > p.sheetHeight() }

func isXYChartBody(source string) bool {
	for line := range strings.SplitSeq(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "%%") {
			return strings.HasPrefix(trimmed, "xychart")
		}
	}
	return false
}
