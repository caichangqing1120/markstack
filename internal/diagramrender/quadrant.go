package diagramrender

import (
	"strings"

	"markstack/internal/vectorrender"
)

type quadrantPoint struct {
	label string
	x, y  float64
}

func layoutQuadrantDiagram(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	var title string
	var xLabels, yLabels [2]string
	var quadrants [4]string
	var points []quadrantPoint
	for _, stmt := range lines[1:] {
		line := stmt.text
		var ok bool
		switch {
		case strings.HasPrefix(line, "title "):
			title, ok = chartLabel(strings.TrimPrefix(line, "title "))
		case strings.HasPrefix(line, "x-axis ") || strings.HasPrefix(line, "y-axis "):
			low, high, found := strings.Cut(strings.TrimSpace(line[7:]), "-->")
			labels := &xLabels
			if line[0] == 'y' {
				labels = &yLabels
			}
			labels[0], ok = chartLabel(low)
			if !found || !ok {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			labels[1], ok = chartLabel(high)
		case strings.HasPrefix(line, "quadrant-"):
			if len(line) < 12 || line[9] < '1' || line[9] > '4' || line[10] != ' ' {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			quadrants[line[9]-'1'], ok = chartLabel(line[11:])
		default:
			name, data, found := strings.Cut(line, ":")
			name, ok = chartLabel(name)
			coords, valid := chartList(data)
			if !found || !ok || !valid || len(coords) != 2 || len(points) >= maxNodes {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			x, validX := chartNumber(coords[0])
			y, validY := chartNumber(coords[1])
			if !validX || !validY || x < 0 || x > 1 || y < 0 || y > 1 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			points = append(points, quadrantPoint{name, x, y})
		}
		if !ok {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
	}
	if len(points) == 0 {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}
	const margin, gridSize = 24.0, 360.0
	left := margin + max(measure(yLabels[0], 12), measure(yLabels[1], 12)) + 14
	top := margin
	if title != "" {
		top += 32
	}
	scene := vectorrender.Scene{Width: max(left+gridSize+margin, measure(title, 16)+margin*2), Height: top + gridSize + 56}
	if title != "" {
		op := chartLabelOp(title, margin, margin+15, 16, measure)
		op.Bold = true
		scene.Ops = append(scene.Ops, op)
	}
	positions := [4]point{{X: left + gridSize/2, Y: top}, {X: left, Y: top}, {X: left, Y: top + gridSize/2}, {X: left + gridSize/2, Y: top + gridSize/2}}
	for index, p := range positions {
		scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Rect, At: p, Width: gridSize / 2, Height: gridSize / 2, Fill: mindmapFills[index+1], Size: .6})
		if label := quadrants[index]; label != "" {
			scene.Ops = append(scene.Ops, chartLabelOp(label, max(0, p.X+(gridSize/2-measure(label, 12))/2), p.Y+23, 12, measure))
			scene.Width = max(scene.Width, p.X+(gridSize/2+measure(label, 12))/2+margin)
		}
	}
	for i, label := range xLabels {
		if label != "" {
			x := left
			if i == 1 {
				x += gridSize - measure(label, 12)
			}
			scene.Ops = append(scene.Ops, chartLabelOp(label, max(0, x), top+gridSize+28, 12, measure))
			scene.Width = max(scene.Width, x+measure(label, 12)+margin)
		}
	}
	for i, label := range yLabels {
		if label != "" {
			y := top + gridSize
			if i == 1 {
				y = top + 12
			}
			scene.Ops = append(scene.Ops, chartLabelOp(label, margin, y, 12, measure))
		}
	}
	for index, p := range points {
		x, y := left+p.x*gridSize, top+(1-p.y)*gridSize
		labelX := x + 10
		if p.x > .8 {
			labelX = x - measure(p.label, 12) - 10
		}
		labelX = max(0, labelX)
		scene.Width = max(scene.Width, labelX+measure(p.label, 12)+margin)
		scene.Ops = append(scene.Ops, chartCircle(x, y, 5, piePalette[index%len(piePalette)]), chartLabelOp(p.label, labelX, y+4, 12, measure))
	}
	scene.Baseline = scene.Height
	return scene, nil
}
