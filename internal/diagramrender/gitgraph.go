package diagramrender

import (
	"sort"
	"strconv"
	"strings"

	"markstack/internal/vectorrender"
)

type gitBranch struct {
	name  string
	head  int
	order int
}

type gitCommit struct {
	id, tag, style string
	branch         int
	parents        []int
}

func gitOptions(value string) (id, tag, style string, ok bool) {
	seen := make(map[string]bool)
	for value != "" {
		name, rest := identifier(value)
		if name == "" || seen[name] || !strings.HasPrefix(rest, ":") {
			return "", "", "", false
		}
		word, tail, valid := chartWord(rest[1:])
		if !valid || len(word) > 160 {
			return "", "", "", false
		}
		switch name {
		case "id":
			id = word
		case "tag":
			tag = word
		case "type":
			if word != "NORMAL" && word != "REVERSE" && word != "HIGHLIGHT" {
				return "", "", "", false
			}
			style = word
		default:
			return "", "", "", false
		}
		seen[name], value = true, tail
	}
	return id, tag, style, true
}

func layoutGitGraph(lines []diagramLine, measure vectorrender.Measure) (vectorrender.Scene, error) {
	direction := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(lines[0].text, "gitGraph")), ":"))
	if direction == "" {
		direction = "LR"
	}
	if direction != "LR" && direction != "TB" && direction != "BT" {
		return vectorrender.Scene{}, lines[0].problem("header")
	}
	branches := []gitBranch{{name: "main", head: -1}}
	byName := map[string]int{"main": 0}
	ids := make(map[string]bool)
	var commits []gitCommit
	current, nextID := 0, 0
	for _, stmt := range lines[1:] {
		raw := stmt.text
		line := strings.TrimSpace(strings.TrimSuffix(raw, ";"))
		command, rest, ok := chartWord(line)
		if !ok {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		switch command {
		case "branch":
			name, options, valid := chartWord(rest)
			if !valid || len(name) > 100 || len(branches) >= maxNodes {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			if _, exists := byName[name]; exists {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			order := len(branches)
			if options != "" {
				if !strings.HasPrefix(options, "order:") {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
				var err error
				order, err = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(options, "order:")))
				if err != nil || order < 0 {
					return vectorrender.Scene{}, stmt.problem("statement")
				}
			}
			branches = append(branches, gitBranch{name, branches[current].head, order})
			current = len(branches) - 1
			byName[name] = current
			continue
		case "checkout", "switch":
			name, tail, valid := chartWord(rest)
			target, exists := byName[name]
			if !valid || tail != "" || !exists {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			current = target
			continue
		case "commit", "merge":
		default:
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		commit := gitCommit{branch: current}
		if head := branches[current].head; head >= 0 {
			commit.parents = append(commit.parents, head)
		}
		if command == "merge" {
			name, tail, valid := chartWord(rest)
			branch, exists := byName[name]
			if !valid || !exists || branch == current || branches[branch].head < 0 || branches[current].head < 0 || branches[branch].head == branches[current].head {
				return vectorrender.Scene{}, stmt.problem("statement")
			}
			commit.parents = append(commit.parents, branches[branch].head)
			rest = tail
		}
		commit.id, commit.tag, commit.style, ok = gitOptions(rest)
		if !ok || len(commits) >= maxNodes {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		if commit.id == "" {
			for commit.id == "" || ids[commit.id] {
				commit.id = "c" + strconv.Itoa(nextID)
				nextID++
			}
		}
		if ids[commit.id] {
			return vectorrender.Scene{}, stmt.problem("statement")
		}
		ids[commit.id] = true
		commits = append(commits, commit)
		branches[current].head = len(commits) - 1
	}
	if len(commits) == 0 {
		return vectorrender.Scene{}, lines[len(lines)-1].problem("statement")
	}
	lanes := make([]int, len(branches))
	for i := range lanes {
		lanes[i] = i
	}
	sort.SliceStable(lanes, func(i, j int) bool { return branches[lanes[i]].order < branches[lanes[j]].order })
	rank := make([]int, len(branches))
	labelWidth, commitWidth := 0.0, 0.0
	for lane, branch := range lanes {
		rank[branch] = lane
		labelWidth = max(labelWidth, measure(branches[branch].name, 13))
	}
	for _, commit := range commits {
		commitWidth = max(commitWidth, max(measure(commit.id, 11), measure(commit.tag, 11)))
	}
	const margin = 24.0
	step, laneStep := max(76, commitWidth+24), 90.0
	startX, startY := margin+labelWidth+30+commitWidth/2, margin+20
	scene := vectorrender.Scene{Width: startX + float64(len(commits)-1)*step + commitWidth/2 + margin, Height: startY + float64(len(branches)-1)*laneStep + 68}
	vertical := direction != "LR"
	if vertical {
		laneStep = max(110, commitWidth+labelWidth+42)
		startX, startY, step = margin+12, margin+48, 78
		scene.Width = startX + float64(len(branches)-1)*laneStep + commitWidth + margin*2
		scene.Height = startY + float64(len(commits)-1)*step + margin*2
	}
	positions := make([]point, len(commits))
	for index, commit := range commits {
		p := point{X: startX + float64(index)*step, Y: startY + float64(rank[commit.branch])*laneStep}
		if vertical {
			timeIndex := index
			if direction == "BT" {
				timeIndex = len(commits) - 1 - index
			}
			p = point{X: startX + float64(rank[commit.branch])*laneStep, Y: startY + float64(timeIndex)*step}
		}
		positions[index] = p
	}
	for _, branch := range lanes {
		p := point{X: margin, Y: startY + float64(rank[branch])*laneStep + 4}
		if vertical {
			p = point{X: max(0, startX+float64(rank[branch])*laneStep-measure(branches[branch].name, 13)/2), Y: margin + 12}
		}
		scene.Ops = append(scene.Ops, chartLabelOp(branches[branch].name, p.X, p.Y, 13, measure))
		scene.Width = max(scene.Width, p.X+measure(branches[branch].name, 13)+margin)
	}
	for index, commit := range commits {
		p := positions[index]
		for _, parent := range commit.parents {
			from := positions[parent]
			path := []point{from, p}
			if from.X != p.X && from.Y != p.Y {
				if vertical {
					path = []point{from, {X: from.X, Y: (from.Y + p.Y) / 2}, {X: p.X, Y: (from.Y + p.Y) / 2}, p}
				} else {
					path = []point{from, {X: (from.X + p.X) / 2, Y: from.Y}, {X: (from.X + p.X) / 2, Y: p.Y}, p}
				}
			}
			scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Points: path, Size: 1.8})
		}
	}
	for index, commit := range commits {
		p := positions[index]
		radius := 6.0
		if commit.style == "HIGHLIGHT" {
			radius = 9
		}
		scene.Ops = append(scene.Ops, chartCircle(p.X, p.Y, radius, piePalette[rank[commit.branch]%len(piePalette)]))
		if len(commit.parents) == 2 {
			scene.Ops = append(scene.Ops, chartCircle(p.X, p.Y, 2, "#ffffff"))
		}
		if commit.style == "REVERSE" {
			scene.Ops = append(scene.Ops, vectorrender.Op{Kind: vectorrender.Line, Size: 1.5, Points: []point{{X: p.X - 4, Y: p.Y - 4}, {X: p.X + 4, Y: p.Y + 4}}})
		}
		labelX, labelY := p.X-measure(commit.id, 11)/2, p.Y+24
		if vertical {
			labelX, labelY = p.X+14, p.Y+4
		}
		scene.Ops = append(scene.Ops, chartLabelOp(commit.id, labelX, labelY, 11, measure))
		if commit.tag != "" {
			tagX, tagY := p.X-measure(commit.tag, 11)/2, p.Y+44
			if vertical {
				tagX, tagY = p.X+14, p.Y+22
			}
			scene.Ops = append(scene.Ops, chartLabelOp(commit.tag, tagX, tagY, 11, measure))
		}
	}
	scene.Baseline = scene.Height
	return scene, nil
}
