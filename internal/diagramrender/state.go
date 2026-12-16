package diagramrender

import (
	"fmt"
	"strings"

	"markstack/internal/vectorrender"
)

func layoutStateDiagram(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	graph := diagram{
		ids:         make(map[string]int),
		subgraphIDs: make(map[string]int),
		measure:     measure,
	}
	dir := "TD"
	inNote := false
	startCount := 0
	endCount := 0

	resolveStateID := func(raw string, isStart bool) (string, string, byte, bool) {
		token := strings.TrimSpace(raw)
		if token == "" {
			return "", "", 0, false
		}
		if token == "[*]" {
			if isStart {
				startCount++
				id := fmt.Sprintf("__state_start_%d", startCount)
				return id, "● 开始", '(', true
			}
			endCount++
			id := fmt.Sprintf("__state_end_%d", endCount)
			return id, "◉ 结束", '(', true
		}
		id, rest := flowIdentifier(token)
		if id == "" || rest != "" {
			return "", "", 0, false
		}
		return id, id, '(', true
	}

	ensureStateNode := func(id, label string, shape byte) int {
		if idx, exists := graph.ids[id]; exists {
			if label != "" && label != id && !graph.nodes[idx].explicit {
				graph.nodes[idx].label = label
				graph.nodes[idx].explicit = true
			}
			return idx
		}
		if len(graph.nodes) >= maxNodes {
			return -1
		}
		sg := -1
		if len(graph.openSubgraphs) > 0 {
			sg = graph.openSubgraphs[len(graph.openSubgraphs)-1]
		}
		idx := len(graph.nodes)
		graph.ids[id] = idx
		graph.nodes = append(graph.nodes, node{
			label:    label,
			shape:    shape,
			subgraph: sg,
			explicit: label != id,
		})
		return idx
	}

	for _, stmt := range lines {
		rawLine := stmt.text
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, ";"))
		if line == "" {
			continue
		}
		if inNote {
			if strings.EqualFold(line, "end note") {
				inNote = false
			}
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "note ") {
			if !strings.Contains(line, ":") {
				inNote = true
			}
			continue
		}
		if strings.HasPrefix(lower, "direction ") {
			d := strings.ToUpper(strings.TrimSpace(line[len("direction "):]))
			switch d {
			case "TD", "TB", "BT", "LR", "RL":
				if len(graph.openSubgraphs) == 0 {
					dir = d
				}
			default:
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			continue
		}
		if line == "}" {
			if len(graph.openSubgraphs) == 0 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			graph.openSubgraphs = graph.openSubgraphs[:len(graph.openSubgraphs)-1]
			continue
		}
		if strings.HasPrefix(lower, "state ") {
			rest := strings.TrimSpace(line[len("state "):])
			if strings.HasSuffix(rest, "{") {
				titlePart := strings.TrimSpace(strings.TrimSuffix(rest, "{"))
				id := titlePart
				title := titlePart
				if strings.HasPrefix(titlePart, `"`) {
					if endQ := strings.IndexByte(titlePart[1:], '"'); endQ >= 0 {
						title = titlePart[1 : endQ+1]
						after := strings.TrimSpace(titlePart[endQ+2:])
						if strings.HasPrefix(strings.ToLower(after), "as ") {
							id = strings.TrimSpace(after[3:])
						}
					}
				} else if idx := strings.Index(strings.ToLower(titlePart), " as "); idx > 0 {
					title = strings.Trim(strings.TrimSpace(titlePart[:idx]), `"`)
					id = strings.TrimSpace(titlePart[idx+4:])
				}
				if id == "" || len(graph.subgraphs) >= maxNodes {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
				parent := -1
				if len(graph.openSubgraphs) > 0 {
					parent = graph.openSubgraphs[len(graph.openSubgraphs)-1]
				}
				sgIdx := len(graph.subgraphs)
				graph.subgraphIDs[id] = sgIdx
				graph.subgraphs = append(graph.subgraphs, flowSubgraph{id: id, title: title, parent: parent})
				graph.openSubgraphs = append(graph.openSubgraphs, sgIdx)
				continue
			}
			// state "Description" as id
			if idx := strings.Index(strings.ToLower(rest), " as "); idx > 0 {
				desc := strings.Trim(strings.TrimSpace(rest[:idx]), `"`)
				id := strings.TrimSpace(rest[idx+4:])
				if id == "" || !vectorrender.ValidLabel(desc) || ensureStateNode(id, desc, '(') < 0 {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
				continue
			}
			if ensureStateNode(rest, rest, '(') < 0 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			continue
		}

		// Transition: A --> B [: label]
		if arrowIdx := strings.Index(line, "-->"); arrowIdx > 0 {
			leftRaw := strings.TrimSpace(line[:arrowIdx])
			rightFull := strings.TrimSpace(line[arrowIdx+3:])
			rightRaw := rightFull
			edgeLabel := ""
			if colon := strings.IndexByte(rightFull, ':'); colon >= 0 {
				rightRaw = strings.TrimSpace(rightFull[:colon])
				edgeLabel = strings.TrimSpace(rightFull[colon+1:])
				if !vectorrender.ValidLabel(edgeLabel) {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
			}
			fromID, fromLabel, fromShape, ok1 := resolveStateID(leftRaw, true)
			toID, toLabel, toShape, ok2 := resolveStateID(rightRaw, false)
			if !ok1 || !ok2 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			u := ensureStateNode(fromID, fromLabel, fromShape)
			v := ensureStateNode(toID, toLabel, toShape)
			if u < 0 || v < 0 || len(graph.edges) >= maxEdges {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			graph.edges = append(graph.edges, edge{from: u, to: v, label: edgeLabel})
			continue
		}

		// State description: StateId : Description
		if colon := strings.IndexByte(line, ':'); colon > 0 {
			id := strings.TrimSpace(line[:colon])
			desc := strings.TrimSpace(line[colon+1:])
			cleanID, rest := flowIdentifier(id)
			if cleanID == "" || rest != "" || !vectorrender.ValidLabel(desc) {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			if ensureStateNode(cleanID, desc, '(') < 0 {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			continue
		}

		return vectorrender.Scene{}, stmt.problem("statement")
	}
	if len(graph.openSubgraphs) != 0 || len(graph.nodes) == 0 {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}
	graph.resolveSubgraphEdges()
	return graph.flowLayout(dir), nil
}
