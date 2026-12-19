package diagramrender

import (
	"errors"
	"markstack/internal/vectorrender"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrUnsupported = errors.New("unsupported or malformed Mermaid")

const (
	labelSize     = 14.0
	subgraphTitle = 12.5
	maxLines      = 512
	maxNodes      = 128
	maxEdges      = 512
)

type point = vectorrender.Point

type diagramLabel struct {
	lines []string
	width float64
}

type node struct {
	label    string
	shape    byte
	subgraph int
	explicit bool
	wrapped  diagramLabel
	box      vectorrender.Op
}

type edge struct {
	from, to           int
	fromGroup, toGroup *flowSubgraph
	label              string
	dashed, thick      bool
}

type flowSubgraph struct {
	id, title string
	line      int
	parent    int
	children  []int
	box       vectorrender.Op
}

type diagram struct {
	compactFlow   bool
	badLabel      bool
	ids           map[string]int
	nodes         []node
	edges         []edge
	subgraphs     []flowSubgraph
	subgraphIDs   map[string]int
	openSubgraphs []int
	measure       vectorrender.Measure
}

type sequenceEventKind uint8

const (
	sequenceMessage sequenceEventKind = iota
	sequenceActivation
	sequenceNote
	sequenceOpen
	sequenceBranch
	sequenceEnd
)

type sequenceEvent struct {
	kind          sequenceEventKind
	from, to      int
	number        int
	text, keyword string
	dashed        bool
	activation    byte
}

type sequenceDiagram struct {
	*diagram
	events   []sequenceEvent
	open     []string
	numbered bool
	messages int
}

func Layout(source string, measure vectorrender.Measure) (vectorrender.Scene, error) {
	return layout(source, measure, false)
}

func firstDiagramLine(source string) string {
	for line := range strings.SplitSeq(source, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "%%") {
			return line
		}
	}
	return ""
}

// IsFlowchart matches the first non-comment line of a parsed diagram.
func IsFlowchart(source string) bool {
	fields := strings.Fields(firstDiagramLine(source))
	return len(fields) > 0 && (fields[0] == "graph" || fields[0] == "flowchart")
}

// CompactFlowchart changes only the layout, preserving nodes, edges, labels
// and the direction of progression. The caller checks the final print size.
func CompactFlowchart(source string, measure vectorrender.Measure) (vectorrender.Scene, error) {
	return layout(source, measure, true)
}

func CompactXYChart(source string, measure vectorrender.Measure) (vectorrender.Scene, error) {
	if !strings.HasPrefix(firstDiagramLine(source), "xychart") {
		return vectorrender.Scene{}, ErrUnsupported
	}
	return layout(source, measure, true)
}

func diagramLines(source string) ([]diagramLine, error) {
	if len(source) > 65536 || !utf8.ValidString(source) {
		return nil, &Diagnostic{Line: 1, Reason: "limit"}
	}
	var lines []diagramLine
	number := 0
	for line := range strings.SplitSeq(source, "\n") {
		number++
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "%%") {
			if len(lines) > maxLines {
				return nil, &Diagnostic{Line: number, Reason: "limit"}
			}
			lines = append(lines, diagramLine{number: number, text: line})
		}
	}
	if len(lines) == 0 {
		return nil, &Diagnostic{Line: 1, Reason: "body"}
	}
	if len(lines) == 1 {
		return nil, lines[0].problem("body")
	}
	return lines, nil
}

func parseSequence(lines []diagramLine, graph *diagram) (*sequenceDiagram, error) {
	sequence := &sequenceDiagram{diagram: graph}
	var openings []int
	for _, line := range lines[1:] {
		if !sequence.parse(line.text) {
			return nil, line.problem("sequence")
		}
		if len(sequence.open) > len(openings) {
			openings = append(openings, line.number)
		}
		openings = openings[:len(sequence.open)]
	}
	if len(openings) != 0 {
		return nil, &Diagnostic{Line: openings[len(openings)-1], Reason: "end"}
	}
	if len(graph.nodes) == 0 {
		return nil, lines[0].problem("body")
	}
	return sequence, nil
}

