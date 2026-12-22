package main

import (
	"strings"

	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/workspace"
)

var renderedInlineKinds = map[formatCommand]command.InlineKind{
	cmdBold: command.Strong, cmdItalic: command.Emphasis, cmdUnderline: command.Underline,
	cmdStrike: command.Strike, cmdHighlight: command.Highlight, cmdInlineCode: command.Code,
	cmdInlineMath: command.Math, cmdSubscript: command.Subscript, cmdSuperscript: command.Superscript,
}

func inlineSourceSelection(source string, block markdownedit.Block, selection text.Range) (editing.Selection, bool) {
	if selection.Start < 0 || selection.End < 0 || max(selection.Start, selection.End) > len([]rune(block.Visible)) {
		return editing.Selection{}, false
	}
	locator, i := blockLocator(source, block)
	if locator == nil {
		return editing.Selection{}, false
	}
	a, b := byteOffsetOfRune(block.Visible, selection.Start), byteOffsetOfRune(block.Visible, selection.End)
	start, end := locator.VisibleToSource(i, min(a, b)), locator.VisibleToSourceUpstream(i, max(a, b))
	if a > b {
		start, end = end, start
	}
	sel := editing.TextSelection(start, end)
	return sel, sel.Validate(source) == nil
}

// blockLocator projects a single block fragment instead of reparsing the whole
// document. Full-document locators stay as a fallback for unusual fragments.
func blockLocator(source string, block markdownedit.Block) (*markdownedit.Locator, int) {
	if block.Start >= 0 && block.End > block.Start && block.End <= len(source) {
		fragment := source[block.Start:block.End]
		locator := markdownedit.NewLocator([]byte(fragment))
		if len(locator.Blocks) == 1 && locator.Blocks[0].Start == 0 && locator.Blocks[0].Visible == block.Visible {
			locator.Shift(block.Start)
			return locator, 0
		}
	}
	locator := markdownedit.NewLocator([]byte(source))
	i := locator.BlockAt(block.Start)
	if i < 0 || locator.Blocks[i].Start != block.Start {
		return nil, -1
	}
	return locator, i
}

func (state *model) renderedInlineSelection(wholeWhenCollapsed bool) (editing.Selection, bool) {
	current := state.session.Current()
	if current == nil || state.mode != renderedMode {
		return editing.Selection{}, false
	}
	if state.selection.active && state.selection.documentID == current.ID && state.selection.source == current.Text() && state.selection.tableText == nil && state.selection.sourceSelection.Card < 0 {
		return state.selection.sourceSelection, state.selection.sourceSelection.Validate(current.Text()) == nil
	}
	sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if ok && wholeWhenCollapsed && sel.Anchor == sel.Head && !state.rich.virtual {
		sel = editing.TextSelection(state.rich.block.Start, state.rich.block.End)
	}
	return sel, ok
}

func (state *model) commitRenderedInline(sel editing.Selection, r command.Result, link bool) {
	// Whole-block formatting is a command range, not a new user selection.
	// Keep a collapsed caret collapsed and preserve its visible-text position.
	if !state.selection.active && state.rich.active && state.rich.input != nil {
		if actual, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok && actual.Anchor == actual.Head {
			if r.Err == nil && len(r.Patches) > 0 {
				before := markdownedit.NewLocator([]byte(state.rich.source))
				i := before.BlockAt(state.rich.block.Start)
				offset := before.SourceToVisible(i, actual.Head)
				next := command.Apply([]byte(state.rich.source), r.Patches)
				after := markdownedit.NewLocator(next)
				for j, b := range after.Blocks {
					if b.Start <= r.Sel.Head && b.End >= r.Sel.Head && offset <= len(b.Visible) {
						at := after.VisibleToSource(j, offset)
						r.Sel = editing.TextSelection(at, at)
						break
					}
				}
			}
			sel = actual
		}
	}
	r = validateRenderedInlineResult(r)
	result := applyMarkdownCommandWithSelection(state, sel, r, true)
	state.focusRequest = result.Focus
	if r.Err == nil && len(r.Patches) > 0 && link && state.rich.active && state.rich.input != nil {
		state.rich.linkTail.continuePending = true
		state.rich.linkTail.continueCaret = max(state.rich.input.Selection().Start, state.rich.input.Selection().End)
		for _, in := range state.parseMarkdownInlines(state.rich.source) {
			if state.rich.block.Kind == markdownedit.Paragraph && in.Kind == "link" && in.Content.Start <= r.Sel.Head && in.Content.End >= r.Sel.Head {
				state.rich.linkTail.continueSourceEnd = in.Span.End
			}
		}
		state.rememberCurrentView(false)
	}
}

func (state *model) runRenderedInline(cmd formatCommand) bool {
	kind, supported := renderedInlineKinds[cmd]
	if state.mode != renderedMode || !supported && cmd != cmdLink && cmd != cmdClear {
		return false
	}
	sel, ok := state.renderedInlineSelection(true)
	if !ok {
		return false
	}
	if cmd == cmdLink {
		context := state.formatContext()
		state.openLinkEditor()
		state.sourceLink = sourceLinkSelection{document: context.document, source: context.source, selection: runeSelection([]byte(context.source), sel), context: &context}
		if value, err := vivaapp.ClipboardText(); err == nil {
			destination := strings.TrimSpace(value)
			lower := strings.ToLower(destination)
			if (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) && markdownedit.SafeLinkURL(destination) {
				state.chrome.linkInput.Editor = text.NewEditor(destination)
				state.applyLinkBlock()
			}
		}
		return true
	}
	if cmd == cmdClear {
		state.commitRenderedInline(sel, command.ClearInlineFormatting([]byte(state.session.Current().Text()), sel, state.session.Current().Newline()), false)
		return true
	}
	state.commitRenderedInline(sel, command.ToggleInline([]byte(state.session.Current().Text()), sel, kind, state.session.Current().Newline()), false)
	return true
}

func runSourceInlineCommand(state *model, cmd formatCommand) bool {
	current := state.session.Current()
	if current == nil || state.mode != editMode && state.mode != splitMode || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return false
	}
	kind, supported := renderedInlineKinds[cmd]
	if !supported && cmd != cmdClear {
		return false
	}
	native := directedCodeSelection(editoradapter.Native(current.Editor))
	if native.Start == native.End {
		return false
	}
	sel := editing.TextSelection(current.Editor.ByteOffset(native.Start), current.Editor.ByteOffset(native.End))
	var result command.Result
	if cmd == cmdClear {
		result = command.ClearInlineFormatting([]byte(current.Text()), sel, current.Newline())
	} else {
		result = command.ToggleInline([]byte(current.Text()), sel, kind, current.Newline())
	}
	commitInlineSelectionResult(state, sel, sourceID, result)
	return true
}

// The command layer can format valid source that the legacy visible-text
// surface cannot continue editing. Keep those editor surfaces protected until
// their source projection/history handoff is verified.
func validateRenderedInlineResult(r command.Result) command.Result {
	if r.Err != nil || r.Snapshot == nil {
		return r
	}
	for _, b := range r.Snapshot.Blocks {
		if r.Sel.Head >= b.Start && r.Sel.Head <= b.End && b.Kind != markdownedit.Paragraph && !b.Editable {
			r.Patches = nil
			r.Err = command.ErrInlineBoundary
			return r
		}
	}
	return r
}
