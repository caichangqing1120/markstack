package main

import (
	"strings"
	"unicode/utf8"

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
	current := state.session.Current()
	if !state.renderedContextMatches(menu) || menu.target != richInputID || current == nil || current.Kind != workspace.MarkdownKind ||
		current.ReadOnly() || !state.rich.active || state.rich.virtual || state.rich.virtualLiteral || state.rich.input != menu.owner ||
		state.rich.input.String() != state.rich.block.Visible || !state.pendingFormatCompositionFocus().IsZero() {
		return false
	}
	destination := ""
	if command == cmdLink {
		destination = "https://example.com"
	}
	_, ok := safeRenderedInlinePatch(current.Text(), state.rich.block, menu.selection, command, destination)
	return ok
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
		context.source != current.Text() || context.view.index != state.rich.index {
		return result
	}
	if command == cmdLink {
		from := block.Start + byteOffsetOfRune(block.Visible, menu.selection.Start)
		to := block.Start + byteOffsetOfRune(block.Visible, menu.selection.End)
		selection := text.Range{Start: formatCaretRange(context.source, from).Start, End: formatCaretRange(context.source, to).Start}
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
	patch, ok := safeRenderedInlinePatch(context.source, block, menu.selection, command, "")
	if !ok {
		return result
	}
	state.closeRenderedContextMenu()
	state.commitFormat(context, patch.Start, patch.End, patch.Text, patch.Start+len(patch.Text), context.start, block.Kind, -1)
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
		state.rich.virtual || state.rich.virtualLiteral || state.rich.input != snapshot.owner ||
		state.rich.input.Selection() != snapshot.selection || state.rich.index != snapshot.viewIndex ||
		state.rich.block.Start != snapshot.blockStart || state.rich.block.End != snapshot.blockEnd ||
		state.rich.block.Kind != snapshot.blockKind || state.rich.block.Visible != link.context.block.Visible ||
		!state.pendingFormatCompositionFocus().IsZero() {
		state.message = state.local("链接目标已变化；原文未修改", "Link target changed; source is unchanged")
		state.dismissLinkEditor()
		return
	}
	patch, ok := safeRenderedInlinePatch(link.source, link.context.block, snapshot.selection, cmdLink, destination)
	if !ok || link.selection.Start != formatCaretRange(link.source, patch.Start).Start ||
		link.selection.End != formatCaretRange(link.source, patch.End).Start {
		state.message = state.local("无法安全创建链接；请在源码模式修改", "Cannot safely create this link; edit it in source mode")
		state.dismissLinkEditor()
		return
	}
	context := *link.context
	context.continueLink = true
	state.commitFormat(context, patch.Start, patch.End, patch.Text, patch.Start+len(patch.Text), context.start, snapshot.blockKind, -1)
	if current.Text() != link.source[:patch.Start]+patch.Text+link.source[patch.End:] {
		state.message = state.local("链接未应用；原文未修改", "Link was not applied; source is unchanged")
	}
	state.dismissLinkEditor()
}

func safeRenderedInlinePatch(source string, block markdownedit.Block, selection text.Range, command formatCommand, destination string) (markdownedit.SourcePatch, bool) {
	if block.Kind != markdownedit.Heading && block.Kind != markdownedit.Quote && block.Kind != markdownedit.ListItem ||
		!block.Editable || block.Task || block.Visible == "" || block.Start < 0 || block.End > len(source) || block.Start >= block.End ||
		source[block.Start:block.End] != block.Visible || strings.ContainsAny(block.Visible, "\r\n") ||
		selection.Start < 0 || selection.Start >= selection.End || selection.End > utf8.RuneCountInString(block.Visible) {
		return markdownedit.SourcePatch{}, false
	}
	from := byteOffsetOfRune(block.Visible, selection.Start)
	to := byteOffsetOfRune(block.Visible, selection.End)
	selected := block.Visible[from:to]
	if selected == "" || strings.TrimSpace(selected) != selected {
		return markdownedit.SourcePatch{}, false
	}
	replacement := ""
	switch command {
	case cmdBold:
		replacement = "**" + selected + "**"
	case cmdItalic:
		replacement = "*" + selected + "*"
	case cmdInlineCode:
		if strings.ContainsRune(selected, '`') {
			return markdownedit.SourcePatch{}, false
		}
		replacement = "`" + selected + "`"
	case cmdLink:
		if !markdownedit.SafeLinkURL(destination) {
			return markdownedit.SourcePatch{}, false
		}
		escaped := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(selected)
		replacement = "[" + escaped + "](" + destination + ")"
	default:
		return markdownedit.SourcePatch{}, false
	}
	patch := markdownedit.SourcePatch{Start: block.Start + from, End: block.Start + to, Text: replacement}
	next := source[:patch.Start] + patch.Text + source[patch.End:]
	if !safeRenderedInlineStructure(source, next, block, patch) {
		return markdownedit.SourcePatch{}, false
	}
	return patch, true
}

func safeRenderedInlineStructure(before, after string, block markdownedit.Block, patch markdownedit.SourcePatch) bool {
	original := markdownedit.Parse([]byte(before))
	candidate := markdownedit.Parse([]byte(after))
	if len(original) != len(candidate) {
		return false
	}
	target := -1
	for index, item := range original {
		if item.Kind == block.Kind && item.Start == block.Start && item.End == block.End && item.Visible == block.Visible && item.Editable == block.Editable {
			target = index
			break
		}
	}
	if target < 0 {
		return false
	}
	delta := len(patch.Text) - (patch.End - patch.Start)
	shift := func(position int) int {
		if position >= patch.End {
			return position + delta
		}
		return position
	}
	for index, item := range original {
		updated := candidate[index]
		if updated.Kind != item.Kind || updated.Visible != item.Visible || updated.Editable != item.Editable ||
			updated.Task != item.Task || updated.Checked != item.Checked || updated.Comment != item.Comment ||
			updated.Start != shift(item.Start) || updated.End != shift(item.End) {
			return false
		}
		if item.Task && updated.TaskStart != shift(item.TaskStart) {
			return false
		}
		if (item.List == nil) != (updated.List == nil) {
			return false
		}
		if item.List != nil {
			oldMarker, newMarker := item.List, updated.List
			if oldMarker.Depth != newMarker.Depth || newMarker.Line != shift(oldMarker.Line) ||
				newMarker.Start != shift(oldMarker.Start) || newMarker.Content != shift(oldMarker.Content) ||
				newMarker.Parent != shift(oldMarker.Parent) || newMarker.Previous != shift(oldMarker.Previous) {
				return false
			}
		}
	}
	return candidate[target].Kind == block.Kind && candidate[target].Editable
}
