package main

import (
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (c activeSurfaceController) unwrapRenderedInline(event vivaapp.TextEvent) (vivaapp.TextState, bool) {
	if event.Kind != vivaapp.TextCommandEvent || event.Command != vivaapp.TextDeleteBackward && event.Command != vivaapp.TextDeleteForward {
		return vivaapp.TextState{}, false
	}
	s := c.state
	current := s.session.Current()
	rich := &s.rich
	if s.mode != renderedMode || current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() ||
		!rich.active || rich.virtual || rich.input == nil || rich.block.IsCard() || !rich.block.Editable ||
		rich.documentID != current.ID || rich.source != current.Text() || rich.revealState.active != nil || rich.revealState.live != nil ||
		rich.richComposing() || rich.input.String() != rich.block.Visible {
		return vivaapp.TextState{}, false
	}
	selection := rich.input.Selection()
	if selection.Start != selection.End {
		return vivaapp.TextState{}, false
	}
	locator, blockIndex, inlines, ok := c.inlineContext()
	if !ok {
		return vivaapp.TextState{}, false
	}
	caretByte := byteOffsetOfRune(rich.block.Visible, selection.Start)
	var (
		result markdownedit.InlineUnwrapResult
		found  bool
	)
	closeOuter := false
	if event.Command == vivaapp.TextDeleteBackward {
		if rich.atInlineExit() {
			closeOuter = true
			result, found = markdownedit.PlanInlineUnwrap(rich.source, rich.block, inlines, locator, blockIndex, markdownedit.UnwrapCloseOuterBackspace, rich.caretState.inlineExit, caretByte)
		} else {
			result, found = markdownedit.PlanInlineUnwrap(rich.source, rich.block, inlines, locator, blockIndex, markdownedit.UnwrapOpenInnerLineStartBackspace, 0, caretByte)
		}
	} else {
		if rich.atInlineExit() {
			return vivaapp.TextState{}, false
		}
		result, found = markdownedit.PlanInlineUnwrap(rich.source, rich.block, inlines, locator, blockIndex, markdownedit.UnwrapCloseInnerDelete, 0, caretByte)
		if !found {
			result, found = markdownedit.PlanInlineUnwrap(rich.source, rich.block, inlines, locator, blockIndex, markdownedit.UnwrapOpenOuterDelete, 0, caretByte)
		}
	}
	if !found {
		return vivaapp.TextState{}, false
	}
	beforeSource := current.Text()
	nextBytes := make([]byte, 0, len(beforeSource))
	previous := 0
	for _, patch := range result.Patches {
		nextBytes = append(nextBytes, beforeSource[previous:patch.Start]...)
		previous = patch.End
	}
	nextBytes = append(nextBytes, beforeSource[previous:]...)
	nextSource := string(nextBytes)
	beforeCaret := locator.VisibleToSource(blockIndex, caretByte)
	beforeSel := editing.TextSelection(beforeCaret, beforeCaret)
	if beforeSel.Validate(beforeSource) != nil {
		beforeSel = editing.TextSelection(rich.block.Start, rich.block.Start)
	}
	nextLocator := markdownedit.NewLocator(nextBytes)
	afterCaret := beforeCaret
	if blockIndex >= 0 && blockIndex < len(nextLocator.Blocks) && nextLocator.Blocks[blockIndex].Visible == rich.block.Visible {
		afterCaret = nextLocator.VisibleToSource(blockIndex, caretByte)
	}
	afterSel := editing.TextSelection(afterCaret, afterCaret)
	if afterSel.Validate(nextSource) != nil {
		afterSel = editing.TextSelection(rich.block.Start, rich.block.Start)
	}
	target := s.captureViewTarget(current)
	target.Selection = beforeSel
	current.RememberViewTarget(target, true)
	current.RememberViewSelection(afterSel)
	patches := make([]session.Patch, len(result.Patches))
	for i, p := range result.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	if err := current.ApplyPatches(patches, runeSelection([]byte(beforeSource), beforeSel), runeSelection(nextBytes, afterSel)); err != nil {
		s.message = err.Error()
		s.invalidator.Invalidate()
		return vivaapp.TextStateOf(rich.input), true
	}
	current.RememberViewSelection(afterSel)
	rich.source = current.Text()
	blocks := markdownedit.Parse([]byte(rich.source))
	if rich.sourceIndex >= 0 && rich.sourceIndex < len(blocks) && blocks[rich.sourceIndex].Visible == rich.input.String() && blocks[rich.sourceIndex].Editable {
		rich.block = blocks[rich.sourceIndex]
	}
	rich.commandSnapshot = nil
	rich.markers = nil
	rich.markerCache = renderedMarkerCache{}
	rich.revealState.source = ""
	rich.caretState.inlineExit = 0
	rich.caretState.exitByEnd = false
	rich.caretState.upstream = false
	if closeOuter {
		// Preserve the closing outer-edge position across stacked layers so the
		// next Backspace peels the next nested delimiter instead of deleting text.
		if selection.Start == rich.input.RuneCount() {
			for _, in := range markdownedit.ParseInlines([]byte(rich.source)) {
				if in.Span.Start >= rich.block.Start && in.Span.End <= rich.block.End && in.MarkerClose.End == rich.block.End && in.MarkerClose.End > in.MarkerClose.Start {
					switch in.Kind {
					case "strong", "emphasis", "code", "strike", "highlight":
						rich.caretState.inlineExit = rich.block.End
						rich.caretState.exitCaret = selection.Start
					}
				}
			}
		}
	}
	rich.typed = true
	s.outlinePanel.source = ""
	s.preview.layoutKey = previewLayoutKey{}
	s.message = ""
	s.rememberCurrentView(false)
	s.invalidator.Invalidate()
	next := renderedInputState(rich.input)
	next.Redraw = true
	return next, true
}
