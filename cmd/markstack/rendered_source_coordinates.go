package main

import (
	"github.com/vivaui/viva/text"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"strings"
	"unicode/utf8"
)

func renderedInputSourceEdit(before, after string, caret int) (int, int, string) {
	if caret < 0 || caret > len(after) || !utf8.ValidString(after[:caret]) || !strings.HasSuffix(before, after[caret:]) {
		return 0, len(before), after
	}
	end := len(before) - len(after[caret:])
	start := 0
	for start < end && start < caret {
		original, originalSize := utf8.DecodeRuneInString(before[start:end])
		replacement, replacementSize := utf8.DecodeRuneInString(after[start:caret])
		if original != replacement || originalSize != replacementSize {
			break
		}
		start += originalSize
	}
	return start, end, after[start:caret]
}
func codeSourceHistorySelection(current *session.Document, block markdownedit.Block) (text.Range, bool) {
	source := current.Text()
	selection := current.Editor.Selection()
	start, end := byteOffsetOfRune(source, selection.Start), byteOffsetOfRune(source, selection.End)
	if !block.Code.Editable || start < block.Code.Start || end > block.Code.End || block.Code.End > len(source) {
		return text.Range{}, false
	}
	limit := utf8.RuneCountInString(block.Code.Visible)
	visible := text.Range{
		Start: min(limit, utf8.RuneCountInString(strings.ReplaceAll(source[block.Code.Start:start], "\r\n", "\n"))),
		End:   min(limit, utf8.RuneCountInString(strings.ReplaceAll(source[block.Code.Start:end], "\r\n", "\n"))),
	}
	if current.Editor.Caret() == selection.Start {
		visible.Start, visible.End = visible.End, visible.Start
	}
	return visible, true
}
