package diagramrender

import (
	"strconv"
	"strings"

	"markstack/internal/vectorrender"
)

type journeyTask struct {
	name, section string
	score         int
	actors        []string
}

func layoutJourneyDiagram(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	var title, section string
	var tasks []journeyTask
	var actors []string
	actorSet := make(map[string]bool)
	actorCount := 0
	for _, stmt := range lines[1:] {
		line := stmt.text
		var ok bool
		switch {
		case strings.HasPrefix(line, "title "):
			title, ok = chartLabel(strings.TrimPrefix(line, "title "))
		case strings.HasPrefix(line, "section "):
			section, ok = chartLabel(strings.TrimPrefix(line, "section "))
		default:
			parts := strings.Split(line, ":")
			if len(parts) < 2 || len(parts) > 3 || len(tasks) >= maxNodes {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			name, valid := chartLabel(parts[0])
			score, err := strconv.Atoi(strings.TrimSpace(parts[1]))
			if !valid || err != nil || score < 1 || score > 5 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			task := journeyTask{name: name, section: section, score: score}
			if len(parts) == 3 {
				for _, raw := range strings.Split(parts[2], ",") {
					actor, valid := chartLabel(raw)
					if !valid || actorCount >= maxEdges {
						return vectorrender.Scene{}, stmt.problem("statement")
					}
					task.actors = append(task.actors, actor)
					actorCount++
					if !actorSet[actor] {
						actors, actorSet[actor] = append(actors, actor), true
					}
				}
			}
			tasks = append(tasks, task)
			ok = true
		}
		if !ok {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
	}
	if len(tasks) == 0 || len(actors) > maxNodes {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}
	const margin, cardWidth, gap = 24.0, 160.0, 24.0
	labelWidth := 0.0
	for _, actor := range actors {
		labelWidth = max(labelWidth, measure(actor, 12)+18)
	}
	startX := margin + labelWidth
	top := margin + 36
	if title != "" {
		top += 30
	}
	graph := diagram{measure: measure}
	labels := make([]diagramLabel, len(tasks))
	maxCardHeight := 52.0
	for index, task := range tasks {
		labels[index] = graph.wrap(task.name, cardWidth-20)
		maxCardHeight = max(maxCardHeight, float64(len(labels[index].lines))*18+16)
	}
	baseY := top + maxCardHeight + 130
	scene := vectorrender.Scene{Width: max(startX+float64(len(tasks))*(cardWidth+gap)-gap+margin, measure(title, 16)+margin*2), Height: baseY + float64(len(actors))*24 + 64}
	if title != "" {
		op := chartLabelOp(title, margin, margin+16, 16, measure)
		op.Bold = true
		scene.Ops = append(scene.Ops, op)
	}
	var scorePoints []point
	for index, task := range tasks {
		x := startX + float64(index)*(cardWidth+gap)
		if task.section != "" && (index == 0 || tasks[index-1].section != task.section) {
			end := index + 1
			for end < len(tasks) && tasks[end].section == task.section {
				end++
			}
			w := float64(end-index)*(cardWidth+gap) - gap
			scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Rect, At: point{X: x, Y: top - 28}, Width: w, Height: 24, Size: .7, Group: true}, chartLabelOp(task.section, x+8, top-11, 12, measure))
			scene.Width = max(scene.Width, x+8+measure(task.section, 12)+margin)
		}
		label := labels[index]
		cardHeight := maxCardHeight
		scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Rect, At: point{X: x, Y: top}, Width: cardWidth, Height: cardHeight, Radius: 7, Size: 1, Fill: mindmapFills[1+index%(len(mindmapFills)-1)]})
		for row, text := range label.lines {
			scene.Ops = append(scene.Ops, chartLabelOp(text, x+10, top+22+float64(row)*18, 13, measure))
		}
		p := point{X: x + cardWidth/2, Y: baseY - float64(task.score)*20}
		scorePoints = append(scorePoints, p)
		colors := [...]string{"#f87171", "#fb923c", "#facc15", "#a3e635", "#4ade80"}
		score := strconv.Itoa(task.score)
		scene.Ops = append(scene.Ops, chartCircle(p.X, p.Y, 12, colors[task.score-1]), chartLabelOp(score, p.X-measure(score, 12)/2, p.Y+4, 12, measure))
		for actorIndex, actor := range actors {
			for _, involved := range task.actors {
				if involved == actor {
					scene.Ops = append(scene.Ops, chartCircle(p.X, baseY+34+float64(actorIndex)*24, 5, piePalette[actorIndex%len(piePalette)]))
					break
				}
			}
		}
	}
	if len(scorePoints) > 1 {
		connection := vectorrender.Op{Kind: vectorrender.Line, Size: 1.5, Points: scorePoints}
		scene.Ops = append([]vectorrender.Op{connection}, scene.Ops...)
	}
	for index, actor := range actors {
		scene.Ops = append(scene.Ops, chartLabelOp(actor, margin, baseY+38+float64(index)*24, 12, measure))
	}
	scene.Baseline = scene.Height
	return scene, nil
}
