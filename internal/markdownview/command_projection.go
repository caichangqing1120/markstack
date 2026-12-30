package markdownview

import (
	"bytes"
	"github.com/vivaui/viva/markdown"
	"markstack/internal/markdownedit"
)

// PreviewProjection reuses only the canonical, byte-identical source ranges.
// Pointer-keyed formula maps must be built from the new document's own spans.
func PreviewProjection(source string, snapshot *markdownedit.Snapshot) markdownedit.Projection {
	if snapshot != nil && snapshot.Preview != nil && bytes.Equal(snapshot.Source, []byte(source)) {
		return *snapshot.Preview
	}
	return markdownedit.ParseProjection([]byte(source))
}

func ParseEditable(document *markdown.Document, source string, snapshot *markdownedit.Snapshot) (map[*markdown.Span][]InlineFormula, map[int]bool) {
	if snapshot == nil || snapshot.Preview == nil || !bytes.Equal(snapshot.Source, []byte(source)) {
		return Parse(document, source, true)
	}
	formulas, display := Project(document, source, snapshot.Preview.Technical)
	RestoreHeadingLeadingSpaces(document, source)
	return formulas, display
}

// ProjectFrame uses one source revision for block mapping, inline ranges and
// formula positions. Only the span pointers depend on this Viva document.
func ProjectFrame(doc *markdown.Document, source string, snap *markdownedit.Snapshot, technical bool) (markdownedit.Projection, map[*markdown.Span][]InlineFormula, map[int]bool) {
	defer RestoreHeadingLeadingSpaces(doc, source)
	if technical {
		p := PreviewProjection(source, snap)
		formulas, display := Project(doc, source, p.Technical)
		return p, formulas, display
	}
	ParseFresh(doc, source)
	if snap != nil && bytes.Equal(snap.Source, []byte(source)) {
		return markdownedit.Projection{Blocks: snap.Blocks}, nil, nil
	}
	return markdownedit.Projection{Blocks: markdownedit.Parse([]byte(source))}, nil, nil
}

// FrameSnapshot chooses a complete, source-identical revision. A text-only
// local snapshot may lack the technical data needed for the next full paint.
func FrameSnapshot(src string, previous, command *markdownedit.Snapshot, technical, large bool) *markdownedit.Snapshot {
	if command != nil && bytes.Equal(command.Source, []byte(src)) {
		previous = command
	}
	if previous != nil && bytes.Equal(previous.Source, []byte(src)) && (!technical || previous.Preview != nil) {
		return previous
	}
	if technical {
		return markdownedit.ParseProjectedSnapshot([]byte(src))
	}
	if large {
		return markdownedit.ParseSnapshot([]byte(src))
	}
	return nil
}
