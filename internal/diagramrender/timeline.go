package diagramrender

import (
	"strings"

	"markstack/internal/vectorrender"
)

type timelineEntry struct {
	time, section string
	events        []string
}

func layoutTimelineDiagram(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	var title, section string
	var entries []timelineEntry
	eventCount := 0
	for _, stmt := range lines[1:] {
		line := stmt.text
		var ok bool
		switch {
		case strings.HasPrefix(line, "title "):
			title, ok = chartLabel(strings.TrimPrefix(line, "title "))
		case strings.HasPrefix(line, "section "):
			section, ok = chartLabel(strings.TrimPrefix(line, "section "))
		default:
			time, content, found := strings.Cut(line, ":")
			if !found {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			time = strings.TrimSpace(time)
			if time != "" {
				time, ok = chartLabel(time)
				if !ok || len(entries) >= maxNodes {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
				entries = append(entries, timelineEntry{time: time, section: section})
			} else if len(entries) == 0 || entries[len(entries)-1].section != section {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			for _, raw := range strings.Split(content, ":") {
				event, valid := chartLabel(raw)
				if !valid || eventCount >= maxNodes {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
				entries[len(entries)-1].events = append(entries[len(entries)-1].events, event)
				eventCount++
			}
			ok = true
		}
		if !ok {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
	}
	if len(entries) == 0 {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}
	const margin, gap = 24.0, 26.0
	axisY := margin + 62
	if title != "" {
		axisY += 30
	}
	width := margin*2 + float64(len(entries)-1)*gap
	widths := make([]float64, len(entries))
	for index, entry := range entries {
		widths[index] = max(180, measure(entry.time, 13)+24)
		width += widths[index]
	}
	scene := vectorrender.Scene{Width: max(width, measure(title, 16)+margin*2)}
	if title != "" {
		op := chartLabelOp(title, margin, margin+15, 16, measure)
		op.Bold = true
		scene.Ops = append(scene.Ops, op)
	}
	scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Size: 2, Points: []point{{X: margin, Y: axisY}, {X: width - margin, Y: axisY}}})
	graph := diagram{measure: measure}
	x := margin
	for index, entry := range entries {
		cardWidth := widths[index]
		if entry.section != "" && (index == 0 || entries[index-1].section != entry.section) {
			end := index + 1
			for end < len(entries) && entries[end].section == entry.section {
				end++
			}
			sectionWidth := float64(end-index-1) * gap
			for _, entryWidth := range widths[index:end] {
				sectionWidth += entryWidth
			}
			scene.Ops = append(scene.Ops,
				vectorrender.Op{Kind: vectorrender.Rect, At: point{X: x, Y: axisY - 60}, Width: sectionWidth, Height: 24, Size: .7, Group: true},
				chartLabelOp(entry.section, x+8, axisY-43, 12, measure))
			scene.Width = max(scene.Width, x+8+measure(entry.section, 12)+margin)
		}
		timeWidth := measure(entry.time, 13)
		scene.Ops = append(scene.Ops, chartLabelOp(entry.time, x+(cardWidth-timeWidth)/2, axisY-12, 13, measure), chartCircle(x+cardWidth/2, axisY, 5, piePalette[index%len(piePalette)]))
		var labels []string
		for _, event := range entry.events {
			labels = append(labels, graph.wrap(event, cardWidth-24).lines...)
		}
		height := float64(len(labels))*20 + 20
		scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Rect, At: point{X: x, Y: axisY + 20}, Width: cardWidth, Height: height, Radius: 7, Size: 1, Fill: mindmapFills[1+index%(len(mindmapFills)-1)]})
		for row, label := range labels {
			scene.Ops = append(scene.Ops, chartLabelOp(label, x+12, axisY+43+float64(row)*20, 13, measure))
		}
		scene.Height = max(scene.Height, axisY+20+height+margin)
		x += cardWidth + gap
	}
	scene.Baseline = scene.Height
	return scene, nil
}
