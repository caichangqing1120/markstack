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
	_, metadata := markdownsyntax.Metadata(source)
	technical, large := metadata || markdownview.HasTechnicalSyntax(source), len(source) >= editorcore.LocalIncrementalThreshold
	if state.session != nil && (state.mode == renderedMode || state.mode == splitMode && !technical && large) {
		if d := state.session.Current(); d != nil && !d.ReadOnly() && !d.Composing() && source == d.CommittedText() {
			var cmd *markdownedit.Snapshot
			if state.preview.documentID != d.ID {
				previous = nil
			}
			if state.mode == renderedMode && state.rich.documentID == d.ID {
				cmd = state.rich.commandSnapshot
			}
			state.preview.sourceSnapshot = markdownview.FrameSnapshot(source, previous, cmd, technical, large)
			if state.mode == splitMode {
				state.preview.splitRevision = d.Editor.TrackEdits()
			}
		}
	}
	p, formulas, display := markdownview.ProjectFrame(&state.parsed, source, state.preview.sourceSnapshot, technical)
	state.preview.formulas, state.preview.displayMath = formulas, display
	state.preview.inlineSource, state.preview.sourceInlines = "", nil
	if technical {
		state.preview.inlineSource, state.preview.sourceInlines = source, p.Inlines
	}
	state.preview.centeredHeadings = markdownview.CenteredHeadings(&state.parsed, source)
	return p.Blocks
}

func (preview *previewView) parseInlines(source string) []markdownedit.InlineSpan {
	if source != "" && preview.inlineSource == source {
		return preview.sourceInlines
	}
	return markdownedit.ParseInlines([]byte(source))
}
