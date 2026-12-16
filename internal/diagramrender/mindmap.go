package diagramrender

import (
	"strings"

	"markstack/internal/vectorrender"
)

type mindmapNode struct {
	label    string
	indent   int
	depth    int
	branch   int
	children []*mindmapNode
	width    float64
	height   float64
	subH     float64
	x, y     float64
}

var mindmapFills = []string{
	"#dbeafe", // root soft blue
	"#e0f2fe", // branch 1 sky
	"#dcfce7", // branch 2 emerald
	"#fef3c7", // branch 3 amber
	"#f3e8ff", // branch 4 purple
	"#ffe4e6", // branch 5 rose
	"#ccfbf1", // branch 6 teal
}

func layoutMindmapDiagram(rawSource string, measure vectorrender.Measure) (vectorrender.Scene, error) {
	rawLines := strings.Split(strings.ReplaceAll(rawSource, "\r\n", "\n"), "\n")
	type rawEntry struct {
		indent int
		label  string
	}
	var entries []rawEntry
	seenHeader := false
	for index, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "%%") {
			continue
		}
		if !seenHeader {
			first := strings.TrimSpace(strings.TrimSuffix(trimmed, ";"))
			if first != "mindmap" {
				return vectorrender.Scene{}, &Diagnostic{Line: index + 1, Reason: "header"}
			}
			seenHeader = true
			continue
		}
		if strings.HasPrefix(trimmed, "::icon(") || strings.HasPrefix(trimmed, "::: ") {
			continue
		}
		indent := 0
		for i := 0; i < len(line); i++ {
			if line[i] == ' ' {
				indent++
			} else if line[i] == '\t' {
				indent += 4
			} else {
				break
			}
		}
		lbl := cleanMindmapLabel(trimmed)
		if lbl == "" || !vectorrender.ValidLabel(lbl) {
			return vectorrender.Scene{}, &Diagnostic{Line: index + 1, Reason: "statement"}
		}
		entries = append(entries, rawEntry{indent: indent, label: lbl})
		if len(entries) > maxNodes {
			return vectorrender.Scene{}, &Diagnostic{Line: index + 1, Reason: "limit"}
		}
	}
	if !seenHeader || len(entries) == 0 {
		return vectorrender.Scene{}, &Diagnostic{Line: 1, Reason: "body"}
	}

	root := &mindmapNode{
		label:  entries[0].label,
		indent: entries[0].indent,
		depth:  0,
		branch: 0,
	}
	stack := []*mindmapNode{root}
	branchCounter := 0
	for _, item := range entries[1:] {
		for len(stack) > 1 && item.indent <= stack[len(stack)-1].indent {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		depth := parent.depth + 1
		br := parent.branch
		if depth == 1 {
			branchCounter++
			br = branchCounter
		}
		child := &mindmapNode{
			label:  item.label,
			indent: item.indent,
			depth:  depth,
			branch: br,
		}
		parent.children = append(parent.children, child)
		stack = append(stack, child)
	}

	const (
		margin = 24.0
		hGap   = 46.0
		vGap   = 14.0
		padX   = 14.0
		padY   = 9.0
		fontSz = 13.5
		rootSz = 15.0
	)

	var measureTree func(n *mindmapNode)
	measureTree = func(n *mindmapNode) {
		sz := fontSz
		if n.depth == 0 {
			sz = rootSz
		}
		tw := measure(n.label, sz)
		n.width = max(72.0, tw+2*padX)
		n.height = sz + 2*padY
		if len(n.children) == 0 {
			n.subH = n.height
			return
		}
		sum := 0.0
		for i, ch := range n.children {
			measureTree(ch)
			if i > 0 {
				sum += vGap
			}
			sum += ch.subH
		}
		n.subH = max(n.height, sum)
	}
	measureTree(root)

	maxRight := 0.0
	maxBottom := 0.0
	var placeTree func(n *mindmapNode, x, topY float64)
	placeTree = func(n *mindmapNode, x, topY float64) {
		n.x = x
		n.y = topY + (n.subH-n.height)/2
		if n.x+n.width > maxRight {
			maxRight = n.x + n.width
		}
		if n.y+n.height > maxBottom {
			maxBottom = n.y + n.height
		}
		if len(n.children) == 0 {
			return
		}
		childrenTotal := 0.0
		for i, ch := range n.children {
			if i > 0 {
				childrenTotal += vGap
			}
			childrenTotal += ch.subH
		}
		curY := topY + (n.subH-childrenTotal)/2
		childX := x + n.width + hGap
		for _, ch := range n.children {
			placeTree(ch, childX, curY)
			curY += ch.subH + vGap
		}
	}
	placeTree(root, margin, margin)

	var scene vectorrender.Scene
	var emitEdges func(n *mindmapNode)
	emitEdges = func(n *mindmapNode) {
		startX := n.x + n.width
		startY := n.y + n.height/2
		for _, ch := range n.children {
			endX := ch.x
			endY := ch.y + ch.height/2
			midX := startX + (endX-startX)*0.5
			scene.Ops = append(scene.Ops, vectorrender.Op{
				Kind:   vectorrender.Line,
				Size:   1.5,
				Points: []point{{X: startX, Y: startY}, {X: midX, Y: startY}, {X: midX, Y: endY}, {X: endX, Y: endY}},
			})
			emitEdges(ch)
		}
	}
	emitEdges(root)

	var emitNodes func(n *mindmapNode)
	emitNodes = func(n *mindmapNode) {
		fill := mindmapFills[0]
		if n.branch > 0 {
			fill = mindmapFills[1+(n.branch-1)%(len(mindmapFills)-1)]
		}
		rx := 8.0
		sz := fontSz
		bold := false
		if n.depth == 0 {
			rx = 14.0
			sz = rootSz
			bold = true
		}
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind:   vectorrender.Rect,
			At:     point{X: n.x, Y: n.y},
			Width:  n.width,
			Height: n.height,
			Radius: rx,
			Size:   1.3,
			Fill:   fill,
		})
		tw := measure(n.label, sz)
		scene.Ops = append(scene.Ops, vectorrender.Op{
			Kind:  vectorrender.Text,
			At:    point{X: n.x + (n.width-tw)/2, Y: n.y + n.height/2 + sz*0.35},
			Width: tw,
			Size:  sz,
			Text:  n.label,
			Bold:  bold,
		})
		for _, ch := range n.children {
			emitNodes(ch)
		}
	}
	emitNodes(root)

	scene.Width = maxRight + margin
	scene.Height = maxBottom + margin
	scene.Baseline = scene.Height
	return scene, nil
}

func cleanMindmapLabel(raw string) string {
	s := strings.TrimSpace(strings.TrimSuffix(raw, ";"))
	// Handle id((Label)), root((Label)), id[Label], id(Label), id{{Label}}, id))Label((
	for _, pair := range [][2]string{
		{"((", "))"},
		{"{{", "}}"},
		{"))", "(("},
		{"([", "])"},
		{"[", "]"},
		{"(", ")"},
	} {
		openIdx := strings.Index(s, pair[0])
		if openIdx >= 0 && strings.HasSuffix(s, pair[1]) {
			prefix := strings.TrimSpace(s[:openIdx])
			inner := strings.TrimSpace(s[openIdx+len(pair[0]) : len(s)-len(pair[1])])
			if inner != "" && isSimpleMindmapID(prefix) {
				s = inner
				break
			}
		}
	}
	s = strings.Trim(s, `"'`)
	return strings.TrimSpace(s)
}

func isSimpleMindmapID(s string) bool {
	if s == "" {
		return true
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