func layout(source string, measure vectorrender.Measure, compact bool) (vectorrender.Scene, error) {
	lines, err := diagramLines(source)
	if err != nil {
		return vectorrender.Scene{}, err
	}
	if measure == nil {
		measure = vectorrender.Approximate
	}
	graph := diagram{
		ids:         make(map[string]int),
		subgraphIDs: make(map[string]int),
		measure:     measure,
	}
	if lines[0].text == "sequenceDiagram" {
		sequence, err := parseSequence(lines, &graph)
		if err != nil {
			return vectorrender.Scene{}, err
		}
		return sequence.sequenceLayout(), nil
	}
	firstLine := strings.TrimSpace(strings.TrimSuffix(lines[0].text, ";"))
	switch {
	case firstLine == "stateDiagram" || firstLine == "stateDiagram-v2":
		return layoutStateDiagram(lines[1:], measure)
	case firstLine == "classDiagram":
		return layoutClassDiagram(lines[1:], measure)
	case firstLine == "erDiagram":
		return layoutERDiagram(lines[1:], measure)
	case firstLine == "pie" || strings.HasPrefix(firstLine, "pie "):
		return layoutPieDiagram(lines, measure)
	case firstLine == "mindmap":
		return layoutMindmapDiagram(source, measure)
	case firstLine == "gantt":
		return layoutGanttDiagram(lines, measure)
	case firstLine == "timeline":
		return layoutTimelineDiagram(lines, measure)
	case firstLine == "journey":
		return layoutJourneyDiagram(lines, measure)
	case firstLine == "quadrantChart":
		return layoutQuadrantDiagram(lines, measure)
	case firstLine == "gitGraph" || strings.HasPrefix(firstLine, "gitGraph "):
		return layoutGitGraph(lines, measure)
	case firstLine == "xychart-beta" || firstLine == "xychart" || strings.HasPrefix(firstLine, "xychart-beta ") || strings.HasPrefix(firstLine, "xychart "):
		return layoutXYChart(lines, measure, compact)
	}
	header := strings.Fields(firstLine)
	if len(header) == 0 || (header[0] != "flowchart" && header[0] != "graph") {
		return vectorrender.Scene{}, lines[0].problem("header")
	}
	if len(header) != 2 {
		return vectorrender.Scene{}, lines[0].problem("direction")
	}
	dir := strings.ToUpper(header[1])
	switch dir {
	case "TD", "TB", "BT", "LR", "RL":
	default:
		return vectorrender.Scene{}, lines[0].problem("direction")
	}
	for _, line := range lines[1:] {
		before := len(graph.subgraphs)
		if !graph.flowLine(line.text) {
			if graph.badLabel {
				return vectorrender.Scene{}, line.problem("bracket")
			}
			return vectorrender.Scene{}, line.problem("flow")
		}
		if before < len(graph.subgraphs) {
			graph.subgraphs[before].line = line.number
		}
	}
	if len(graph.openSubgraphs) != 0 {
		group := graph.openSubgraphs[len(graph.openSubgraphs)-1]
		return vectorrender.Scene{}, &Diagnostic{Line: graph.subgraphs[group].line, Reason: "end"}
	}
	if len(graph.nodes) == 0 {
		return vectorrender.Scene{}, lines[0].problem("body")
	}
	graph.resolveSubgraphEdges()
	if compact {
		graph.compactFlow = true
		if dir == "LR" {
			dir = "TB"
		} else if dir == "RL" {
			dir = "BT"
		}
	}
	return graph.flowLayout(dir), nil
}

func identifier(source string) (string, string) {
	end := 0
	for end < len(source) {
		character, length := utf8.DecodeRuneInString(source[end:])
		if !unicode.IsLetter(character) && !unicode.IsDigit(character) && character != '_' {
			break
		}
		end += length
	}
	return source[:end], strings.TrimSpace(source[end:])
}

func flowIdentifier(source string) (string, string) {
	end := 0
	for end < len(source) {
		character, length := utf8.DecodeRuneInString(source[end:])
		if unicode.IsLetter(character) || unicode.IsDigit(character) || character == '_' {
			end += length
			continue
		}
		if character == '-' && end > 0 && end+length < len(source) {
			next, _ := utf8.DecodeRuneInString(source[end+length:])
			if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' {
				end += length
				continue
			}
		}
		break
	}
	return source[:end], strings.TrimSpace(source[end:])
}

func labelValue(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) && len(value) >= 2 {
		value = value[1 : len(value)-1]
	}
	return value, len([]rune(value)) <= 160 && vectorrender.ValidLabel(value)
}

