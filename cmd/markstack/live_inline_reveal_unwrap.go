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
	caretByte := byteOffsetOfRune(rich.block.Visible, selection.Start)
	boundary := markdownedit.UnwrapCloseInnerDelete
	atExit := rich.atInlineExit()
	if event.Command == vivaapp.TextDeleteBackward {
		boundary = markdownedit.UnwrapOpenInnerLineStartBackspace
		if atExit {
			boundary = markdownedit.UnwrapCloseOuterBackspace
		}
	} else if atExit {
		return vivaapp.TextState{}, false
	}
	if !rich.block.MayUnwrapInline(rich.source, caretByte, boundary) {
		return vivaapp.TextState{}, false
	}
	locator, blockIndex, inlines, ok := c.inlineContext()
	if !ok {
		return vivaapp.TextState{}, false
	}
	result, found := markdownedit.PlanInlineUnwrap(rich.source, rich.block, inlines, locator, blockIndex, boundary, rich.caretState.inlineExit, caretByte)
	if !found && boundary == markdownedit.UnwrapCloseInnerDelete {
		result, found = markdownedit.PlanInlineUnwrap(rich.source, rich.block, inlines, locator, blockIndex, markdownedit.UnwrapOpenOuterDelete, 0, caretByte)
	}
	if !found {
		return vivaapp.TextState{}, false
	}
	beforeSel := editing.TextSelection(result.BeforeCaret, result.BeforeCaret)
	afterSel := editing.TextSelection(result.AfterCaret, result.AfterCaret)
	if beforeSel.Validate(rich.source) != nil || afterSel.Validate(string(result.Next)) != nil {
		return vivaapp.TextState{}, false
	}
	target := s.captureViewTarget(current)
	target.Selection = beforeSel
	current.RememberViewTarget(target, true)
	current.RememberViewSelection(afterSel)
	patches := make([]session.Patch, len(result.Patches))
	for i, p := range result.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	if err := current.ApplyPatches(patches, runeSelection([]byte(rich.source), beforeSel), runeSelection(result.Next, afterSel)); err != nil {
		s.message = err.Error()
		s.invalidator.Invalidate()
		return vivaapp.TextStateOf(rich.input), true
	}
	current.RememberViewSelection(afterSel)
	rich.source = current.Text()
	rich.block = result.Block
	rich.commandSnapshot = nil
	rich.markers = nil
	rich.markerCache = renderedMarkerCache{}
	rich.revealState.source = ""
	rich.caretState.inlineExit = 0
	rich.caretState.exitByEnd = false
	rich.caretState.upstream = false
	if result.ClosingMarker {
		// A second Backspace peels the next layer without deleting text.
		rich.caretState.inlineExit = rich.block.End
		rich.caretState.exitCaret = selection.Start
	}
	rich.typed = true
	s.outlinePanel.Source = ""
	s.preview.layoutKey = previewLayoutKey{}
	s.message = ""
	s.rememberCurrentView(false)
	s.invalidator.Invalidate()
	next := renderedInputState(rich.input)
	next.Redraw = true
	return next, true
}
