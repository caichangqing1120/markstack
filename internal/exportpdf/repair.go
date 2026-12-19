package exportpdf

import (
	"strings"
	"unicode/utf8"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Repairs belongs to a single layout pass. Block IDs refer to the original
// proof's top-level blocks, never to positions supplied by a model.
type Repairs struct {
	Blocks    map[int]BlockRepair
	KeyLabels map[rune]bool
	// Explicit, one-export fallback for unsupported supplementary characters.
	CodepointLabels bool
	// Keep later paragraphs from splitting as preceding text moves.
	BalanceParagraphs bool
}

type DiagramOrientation uint8

const (
	DiagramAuto DiagramOrientation = iota
	DiagramPortrait
	DiagramLandscape
)

type BlockRepair struct {
	CompactDiagram bool
	LandscapeTable bool
	Orientation    DiagramOrientation
	CodeColumns    int
	BreakBefore    bool
	Balance        bool
}

// After moving a heading, fit its first figure into the space left by the
// actual wrapped title. Don't squeeze a figure into a sliver of a page.
func (p *pageRenderer) figureHeight(node *htmlnode.Node, maxHeight, gap float64) float64 {
	if p.headingFigure != node {
		return maxHeight
	}
	p.headingFigure = nil
	remaining := p.bottom() - p.pdf.GetY() - gap
	if remaining < p.height()/2 {
		return maxHeight
	}
	return min(maxHeight, remaining)
}

// Keyboard labels are explicit so missing letters, mathematical symbols and
// arbitrary unknown glyphs never become plausible but incorrect characters.
func KeyLabel(r rune) string {
	switch r {
	case '⌃':
		return "Ctrl"
	case '⌘':
		return "Cmd"
	case '⌥':
		return "Option"
	case '⇧':
		return "Shift"
	case '⌫':
		return "Backspace"
	case '⌦':
		return "Delete"
	case '⎋':
		return "Esc"
	case '⇥':
		return "Tab"
	case '↩', '⏎':
		return "Enter"
	}
	return ""
}

// Use the same eligibility check for the initial proof and the rendered PDF.
// Literal text in code, equations and links keeps its original spelling.
func applyKeyLabels(n *htmlnode.Node, labels map[rune]bool, proof *Proof, block int) {
	switch n.DataAtom {
	case atom.Pre, atom.Code, atom.Samp, atom.Math, atom.A:
		return
	}
	if n.Data == "markstack-vector" {
		return
	}
	if n.Type == htmlnode.TextNode {
		var b strings.Builder
		start := 0
		for pos, r := range n.Data {
			key := KeyLabel(r)
			if key == "" {
				continue
			}
			if labels[r] {
				b.WriteString(n.Data[start:pos])
				b.WriteString(key)
				start = pos + utf8.RuneLen(r)
			} else if proof != nil && proof.KeyLabelBlocks[r] == 0 {
				if proof.KeyLabelBlocks == nil {
					proof.KeyLabelBlocks = make(map[rune]int)
				}
				proof.KeyLabelBlocks[r] = block
			}
		}
		if start > 0 {
			b.WriteString(n.Data[start:])
			n.Data = b.String()
		}
		return
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		applyKeyLabels(child, labels, proof, block)
	}
}

// Keep at least two lines together on each side of a paragraph split. Use
// the same shaped lines for measurement and painting, including CJK breaks.
func (flow *inlineFlow) drawBalanced() {
	flow.measureOnly = false
	flow.firstLineDone = false
	p := flow.printer
	for i, line := range flow.lines {
		if i+1 < len(flow.lines) && (i == 0 || i+2 == len(flow.lines)) {
			up, down := flow.lineMetrics(line)
			nextUp, nextDown := flow.lineMetrics(flow.lines[i+1])
			need := up + down + nextUp + nextDown
			if i == 0 && len(flow.lines) == 3 {
				u, d := flow.lineMetrics(flow.lines[2])
				need += u + d
			}
			if need <= p.height() && p.pdf.GetY()+need > p.bottom() && p.pdf.GetY() > p.effectiveTop()+.1 {
				p.pdf.AddPage()
			}
		}
		flow.draw(line)
	}
}