var labelBreaks = strings.NewReplacer("<br/>", "\n", "<br />", "\n", "<br>", "\n")

func singleLineLabel(value string) string {
	return strings.ReplaceAll(labelBreaks.Replace(value), "\n", " · ")
}

func (graph *diagram) declare(id, label string, shape byte) int {
	return graph.declareFlow(id, label, shape, shape != 0)
}

func (graph *diagram) declareFlow(id, label string, shape byte, explicit bool) int {
	if id == "" || len(id) > 100 {
		return -1
	}
	currentSubgraph := -1
	if len(graph.openSubgraphs) > 0 {
		currentSubgraph = graph.openSubgraphs[len(graph.openSubgraphs)-1]
	}
	if index, ok := graph.ids[id]; ok {
		if shape != 0 {
			sg := graph.nodes[index].subgraph
			if sg == -1 {
				sg = currentSubgraph
			}
			graph.nodes[index] = node{label: label, shape: shape, subgraph: sg, explicit: true}
		} else if graph.nodes[index].subgraph == -1 && currentSubgraph >= 0 {
			graph.nodes[index].subgraph = currentSubgraph
		}
		return index
	}
	if len(graph.nodes) == maxNodes {
		return -1
	}
	if label == "" {
		label = id
	}
	for line := range strings.SplitSeq(label, "\n") {
		if !vectorrender.ValidLabel(line) {
			return -1
		}
	}
	index := len(graph.nodes)
	graph.ids[id] = index
	graph.nodes = append(graph.nodes, node{label: label, shape: shape, subgraph: currentSubgraph, explicit: explicit})
	return index
}

func stripFlowClass(rest string) string {
	if !strings.HasPrefix(rest, ":::") {
		return rest
	}
	_, tail := flowIdentifier(rest[3:])
	return tail
}

func (graph *diagram) flowNode(source string) (int, string) {
	id, rest := flowIdentifier(source)
	if id == "" {
		return -1, rest
	}
	switch id {
	case "subgraph", "end", "classDef", "class", "style", "linkStyle", "click", "direction", "accTitle", "accDescr":
		return -1, rest
	}
	rest = stripFlowClass(rest)
	if rest == "" {
		return graph.declareFlow(id, "", 0, false), rest
	}
	shape, start := rest[0], 1
	var closes []string
	switch rest[0] {
	case '[':
		closes = []string{"]"}
	case '(':
		closes = []string{")"}
	case '{':
		closes = []string{"}"}
	case '>':
		shape, start, closes = '(', 1, []string{"]"}
	default:
		return graph.declareFlow(id, "", 0, false), rest
	}
	if len(rest) >= 3 {
		switch rest[:3] {
		case "(((":
			shape, start, closes = 'c', 3, []string{")))"}
		}
	}
	if start == 1 && len(rest) >= 2 {
		switch rest[:2] {
		case "([":
			shape, start, closes = 'p', 2, []string{"])"}
		case "[(":
			shape, start, closes = 'd', 2, []string{")]"}
		case "((":
			shape, start, closes = 'c', 2, []string{"))"}
		case "[[":
			shape, start, closes = 's', 2, []string{"]]"}
		case "{{":
			shape, start, closes = '{', 2, []string{"}}"}
		case "[/", "[\\":
			shape, start, closes = '[', 2, []string{"/]", `\]`}
		}
	}
	quoted := false
	for index := start; index < len(rest); index++ {
		if rest[index] == '"' {
			quoted = !quoted
		}
		if quoted {
			continue
		}
		if rest[index] == '[' && rest[0] == '[' && start == 1 {
			graph.badLabel = true
			return -1, rest
		}
		for _, close := range closes {
			if strings.HasPrefix(rest[index:], close) {
				label, ok := labelValue(rest[start:index])
				if !ok || label == "" {
					return -1, rest
				}
				after := stripFlowClass(strings.TrimSpace(rest[index+len(close):]))
				return graph.declareFlow(id, labelBreaks.Replace(label), shape, true), after
			}
		}
	}
	graph.badLabel = true
	return -1, rest
}

func (graph *diagram) parseNodeList(rest string) ([]int, string, bool) {
	var list []int
	for {
		idx, after := graph.flowNode(rest)
		if idx < 0 {
			return nil, rest, false
		}
		list = append(list, idx)
		rest = after
		if !strings.HasPrefix(rest, "&") {
			break
		}
		rest = strings.TrimSpace(rest[1:])
	}
	return list, rest, true
}

