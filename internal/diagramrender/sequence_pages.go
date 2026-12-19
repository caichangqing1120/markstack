package diagramrender

import (
	"math"
	"slices"
	"strings"

	"markstack/internal/vectorrender"
)

const SequenceLabelSize = labelSize

// A band is the indivisible unit of a sequence: one message (including all
// wrapped lines and its arrow), note, activation, or fragment boundary.
type sequenceBand struct {
	event  sequenceEvent
	label  diagramLabel
	height float64
}

type sequenceLayout struct {
	compact              bool
	headers              []diagramLabel
	widths, centers      []float64
	headerHeight, margin float64
	bands                []sequenceBand
}

func (band sequenceBand) measureHeight(compact bool) float64 {
	h := float64(len(band.label.lines)) * sequenceLineHeight
	switch band.event.kind {
	case sequenceMessage:
		if band.event.from == band.event.to {
			h += 18
		}
		if compact {
			return h + 23
		}
		return h + 32
	case sequenceNote:
		return h + 24
	case sequenceOpen:
		return max(34, h+12)
	case sequenceBranch:
		return max(12, h+10)
	case sequenceActivation:
		return 8
	default:
		return 12
	}
}

func IsSequence(source string) bool {
	for line := range strings.SplitSeq(source, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "%%") {
			return line == "sequenceDiagram"
		}
	}
	return false
}

// SequencePages uses scene units at the smallest acceptable print scale. A
// nil result means that even one complete event or the participant row does
// not fit. The caller can then try a wider sheet or retain the original.
func SequencePages(source string, measure vectorrender.Measure, width, firstHeight, height float64) []vectorrender.Scene {
	if !(width > 0 && height > 0 && firstHeight > 0) {
		return nil
	}
	lines, err := diagramLines(source)
	if err != nil || lines[0].text != "sequenceDiagram" {
		return nil
	}
	if measure == nil {
		measure = vectorrender.Approximate
	}
	seq, err := parseSequence(lines, &diagram{ids: make(map[string]int), measure: measure})
	if err != nil || len(seq.events) == 0 {
		return nil
	}
	// Keep the least-wrapped version that fits, with the fewest sheets.
	var best []vectorrender.Scene
	for _, wrap := range []float64{220, 154, 108, 78, 60, 48} {
		layout := seq.measureSequence(wrap)
		if layout.centers[len(layout.centers)-1]+2*layout.margin+(layout.widths[0]+layout.widths[len(layout.widths)-1])/2 > width {
			continue
		}
		ends := layout.breaks(firstHeight, height)
		if len(ends) == 0 || best != nil && len(ends) >= len(best) {
			continue
		}
		pages := seq.renderParts(layout, ends, width)
		if pages != nil {
			best = pages
			if len(best) == 1 {
				break
			}
		}
	}
	return best
}

type sequenceFrame struct{ start, branch int }

type sequenceContext struct {
	frames []sequenceFrame
	active []int
}

// Reconstruct only the context crossing a page break, never replay a message.
func (c *sequenceContext) advance(i int, event sequenceEvent) {
	switch event.kind {
	case sequenceOpen:
		c.frames = append(c.frames, sequenceFrame{start: i, branch: -1})
	case sequenceBranch:
		c.frames[len(c.frames)-1].branch = i
	case sequenceEnd:
		c.frames = c.frames[:len(c.frames)-1]
	case sequenceMessage, sequenceActivation:
		if event.activation == '+' {
			who := event.from
			if event.kind == sequenceMessage {
				who = event.to
			}
			c.active[who]++
		} else if event.activation == '-' && c.active[event.from] > 0 {
			c.active[event.from]--
		}
	}
}

// Dynamic programming favors fewer sheets, then complete groups, then even
// use of space. A cut cannot leave an opening or a divider without its body.
func (layout sequenceLayout) breaks(firstHeight, height float64) []int {
	bands := layout.bands
	n := len(bands)
	cost := make([]float64, n+1)
	prev := make([]int, n+1)
	content := make([]float64, n+1)
	events := make([]int, n+1)
	resume := make([]float64, n+1)
	context := sequenceContext{active: make([]int, len(layout.headers))}
	fixed := layout.headerHeight + 2*layout.margin + 20
	for i, band := range bands {
		context.advance(i, band.event)
		end := i + 1
		content[end] = content[i] + band.height
		events[end] = events[i]
		if band.event.kind == sequenceMessage || band.event.kind == sequenceNote {
			events[end]++
		}
		cost[end] = math.Inf(1)
		if end < n && (band.event.kind == sequenceOpen || band.event.kind == sequenceBranch || bands[end].event.kind == sequenceEnd || band.event.kind == sequenceActivation && band.event.activation == '+') {
			continue
		}
		for depth, frame := range context.frames {
			resume[end] += bands[frame.start].height
			if frame.branch >= 0 && !(end < n && depth == len(context.frames)-1 && bands[end].event.kind == sequenceBranch) {
				resume[end] += bands[frame.branch].height
			}
		}
		// Each open frame must be closed graphically before the paper ends.
		closing := 12 * float64(len(context.frames))
		penalty := float64(len(context.frames)) * 3
		if end < n && bands[end].event.kind == sequenceBranch {
			penalty -= 2
		}
		for _, depth := range context.active {
			if depth > 0 {
				penalty += .5
			}
		}
		for start := end - 1; start >= 0; start-- {
			minimum := fixed + content[end] - content[start] + closing
			if minimum > max(height, firstHeight) {
				break
			}
			used := minimum + resume[start]
			limit := height
			if start == 0 {
				limit = firstHeight
			}
			if math.IsInf(cost[start], 1) || used > limit || events[start] == events[end] {
				continue
			}
			space := 1 - used/limit
			score := cost[start] + 100 + penalty + space*space*12
			if score < cost[end] {
				cost[end], prev[end] = score, start
			}
		}
	}
	if math.IsInf(cost[n], 1) {
		return nil
	}
	var ends []int
	for i := n; i > 0; i = prev[i] {
		ends = append(ends, i)
	}
	slices.Reverse(ends)
	return ends
}

func (sequence *sequenceDiagram) renderParts(layout sequenceLayout, ends []int, width float64) []vectorrender.Scene {
	var pages []vectorrender.Scene
	var offsets []float64
	context := sequenceContext{active: make([]int, len(layout.headers))}
	first := 0
	var left, right float64
	for _, end := range ends {
		var part []sequenceBand
		for index, count := range context.active {
			for range count {
				part = append(part, sequenceBand{event: sequenceEvent{kind: sequenceActivation, activation: '+', from: index}})
			}
		}
		for depth, frame := range context.frames {
			start := layout.bands[frame.start]
			start.event.keyword += " …"
			part = append(part, start)
			if frame.branch >= 0 && !(depth == len(context.frames)-1 && layout.bands[first].event.kind == sequenceBranch) {
				part = append(part, layout.bands[frame.branch])
			}
		}
		for i := first; i < end; i++ {
			part = append(part, layout.bands[i])
			context.advance(i, layout.bands[i].event)
		}
		for range context.frames {
			part = append(part, sequenceBand{event: sequenceEvent{kind: sequenceEnd}, height: 12})
		}
		scene, offset := sequence.drawSequence(layout, part)
		left, right = max(left, offset), max(right, scene.Width-offset)
		if left+right > width {
			return nil
		}
		offsets = append(offsets, offset)
		pages = append(pages, scene)
		first = end
	}
	// Keep a stable horizontal origin even when only one part has a side note.
	for i := range pages {
		shiftSequence(&pages[i], left-offsets[i])
		pages[i].Width = left + right
	}
	return pages
}
