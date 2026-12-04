package diagramrender

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"markstack/internal/vectorrender"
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
	from, to      int
	label         string
	dashed, thick bool
}

type flowSubgraph struct {
	id, title string
	parent    int
	children  []int
	box       vectorrender.Op
}

type diagram struct {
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
	if len(source) > 65536 || !utf8.ValidString(source) {
		return vectorrender.Scene{}, ErrUnsupported
	}
	var lines []string
	for line := range strings.SplitSeq(source, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "%%") {
			lines = append(lines, line)
		}
	}
	if len(lines) < 2 || len(lines) > maxLines+1 {
		return vectorrender.Scene{}, ErrUnsupported
	}
	if measure == nil {
		measure = vectorrender.Approximate
	}
	graph := diagram{
		ids:         make(map[string]int),
		subgraphIDs: make(map[string]int),
		measure:     measure,
	}
	if lines[0] == "sequenceDiagram" {
		sequence := sequenceDiagram{diagram: &graph}
		for _, line := range lines[1:] {
			if !sequence.parse(line) {
				return vectorrender.Scene{}, ErrUnsupported
			}
		}
		if len(sequence.open) != 0 || len(graph.nodes) == 0 {
			return vectorrender.Scene{}, ErrUnsupported
		}
		return sequence.sequenceLayout(), nil
	}
	firstLine := strings.TrimSpace(strings.TrimSuffix(lines[0], ";"))
	switch {
	case firstLine == "stateDiagram" || firstLine == "stateDiagram-v2":
		return layoutStateDiagram(lines[1:], measure)
	case firstLine == "classDiagram":
		return layoutClassDiagram(lines[1:], measure)
	case firstLine == "erDiagram":
		return layoutERDiagram(lines[1:], measure)
	case firstLine == "pie" || strings.HasPrefix(firstLine, "pie "):
		return layoutPieDiagram(lines, measure)
	}
	header := strings.Fields(firstLine)
	if len(header) != 2 || (header[0] != "flowchart" && header[0] != "graph") {
		return vectorrender.Scene{}, ErrUnsupported
	}
	dir := strings.ToUpper(header[1])
	switch dir {
	case "TD", "TB", "BT", "LR", "RL":
	default:
		return vectorrender.Scene{}, ErrUnsupported
	}
	for _, line := range lines[1:] {
		if !graph.flowLine(line) {
			return vectorrender.Scene{}, ErrUnsupported
		}
	}
	if len(graph.openSubgraphs) != 0 || len(graph.nodes) == 0 {
		return vectorrender.Scene{}, ErrUnsupported
	}
	graph.resolveSubgraphEdges()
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
		if nodeIdx, exists := graph.ids[id]; exists && !graph.nodes[nodeIdx].explicit && graph.nodes[nodeIdx].subgraph < 0 && firstMember[sgIdx] >= 0 {
			aliasToSG[nodeIdx] = sgIdx
		}
	}
	if len(aliasToSG) == 0 {
		return
	}
	for i := range graph.edges {
		if sg, ok := aliasToSG[graph.edges[i].from]; ok {
			graph.edges[i].from = lastMember[sg]
		}
		if sg, ok := aliasToSG[graph.edges[i].to]; ok {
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

func (sequence *sequenceDiagram) parse(line string) bool {
	word, tail := identifier(line)
	if line == word || len(word)+len(tail) < len(line) {
		switch word {
		case "autonumber":
			sequence.numbered = true
			return tail == ""
		case "title", "box":
			return true
		case "participant", "actor":
			return sequence.participant(word, tail)
		case "activate", "deactivate":
			id, rest := identifier(tail)
			index := sequence.declare(id, "", 0)
			if index < 0 || rest != "" {
				return false
			}
			activation := byte('+')
			if word == "deactivate" {
				activation = '-'
			}
			return sequence.add(sequenceEvent{kind: sequenceActivation, from: index, activation: activation})
		case "Note", "note":
			return sequence.note(tail)
		case "alt", "opt", "loop", "par", "critical", "break", "rect", "else", "and", "option", "end":
			return sequence.control(word, tail)
		}
	}
	actors, rawLabel, found := strings.Cut(line, ":")
	label, valid := labelValue(rawLabel)
	if !found || !valid {
		return false
	}
	from, rest := identifier(actors)
	var dashed bool
	switch {
	case strings.HasPrefix(rest, "-->>"):
		dashed, rest = true, rest[4:]
	case strings.HasPrefix(rest, "->>"):
		rest = rest[3:]
	case strings.HasPrefix(rest, "-->"):
		dashed, rest = true, rest[3:]
	case strings.HasPrefix(rest, "->"):
		rest = rest[2:]
	case strings.HasPrefix(rest, "--x"):
		dashed, rest = true, rest[3:]
	case strings.HasPrefix(rest, "-x"):
		rest = rest[2:]
	case strings.HasPrefix(rest, "--)"):
		dashed, rest = true, rest[3:]
	case strings.HasPrefix(rest, "-)"):
		rest = rest[2:]
	default:
		return false
	}
	var activation byte
	if len(rest) > 0 && (rest[0] == '+' || rest[0] == '-') {
		activation, rest = rest[0], rest[1:]
	}
	to, extra := identifier(strings.TrimSpace(rest))
	if extra != "" {
		return false
	}
	start, end := sequence.declare(from, "", 0), sequence.declare(to, "", 0)
	if start < 0 || end < 0 {
		return false
	}
	sequence.messages++
	event := sequenceEvent{kind: sequenceMessage, from: start, to: end, text: singleLineLabel(label), dashed: dashed, activation: activation}
	if sequence.numbered {
		event.number = sequence.messages
	}
	return sequence.add(event)
}

func (sequence *sequenceDiagram) add(event sequenceEvent) bool {
	if len(sequence.events) == maxEdges {
		return false
	}
	sequence.events = append(sequence.events, event)
	return true
}

func (sequence *sequenceDiagram) participant(word, tail string) bool {
	id, rest := identifier(tail)
	shape := byte('(')
	if word == "actor" {
		shape = 'a'
	}
	value := id
	if rest != "" {
		alias, label := identifier(rest)
		var valid bool
		value, valid = labelValue(label)
		if alias != "as" || !valid || value == "" {
			return false
		}
	}
	return sequence.declare(id, singleLineLabel(value), shape) >= 0
}

func (sequence *sequenceDiagram) note(tail string) bool {
	targets, raw, found := strings.Cut(tail, ":")
	value, valid := labelValue(raw)
	if !found || !valid || value == "" {
		return false
	}
	position, rest := identifier(targets)
	if position == "left" || position == "right" {
		of, after := identifier(rest)
		if of != "of" {
			return false
		}
		rest = after
	} else if position != "over" {
		return false
	}
	id, extra := identifier(rest)
	from := sequence.declare(id, "", 0)
	if from < 0 {
		return false
	}
	to := from
	if position == "over" && strings.HasPrefix(extra, ",") {
		id, extra = identifier(strings.TrimSpace(extra[1:]))
		to = sequence.declare(id, "", 0)
	}
	return extra == "" && to >= 0 && sequence.add(sequenceEvent{kind: sequenceNote, from: from, to: to, keyword: position, text: labelBreaks.Replace(value)})
}

func (sequence *sequenceDiagram) control(word, tail string) bool {
	value, valid := labelValue(tail)
	if !valid {
		return false
	}
	kind := sequenceOpen
	switch word {
	case "end":
		if tail != "" || len(sequence.open) == 0 {
			return false
		}
		sequence.open = sequence.open[:len(sequence.open)-1]
		kind = sequenceEnd
	case "else", "and", "option":
		if len(sequence.open) == 0 {
			return false
		}
		parent := sequence.open[len(sequence.open)-1]
		if word == "else" && parent != "alt" || word == "and" && parent != "par" || word == "option" && parent != "critical" {
			return false
		}
		kind = sequenceBranch
	default:
		sequence.open = append(sequence.open, word)
	}
	return sequence.add(sequenceEvent{kind: kind, keyword: word, text: singleLineLabel(value)})
}

func (graph *diagram) wrap(value string, limit float64) diagramLabel {
	var label diagramLabel
	if value == "" {
		return label
	}
	for line := range strings.SplitSeq(value, "\n") {
		for graph.measure(line, labelSize) > limit {
			cut, space := 0, 0
			for index, character := range line {
				if index != 0 && graph.measure(line[:index], labelSize) > limit {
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
		}
		label.lines = append(label.lines, line)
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
	const margin, separation, crossSubgraphSep = 24.0, 28.0, 48.0
	baseMainGap := 64.0
	for _, e := range graph.edges {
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
			item.wrapped = graph.wrap(item.label, 200)
			textH := float64(max(1, len(item.wrapped.lines))) * 20
			width, height := max(78, item.wrapped.width+26), max(42, textH+16)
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
			titleW := graph.measure(graph.subgraphs[sgIdx].title, subgraphTitle) + 28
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
		a, b := center(from), center(to)
		var points []point
		var at point
		if ranks[e.to] != ranks[e.from]+1 {
			backLane += 17
			lane := edgeOuter + backLane
			if horizontal {
				if direction == "RL" {
					a.Y += from.Height / 2
					b.Y += to.Height / 2
				} else {
					a.Y += from.Height / 2
					b.Y += to.Height / 2
				}
				if e.from == e.to {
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
				if e.from == e.to {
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
			Size:      subgraphTitle,
			Width:     graph.measure(sg.title, subgraphTitle),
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

func (sequence *sequenceDiagram) drawLabel(ops []vectorrender.Op, label diagramLabel, x, y float64, halo ...bool) []vectorrender.Op {
	backed := len(halo) > 0 && halo[0]
	for index, line := range label.lines {
		if line != "" {
			ops = append(ops, sequence.text(line, point{X: x, Y: y + float64(index)*sequenceLineHeight}, backed))
		}
	}
	return ops
}

func (sequence *sequenceDiagram) columns(headers, labels []diagramLabel) ([]float64, []float64) {
	widths, gaps := make([]float64, len(headers)), make([]float64, len(headers)-1)
	for index, header := range headers {
		widths[index] = max(88, header.width+26)
		if index > 0 {
			gaps[index-1] = 48 + (widths[index-1]+widths[index])/2
		}
	}
	ensure := func(left, right int, minimum float64) {
		if left < 0 || right >= len(widths) || left == right {
			return
		}
		var span float64
		for _, gap := range gaps[left:right] {
			span += gap
		}
		if span < minimum {
			extra := (minimum - span) / float64(right-left)
			for index := left; index < right; index++ {
				gaps[index] += extra
			}
		}
	}
	for index, event := range sequence.events {
		width := labels[index].width
		left, right := min(event.from, event.to), max(event.from, event.to)
		switch event.kind {
		case sequenceMessage:
			if left == right {
				ensure(left, right+1, max(32, width+12)+20)
			} else {
				ensure(left, right, width+20)
			}
		case sequenceNote:
			switch event.keyword {
			case "left":
				ensure(left-1, left, width+46)
			case "right":
				ensure(right, right+1, width+46)
			case "over":
				if left != right {
					ensure(left, right, width+28)
				} else {
					ensure(left-1, left, width/2+28)
					ensure(right, right+1, width/2+28)
				}
			}
		}
	}
	x := make([]float64, len(widths))
	for index, gap := range gaps {
		x[index+1] = x[index] + gap
	}
	return widths, x
}

type sequenceFragment struct {
	left, right, top, bottom float64
	keyword                  string
	label                    diagramLabel
	branches                 []sequenceDivider
}

type sequenceDivider struct {
	y     float64
	label diagramLabel
}

func (fragment *sequenceFragment) include(left, right float64) {
	fragment.left, fragment.right = min(fragment.left, left), max(fragment.right, right)
}

func (sequence *sequenceDiagram) drawFragment(ops []vectorrender.Op, fragment sequenceFragment) []vectorrender.Op {
	left, right, top, bottom := fragment.left, fragment.right, fragment.top, fragment.bottom
	ops = append(ops, vectorrender.Op{Kind: vectorrender.Line, Size: 1.3, Points: []point{
		{X: left, Y: top}, {X: right, Y: top}, {X: right, Y: bottom}, {X: left, Y: bottom}, {X: left, Y: top},
	}})
	tagWidth := sequence.measure(fragment.keyword, labelSize) + 18
	ops = append(ops, vectorrender.Op{Kind: vectorrender.Rect, At: point{X: left, Y: top}, Width: tagWidth, Height: 24, Radius: 3, Size: 1.3},
		sequence.text(fragment.keyword, point{X: left + tagWidth/2, Y: top + 12}, false))
	ops = sequence.drawLabel(ops, fragment.label, left+tagWidth+8+fragment.label.width/2, top+12)
	for _, branch := range fragment.branches {
		ops = append(ops, vectorrender.Op{Kind: vectorrender.Line, Size: 1.2, Dashed: true, Points: []point{{X: left, Y: branch.y}, {X: right, Y: branch.y}}})
		ops = sequence.drawLabel(ops, branch.label, left+8+branch.label.width/2, branch.y+14)
	}
	return ops
}

func (sequence *sequenceDiagram) sequenceLayout() vectorrender.Scene {
	const margin, barWidth = 24.0, 8.0
	headers, labels := make([]diagramLabel, len(sequence.nodes)), make([]diagramLabel, len(sequence.events))
	headerHeight := 38.0
	for index, participant := range sequence.nodes {
		headers[index] = sequence.wrap(participant.label, 210)
		headerHeight = max(headerHeight, float64(len(headers[index].lines))*sequenceLineHeight+18)
	}
	for index, event := range sequence.events {
		label := sequence.wrap(event.text, 260)
		if event.number > 0 {
			prefix := strconv.Itoa(event.number) + ". "
			if len(label.lines) == 0 {
				label.lines = []string{prefix}
			} else {
				label.lines[0] = prefix + label.lines[0]
			}
			label.width = max(label.width, sequence.measure(label.lines[0], labelSize))
		}
		labels[index] = label
	}
	widths, x := sequence.columns(headers, labels)
	left, right := -widths[0]/2, x[len(x)-1]+widths[len(x)-1]/2
	var content, activations vectorrender.Scene
	var fragments []sequenceFragment
	var open []int
	include := func(low, high float64) {
		left, right = min(left, low), max(right, high)
		if len(open) > 0 {
			fragments[open[len(open)-1]].include(low, high)
		}
	}
	starts := make([][]float64, len(x))
	endActivation := func(index int, y float64) {
		depth := len(starts[index]) - 1
		if depth < 0 {
			return
		}
		start := starts[index][depth]
		starts[index] = starts[index][:depth]
		activations.Ops = append(activations.Ops, vectorrender.Op{Kind: vectorrender.Rect,
			At: point{X: x[index] - barWidth/2 + float64(min(depth, 4))*3, Y: start}, Width: barWidth, Height: max(1, y-start), Size: 1.2})
	}
	y := margin + headerHeight + 16
	for index, event := range sequence.events {
		label := labels[index]
		labelHeight := float64(len(label.lines)) * sequenceLineHeight
		from, to := x[event.from], x[event.to]
		switch event.kind {
		case sequenceMessage:
			arrowY := y + labelHeight + 8
			if event.activation == '+' {
				starts[event.to] = append(starts[event.to], arrowY)
			}
			if event.from == event.to {
				to = from + max(32, label.width+12)
				arrow(&content, event.dashed, 1.45, point{X: from, Y: arrowY}, point{X: to, Y: arrowY}, point{X: to, Y: arrowY + 18}, point{X: from, Y: arrowY + 18})
			} else {
				arrow(&content, event.dashed, 1.45, point{X: from, Y: arrowY}, point{X: to, Y: arrowY})
			}
			if event.activation == '-' {
				end := arrowY
				if event.from == event.to {
					end += 18
				}
				endActivation(event.from, end)
			}
			include(min(from, to)-8, max(from, to)+8)
			content.Ops = sequence.drawLabel(content.Ops, label, (from+to)/2, y+10, true)
			y = arrowY + 24
			if event.from == event.to {
				y += 18
			}
		case sequenceActivation:
			if event.activation == '+' {
				starts[event.from] = append(starts[event.from], y)
			} else {
				endActivation(event.from, y)
			}
			include(from-6, from+18)
			y += 8
		case sequenceNote:
			width := max(40, label.width+20)
			middle := (from + to) / 2
			if event.keyword == "left" {
				middle = from - 12 - width/2
			} else if event.keyword == "right" {
				middle = from + 12 + width/2
			}
			height := labelHeight + 12
			content.Ops = append(content.Ops, vectorrender.Op{Kind: vectorrender.Rect, At: point{X: middle - width/2, Y: y}, Width: width, Height: height, Radius: 6, Size: 1.2})
			content.Ops = sequence.drawLabel(content.Ops, label, middle, y+16)
			include(middle-width/2, middle+width/2)
			y += height + 12
		case sequenceOpen:
			open = append(open, len(fragments))
			fragments = append(fragments, sequenceFragment{left: math.Inf(1), right: math.Inf(-1), top: y, keyword: event.keyword, label: label})
			y += max(34, labelHeight+12)
		case sequenceBranch:
			fragment := &fragments[open[len(open)-1]]
			fragment.branches = append(fragment.branches, sequenceDivider{y: y, label: label})
			y += max(12, labelHeight+10)
		case sequenceEnd:
			fragment := &fragments[open[len(open)-1]]
			open = open[:len(open)-1]
			if math.IsInf(fragment.left, 1) {
				fragment.include(x[0], x[len(x)-1])
			}
			fragment.left -= 10
			fragment.right += 10
			fragment.right = max(fragment.right, fragment.left+sequence.measure(fragment.keyword, labelSize)+36+fragment.label.width)
			for _, branch := range fragment.branches {
				fragment.right = max(fragment.right, fragment.left+branch.label.width+16)
			}
			fragment.bottom = y
			include(fragment.left, fragment.right)
			y += 12
		}
	}
	bottom := y + 4
	for index := range starts {
		for len(starts[index]) > 0 {
			endActivation(index, bottom)
		}
	}
	scene := vectorrender.Scene{Width: right - left + 2*margin, Height: bottom + margin}
	for index, participant := range sequence.nodes {
		middle := x[index]
		radius := 8.0
		if participant.shape == 'a' {
			radius = headerHeight / 2
		}
		scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Size: 1.2, Dashed: true, Points: []point{{X: middle, Y: margin + headerHeight}, {X: middle, Y: bottom}}},
			vectorrender.Op{Kind: vectorrender.Rect, At: point{X: middle - widths[index]/2, Y: margin}, Width: widths[index], Height: headerHeight, Radius: radius, Size: 1.4})
		headerY := margin + (headerHeight-float64(len(headers[index].lines)-1)*sequenceLineHeight)/2
		scene.Ops = sequence.drawLabel(scene.Ops, headers[index], middle, headerY)
	}
	for _, fragment := range fragments {
		scene.Ops = sequence.drawFragment(scene.Ops, fragment)
	}
	scene.Ops = append(scene.Ops, activations.Ops...)
	scene.Ops = append(scene.Ops, content.Ops...)
	for index := range scene.Ops {
		op := &scene.Ops[index]
		op.At.X += margin - left
		for pointIndex := range op.Points {
			op.Points[pointIndex].X += margin - left
		}
	}
	return scene
}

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
