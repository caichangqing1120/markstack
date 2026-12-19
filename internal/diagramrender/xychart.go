package diagramrender

import (
	"math"
	"strconv"
	"strings"

	"markstack/internal/vectorrender"
)

type xyAxis struct {
	label      string
	categories []string
	min, max   float64
	ranged     bool
}

type xySeries struct {
	bar    bool
	label  string
	values []float64
}

func parseXYAxis(value string, categorical bool) (xyAxis, bool) {
	var axis xyAxis
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, `"`) {
		var ok bool
		axis.label, value, ok = chartWord(value)
		if !ok {
			return axis, false
		}
	}
	if categorical && strings.Contains(value, "[") {
		start := strings.IndexByte(value, '[')
		if prefix := strings.TrimSpace(value[:start]); prefix != "" {
			var ok bool
			axis.label, ok = chartLabel(prefix)
			if !ok {
				return axis, false
			}
		}
		var ok bool
		axis.categories, ok = chartList(value[start:])
		return axis, ok
	}
	if low, high, found := strings.Cut(value, "-->"); found {
		low = strings.TrimSpace(low)
		parts := strings.Fields(low)
		if len(parts) == 0 {
			return axis, false
		}
		minimum := parts[len(parts)-1]
		if label := strings.TrimSpace(strings.TrimSuffix(low, minimum)); label != "" {
			var ok bool
			axis.label, ok = chartLabel(label)
			if !ok {
				return axis, false
			}
		}
		var okMin, okMax bool
		axis.min, okMin = chartNumber(minimum)
		axis.max, okMax = chartNumber(high)
		axis.ranged = true
		return axis, okMin && okMax && axis.min < axis.max && !math.IsInf(axis.max-axis.min, 0)
	}
	if value != "" {
		if categorical && strings.Contains(value, ",") {
			var ok bool
			axis.categories, ok = chartList("[" + value + "]")
			return axis, ok
		}
		var ok bool
		axis.label, ok = chartLabel(value)
		return axis, ok
	}
	return axis, axis.label != ""
}

