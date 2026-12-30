package main

import (
	"strings"

	"markstack/internal/editing"
	mdcommand "markstack/internal/markdownedit/command"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
)

type safeRenderedInlineLinkContext struct {
	owner                *text.Editor
	selection            text.Range
	blockStart, blockEnd int
	blockKind            markdownedit.Kind
	viewIndex            int
}

func (state *model) canSafeRenderedContextInline(menu renderedContextMenu, command formatCommand) bool {
	// Heading selection formatting still uses the conservative context path.
	// A mapped link at the caret is edited by its own range-aware controls.
	if command == cmdLink && state.rich.block.Kind == markdownedit.Heading {
		return false
	}
	current := state.session.Current()
	if !state.renderedContextMatches(menu) || menu.target != richInputID || current == nil || current.Kind != workspace.MarkdownKind ||
		current.ReadOnly() || !state.rich.block.Editable || state.rich.block.Task || !state.rich.active || state.rich.virtual || state.rich.virtualBlock.literal || state.rich.input != menu.owner ||
		state.rich.revealState.active == nil && state.rich.input.String() != state.rich.block.Visible || !state.pendingFormatCompositionFocus().IsZero() {
		return false
	}
	destination := ""
	if command == cmdLink {
		destination = "https://example.com"
	}
	sel, ok := state.rich.contextInlineSelection(menu.selection)
	if !ok {
		return false
	}
	r := mdcommand.ValidateInlineResult(contextInlineResult(current.Text(), sel, command, destination, current.Newline()))
	if command == cmdInlineCode && state.rich.block.Kind == markdownedit.Heading {
		return r.KeepsVisible(state.rich.block)
	}
	return r.Err == nil && len(r.Patches) > 0
}

func (state *model) performSafeRenderedContextInline(menu renderedContextMenu, command formatCommand) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true, Focus: richInputID}
	if !state.canSafeRenderedContextInline(menu, command) {
		return result
	}
	current := state.session.Current()
	block := state.rich.block
	context := state.formatContext()
	if context.block.Kind != block.Kind || context.block.Start != block.Start || context.block.End != block.End ||
		context.source != current.Text() || context.view.Index != state.rich.index {
		return result
	}
	if command == cmdLink {
		sel, _ := state.rich.contextInlineSelection(menu.selection)
		from, to := sel.Anchor, sel.Head
		selection := text.Range{Start: markdownedit.FormatCaretRange(context.source, from).Start, End: markdownedit.FormatCaretRange(context.source, to).Start}
		snapshot := safeRenderedInlineLinkContext{
			owner: menu.owner, selection: menu.selection, blockStart: block.Start, blockEnd: block.End,
			blockKind: block.Kind, viewIndex: state.rich.index,
		}
		state.closeRenderedContextMenu()
		state.openLinkEditor()
		state.sourceLink = sourceLinkSelection{document: current, source: context.source, selection: selection, context: &context, safeContext: &snapshot}
		result.Focus = linkInputID
		return result
	}
	sel, ok := state.rich.contextInlineSelection(menu.selection)
	if !ok {
		return result
	}
	state.closeRenderedContextMenu()
	state.commitRenderedInline(sel, contextInlineResult(context.source, sel, command, "", current.Newline()), false)
	if !state.focusRequest.IsZero() {
		result.Focus = state.focusRequest
	}
	return result
}

func (state *model) applySafeRenderedContextLink(link sourceLinkSelection, destination string) {
	current := state.session.Current()
	snapshot := link.safeContext
	if snapshot == nil || link.context == nil || current == nil || current != link.document || current.Text() != link.source ||
		current.Kind != workspace.MarkdownKind || current.ReadOnly() || state.mode != renderedMode || !state.rich.active ||
		state.rich.virtual || state.rich.virtualBlock.literal || state.rich.input != snapshot.owner ||
		state.rich.input.Selection() != snapshot.selection || state.rich.index != snapshot.viewIndex ||
		state.rich.block.Start != snapshot.blockStart || state.rich.block.End != snapshot.blockEnd ||
		state.rich.block.Kind != snapshot.blockKind || state.rich.block.Visible != link.context.block.Visible ||
		!state.pendingFormatCompositionFocus().IsZero() {
		state.message = state.local("链接目标已变化；原文未修改", "Link target changed; source is unchanged")
		state.dismissLinkEditor()
		return
	}
	sel, ok := state.rich.contextInlineSelection(snapshot.selection)
	if !ok {
		state.dismissLinkEditor()
		return
	}
	state.commitRenderedInline(sel, mdcommand.SetLink([]byte(link.source), sel, destination, current.Newline()), true)
	state.dismissLinkEditor()
}

func safeRenderedInlinePatch(source string, block markdownedit.Block, selection text.Range, cmd formatCommand, destination string) (markdownedit.SourcePatch, bool) {
	if cmd == cmdLink && block.Kind == markdownedit.Heading {
		return markdownedit.SourcePatch{}, false
	}
	sel, ok := inlineSourceSelection(source, block, selection)
	if !ok || sel.Anchor == sel.Head || !block.Editable || block.Task {
		return markdownedit.SourcePatch{}, false
	}
	newline := "\n"
	if strings.Contains(source, "\r\n") {
		newline = "\r\n"
	}
	var r mdcommand.Result
	if cmd == cmdLink {
		r = mdcommand.SetLink([]byte(source), sel, destination, newline)
	} else if kind, exists := renderedInlineKinds[cmd]; exists {
		r = mdcommand.ToggleInline([]byte(source), sel, kind, newline)
	} else {
		return markdownedit.SourcePatch{}, false
	}
	r = mdcommand.ValidateInlineResult(r)
	if r.Err != nil || len(r.Patches) != 1 || (cmd == cmdInlineCode && block.Kind == markdownedit.Heading && !r.KeepsVisible(block)) {
		return markdownedit.SourcePatch{}, false
	}
	return r.Patches[0], true
}

func (state *renderedEditor) contextInlineSelection(selection text.Range) (editing.Selection, bool) {
	rich := state
	if rich.revealState.active != nil && rich.input != nil && rich.input.Selection() == selection {
		sel := revealSelection(rich.revealState.active, rich.input)
		return sel, sel.Validate(rich.source) == nil
	}
	return inlineSourceSelection(rich.source, rich.block, selection)
}
func contextInlineResult(source string, sel editing.Selection, cmd formatCommand, destination, newline string) mdcommand.Result {
	if cmd == cmdLink {
		return mdcommand.SetLink([]byte(source), sel, destination, newline)
	}
	return mdcommand.ToggleInline([]byte(source), sel, renderedInlineKinds[cmd], newline)
}
