package main

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/workspace"
)

func canCopyPlain(state *model) bool {
	doc := state.session.Current()
	if doc == nil || state.settingsOpen || state.session.Pending() != nil || state.chrome.linkOpen || !state.pendingCompositionFocus().IsZero() {
		return false
	}
	switch state.mode {
	case readMode:
		return doc.Kind == workspace.MarkdownKind && len(state.parsed.Blocks) > 0
	case editMode, splitMode:
		return doc.Text() != ""
	case renderedMode:
		return state.rich.active || state.selection.active || state.codeBlock.active || state.table.active || state.html.active
	}
	return false
}

func plainSelection(input *text.Editor) string {
	if input == nil {
		return ""
	}
	r := input.Selection()
	return input.String()[input.ByteOffset(r.Start):input.ByteOffset(r.End)]
}

func plainMarkdownFragment(value string) string {
	var doc markdown.Document
	markdownview.Parse(&doc, value, true)
	var lines []string
	for i := range doc.Blocks {
		lines = append(lines, markdownview.Plain(&doc, i))
	}
	if len(lines) == 0 {
		return value
	}
	return strings.Join(lines, "\n")
}

func documentPlainText(state *model) string {
	if !canCopyPlain(state) {
		return ""
	}
	current := state.session.Current()
	if state.mode == readMode {
		if readingSelectionValid(&state.reading, state.mode, state.session.Current()) {
			if !state.reading.Selection.Empty() {
				return state.preview.readingSelectedText(&state.reading, &state.parsed)
			}
			if row := state.reading.Selection.Focus.Surface; row >= 0 && row < len(state.parsed.Blocks) {
				return markdownview.Plain(&state.parsed, row)
			}
		}
		if i := state.preview.firstVisible(state.previewScroll); i >= 0 && i < len(state.parsed.Blocks) {
			return markdownview.Plain(&state.parsed, i)
		}
		return ""
	}
	if state.mode == editMode || state.mode == splitMode {
		source, sel := current.Text(), current.Editor.Selection()
		start, end := current.Editor.ByteOffset(sel.Start), current.Editor.ByteOffset(sel.End)
		if start == end {
			start, end = markdownedit.FormatLineStart(source, start), markdownedit.FormatLineEnd(source, end)
			if end <= start {
				return ""
			}
		}
		value := source[start:end]
		if current.Kind != workspace.MarkdownKind {
			return value
		}
		// A fragment inside a code fence does not contain the fence itself.
		// Do not reinterpret code such as **raw** as standalone Markdown.
		if strings.ContainsAny(source[:start], "`~$") {
			for _, block := range markdownedit.Parse([]byte(source)) {
				if block.Kind == markdownedit.FencedCode && start >= block.Code.Start && end <= block.Code.End {
					return value
				}
			}
		}
		return plainMarkdownFragment(value)
	}
	if state.selection.active && state.selection.documentID == current.ID && state.selection.source == current.Text() {
		return state.selection.visible
	}
	if current.Kind == workspace.RichHTMLKind {
		if s := state.html.crossSelection; s != nil {
			return s.visible
		}
		if value := plainSelection(state.html.input); value != "" {
			return value
		}
		if state.html.input != nil {
			return state.html.input.String()
		}
		return ""
	}
	row, input := state.renderedStructureInput()
	if input == nil {
		return ""
	}
	if state.table.active && state.table.textInput.CopyOverride && state.table.textInput.CopyText != nil && input.Selection().Start != input.Selection().End {
		return state.table.textInput.CopyText()
	}
	if sel := plainSelection(input); sel != "" {
		if state.rich.revealState.active != nil {
			return plainMarkdownFragment(sel)
		}
		return sel
	}
	if state.codeBlock.active || state.rich.virtual {
		return input.String()
	}
	if row >= 0 && row < len(state.parsed.Blocks) {
		return markdownview.Plain(&state.parsed, row)
	}
	return ""
}

func copyPlain(state *model, value string) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	if value == "" || !state.pendingCompositionFocus().IsZero() {
		return result
	}
	if err := vivaapp.SetClipboardText(value); err != nil {
		state.message = err.Error()
		return result
	}
	state.showToast("已复制到剪贴板", "Copied to clipboard")
	return result
}