func layoutXYChart(lines []diagramLine, measure vectorrender.Measure, compact bool) (vectorrender.Scene, error) {
	header := strings.Fields(lines[0].text)
	if len(header) > 2 || len(header) == 2 && header[1] != "horizontal" {
		return vectorrender.Scene{}, lines[0].problem("header")
	}
	horizontal := len(header) == 2
	var title string
	var xAxis, yAxis xyAxis
	var series []xySeries
	count, valuesCount := 0, 0
	for _, stmt := range lines[1:] {
		line := stmt.text
		var ok bool
		switch {
		case strings.HasPrefix(line, "title "):
			title, ok = chartLabel(strings.TrimPrefix(line, "title "))
		case strings.HasPrefix(line, "x-axis "):
			xAxis, ok = parseXYAxis(strings.TrimPrefix(line, "x-axis "), true)
		case strings.HasPrefix(line, "y-axis "):
			yAxis, ok = parseXYAxis(strings.TrimPrefix(line, "y-axis "), false)
		case strings.HasPrefix(line, "bar ") || strings.HasPrefix(line, "line "):
			word, value, _ := chartWord(line)
			entry := xySeries{bar: word == "bar"}
			start := strings.IndexByte(value, '[')
			if start < 0 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			if label := strings.TrimSpace(value[:start]); label != "" {
				entry.label, ok = chartLabel(label)
				if !ok {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
			}
			values, valid := chartList(value[start:])
			if !valid || len(values) != count && count != 0 || valuesCount+len(values) > maxEdges {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			for _, raw := range values {
				number, valid := chartNumber(raw)
				if !valid {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
				entry.values = append(entry.values, number)
			}
			count, valuesCount = len(values), valuesCount+len(values)
			series = append(series, entry)
			ok = true
		default:
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		if !ok {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
	}
	if count == 0 || len(xAxis.categories) != 0 && len(xAxis.categories) != count {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}
	if !yAxis.ranged {
		for _, entry := range series {
			for _, value := range entry.values {
				yAxis.min, yAxis.max = min(yAxis.min, value), max(yAxis.max, value)
			}
		}
		if yAxis.min == yAxis.max {
			yAxis.max = yAxis.min + 1
		}
	}
	if math.IsInf(yAxis.max-yAxis.min, 0) {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}
	for _, entry := range series {
		for _, value := range entry.values {
			if value < yAxis.min || value > yAxis.max {
				return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
			}
		}
	}
	if len(xAxis.categories) == 0 {
		for i := range count {
			value := float64(i + 1)
			if xAxis.ranged {
				value = xAxis.min
				if count > 1 {
					value += (xAxis.max - xAxis.min) * (float64(i) / float64(count-1))
				}
			}
			xAxis.categories = append(xAxis.categories, strconv.FormatFloat(value, 'g', 6, 64))
		}
	}
	const margin = 24.0
	maxCategoryWidth, maxTickWidth := 0.0, 0.0
	for _, category := range xAxis.categories {
		maxCategoryWidth = max(maxCategoryWidth, measure(category, 11))
	}
	var ticks []string
	for i := range 5 {
		tick := strconv.FormatFloat(yAxis.min+(yAxis.max-yAxis.min)*(float64(i)/4), 'g', 6, 64)
		ticks = append(ticks, tick)
		maxTickWidth = max(maxTickWidth, measure(tick, 11))
	}
	left := margin + maxTickWidth + 14
	top := margin + 20
	if title != "" {
		top += 30
	}
	if yAxis.label != "" || xAxis.label != "" {
		top += 22
	}
	// Reclaim empty plot space for narrow paper. Keep the original category
	// band width and leave room for all five ticks on a horizontal axis.
	minWidth := 400.0
	if compact {
		minWidth = 330
		if horizontal {
			minWidth = max(minWidth, 4*(maxTickWidth+8))
		}
	}
	plotWidth, plotHeight := max(minWidth, float64(count)*56), 240.0
	if horizontal {
		left, plotWidth, plotHeight = margin+maxCategoryWidth+14, minWidth, max(240, float64(count)*32)
	}
	scene := vectorrender.Scene{Width: max(left+plotWidth+margin, measure(title, 16)+margin*2), Height: top + plotHeight + 82}
	if title != "" {
		op := chartLabelOp(title, margin, margin+16, 16, measure)
		op.Bold = true
		scene.Ops = append(scene.Ops, op)
	}
	if yAxis.label != "" {
		scene.Ops = append(scene.Ops, chartLabelOp(yAxis.label, left, top-14, 12, measure))
		scene.Width = max(scene.Width, left+measure(yAxis.label, 12)+margin)
	}
	if xAxis.label != "" {
		x := left + (plotWidth-measure(xAxis.label, 12))/2
		scene.Ops = append(scene.Ops, chartLabelOp(xAxis.label, max(0, x), top+plotHeight+66, 12, measure))
		scene.Width = max(scene.Width, x+measure(xAxis.label, 12)+margin)
	}
	for i, tick := range ticks {
		fraction := float64(i) / 4
		if horizontal {
			x := left + fraction*plotWidth
			scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Size: .7, Dashed: true, Points: []point{{X: x, Y: top}, {X: x, Y: top + plotHeight}}}, chartLabelOp(tick, x-measure(tick, 11)/2, top+plotHeight+24, 11, measure))
		} else {
			y := top + (1-fraction)*plotHeight
			scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Size: .7, Dashed: true, Points: []point{{X: left, Y: y}, {X: left + plotWidth, Y: y}}}, chartLabelOp(tick, margin, y+4, 11, measure))
		}
	}
	band := plotWidth / float64(count)
	if horizontal {
		band = plotHeight / float64(count)
	}
	graph := diagram{measure: measure}
	for i, category := range xAxis.categories {
		position := (float64(i) + .5) * band
		if horizontal {
			scene.Ops = append(scene.Ops, chartLabelOp(category, margin, top+position+4, 11, measure))
		} else {
			label := graph.wrap(category, max(16, band-8))
			for row, text := range label.lines {
				y := top + plotHeight + 23 + float64(row)*16
				scene.Ops = append(scene.Ops, chartLabelOp(text, max(0, left+position-measure(text, 11)/2), y, 11, measure))
				scene.Height = max(scene.Height, y+42)
			}
		}
	}
	barCount := 0
	for _, entry := range series {
		if entry.bar {
			barCount++
		}
	}
	barIndex := 0
	zero := (min(max(0, yAxis.min), yAxis.max) - yAxis.min) / (yAxis.max - yAxis.min)
	for index, entry := range series {
		var path []point
		for i, value := range entry.values {
			category := (float64(i) + .5) * band
			fraction := (value - yAxis.min) / (yAxis.max - yAxis.min)
			if entry.bar {
				barWidth := min(40, band*.72/float64(barCount))
				offset := (float64(barIndex) - float64(barCount-1)/2) * barWidth
				var box vectorrender.Op
				if horizontal {
					box = vectorrender.Op{Kind: vectorrender.Rect, At: point{X: left + min(zero, fraction)*plotWidth, Y: top + category + offset - barWidth/2}, Width: math.Abs(fraction-zero) * plotWidth, Height: barWidth}
				} else {
					box = vectorrender.Op{Kind: vectorrender.Rect, At: point{X: left + category + offset - barWidth/2, Y: top + (1-max(zero, fraction))*plotHeight}, Width: barWidth, Height: math.Abs(fraction-zero) * plotHeight}
				}
				box.Fill, box.Size, box.Radius = piePalette[index%len(piePalette)], .7, 2
				scene.Ops = append(scene.Ops, box)
			} else if horizontal {
				path = append(path, point{X: left + fraction*plotWidth, Y: top + category})
			} else {
				path = append(path, point{X: left + category, Y: top + (1-fraction)*plotHeight})
			}
		}
		if entry.bar {
			barIndex++
		} else {
			scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Points: path, Size: 2})
			for _, p := range path {
				scene.Ops = append(scene.Ops, chartCircle(p.X, p.Y, 3, piePalette[index%len(piePalette)]))
			}
		}
		if entry.label != "" {
			scene.Ops = append(scene.Ops, chartLabelOp(entry.label, left, scene.Height+16, 12, measure))
			scene.Width = max(scene.Width, left+measure(entry.label, 12)+margin)
			scene.Height += 26
		}
	}
	scene.Baseline = scene.Height
	return scene, nil
}
