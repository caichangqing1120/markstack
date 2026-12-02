package markdownedit

import (
	"bytes"
	"crypto/sha256"
	"strings"

	"github.com/yuin/goldmark/ast"
)

// Only literal text is admitted here. Inline styles and compound quote children
// retain their existing protection until their own editing surface is migrated.
func plainMultilineQuote(source []byte, node ast.Node, block Block) Block {
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		leaf, ok := child.(*ast.Text)
		if !ok || leaf.IsRaw() || leaf.HardLineBreak() || leaf.Segment.Padding != 0 || bytes.ContainsAny(leaf.Segment.Value(source), "\\&\r\n") {
			return block
		}
	}
	var visible strings.Builder
	var parts []inlinePart
	for i := 0; i < node.Lines().Len(); i++ {
		line := node.Lines().At(i)
		end := line.Stop
		for end > line.Start && (source[end-1] == '\r' || source[end-1] == '\n') {
			end--
		}
		if i > 0 {
			visible.WriteByte('\n')
		}
		start := visible.Len()
		visible.Write(source[line.Start:end])
		parts = append(parts, inlinePart{visibleStart: start, visibleEnd: visible.Len(), sourceStart: line.Start, sourceEnd: end, rawStart: line.Start, rawEnd: end, crossSafe: true})
	}
	block.Visible, block.Editable, block.styled, block.parts = visible.String(), true, true, parts
	return block
}

func replaceMultilineQuote(source []byte, block Block, value string) ([]byte, error) {
	if sha256.Sum256(source) != block.source {
		return nil, ErrStaleBlock
	}
	from, to, end := visibleDiff(block.Visible, value)
	if strings.ContainsAny(value[from:end], "\r\n") {
		return nil, ErrReadOnlyBlock
	}
	l := NewLocator(source)
	i := l.BlockAt(block.Start)
	a, b := l.VisibleToSource(i, from), l.VisibleToSourceUpstream(i, to)
	if a > b {
		return nil, ErrReadOnlyBlock
	}
	next := append(bytes.Clone(source[:a]), value[from:end]...)
	next = append(next, source[b:]...)
	for _, candidate := range Parse(next) {
		if candidate.Kind == Quote && candidate.Start == block.Start && candidate.Editable && candidate.Visible == value {
			return next, nil
		}
	}
	return nil, ErrReadOnlyBlock
}
