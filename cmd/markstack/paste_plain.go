package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func (r commandRegistry) canPastePlain() bool { return canPasteClipboardPlain(r.state) }

func canPasteClipboardPlain(state *model) bool {
	current := state.session.Current()
	if current == nil || current.ReadOnly() || !state.pendingCompositionFocus().IsZero() || state.mode == readMode || state.settingsOpen || state.session.Pending() != nil || state.find.open && !state.find.compositionFocus().IsZero() {
		return false
	}
	if state.mode == editMode || state.mode == splitMode {
		return true
	}
	return state.mode == renderedMode && (state.rich.active || state.table.active || state.codeBlock.active || state.selection.active || state.html.active || state.html.atomic)
}

func pasteClipboardPlain(state *model) (result gfx.EventResult) {
	result = gfx.EventResult{Handled: true, Repaint: true}
	if !canPasteClipboardPlain(state) {
		result.Focus = state.pendingCompositionFocus()
		return result
	}
	value, err := vivaapp.ClipboardText()
	if err != nil {
		state.message = err.Error()
		return result
	}
	return pastePlainText(state, value)
}

func pastePlainText(state *model, value string) (result gfx.EventResult) {
	result = gfx.EventResult{Handled: true, Repaint: true}
	defer func() {
		if !result.Focus.IsZero() {
			state.focusRequest = result.Focus
		}
	}()
	if !canPasteClipboardPlain(state) || value == "" {
		result.Focus = state.pendingCompositionFocus()
		return result
	}
	if !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
		state.message = state.local("剪贴板文本无效，原文未改", "Clipboard text is invalid; source unchanged")
		return result
	}
	if len(value) > workspace.MaxDocumentSize {
		state.message = state.local("内容超过文档大小限制，原文未改", "Content exceeds the document size limit; source unchanged")
		return result
	}
	current := state.session.Current()
	if state.mode == editMode || state.mode == splitMode {
		before := directedCodeSelection(editoradapter.Native(current.Editor))
		a, b := current.Editor.ByteOffset(min(before.Start, before.End)), current.Editor.ByteOffset(max(before.Start, before.End))
		value = normalizeDocumentNewlines(value, current.Newline())
		if !current.FitsSavedSize(len(current.Text()) - (b - a) + len(value)) {
			state.message = state.local("内容超过文档大小限制，原文未改", "Content exceeds the document size limit; source unchanged")
			return result
		}
		if current.Encoding() != workspace.EncodingUTF8 {
			size, err := current.EncodedReplacementSize(a, b, value)
			if err != nil {
				state.message = err.Error()
				return result
			}
			if size > workspace.MaxDocumentSize {
				state.message = state.local("内容超过文档大小限制，原文未改", "Content exceeds the document size limit; source unchanged")
				return result
			}
		}
		caret := current.Editor.RuneIndex(a) + utf8.RuneCountInString(value)
		if err := current.EditRange(a, b, value, session.RangeEditSelection{Before: before, After: text.Range{Start: caret, End: caret}}); err != nil {
			state.message = err.Error()
			return result
		}
		state.rich, state.selection = renderedEditor{}, renderedSelection{}
		result.Focus = sourceID
		return result
	}
	value = normalizeRenderedClipboard(value)
	if current.Kind == workspace.RichHTMLKind {
		_, err := state.onHTMLTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: value})
		if err != nil {
			state.message = err.Error()
		}
		result.Focus = htmlInputID
		return result
	}
	if state.selection.active {
		if state.selection.tableText != nil {
			return applyTableSelectionReplacement(state, value, nil)
		}
		selection := state.selection
		sel, deletable := renderedDeletionSelection(state, selection)
		if selection.source != current.Text() || selection.documentID != current.ID || !selection.editable && !deletable {
			return result
		}
		return applyMarkdownCommandWithSelection(state, sel, command.InsertText([]byte(current.Text()), sel, markdownedit.LiteralMarkdown(value), current.Newline()), false)
	}
	if state.table.active {
		_, err := state.onTableCellTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: value})
		if err != nil {
			state.message = err.Error()
		}
		syncTableCell(state, current)
		result.Focus = tableInputID
		return result
	}
	if state.codeBlock.active {
		_, err := state.onCodeBlockTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: value})
		if err != nil {
			state.message = err.Error()
		}
		state.syncCodeBlockEdit(current, nil)
		result.Focus = codeInputID
		return result
	}
	if state.rich.active {
		if sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{}); ok {
			inserted := value
			if state.rich.revealState.active == nil {
				inserted = markdownedit.LiteralMarkdown(value)
			}
			return applyMarkdownCommandWithSelection(state, sel, command.InsertText([]byte(current.Text()), sel, inserted, current.Newline()), false)
		}
		if state.rich.input != nil && state.rich.source == current.Text() && state.rich.documentID == current.ID {
			state.rich.input.Insert(value)
			state.syncRendered(current)
			result.Focus = richInputID
		}
	}
	return result
}