func parseFlowArrow(rest string) (label, after string, dashed, thick, ok bool) {
	type arrowSpec struct {
		prefix        string
		dashed, thick bool
	}
	specs := [...]arrowSpec{
		{"---->", false, false},
		{"--->", false, false},
		{"-->", false, false},
		{"----", false, false},
		{"---", false, false},
		{"<-->", false, false},
		{"o--o", false, false},
		{"x--x", false, false},
		{"-..->", true, false},
		{"-.->", true, false},
		{"-.-", true, false},
		{"===>", false, true},
		{"==>", false, true},
		{"===", false, true},
	}
	for _, spec := range specs {
		if strings.HasPrefix(rest, spec.prefix) {
			tail := strings.TrimSpace(rest[len(spec.prefix):])
			if strings.HasPrefix(tail, "|") {
				value, next, found := strings.Cut(tail[1:], "|")
				parsed, valid := labelValue(value)
				if !found || !valid {
					return "", rest, false, false, false
				}
				return singleLineLabel(parsed), strings.TrimSpace(next), spec.dashed, spec.thick, true
			}
			return "", tail, spec.dashed, spec.thick, true
		}
	}
	// Inline edge label forms: -- text -->, -- text ---, -. text .->, -. text .-, == text ==>, == text ===
	type inlineSpec struct {
		open          string
		closes        []string
		dashed, thick bool
	}
	inlines := [...]inlineSpec{
		{"--", []string{"-->", "---"}, false, false},
		{"-.", []string{".->", ".-"}, true, false},
		{"==", []string{"==>", "==="}, false, true},
	}
	for _, spec := range inlines {
		if !strings.HasPrefix(rest, spec.open) || len(rest) <= len(spec.open) {
			continue
		}
		next := rest[len(spec.open)]
		if next == '-' || next == '.' || next == '>' || next == '=' {
			continue
		}
		bestIdx := -1
		bestClose := ""
		for _, close := range spec.closes {
			if idx := strings.Index(rest[len(spec.open):], close); idx >= 0 {
				abs := len(spec.open) + idx
				if bestIdx < 0 || abs < bestIdx {
					bestIdx, bestClose = abs, close
				}
			}
		}
		if bestIdx < 0 {
			return "", rest, false, false, false
		}
		parsed, valid := labelValue(rest[len(spec.open):bestIdx])
		if !valid {
			return "", rest, false, false, false
		}
		tail := strings.TrimSpace(rest[bestIdx+len(bestClose):])
		return singleLineLabel(parsed), tail, spec.dashed, spec.thick, true
	}
	return "", rest, false, false, false
}

func (graph *diagram) flowLine(line string) bool {
	trimmed := strings.TrimSpace(strings.TrimSuffix(line, ";"))
	if trimmed == "" {
		return true
	}
	word, tail := flowIdentifier(trimmed)
	if word != "" && (len(trimmed) == len(word) || unicode.IsSpace(rune(trimmed[len(word)])) || trimmed[len(word)] == '{' || trimmed[len(word)] == ':') {
		switch strings.ToLower(word) {
		case "end":
			if tail != "" || len(graph.openSubgraphs) == 0 {
				return false
			}
			graph.openSubgraphs = graph.openSubgraphs[:len(graph.openSubgraphs)-1]
			return true
		case "subgraph":
			return graph.openSubgraph(tail)
		case "direction", "style", "classdef", "class", "linkstyle", "click", "acctitle", "accdescr":
			return true
		}
	}
	return graph.flow(line)
}

