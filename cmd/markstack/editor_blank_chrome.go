package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Empty chrome has no editing command to apply. Leave actual buttons and the
// existing blank-canvas insertion behavior to their own pointer handlers.
func onEditorBlankChromePointer(state *model, event gfx.PointerEvent) gfx.EventResult {
	if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonPrimary || !event.Target.IsZero() ||
		state.mode != renderedMode || state.previewRect.Width <= 0 ||
		contains(state.previewRect, ui.Point{X: event.X, Y: event.Y}) ||
		(!state.table.active && !state.codeBlock.active && !state.selection.active) ||
		modalBlockingFileContext(state) || state.chrome.fileMenuOpen || state.chrome.appearanceOpen || state.chrome.statsOpen ||
		state.chrome.inPaperTOCPopover || state.table.moreOpen || state.find.open || !state.chrome.formatMenu.trigger.IsZero() ||
		state.chrome.headingMenuOpen || state.chrome.linkOpen || state.codeBlock.languageInput != nil || state.slash.documentID != 0 || state.renderedContext.open {
		return gfx.EventResult{}
	}
	if focus := state.pendingCompositionFocus(); !focus.IsZero() {
		return gfx.EventResult{Handled: true, Focus: focus}
	}
	if !state.flushCardDraft() {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.focusRequest}
	}
	state.deactivateRenderedView(state.session.Current())
	state.table, state.codeBlock = tableEditor{}, codeBlockEditor{}
	return gfx.EventResult{Handled: true, Repaint: true, Focus: renderedModeID}
}
