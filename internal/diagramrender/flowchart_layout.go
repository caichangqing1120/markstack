package diagramrender

import (
	"markstack/internal/vectorrender"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (graph *diagram) wrap(value string, limit float64) diagramLabel {
	return graph.wrapFirst(value, limit, limit)
}

// Numbered messages need the prefix width only on the first line.
func (graph *diagram) wrapFirst(value string, firstLimit, limit float64) diagramLabel {
	var label diagramLabel
	available := firstLimit
	if value == "" {
		return label
	}
	for line := range strings.SplitSeq(value, "\n") {
		for graph.measure(line, labelSize) > available {
			cut, space := 0, 0
			for index, character := range line {
				if index != 0 && graph.measure(line[:index], labelSize) > available {
					break
				}
				cut = index
				if unicode.IsSpace(character) {
					space = index
				}
			}
			if space > 0 {
				cut = space
			}
			if cut == 0 {
				_, cut = utf8.DecodeRuneInString(line)
			}
			label.lines = append(label.lines, strings.TrimRight(line[:cut], " "))
			line = strings.TrimLeft(line[cut:], " ")
			available = limit
		}
		label.lines = append(label.lines, line)
		available = limit
	}
	for _, line := range label.lines {
		label.width = max(label.width, graph.measure(line, labelSize))
	}
	return label
}

func (graph *diagram) rootSubgraph(nodeIndex int) int {
	sg := graph.nodes[nodeIndex].subgraph
	for sg >= 0 && graph.subgraphs[sg].parent >= 0 {
		sg = graph.subgraphs[sg].parent
	}
	return sg
}

func (graph *diagram) subgraphContains(ancestor, child int) bool {
	for sg := child; sg >= 0; sg = graph.subgraphs[sg].parent {
		if sg == ancestor {
			return true
		}
	}
	return false
}

func (graph *diagram) siblingSubgraphs(sgA, sgB int) (int, int) {
	if sgA < 0 || sgB < 0 || sgA == sgB || graph.subgraphContains(sgA, sgB) || graph.subgraphContains(sgB, sgA) {
		return -1, -1
	}
	ancestorsA := make(map[int]int) // parent -> child below it on sgA's chain
	for cur, prev := sgA, -1; ; {
		ancestorsA[graph.subgraphs[cur].parent] = cur
		prev = cur
		cur = graph.subgraphs[cur].parent
		if cur < 0 {
			_ = prev
			break
		}
	}
	for cur := sgB; cur >= 0; cur = graph.subgraphs[cur].parent {
		p := graph.subgraphs[cur].parent
		if childA, ok := ancestorsA[p]; ok && childA != cur {
			return childA, cur
		}
	}
	return -1, -1
}

func (graph *diagram) layers() ([][]int, []int) {
	outgoing := make([][]int, len(graph.nodes))
	for index, e := range graph.edges {
		outgoing[e.from] = append(outgoing[e.from], index)
	}
	state := make([]byte, len(graph.nodes))
	back := make([]bool, len(graph.edges))
	var order []int
	var visit func(int)
	visit = func(from int) {
		state[from] = 1
		for _, index := range outgoing[from] {
			to := graph.edges[index].to
			if state[to] == 1 {
				back[index] = true
			} else if state[to] == 0 {
				visit(to)
			}
		}
		state[from] = 2
		order = append(order, from)
	}
	for index := range graph.nodes {
		if state[index] == 0 {
			visit(index)
		}
	}
	ranks := make([]int, len(graph.nodes))
	for index := len(order) - 1; index >= 0; index-- {
		from := order[index]
		for _, id := range outgoing[from] {
			if !back[id] {
				to := graph.edges[id].to
				ranks[to] = max(ranks[to], ranks[from]+1)
			}
		}
	}
	if len(graph.subgraphs) > 1 {
		nSG := len(graph.subgraphs)
		sgAdj := make([][]int, nSG)
		for idx, e := range graph.edges {
			if back[idx] {
				continue
			}
			a, b := graph.siblingSubgraphs(graph.nodes[e.from].subgraph, graph.nodes[e.to].subgraph)
			if a >= 0 && b >= 0 {
				sgAdj[a] = append(sgAdj[a], b)
			}
		}
		canReach := func(src, dst int) bool {
			seen := make([]bool, nSG)
			queue := []int{src}
			seen[src] = true
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				if cur == dst {
					return true
				}
				for _, nxt := range sgAdj[cur] {
					if !seen[nxt] {
						seen[nxt] = true
						queue = append(queue, nxt)
					}
				}
			}
			return false
		}
		for pass := 0; pass < nSG; pass++ {
			changed := false
			for idx, e := range graph.edges {
				if back[idx] {
					continue
				}
				a, b := graph.siblingSubgraphs(graph.nodes[e.from].subgraph, graph.nodes[e.to].subgraph)
				if a < 0 || b < 0 || canReach(b, a) {
					continue
				}
				maxA, minB := -1, math.MaxInt
				for ni := range graph.nodes {
					if graph.subgraphContains(a, graph.nodes[ni].subgraph) {
						maxA = max(maxA, ranks[ni])
					}
					if graph.subgraphContains(b, graph.nodes[ni].subgraph) {
						minB = min(minB, ranks[ni])
					}
				}
				if maxA >= 0 && minB <= maxA {
					delta := maxA + 1 - minB
					for ni := range graph.nodes {
						if graph.subgraphContains(b, graph.nodes[ni].subgraph) {
							ranks[ni] += delta
						}
					}
					// Propagate along forward non-back edges from updated nodes.
					for index := len(order) - 1; index >= 0; index-- {
						u := order[index]
						for _, eid := range outgoing[u] {
							if !back[eid] {
								v := graph.edges[eid].to
								ranks[v] = max(ranks[v], ranks[u]+1)
							}
						}
					}
					changed = true
				}
			}
			if !changed {
				break
			}
		}
	}
	var layers [][]int
	for index, rank := range ranks {
		for len(layers) <= rank {
			layers = append(layers, nil)
		}
		layers[rank] = append(layers[rank], index)
	}
	for _, layer := range layers {
		sort.SliceStable(layer, func(i, j int) bool {
			return graph.rootSubgraph(layer[i]) < graph.rootSubgraph(layer[j])
		})
	}
	return layers, ranks
}

