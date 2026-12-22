package main

import (
	"markstack/internal/editorcore"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
)

// Only the source metadata is shared. Viva still owns span creation and the
// formula pointer map is rebuilt after each Parse, preserving card lifetimes.
func (state *model) parseMarkdownProjectionWithBlocks(source string) []markdownedit.Block {
	previous := state.preview.sourceSnapshot
	state.preview.sourceSnapshot = nil
	state.preview.typingBuffer = markdownedit.TypingBuffer{}
	_, hasMetadata := markdownsyntax.Metadata(source)
	if !hasMetadata && !markdownview.HasTechnicalSyntax(source) {
		state.preview.inlineSource, state.preview.sourceInlines = "", nil
		markdownview.ParseFresh(&state.parsed, source)
		state.preview.formulas, state.preview.displayMath = nil, nil
		markdownview.RestoreHeadingLeadingSpaces(&state.parsed, source)
		state.preview.centeredHeadings = markdownview.CenteredHeadings(&state.parsed, source)
		if (state.mode == splitMode || state.mode == renderedMode) && len(source) >= editorcore.LocalIncrementalThreshold {
			d := state.session.Current()
			if d != nil && !d.ReadOnly() && !d.Composing() && source == d.CommittedText() {
				if previous == nil || state.preview.documentID != d.ID || !bytesEqualString(previous.Source, source) {
					previous = markdownedit.ParseSnapshot([]byte(source))
				}
				state.preview.sourceSnapshot = previous
				if state.mode == splitMode {
					state.preview.splitRevision = d.Editor.TrackEdits()
				}
				return previous.Blocks
			}
		}
		return markdownedit.Parse([]byte(source))
	}
	projection := markdownedit.ParseProjection([]byte(source))
	state.preview.inlineSource, state.preview.sourceInlines = source, projection.Inlines
	state.preview.formulas, state.preview.displayMath = markdownview.Project(&state.parsed, source, projection.Technical)
	markdownview.RestoreHeadingLeadingSpaces(&state.parsed, source)
	state.preview.centeredHeadings = markdownview.CenteredHeadings(&state.parsed, source)
	return projection.Blocks
}

func (preview *previewView) parseInlines(source string) []markdownedit.InlineSpan {
	if source != "" && preview.inlineSource == source {
		return preview.sourceInlines
	}
	return markdownedit.ParseInlines([]byte(source))
}