func (graph *diagram) openSubgraph(tail string) bool {
	tail = strings.TrimSpace(strings.TrimSuffix(tail, ";"))
	if tail == "" || len(graph.subgraphs) >= 32 {
		return false
	}
	var id, title string
	if strings.HasPrefix(tail, `"`) {
		parsed, ok := labelValue(tail)
		if !ok || parsed == "" {
			return false
		}
		title = singleLineLabel(parsed)
		id = "__sg_" + strconv.Itoa(len(graph.subgraphs))
	} else {
		candidateID, rest := flowIdentifier(tail)
		if candidateID != "" && rest == "" {
			id, title = candidateID, candidateID
		} else if candidateID != "" && strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]") {
			parsed, ok := labelValue(rest[1 : len(rest)-1])
			if !ok || parsed == "" {
				return false
			}
			id, title = candidateID, singleLineLabel(parsed)
		} else {
			parsed, ok := labelValue(tail)
			if !ok || parsed == "" {
				return false
			}
			title = singleLineLabel(parsed)
			id = candidateID
			if id == "" {
				id = "__sg_" + strconv.Itoa(len(graph.subgraphs))
			}
		}
	}
	parent := -1
	if len(graph.openSubgraphs) > 0 {
		parent = graph.openSubgraphs[len(graph.openSubgraphs)-1]
	}
	idx := len(graph.subgraphs)
	graph.subgraphs = append(graph.subgraphs, flowSubgraph{id: id, title: title, parent: parent})
	graph.subgraphIDs[id] = idx
	if parent >= 0 {
		graph.subgraphs[parent].children = append(graph.subgraphs[parent].children, idx)
	}
	graph.openSubgraphs = append(graph.openSubgraphs, idx)
	return true
}

func (graph *diagram) flow(rest string) bool {
	for rest != "" {
		fromList, tail, ok := graph.parseNodeList(rest)
		if !ok {
			return false
		}
		rest = tail
		for {
			label, after, dashed, thick, matched := parseFlowArrow(rest)
			if !matched {
				break
			}
			toList, next, ok := graph.parseNodeList(after)
			if !ok {
				return false
			}
			if len(graph.edges)+len(fromList)*len(toList) > maxEdges {
				return false
			}
			for _, from := range fromList {
				for _, to := range toList {
					graph.edges = append(graph.edges, edge{from: from, to: to, label: label, dashed: dashed, thick: thick})
				}
			}
			fromList, rest = toList, next
		}
		if rest == "" {
			return true
		}
		if rest[0] != ';' {
			return false
		}
		rest = strings.TrimSpace(rest[1:])
	}
	return true
}

func (graph *diagram) resolveSubgraphEdges() {
	if len(graph.subgraphs) == 0 {
		return
	}
	firstMember := make([]int, len(graph.subgraphs))
	lastMember := make([]int, len(graph.subgraphs))
	for i := range firstMember {
		firstMember[i], lastMember[i] = -1, -1
	}
	for nodeIdx, item := range graph.nodes {
		for sg := item.subgraph; sg >= 0; sg = graph.subgraphs[sg].parent {
			if firstMember[sg] < 0 {
				firstMember[sg] = nodeIdx
			}
			lastMember[sg] = nodeIdx
		}
	}
	aliasToSG := make(map[int]int)
	for id, sgIdx := range graph.subgraphIDs {
		if nodeIdx, exists := graph.ids[id]; exists && !graph.nodes[nodeIdx].explicit && graph.nodes[nodeIdx].subgraph != sgIdx && firstMember[sgIdx] >= 0 {
			aliasToSG[nodeIdx] = sgIdx
		}
	}
	if len(aliasToSG) == 0 {
		return
	}
	// Member indices anchor the rank calculation. Keep the actual group
	// endpoints for routing after the frames have been laid out.
	for i := range graph.edges {
		if sg, ok := aliasToSG[graph.edges[i].from]; ok {
			graph.edges[i].fromGroup = &graph.subgraphs[sg]
			graph.edges[i].from = lastMember[sg]
		}
		if sg, ok := aliasToSG[graph.edges[i].to]; ok {
			graph.edges[i].toGroup = &graph.subgraphs[sg]
			graph.edges[i].to = firstMember[sg]
		}
	}
	// Remove placeholder nodes created solely by subgraph-ID edges by compacting slices.
	remap := make([]int, len(graph.nodes))
	kept := make([]node, 0, len(graph.nodes))
	for i, n := range graph.nodes {
		if _, placeholder := aliasToSG[i]; placeholder {
			remap[i] = -1
			continue
		}
		remap[i] = len(kept)
		kept = append(kept, n)
	}
	graph.nodes = kept
	for id, old := range graph.ids {
		if remap[old] < 0 {
			delete(graph.ids, id)
		} else {
			graph.ids[id] = remap[old]
		}
	}
	for i := range graph.edges {
		graph.edges[i].from = remap[graph.edges[i].from]
		graph.edges[i].to = remap[graph.edges[i].to]
	}
}