func (graph *diagram) flowLayout(direction string) vectorrender.Scene {
	horizontal := direction == "LR" || direction == "RL"
	layers, ranks := graph.layers()
	const crossSubgraphSep = 48.0
	margin, separation, baseMainGap := 24.0, 28.0, 64.0
	groupFont, nodeWidth, wrap := subgraphTitle, 78.0, 200.0
	if graph.compactFlow {
		margin, separation, baseMainGap = 12, 20, 30
		groupFont, nodeWidth, wrap = labelSize, 62, 154
	}
	for _, e := range graph.edges {
		if graph.compactFlow && e.label != "" {
			baseMainGap = max(baseMainGap, 48)
		}
		if horizontal {
			baseMainGap = max(baseMainGap, graph.measure(e.label, labelSize)+30)
		}
	}
	main, cross := make([]float64, len(layers)), make([]float64, len(layers))
	mainSize, crossSize := 2*margin, 0.0
	for rank, layer := range layers {
		prevRoot := -2
		for pos, index := range layer {
			item := &graph.nodes[index]
			item.wrapped = graph.wrap(item.label, wrap)
			textH := float64(max(1, len(item.wrapped.lines))) * 20
			width, height := max(nodeWidth, item.wrapped.width+26), max(42, textH+16)
			if item.shape == '{' {
				width, height = max(88, item.wrapped.width*1.45+32), max(62, textH*1.45+26)
			} else if item.shape == 'c' {
				side := max(width, height)
				width, height = side, side
			} else if item.shape == 'd' {
				height += 8
			} else if item.shape == 's' {
				width += 12
			}
			item.box = vectorrender.Op{Kind: vectorrender.Rect, Width: width, Height: height, Size: 1.4}
			// Leave room for a single-line title even when a group only
			// contains a short label and has a neighbour on either side.
			if horizontal && item.subgraph >= 0 {
				width = max(width, graph.measure(graph.subgraphs[item.subgraph].title, groupFont)+28)
			}
			if horizontal {
				width, height = height, width
			}
			main[rank] = max(main[rank], height)
			root := graph.rootSubgraph(index)
			if pos > 0 {
				if root != prevRoot && (root >= 0 || prevRoot >= 0) {
					cross[rank] += crossSubgraphSep
				} else {
					cross[rank] += separation
				}
			}
			cross[rank] += width
			prevRoot = root
		}
		mainSize += main[rank]
		crossSize = max(crossSize, cross[rank])
	}
	layerGaps := make([]float64, max(0, len(layers)-1))
	for rank := 0; rank+1 < len(layers); rank++ {
		gap := baseMainGap
		if len(graph.subgraphs) > 0 {
			setA := make(map[int]bool)
			setB := make(map[int]bool)
			for _, ni := range layers[rank] {
				for sg := graph.nodes[ni].subgraph; sg >= 0; sg = graph.subgraphs[sg].parent {
					setA[sg] = true
				}
			}
			for _, ni := range layers[rank+1] {
				for sg := graph.nodes[ni].subgraph; sg >= 0; sg = graph.subgraphs[sg].parent {
					setB[sg] = true
				}
			}
			exits, enters := 0, 0
			for sg := range setA {
				if !setB[sg] {
					exits++
				}
			}
			for sg := range setB {
				if !setA[sg] {
					enters++
				}
			}
			if exits > 0 && enters > 0 {
				gap += 48
			} else if exits > 0 || enters > 0 {
				gap += 34
			}
		}
		layerGaps[rank] = gap
		mainSize += gap
	}
	for _, e := range graph.edges {
		if !horizontal {
			crossSize = max(crossSize, graph.measure(e.label, labelSize)+24)
		}
	}
	crossSize += 2 * margin
	mainAt := margin
	for rank, layer := range layers {
		crossAt := (crossSize - cross[rank]) / 2
		prevRoot := -2
		for pos, index := range layer {
			root := graph.rootSubgraph(index)
			if pos > 0 {
				if root != prevRoot && (root >= 0 || prevRoot >= 0) {
					crossAt += crossSubgraphSep
				} else {
					crossAt += separation
				}
			}
			prevRoot = root
			box := &graph.nodes[index].box
			if horizontal {
				box.At = point{X: mainAt + (main[rank]-box.Width)/2, Y: crossAt}
				crossAt += box.Height
				if direction == "RL" {
					box.At.X = mainSize - box.At.X - box.Width
				}
			} else {
				box.At = point{X: crossAt, Y: mainAt + (main[rank]-box.Height)/2}
				crossAt += box.Width
				if direction == "BT" {
					box.At.Y = mainSize - box.At.Y - box.Height
				}
			}
		}
		if rank < len(layerGaps) {
			mainAt += main[rank] + layerGaps[rank]
		}
	}

	// Compute subgraph bounding boxes innermost-to-outermost.
	if len(graph.subgraphs) > 0 {
		for sgIdx := len(graph.subgraphs) - 1; sgIdx >= 0; sgIdx-- {
			minX, minY := math.Inf(1), math.Inf(1)
			maxX, maxY := math.Inf(-1), math.Inf(-1)
			empty := true
			for _, item := range graph.nodes {
				if item.subgraph == sgIdx {
					minX, minY = min(minX, item.box.At.X), min(minY, item.box.At.Y)
					maxX, maxY = max(maxX, item.box.At.X+item.box.Width), max(maxY, item.box.At.Y+item.box.Height)
					empty = false
				}
			}
			for _, child := range graph.subgraphs[sgIdx].children {
				cb := graph.subgraphs[child].box
				if cb.Width > 0 {
					minX, minY = min(minX, cb.At.X), min(minY, cb.At.Y)
					maxX, maxY = max(maxX, cb.At.X+cb.Width), max(maxY, cb.At.Y+cb.Height)
					empty = false
				}
			}
			if empty {
				continue
			}
			minX -= 16
			maxX += 16
			minY -= 32
			maxY += 16
			titleW := graph.measure(graph.subgraphs[sgIdx].title, groupFont) + 28
			if maxX-minX < titleW {
				extra := (titleW - (maxX - minX)) / 2
				minX -= extra
				maxX += extra
			}
			graph.subgraphs[sgIdx].box = vectorrender.Op{
				Kind:   vectorrender.Rect,
				At:     point{X: minX, Y: minY},
				Width:  maxX - minX,
				Height: maxY - minY,
				Radius: 10,
				Size:   1.2,
				Group:  true,
			}
		}
	}

	edgeOuter := crossSize - margin
	for _, sg := range graph.subgraphs {
		if sg.box.Width <= 0 {
			continue
		}
		if horizontal {
			edgeOuter = max(edgeOuter, sg.box.At.Y+sg.box.Height)
		} else {
			edgeOuter = max(edgeOuter, sg.box.At.X+sg.box.Width)
		}
	}

	var edgeOps, nodeOps, labels []vectorrender.Op
	var edgeScene vectorrender.Scene
	backLane := 0.0
	for _, e := range graph.edges {
		from, to := graph.nodes[e.from].box, graph.nodes[e.to].box
		if e.fromGroup != nil {
			from = e.fromGroup.box
		}
		if e.toGroup != nil {
			to = e.toGroup.box
		}
		a, b := center(from), center(to)
		var points []point
		var at point
		if ranks[e.to] != ranks[e.from]+1 {
			backLane += 17
			lane := edgeOuter + backLane
			if horizontal {
				a.Y += from.Height / 2
				b.Y += to.Height / 2
				if e.from == e.to && e.fromGroup == e.toGroup {
					a.X -= from.Width * .25
					b.X += to.Width * .25
					if graph.nodes[e.from].shape == '{' {
						a.Y -= from.Height * .25
						b.Y -= to.Height * .25
					}
				}
				points = []point{a, {X: a.X, Y: lane}, {X: b.X, Y: lane}, b}
				at = point{X: (a.X + b.X) / 2, Y: lane}
			} else {
				a.X += from.Width / 2
				b.X += to.Width / 2
				if e.from == e.to && e.fromGroup == e.toGroup {
					a.Y -= from.Height * .25
					b.Y += to.Height * .25
					if graph.nodes[e.from].shape == '{' {
						a.X -= from.Width * .25
						b.X -= to.Width * .25
					}
				}
				points = []point{a, {X: lane, Y: a.Y}, {X: lane, Y: b.Y}, b}
				at = point{X: lane, Y: (a.Y + b.Y) / 2}
			}
		} else if horizontal {
			sign := math.Copysign(1, b.X-a.X)
			a.X += sign * from.Width / 2
			b.X -= sign * to.Width / 2
			mid := (a.X + b.X) / 2
			points = []point{a, {X: mid, Y: a.Y}, {X: mid, Y: b.Y}, b}
			at = point{X: mid, Y: (a.Y + b.Y) / 2}
		} else {
			sign := math.Copysign(1, b.Y-a.Y)
			a.Y += sign * from.Height / 2
			b.Y -= sign * to.Height / 2
			mid := (a.Y + b.Y) / 2
			points = []point{a, {X: a.X, Y: mid}, {X: b.X, Y: mid}, b}
			at = point{X: (a.X + b.X) / 2, Y: mid}
		}
		stroke := 1.45
		if e.thick {
			stroke = 3
		}
		arrow(&edgeScene, e.dashed, stroke, points...)
		if e.label != "" {
			text := graph.text(e.label, at, true)
			labels = append(labels, text)
		}
	}
	edgeOps = edgeScene.Ops

	var sgOps []vectorrender.Op
	for _, sg := range graph.subgraphs {
		if sg.box.Width <= 0 {
			continue
		}
		sgOps = append(sgOps, sg.box)
		sgOps = append(sgOps, vectorrender.Op{
			Kind:      vectorrender.Text,
			At:        point{X: sg.box.At.X + 12, Y: sg.box.At.Y + 20},
			Size:      groupFont,
			Width:     graph.measure(sg.title, groupFont),
			Text:      sg.title,
			AlignLeft: true,
		})
	}
	var nodeScene vectorrender.Scene
	for _, item := range graph.nodes {
		graph.drawNode(&nodeScene, item)
	}
	nodeOps = nodeScene.Ops

	var scene vectorrender.Scene
	scene.Ops = append(scene.Ops, sgOps...)
	scene.Ops = append(scene.Ops, edgeOps...)
	scene.Ops = append(scene.Ops, nodeOps...)
	scene.Ops = append(scene.Ops, labels...)

	minX, minY := 0.0, 0.0
	maxX, maxY := crossSize, mainSize
	if horizontal {
		maxX, maxY = mainSize, crossSize
	}
	firstCoord := true
	includePoint := func(px, py float64) {
		if firstCoord {
			minX, maxX, minY, maxY = px, px, py, py
			firstCoord = false
			return
		}
		minX, maxX = min(minX, px), max(maxX, px)
		minY, maxY = min(minY, py), max(maxY, py)
	}
	for _, op := range scene.Ops {
		switch op.Kind {
		case vectorrender.Rect:
			includePoint(op.At.X, op.At.Y)
			includePoint(op.At.X+op.Width, op.At.Y+op.Height)
		case vectorrender.Text:
			includePoint(op.At.X-3, op.At.Y-op.Size)
			includePoint(op.At.X+op.Width+3, op.At.Y+4)
		case vectorrender.Line, vectorrender.Polygon:
			for _, pt := range op.Points {
				includePoint(pt.X, pt.Y)
			}
		}
	}
	shiftX, shiftY := margin-minX, margin-minY
	for i := range scene.Ops {
		op := &scene.Ops[i]
		op.At.X += shiftX
		op.At.Y += shiftY
		for pi := range op.Points {
			op.Points[pi].X += shiftX
			op.Points[pi].Y += shiftY
		}
	}
	scene.Width = max(crossSize, maxX-minX+2*margin)
	if horizontal {
		scene.Width = max(mainSize, maxX-minX+2*margin)
	}
	scene.Height = max(mainSize, maxY-minY+2*margin)
	if horizontal {
		scene.Height = max(crossSize, maxY-minY+2*margin)
	}
	return scene
}

