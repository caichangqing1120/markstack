package diagramrender

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"markstack/internal/vectorrender"
)

type ganttTask struct {
	section string
	name    string
	id      string
	status  string // "", "done", "active", "crit", "milestone"
	start   time.Time
	end     time.Time
}

func layoutGanttDiagram(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	if len(lines) < 2 {
		return vectorrender.Scene{}, lines[0].problem("header")
	}
	title := ""
	currentSection := ""
	var tasks []ganttTask
	byID := make(map[string]ganttTask)
	baseDate := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lastEnd := baseDate

	for _, stmt := range lines[1:] {
		raw := stmt.text
		line := strings.TrimSpace(strings.TrimSuffix(raw, ";"))
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		lower := strings.ToLower(line)
		switch {
		case strings.HasPrefix(lower, "title "):
			title = strings.TrimSpace(line[len("title "):])
			if !vectorrender.ValidLabel(title) {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			continue
		case strings.HasPrefix(lower, "dateformat "),
			strings.HasPrefix(lower, "axisformat "),
			strings.HasPrefix(lower, "tickinterval "),
			strings.HasPrefix(lower, "excludes "),
			strings.HasPrefix(lower, "todaymarker "),
			lower == "inclusiveenddates":
			continue
		case strings.HasPrefix(lower, "section "):
			currentSection = strings.TrimSpace(line[len("section "):])
			if !vectorrender.ValidLabel(currentSection) {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			continue
		}

		colonIdx := strings.IndexByte(line, ':')
		if colonIdx <= 0 {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		taskName := strings.TrimSpace(line[:colonIdx])
		spec := strings.TrimSpace(line[colonIdx+1:])
		if taskName == "" || !vectorrender.ValidLabel(taskName) {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		task, ok := parseGanttTaskSpec(currentSection, taskName, spec, lastEnd, byID)
		if !ok {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		tasks = append(tasks, task)
		if task.id != "" {
			byID[task.id] = task
		}
		lastEnd = task.end
		if len(tasks) > maxNodes {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
	}
	if len(tasks) == 0 {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}

	minStart := tasks[0].start
	maxEnd := tasks[0].end
	for _, t := range tasks[1:] {
		if t.start.Before(minStart) {
			minStart = t.start
		}
		if t.end.After(maxEnd) {
			maxEnd = t.end
		}
	}
	totalHours := max(24.0, maxEnd.Sub(minStart).Hours())
	totalDays := max(1.0, totalHours/24.0)

	const (
		margin  = 22.0
		rowH    = 28.0
		secH    = 24.0
		axisH   = 26.0
		chartW  = 420.0
		fontSz  = 12.5
		secSz   = 12.0
		titleSz = 15.0
	)

	labelColW := 120.0
	for _, t := range tasks {
		labelColW = max(labelColW, measure(t.name, fontSz)+24)
	}
	if currentSection != "" {
		for _, t := range tasks {
			if t.section != "" {
				labelColW = max(labelColW, measure(t.section, secSz)+24)
			}
		}
	}
	labelColW = min(240.0, labelColW)

	var scene vectorrender.Scene
	y := margin
	if title != "" {
		tw := measure(title, titleSz)
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Text, At: point{X: margin, Y: y + 14}, Width: tw, Size: titleSz, Text: title, Bold: true, AlignLeft: true,
		})
		y += 28
	}

	chartX := margin + labelColW
	headerTop := y
	y += axisH

	// Count total body height for vertical grid lines
	bodyH := 0.0
	prevSec := "\x00"
	for _, t := range tasks {
		if t.section != "" && t.section != prevSec {
			bodyH += secH
			prevSec = t.section
		}
		bodyH += rowH
	}

	// Draw date ticks & vertical grid lines
	ticks := min(6, max(2, int(totalDays)))
	for i := 0; i <= ticks; i++ {
		frac := float64(i) / float64(ticks)
		gx := chartX + frac*chartW
		tickTime := minStart.Add(time.Duration(frac * totalHours * float64(time.Hour)))
		lbl := tickTime.Format("01-02")
		lw := measure(lbl, 10.5)
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Text, At: point{X: gx - lw/2, Y: headerTop + 16}, Width: lw, Size: 10.5, Text: lbl, Mono: true,
		})
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind:   vectorrender.Line,
			Size:   1.0,
			Dashed: i > 0 && i < ticks,
			Points: []point{{X: gx, Y: headerTop + axisH - 4}, {X: gx, Y: headerTop + axisH + bodyH}},
		})
	}

	// Render sections and task bars
	prevSec = "\x00"
	for _, t := range tasks {
		if t.section != "" && t.section != prevSec {
			prevSec = t.section
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind:   vectorrender.Rect,
				At:     point{X: margin, Y: y + 2},
				Width:  labelColW + chartW,
				Height: secH - 4,
				Radius: 4,
				Size:   0.8,
				Group:  true,
			})
			sw := measure(t.section, secSz)
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind: vectorrender.Text, At: point{X: margin + 8, Y: y + 16}, Width: sw, Size: secSz, Text: t.section, Bold: true, AlignLeft: true,
			})
			y += secH
		}

		tw := measure(t.name, fontSz)
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Text, At: point{X: margin + 8, Y: y + 18}, Width: min(tw, labelColW-14), Size: fontSz, Text: t.name, AlignLeft: true,
		})

		startFrac := max(0, min(1, t.start.Sub(minStart).Hours()/totalHours))
		endFrac := max(startFrac, min(1, t.end.Sub(minStart).Hours()/totalHours))
		bx := chartX + startFrac*chartW
		bw := max(10.0, (endFrac-startFrac)*chartW)
		fill := "#bfdbfe"
		switch t.status {
		case "done":
			fill = "#cbd5e1"
		case "active":
			fill = "#60a5fa"
		case "crit":
			fill = "#fca5a5"
		case "milestone":
			fill = "#fde68a"
			bw = 14.0
		}
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind:   vectorrender.Rect,
			At:     point{X: bx, Y: y + 5},
			Width:  bw,
			Height: rowH - 10,
			Radius: 5,
			Size:   1.2,
			Fill:   fill,
		})
		durDays := max(1, int(t.end.Sub(t.start).Hours()/24+0.5))
		if t.status != "milestone" && bw >= 42 {
			dText := fmt.Sprintf("%dd", durDays)
			dw := measure(dText, 10.5)
			if dw+8 <= bw {
				scene.Ops = append(scene.Ops, vectorrender.Op{
					Kind: vectorrender.Text, At: point{X: bx + (bw-dw)/2, Y: y + 18}, Width: dw, Size: 10.5, Text: dText, Mono: true,
				})
			}
		}
		y += rowH
	}

	scene.Width = chartX + chartW + margin
	scene.Height = y + margin
	scene.Baseline = scene.Height
	return scene, nil
}

