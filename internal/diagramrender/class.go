package diagramrender

import (
	"math"
	"strings"

	"markstack/internal/vectorrender"
)

type umlClass struct {
	name    string
	fields  []string
	methods []string
	x, y    float64
	w, h    float64
}

type umlRelation struct {
	from, to int
	label    string
	dashed   bool
}

var classRelationTokens = []string{
	"<|--", "--|>", "*--", "--*", "o--", "--o",
	"<|..", "..|>", "..>", "<..", "-->", "<--", "..", "--",
}

func layoutClassDiagram(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	var classes []umlClass
	byName := make(map[string]int)
	var relations []umlRelation

	ensureClass := func(name string) int {
		name = strings.TrimSpace(name)
		if name == "" {
			return -1
		}
		if idx, ok := byName[name]; ok {
			return idx
		}
		if len(classes) >= maxNodes {
			return -1
		}
		idx := len(classes)
		byName[name] = idx
		classes = append(classes, umlClass{name: name})
		return idx
	}

	activeClass := -1
	for _, stmt := range lines {
		rawLine := stmt.text
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, ";"))
		if line == "" {
			continue
		}
		if activeClass >= 0 {
			if line == "}" {
				activeClass = -1
				continue
			}
			if !vectorrender.ValidLabel(line) {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			if strings.Contains(line, "(") {
				classes[activeClass].methods = append(classes[activeClass].methods, line)
			} else {
				classes[activeClass].fields = append(classes[activeClass].fields, line)
			}
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "direction ") || strings.HasPrefix(lower, "note ") {
			continue
		}
		if strings.HasPrefix(line, "class ") {
			rest := strings.TrimSpace(line[len("class "):])
			if strings.HasSuffix(rest, "{") {
				name := strings.TrimSpace(strings.TrimSuffix(rest, "{"))
				idx := ensureClass(name)
				if idx < 0 {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
				activeClass = idx
				continue
			}
			idx := ensureClass(rest)
			if idx < 0 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			continue
		}

		matchedRel := ""
		matchedIdx := -1
		for _, tok := range classRelationTokens {
			if idx := strings.Index(line, tok); idx > 0 {
				matchedRel = tok
				matchedIdx = idx
				break
			}
		}
		if matchedIdx > 0 {
			left := strings.TrimSpace(line[:matchedIdx])
			rightFull := strings.TrimSpace(line[matchedIdx+len(matchedRel):])
			label := ""
			if colon := strings.IndexByte(rightFull, ':'); colon >= 0 {
				label = strings.TrimSpace(rightFull[colon+1:])
				rightFull = strings.TrimSpace(rightFull[:colon])
			}
			// Strip optional cardinality quotes like `"1"` on endpoints.
			left = trimEndpointQuote(left)
			right := trimEndpointQuote(rightFull)
			u := ensureClass(left)
			v := ensureClass(right)
			if u < 0 || v < 0 || len(relations) >= maxEdges || !vectorrender.ValidLabel(label) {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			relations = append(relations, umlRelation{
				from:   u,
				to:     v,
				label:  label,
				dashed: strings.Contains(matchedRel, ".."),
			})
			continue
		}

		if colon := strings.IndexByte(line, ':'); colon > 0 {
			name := strings.TrimSpace(line[:colon])
			member := strings.TrimSpace(line[colon+1:])
			idx := ensureClass(name)
			if idx < 0 || !vectorrender.ValidLabel(member) {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			if strings.Contains(member, "(") {
				classes[idx].methods = append(classes[idx].methods, member)
			} else {
				classes[idx].fields = append(classes[idx].fields, member)
			}
			continue
		}
		return vectorrender.Scene{}, stmt.problem("statement")
	}

	if activeClass >= 0 || len(classes) == 0 {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}

	const (
		padX       = 14.0
		rowH       = 20.0
		headerH    = 30.0
		minBoxW    = 128.0
		gapX       = 44.0
		gapY       = 56.0
		margin     = 24.0
		memberSize = 12.0
	)
	for i := range classes {
		c := &classes[i]
		w := max(minBoxW, measure(c.name, labelSize)+padX*2)
		for _, f := range c.fields {
			w = max(w, measure(f, memberSize)+padX*2)
		}
		for _, m := range c.methods {
			w = max(w, measure(m, memberSize)+padX*2)
		}
		c.w = math.Ceil(w)
		h := headerH
		if len(c.fields) > 0 {
			h += float64(len(c.fields))*rowH + 10
		}
		if len(c.methods) > 0 {
			h += float64(len(c.methods))*rowH + 10
		}
		if len(c.fields) == 0 && len(c.methods) == 0 {
			h = 44
		}
		c.h = h
	}

	layers := assignTopoLayers(len(classes), func(fn func(int, int)) {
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
	rowHeights := make([]float64, len(buckets))
	rowWidths := make([]float64, len(buckets))
	for l, b := range buckets {
		rw := 0.0
		rh := 0.0
		for j, idx := range b {
			if j > 0 {
				rw += gapX
			}
			rw += classes[idx].w
			rh = max(rh, classes[idx].h)
		}
		rowWidths[l] = rw
		rowHeights[l] = rh
		maxRowW = max(maxRowW, rw)
	}

	curY := margin
	for l, b := range buckets {
		curX := margin + (maxRowW-rowWidths[l])/2
		for _, idx := range b {
			classes[idx].x = curX
			classes[idx].y = curY
			curX += classes[idx].w + gapX
		}
		curY += rowHeights[l] + gapY
	}
	totalW := max(maxRowW+margin*2, 220)
	totalH := max(curY-gapY+margin, 120)

	var scene vectorrender.Scene
	for _, r := range relations {
		from, to := classes[r.from], classes[r.to]
		ax := from.x + from.w/2
		ay := from.y + from.h
		bx := to.x + to.w/2
		by := to.y
		if from.y > to.y {
			ay = from.y
			by = to.y + to.h
		} else if math.Abs(from.y-to.y) < 1 {
			ay = from.y + from.h/2
			by = to.y + to.h/2
			if from.x < to.x {
				ax, bx = from.x+from.w, to.x
			} else {
				ax, bx = from.x, to.x+to.w
			}
		}
		midY := (ay + by) / 2
		pts := []point{{X: ax, Y: ay}, {X: ax, Y: midY}, {X: bx, Y: midY}, {X: bx, Y: by}}
		arrow(&scene, r.dashed, 1.45, pts...)
		if r.label != "" {
			w := measure(r.label, memberSize)
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind: vectorrender.Text, At: point{X: (ax+bx)/2 - w/2, Y: midY + 4},
				Width: w, Size: memberSize, Text: r.label, Label: true, AlignLeft: true,
			})
		}
	}

	for _, c := range classes {
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Rect, At: point{X: c.x, Y: c.y}, Width: c.w, Height: c.h, Radius: 4, Size: 1.4,
		})
		titleW := measure(c.name, labelSize)
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind: vectorrender.Text, At: point{X: c.x + (c.w-titleW)/2, Y: c.y + 20},
			Width: titleW, Size: labelSize, Text: c.name, AlignLeft: true,
		})
		yPos := c.y + headerH
		if len(c.fields) > 0 || len(c.methods) > 0 {
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind: vectorrender.Line, Size: 1.0,
				Points: []point{{X: c.x, Y: yPos}, {X: c.x + c.w, Y: yPos}},
			})
		}
		for _, f := range c.fields {
			yPos += rowH - 2
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind: vectorrender.Text, At: point{X: c.x + padX, Y: yPos},
				Width: measure(f, memberSize), Size: memberSize, Text: f, Mono: true, AlignLeft: true,
			})
		}
		if len(c.fields) > 0 && len(c.methods) > 0 {
			yPos += 10
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind: vectorrender.Line, Size: 1.0,
				Points: []point{{X: c.x, Y: yPos}, {X: c.x + c.w, Y: yPos}},
			})
		}
		for _, m := range c.methods {
			yPos += rowH - 2
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind: vectorrender.Text, At: point{X: c.x + padX, Y: yPos},
				Width: measure(m, memberSize), Size: memberSize, Text: m, Mono: true, AlignLeft: true,
			})
		}
	}

	scene.Width = totalW
	scene.Height = totalH
	scene.Baseline = totalH
	return scene, nil
}

