package main

import (
	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"unicode/utf8"
)

// Formatting a document-background target uses the native source caret. It
// does not require the user to enter another mode just to activate the view.
func (state *model) ensureMarkdownCommandTarget() bool {
	current := state.session.Current()
	if current == nil || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	if l := state.sourceLocation; l != nil && l.documentID == current.ID && l.source == current.Text() {
		state.message = l.reason
		return false
	}
	if state.rich.active || state.table.active || state.codeBlock.active || state.selection.active && state.selection.editable {
		return true
	}
	state.parseEditableMarkdown(current.Text())
	if state.restoreNativeViewSelection(current) {
		return true
	}
	at := current.Editor.ByteOffset(current.Editor.Caret())
	if state.restoreMarkdownCommandCaret(editing.TextSelection(at, at)) {
		return true
	}
	state.explainMarkdownRawBlock(at, at)
	return false
}

// Only proven raw/unknown syntax (or broken UTF-8) may suggest source editing.
// All calls expose the existing one-click action at the exact source offset.
// A stale projection of a known block is refreshed instead of misclassified as
// a damaged document or used to authorize an unvalidated source replacement.
func (state *model) explainMarkdownRawBlock(start, end int, unprovenTable ...bool) {
	current := state.session.Current()
	if current == nil {
		return
	}
	source := current.Text()
	start = max(0, min(start, len(source)))
	end = max(start, min(end, len(source)))
	if !utf8.ValidString(source) {
		state.revealSourceLocation(start, end, "文档包含损坏的 UTF-8 字节；请在源码模式检查原文")
		state.message = state.sourceLocation.reason
		return
	}
	raw := len(unprovenTable) > 0 && unprovenTable[0]
	for _, b := range markdownedit.Parse([]byte(source)) {
		if b.Start > end || b.End < start {
			continue
		}
		raw = raw || b.Kind == markdownedit.Raw || b.Kind == markdownedit.FencedCode && !b.Code.Editable
		if b.Kind == markdownedit.Table {
			for _, c := range b.Cells {
				if !c.Editable && c.End > c.Start && c.Start <= end && c.End >= start {
					raw = true
				}
			}
		}
	}
	if raw {
		state.revealSourceLocation(start, end, "此原始块的内部语法尚不能安全拆解；可在源码模式编辑原文")
		state.message = state.sourceLocation.reason
		return
	}
	state.parseEditableMarkdown(source)
	state.sourceLocation = nil
	state.message = state.local("视图位置已更新，可对所选块使用结构命令", "View position updated; structure commands are available for the selected block")
}

// A known text block can receive a structural/inline command even when its
// multiline projection has no native visible editor. The source caret remains
// the authority and the resulting patch uses the same Undo path.
func (state *model) runNativeMarkdownFormat(cmd formatCommand) bool {
	current := state.session.Current()
	if current == nil {
		return false
	}
	if l := state.sourceLocation; l != nil && l.documentID == current.ID && l.source == current.Text() {
		return false
	}
	native := directedCodeSelection(editoradapter.Native(current.Editor))
	sel := editing.TextSelection(current.Editor.ByteOffset(native.Start), current.Editor.ByteOffset(native.End))
	locator := markdownedit.NewLocator([]byte(current.Text()))
	i := locator.BlockAt(sel.Head)
	if i < 0 {
		return false
	}
	b := locator.Blocks[i]
	if b.List != nil && (cmd == cmdBullet || cmd == cmdOrdered || cmd == cmdTask) && b.List.HasOtherBlocks {
		state.message = command.ErrorText(state.effectiveLocale(), markdownedit.ErrReadOnlyBlock)
		return false
	}
	switch b.Kind {
	case markdownedit.Paragraph, markdownedit.Heading, markdownedit.ListItem, markdownedit.Quote:
	default:
		return false
	}
	kind, level := markdownedit.Paragraph, 0
	switch {
	case cmd >= cmdParagraph && cmd <= cmdHeading6:
		level = int(cmd - cmdParagraph)
		if level > 0 {
			kind = markdownedit.Heading
		}
	case cmd == cmdQuote:
		kind = markdownedit.Quote
	case cmd == cmdBullet:
		kind = markdownedit.ListItem
	case cmd == cmdOrdered:
		kind, level = markdownedit.ListItem, 1
	case cmd == cmdTask:
		kind, level = markdownedit.ListItem, 2
	default:
		if _, ok := renderedInlineKinds[cmd]; ok || cmd == cmdClear {
			r := contextInlineResult(current.Text(), sel, cmd, "", current.Newline())
			applyMarkdownCommandWithSelection(state, sel, r, false)
			return true
		}
		return false
	}
	if sel.Anchor == sel.Head {
		sel = editing.TextSelection(b.Start, b.End)
	}
	applyMarkdownCommandWithSelection(state, sel, command.SetBlockKind([]byte(current.Text()), sel, kind, level, current.Newline()), false)
	return true
}