func parseGanttTaskSpec(section, name, spec string, defaultStart time.Time, byID map[string]ganttTask) (ganttTask, bool) {
	parts := strings.Split(spec, ",")
	tokens := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			tokens = append(tokens, s)
		}
	}
	status := ""
	idx := 0
	for idx < len(tokens) {
		low := strings.ToLower(tokens[idx])
		if low == "done" || low == "active" || low == "crit" || low == "milestone" {
			if status == "" || low == "crit" || low == "milestone" {
				status = low
			}
			idx++
		} else {
			break
		}
	}
	rem := tokens[idx:]
	var taskID string
	start := defaultStart
	end := start.Add(24 * time.Hour)
	hasTiming := false

	parseStartToken := func(tok string) (time.Time, bool) {
		low := strings.ToLower(tok)
		if strings.HasPrefix(low, "after ") {
			refID := strings.Fields(tok[len("after "):])
			if len(refID) > 0 {
				if ref, ok := byID[refID[0]]; ok {
					return ref.end, true
				}
			}
			return time.Time{}, false
		}
		return parseGanttDate(tok)
	}

	switch len(rem) {
	case 0:
		return ganttTask{}, false
	case 1:
		if d, ok := parseGanttDuration(rem[0]); ok {
			end = start.Add(d)
			hasTiming = true
		} else if dt, ok := parseStartToken(rem[0]); ok {
			start = dt
			end = start.Add(24 * time.Hour)
			hasTiming = true
		}
	case 2:
		if dt, ok := parseStartToken(rem[0]); ok {
			start = dt
			if d, okDur := parseGanttDuration(rem[1]); okDur {
				end = start.Add(d)
				hasTiming = true
			} else if dt2, okDt2 := parseGanttDate(rem[1]); okDt2 && !dt2.Before(start) {
				if dt2.Equal(start) {
					dt2 = start.Add(24 * time.Hour)
				}
				end = dt2
				hasTiming = true
			}
		} else {
			taskID = rem[0]
			if d, okDur := parseGanttDuration(rem[1]); okDur {
				end = start.Add(d)
				hasTiming = true
			}
		}
	default:
		taskID = rem[0]
		dt, ok := parseStartToken(rem[1])
		if !ok {
			return ganttTask{}, false
		}
		start = dt
		if d, okDur := parseGanttDuration(rem[2]); okDur {
			end = start.Add(d)
			hasTiming = true
		} else if dt2, okDt2 := parseGanttDate(rem[2]); okDt2 && !dt2.Before(start) {
			if dt2.Equal(start) {
				dt2 = start.Add(24 * time.Hour)
			}
			end = dt2
			hasTiming = true
		}
	}
	if !hasTiming {
		return ganttTask{}, false
	}
	if status == "milestone" {
		end = start.Add(12 * time.Hour)
	}
	return ganttTask{
		section: section,
		name:    name,
		id:      taskID,
		status:  status,
		start:   start,
		end:     end,
	}, true
}

func parseGanttDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", "2006/01/02", "2006-1-2"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func parseGanttDuration(s string) (time.Duration, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) < 2 {
		return 0, false
	}
	unit := s[len(s)-1]
	val, err := strconv.ParseFloat(s[:len(s)-1], 64)
	if err != nil || val < 0 {
		return 0, false
	}
	if val == 0 {
		val = 0.5
	}
	switch unit {
	case 'd':
		return time.Duration(val * 24 * float64(time.Hour)), true
	case 'w':
		return time.Duration(val * 7 * 24 * float64(time.Hour)), true
	case 'h':
		return time.Duration(max(6, val) * float64(time.Hour)), true
	default:
		return 0, false
	}
}