func trimEndpointQuote(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, `"`) {
		if idx := strings.IndexByte(s[1:], '"'); idx >= 0 {
			s = strings.TrimSpace(s[idx+2:])
		}
	}
	if idx := strings.LastIndexByte(s, '"'); idx >= 0 && strings.HasSuffix(s, `"`) {
		if prev := strings.LastIndexByte(s[:idx], '"'); prev >= 0 {
			s = strings.TrimSpace(s[:prev])
		}
	}
	return s
}

func assignTopoLayers(n int, visitEdges func(func(u, v int))) []int {
	layers := make([]int, n)
	adj := make([][]int, n)
	indeg := make([]int, n)
	visitEdges(func(u, v int) {
		if u == v || u < 0 || v < 0 || u >= n || v >= n {
			return
		}
		adj[u] = append(adj[u], v)
		indeg[v]++
	})
	queue := make([]int, 0, n)
	for i := range n {
		if indeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	visited := make([]bool, n)
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		visited[u] = true
		for _, v := range adj[u] {
			if layers[v] < layers[u]+1 {
				layers[v] = min(n-1, layers[u]+1)
			}
			indeg[v]--
			if indeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	// Fallback placement for cycles
	for i := range n {
		if !visited[i] {
			layers[i] = i % max(1, int(math.Ceil(math.Sqrt(float64(n)))))
		}
	}
	return layers
}
