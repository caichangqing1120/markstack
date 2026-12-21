package main

import (
	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/clipboardhtml"
	"markstack/internal/htmltomd"
	"markstack/internal/markdownedit/command"
	"markstack/internal/workspace"
)

var readNativeClipboardHTML = clipboardhtml.ReadHTML

func (state *model) smartPasteMarkdown(plainFallback string, allowTSV bool, convert func(string) (string, bool)) (string, bool) {
	current := state.session.Current()
	if current == nil || current.Kind != workspace.MarkdownKind || current.ReadOnly() {
		return "", false
	}
	if rawHTML := readNativeClipboardHTML(); rawHTML != "" {
		if md, ok := convert(rawHTML); ok {
			return md, true
		}
	}
	if allowTSV && plainFallback != "" {
		if md, ok := htmltomd.ConvertTSV(plainFallback); ok {
			return md, true
		}
		if md, ok := htmltomd.ConvertCSV(plainFallback); ok {
			return md, true
		}
	}
	return "", false
}

func (state *model) pasteClipboardAsMarkdown() gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	current := state.session.Current()
	if current == nil || current.ReadOnly() {
		return result
	}
	if state.documentComposing(current) {
		return result
	}
	plain, err := vivaapp.ClipboardText()
	if err != nil {
		state.message = err.Error()
		return result
	}
	text := plain
	if md, ok := state.smartPasteMarkdown(plain, true, htmltomd.Convert); ok {
		text = md
	}
	if text == "" {
		return result
	}
	if state.mode == renderedMode && state.selection.active {
		return state.applyRenderedSelectionCommand(text, false)
	}
	if state.mode == renderedMode {
		if state.rich.active {
			event := vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: text}
			// This command already converted the clipboard. A second automatic
			// conversion could read different data or discard explicit images.
			if _, err := applyRenderedTextEvent(state, event, false); err != nil {
				state.message = err.Error()
			}
			if state.rich.active {
				result.Focus = richInputID
			}
			return result
		}
		if _, err := state.onMarkdownSourceTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: text}); err != nil {
			state.message = err.Error()
		}
		state.resetDocumentView()
		return result
	}
	if state.mode == editMode || state.mode == splitMode {
		if _, err := state.onMarkdownSourceTextEvent(vivaapp.TextEvent{Kind: vivaapp.TextPaste, Text: text}); err != nil {
			state.message = err.Error()
		}
		result.Focus = sourceID
		return result
	}
	return result
}

func pasteWritingClipboard(state *model, matchStyle bool) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if !canPasteClipboardPlain(state) {
		result.Focus = state.pendingCompositionFocus()
		return result
	}
	plain, err := vivaapp.ClipboardText()
	if err != nil {
		state.message = err.Error()
		return result
	}
	current := state.session.Current()
	if current.Kind != workspace.MarkdownKind || state.table.active || state.codeBlock.active {
		return pastePlainText(state, plain)
	}
	content, ok := htmltomd.ConvertForPaste(readNativeClipboardHTML(), matchStyle)
	if !ok {
		if content, ok = htmltomd.ConvertTSV(plain); !ok {
			return pastePlainText(state, plain)
		}
	}
	if state.mode != renderedMode {
		return pastePlainText(state, content)
	}
	if state.selection.active {
		return state.applyRenderedSelectionCommand(content, false)
	}
	sel, ok := state.markdownCommandSelection(vivaapp.TextEvent{})
	if !ok {
		return result
	}
	return applyMarkdownCommandWithSelection(state, sel, command.InsertMarkdown([]byte(current.Text()), sel, content, current.Newline()), false)
}
