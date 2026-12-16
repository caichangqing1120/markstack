package diagramrender

import (
	"math"
	"regexp"
	"strings"

	"markstack/internal/vectorrender"
)

type erEntity struct {
	name  string
	attrs []string
	x, y  float64
	w, h  float64
}

type erRelation struct {
	from, to  int
	leftCard  string
	rightCard string
	label     string
	dashed    bool
}

var erRelationRe = regexp.MustCompile(`^([A-Za-z0-9_\p{Han}-]+)\s+([|o}][|o])\s*(--|\.\.)\s*([|o{][|o{])\s+([A-Za-z0-9_\p{Han}-]+)\s*(?::\s*(.+))?$`)

func layoutERDiagram(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	var entities []erEntity
	byName := make(map[string]int)
	var relations []erRelation

	ensureEntity := func(name string) int {
		name = strings.TrimSpace(name)
		if name == "" {
			return -1
		}
		if idx, ok := byName[name]; ok {
			return idx
		}
		if len(entities) >= maxNodes {
			return -1
		}
		idx := len(entities)
		byName[name] = idx
		entities = append(entities, erEntity{name: name})
		return idx
	}

	activeEntity := -1
	for _, stmt := range lines {
		rawLine := stmt.text
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, ";"))
		if line == "" {
			continue
		}
		if activeEntity >= 0 {
			if line == "}" {
				activeEntity = -1
				continue
			}
			if !vectorrender.ValidLabel(line) {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			entities[activeEntity].attrs = append(entities[activeEntity].attrs, line)
			continue
		}
		if strings.HasSuffix(line, "{") {
			name := strings.TrimSpace(strings.TrimSuffix(line, "{"))
			idx := ensureEntity(name)
			if idx < 0 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			activeEntity = idx
			continue
		}
		m := erRelationRe.FindStringSubmatch(line)
		if len(m) == 7 {
			u := ensureEntity(m[1])
			v := ensureEntity(m[5])
			label := strings.Trim(strings.TrimSpace(m[6]), `"`)
			if u < 0 || v < 0 || len(relations) >= maxEdges || !vectorrender.ValidLabel(label) {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			relations = append(relations, erRelation{
				from:      u,
				to:        v,
				leftCard:  m[2],
				rightCard: m[4],
				label:     label,
				dashed:    m[3] == "..",
			})
			continue
		}
		return vectorrender.Scene{}, stmt.problem("statement")
	}
	if activeEntity >= 0 || len(entities) == 0 {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}

	const (
		padX     = 14.0
		rowH     = 20.0
		headerH  = 30.0
		minBoxW  = 136.0
		gapX     = 52.0
		gapY     = 56.0
		margin   = 24.0
		attrSize = 12.0
	)
	for i := range entities {
		e := &entities[i]
		w := max(minBoxW, measure(e.name, labelSize)+padX*2)
		for _, a := range e.attrs {
			w = max(w, measure(a, attrSize)+padX*2)
		}
		e.w = math.Ceil(w)
		if len(e.attrs) > 0 {
			e.h = headerH + float64(len(e.attrs))*rowH + 10
		} else {
			e.h = 44
		}
	}

	layers := assignTopoLayers(len(entities), func(fn func(int, int)) {
		for _, r := range relations {
			fn(r.from, r.to)
		}
	})
	maxLayer := 0
	for _, l := range layers {
		maxLayer = max(maxLayer, l)
	}
	buckets := make([][]int, maxLayer+1)
	for i, l := range layers {
		buckets[l] = append(buckets[l], i)
	}
	maxRowW := 0.0
	rowWidths := make([]float64, len(buckets))
	rowHeights := make([]float64, len(buckets))
	for l, b := range buckets {
		rw, rh := 0.0, 0.0
		for j, idx := range b {
			if j > 0 {
				rw += gapX
			}
			rw += entities[idx].w
			rh = max(rh, entities[idx].h)
		}
		rowWidths[l], rowHeights[l] = rw, rh
		maxRowW = max(maxRowW, rw)
	}
	curY := margin
	for l, b := range buckets {
		curX := margin + (maxRowW-rowWidths[l])/2
		for _, idx := range b {
			entities[idx].x = curX
			entities[idx].y = curY
			curX += entities[idx].w + gapX
		}
		curY += rowHeights[l] + gapY
	}
	totalW := max(maxRowW+margin*2, 220)
	totalH := max(curY-gapY+margin, 120)

	var scene vectorrender.Scene
	for _, r := range relations {
		from, to := entities[r.from], entities[r.to]
		ax, ay := from.x+from.w/2, from.y+from.h
		bx, by := to.x+to.w/2, to.y
		if from.y > to.y {
			ay, by = from.y, to.y+to.h
		} else if math.Abs(from.y-to.y) < 1 {
			ay, by = from.y+from.h/2, to.y+to.h/2
			if from.x < to.x {
				ax, bx = from.x+from.w, to.x
			} else {
				ax, bx = from.x, to.x+to.w
			}
		}
		midY := (ay + by) / 2
		pts := []point{{X: ax, Y: ay}, {X: ax, Y: midY}, {X: bx, Y: midY}, {X: bx, Y: by}}
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Line, Dashed: r.dashed, Size: 1.45, Points: pts,
		})
		lTag := erCardTag(r.leftCard)
		rTag := erCardTag(r.rightCard)
		scene.Ops = append(scene.Ops,
			vectorrender.Op{Kind: vectorrender.Text, At: point{X: ax + 4, Y: ay + (midY-ay)*0.35}, Width: measure(lTag, 11), Size: 11, Text: lTag, Label: true, AlignLeft: true},
			vectorrender.Op{Kind: vectorrender.Text, At: point{X: bx + 4, Y: by - (by-midY)*0.35}, Width: measure(rTag, 11), Size: 11, Text: rTag, Label: true, AlignLeft: true},
		)
		if r.label != "" {
			w := measure(r.label, attrSize)
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind: vectorrender.Text, At: point{X: (ax+bx)/2 - w/2, Y: midY + 4},
				Width: w, Size: attrSize, Text: r.label, Label: true, AlignLeft: true,
			})
		}
	}

	for _, e := range entities {
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Rect, At: point{X: e.x, Y: e.y}, Width: e.w, Height: e.h, Radius: 4, Size: 1.4,
		})
		titleW := measure(e.name, labelSize)
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Text, At: point{X: e.x + (e.w-titleW)/2, Y: e.y + 20},
			Width: titleW, Size: labelSize, Text: e.name, AlignLeft: true,
		})
		if len(e.attrs) > 0 {
			yPos := e.y + headerH
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind: vectorrender.Line, Size: 1.0,
				Points: []point{{X: e.x, Y: yPos}, {X: e.x + e.w, Y: yPos}},
			})
			for _, a := range e.attrs {
				yPos += rowH - 2
				scene.Ops = append(scene.Ops, vectorrender.Op{
					Kind: vectorrender.Text, At: point{X: e.x + padX, Y: yPos},
					Width: measure(a, attrSize), Size: attrSize, Text: a, Mono: true, AlignLeft: true,
				})
			}
		}
	}

	scene.Width = totalW
	scene.Height = totalH
	scene.Baseline = totalH
	return scene, nil
}

func erCardTag(sym string) string {
	switch sym {
	case "||":
		return "1"
	case "|o", "o|":
		return "0..1"
	case "}|", "|{":
		return "1..N"
	case "}o", "o{":
		return "0..N"
	default:
		return sym
	}
}