const sequenceLineHeight = 20.0

func center(box vectorrender.Op) point {
	return point{X: box.At.X + box.Width/2, Y: box.At.Y + box.Height/2}
}

func (graph *diagram) drawNode(scene *vectorrender.Scene, item node) {
	box := item.box
	middle := center(box)
	switch item.shape {
	case '(':
		box.Radius = 8
	case 'p', 'c':
		box.Radius = box.Height / 2
	case 'd':
		box.Radius = 9
	case '{':
		box.Kind = vectorrender.Polygon
		box.Points = []point{{X: box.At.X, Y: middle.Y}, {X: middle.X, Y: box.At.Y}, {X: box.At.X + box.Width, Y: middle.Y}, {X: middle.X, Y: box.At.Y + box.Height}}
	}
	scene.Ops = append(scene.Ops, box)
	if item.shape == 'd' {
		scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Size: box.Size, Points: []point{
			{X: box.At.X + 1, Y: box.At.Y + 8}, {X: box.At.X + box.Width*.2, Y: box.At.Y + 12},
			{X: box.At.X + box.Width*.8, Y: box.At.Y + 12}, {X: box.At.X + box.Width - 1, Y: box.At.Y + 8},
		}})
		middle.Y += 3
	} else if item.shape == 's' {
		for _, offset := range []float64{8, box.Width - 8} {
			x := box.At.X + offset
			scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Size: box.Size, Points: []point{{X: x, Y: box.At.Y}, {X: x, Y: box.At.Y + box.Height}}})
		}
	}
	lines := item.wrapped.lines
	if len(lines) == 0 {
		lines = []string{item.label}
	}
	const nodeLineHeight = 20.0
	startY := middle.Y - float64(len(lines)-1)*nodeLineHeight/2
	for index, line := range lines {
		if line != "" {
			scene.Ops = append(scene.Ops, graph.text(line, point{X: middle.X, Y: startY + float64(index)*nodeLineHeight}, false))
		}
	}
}

func (graph *diagram) text(value string, at point, label bool) vectorrender.Op {
	width := graph.measure(value, labelSize)
	return vectorrender.Op{Kind: vectorrender.Text, At: point{X: at.X - width/2, Y: at.Y + labelSize*.33}, Size: labelSize, Width: width, Text: value, Label: label}
}

func arrow(scene *vectorrender.Scene, dashed bool, size float64, points ...point) {
	start, end := points[len(points)-2], points[len(points)-1]
	length := math.Hypot(end.X-start.X, end.Y-start.Y)
	if length == 0 {
		return
	}
	ux, uy := (end.X-start.X)/length, (end.Y-start.Y)/length
	base := point{X: end.X - ux*8, Y: end.Y - uy*8}
	points[len(points)-1] = base
	scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Size: size, Points: points, Dashed: dashed},
		vectorrender.Op{Kind: vectorrender.Polygon, Points: []point{end, {X: base.X - uy*4, Y: base.Y + ux*4}, {X: base.X + uy*4, Y: base.Y - ux*4}}})
}
