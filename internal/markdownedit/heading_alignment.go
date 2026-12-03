package markdownedit

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"markstack/internal/markdownsyntax"
)

// parseHeadingSource preserves original coordinates while hiding only proven
// heading alignment metadata. All editor/inline/projection parsers share this
// path; a capture parser must recreate its context for each invocation.
func parseHeadingSource(source []byte, parse func(text.Reader) ast.Node) ast.Node {
	reader, _, _ := projectionReader(source)
	root := parse(reader)
	if !bytes.Contains(source, []byte(markdownsyntax.CenterHeadingMarker)) {
		return root
	}
	var masked []byte
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if _, ok := node.(*ast.Heading); !ok || node.Lines().Len() != 1 {
			return ast.WalkContinue, nil
		}
		line := node.Lines().At(0)
		a, b, ok := markdownsyntax.CenterHeadingMarkerRange(source, line.Start, line.Stop)
		if ok {
			if masked == nil {
				masked = bytes.Clone(source)
			}
			for i := a; i < b; i++ {
				masked[i] = ' '
			}
		}
		return ast.WalkContinue, nil
	})
	if masked != nil {
		reader, _, _ = projectionReader(masked)
		root = parse(reader)
	}
	return root
}
