package diagramrender

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"markstack/internal/vectorrender"
)

type pieSlice struct {
	label string
	value float64
	color string
}

var piePalette = []string{
	"#3b82f6",
	"#10b981",
	"#f59e0b",
	"#ef4444",
	"#8b5cf6",
	"#06b6d4",
	"#ec4899",
	"#64748b",
}

func layoutPieDiagram(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	if len(lines) < 2 {
		return vectorrender.Scene{}, lines[0].problem("header")
	}
	title := ""
	showData := false
	headerRest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(lines[0].text, ";"), "pie"))
	if strings.HasPrefix(headerRest, "showData") {
		showData = true
		headerRest = strings.TrimSpace(strings.TrimPrefix(headerRest, "showData"))
	}
	if strings.HasPrefix(strings.ToLower(headerRest), "title ") {
		title = strings.TrimSpace(headerRest[len("title "):])
	}

	var slices []pieSlice
	total := 0.0
	for _, stmt := range lines[1:] {
		raw := stmt.text
		line := strings.TrimSpace(strings.TrimSuffix(raw, ";"))
		if line == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "title ") {
			title = strings.TrimSpace(line[len("title "):])
			continue
		}
		if !strings.HasPrefix(line, `"`) {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		endQ := strings.IndexByte(line[1:], '"')
		if endQ < 0 {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		label := line[1 : endQ+1]
		rest := strings.TrimSpace(line[endQ+2:])
		if !strings.HasPrefix(rest, ":") {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		val, err := strconv.ParseFloat(strings.TrimSpace(rest[1:]), 64)
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 || !vectorrender.ValidLabel(label) {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		slices = append(slices, pieSlice{
			label: label,
			value: val,
			color: piePalette[len(slices)%len(piePalette)],
		})
		total += val
	}
	if len(slices) == 0 || total <= 0 {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}

	const (
		radius  = 88.0
		margin  = 24.0
		legendX = margin + radius*2 + 32
	)
	topY := margin
	var scene vectorrender.Scene
	if title != "" {
		tw := measure(title, 15.0)
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Text, At: point{X: margin, Y: topY + 14}, Width: tw, Size: 15, Text: title, AlignLeft: true,
		})
		topY += 30
	}

	cx := margin + radius
	cy := topY + radius
	angle := -math.Pi / 2
	maxLegendW := 0.0
	legendY := topY + 12

	for i, sl := range slices {
		frac := sl.value / total
		sweep := frac * 2 * math.Pi
		steps := max(8, int(math.Ceil(sweep*24)))
		pts := make([]point, 0, steps+2)
		if len(slices) > 1 {
			pts = append(pts, point{X: cx, Y: cy})
		}
		for s := 0; s <= steps; s++ {
			a := angle + sweep*float64(s)/float64(steps)
			pts = append(pts, point{
				X: cx + radius*math.Cos(a),
				Y: cy + radius*math.Sin(a),
			})
		}
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Polygon, Size: 1.0, Points: pts, Fill: sl.color,
		})
		angle += sweep

		pct := fmt.Sprintf("%.1f%%", frac*100)
		text := fmt.Sprintf("%s (%s)", sl.label, pct)
		if showData {
			text = fmt.Sprintf("%s: %g (%s)", sl.label, sl.value, pct)
		}
		ly := legendY + float64(i)*24
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Rect, At: point{X: legendX, Y: ly}, Width: 13, Height: 13, Radius: 3, Size: 0.6, Fill: sl.color,
		})
		tw := measure(text, 12.5)
		maxLegendW = max(maxLegendW, tw)
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Text, At: point{X: legendX + 20, Y: ly + 11}, Width: tw, Size: 12.5, Text: text, AlignLeft: true,
		})
	}

	pieBottom := cy + radius + margin
	legendBottom := legendY + float64(len(slices))*24 + margin
	scene.Width = max(legendX+20+maxLegendW+margin, margin+radius*2+margin)
	scene.Height = max(pieBottom, legendBottom)
	scene.Baseline = scene.Height
	return scene, nil
}
