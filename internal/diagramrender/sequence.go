package diagramrender

import (
	"markstack/internal/vectorrender"
	"math"
	"strconv"
	"strings"
)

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

func (sequence *sequenceDiagram) drawLabel(ops []vectorrender.Op, label diagramLabel, x, y float64, halo ...bool) []vectorrender.Op {
	backed := len(halo) > 0 && halo[0]
	for index, line := range label.lines {
		if line != "" {
			ops = append(ops, sequence.text(line, point{X: x, Y: y + float64(index)*sequenceLineHeight}, backed))
		}
	}
	return ops
}

func (sequence *sequenceDiagram) columns(headers, labels []diagramLabel, compact bool) ([]float64, []float64) {
	widths, gaps := make([]float64, len(headers)), make([]float64, len(headers)-1)
	minWidth, pad, separation := 88.0, 26.0, 48.0
	if compact {
		minWidth, pad, separation = 42, 14, 14
	}
	for index, header := range headers {
		widths[index] = max(minWidth, header.width+pad)
		if index > 0 {
			gaps[index-1] = separation + (widths[index-1]+widths[index])/2
		}
	}
	type spanConstraint struct {
		from  int
		width float64
	}
	constraints := make([][]spanConstraint, len(headers))
	ensure := func(left, right int, minimum float64) {
		if left < 0 || right >= len(widths) || left == right {
			return
		}
		if compact {
			constraints[right] = append(constraints[right], spanConstraint{left, minimum})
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
		// The leftmost valid center satisfies all spans ending in this column.
		for _, c := range constraints[index+1] {
			x[index+1] = max(x[index+1], x[c.from]+c.width)
		}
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
	ops = sequence.drawLabel(ops, fragment.label, left+tagWidth+8+fragment.label.width/2, top+12, true)
	for _, branch := range fragment.branches {
		ops = append(ops, vectorrender.Op{Kind: vectorrender.Line, Size: 1.2, Dashed: true, Points: []point{{X: left, Y: branch.y}, {X: right, Y: branch.y}}})
		ops = sequence.drawLabel(ops, branch.label, left+8+branch.label.width/2, branch.y+14, true)
	}
	return ops
}

func (sequence *sequenceDiagram) sequenceLayout() vectorrender.Scene {
	layout := sequence.measureSequence(0)
	scene, _ := sequence.drawSequence(layout, layout.bands)
	return scene
}

func (sequence *sequenceDiagram) measureSequence(wrap float64) sequenceLayout {
	compact := wrap > 0
	headerLimit := 210.0
	if compact {
		headerLimit = max(28, wrap-20)
	}
	headers, labels := make([]diagramLabel, len(sequence.nodes)), make([]diagramLabel, len(sequence.events))
	headerHeight := 38.0
	for index, participant := range sequence.nodes {
		headers[index] = sequence.wrap(participant.label, headerLimit)
		headerHeight = max(headerHeight, float64(len(headers[index].lines))*sequenceLineHeight+18)
	}
	for index, event := range sequence.events {
		limit := 260.0
		if compact && (event.kind == sequenceMessage || event.kind == sequenceNote) {
			span := max(1, math.Abs(float64(event.from-event.to)))
			limit = min(limit, wrap*span)
		}
		firstLimit := limit
		if compact && event.number > 0 {
			firstLimit = max(labelSize, limit-sequence.measure(strconv.Itoa(event.number)+". ", labelSize))
		}
		label := sequence.wrapFirst(event.text, firstLimit, limit)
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
	widths, x := sequence.columns(headers, labels, compact)
	layout := sequenceLayout{headers: headers, widths: widths, centers: x, headerHeight: headerHeight, margin: 24}
	if compact {
		layout.margin = 10
		layout.compact = true
	}
	for i, event := range sequence.events {
		band := sequenceBand{event: event, label: labels[i]}
		band.height = band.measureHeight(compact)
		layout.bands = append(layout.bands, band)
	}
	return layout
}

func (sequence *sequenceDiagram) drawSequence(layout sequenceLayout, bands []sequenceBand) (vectorrender.Scene, float64) {
	const barWidth = 8.0
	margin, headerHeight, headers, widths, x := layout.margin, layout.headerHeight, layout.headers, layout.widths, layout.centers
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
	for _, band := range bands {
		event, label := band.event, band.label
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
		case sequenceActivation:
			if event.activation == '+' {
				starts[event.from] = append(starts[event.from], y)
			} else {
				endActivation(event.from, y)
			}
			include(from-6, from+18)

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

		case sequenceOpen:
			open = append(open, len(fragments))
			fragments = append(fragments, sequenceFragment{left: math.Inf(1), right: math.Inf(-1), top: y, keyword: event.keyword, label: label})

		case sequenceBranch:
			fragment := &fragments[open[len(open)-1]]
			fragment.branches = append(fragment.branches, sequenceDivider{y: y, label: label})

		case sequenceEnd:
			fragment := &fragments[open[len(open)-1]]
			open = open[:len(open)-1]
			if math.IsInf(fragment.left, 1) {
				fragment.include(x[0], x[len(x)-1])
			}
			fragment.left -= 10
			fragment.right += 10
			contentRight := fragment.right
			fragment.right = max(fragment.right, fragment.left+sequence.measure(fragment.keyword, labelSize)+36+fragment.label.width)
			for _, branch := range fragment.branches {
				fragment.right = max(fragment.right, fragment.left+branch.label.width+16)
			}
			// A long caption on the right can expand to the left over unused
			// columns. Keep the frame around every nested message and note.
			if layout.compact && fragment.right > right {
				shift := fragment.right - max(right, contentRight)
				fragment.left -= shift
				fragment.right -= shift
			}
			fragment.bottom = y
			include(fragment.left, fragment.right)
		}
		y += band.height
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
	// A resumed activation can span several nested fragment captions.
	scene.Ops = append(scene.Ops, activations.Ops...)
	for _, fragment := range fragments {
		scene.Ops = sequence.drawFragment(scene.Ops, fragment)
	}
	scene.Ops = append(scene.Ops, content.Ops...)
	offset := margin - left
	shiftSequence(&scene, offset)
	return scene, offset
}

func shiftSequence(scene *vectorrender.Scene, offset float64) {
	for index := range scene.Ops {
		op := &scene.Ops[index]
		op.At.X += offset
		for pointIndex := range op.Points {
			op.Points[pointIndex].X += offset
		}
	}
}
