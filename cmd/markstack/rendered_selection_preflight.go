package main

import (
	"strings"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
)

func (state *model) renderedSelectionEditSafe(selection renderedSelection, inserted string) bool {
	current := state.session.Current()
	if current == nil || current.ID != selection.documentID || current.Text() != selection.source ||
		selection.start < 0 || selection.end < selection.start || selection.end > len(selection.source) ||
		strings.ContainsAny(inserted, "\r\n") || !renderedVisibleOffset(&state.parsed, selection.first, selection.firstOffset) ||
		!renderedVisibleOffset(&state.parsed, selection.last, selection.lastOffset) ||
		selection.anchorVirtual == nil && !renderedVisibleOffset(&state.parsed, selection.anchorIndex, selection.anchorOffset) {
		return false
	}
	first := renderedPlain(&state.parsed, selection.first)
	if selection.firstOffset < 0 || selection.firstOffset > len(first) {
		return false
	}
	candidate := selection.source[:selection.start] + selection.prefix + inserted + selection.suffix + selection.source[selection.end:]
	position := selection.start + len(selection.prefix) + len(inserted)
	if inserted == "" && selection.prefix == "" && selection.suffix == "" &&
		(strings.Trim(candidate, "\r\n") == "" || selection.anchorVirtual != nil) {
		return true
	}
	var parsed markdown.Document
	parseTechnicalMarkdown(&parsed, candidate, true)
	blocks := markdownedit.Parse([]byte(candidate))
	normalizeRenderedTasks(&parsed, blocks)
	visiblePrefix := first[:selection.firstOffset] + inserted
	for _, mapped := range renderedMapping(&parsed, blocks) {
		if mapped < 0 {
			continue
		}
		block := blocks[mapped]
		if position >= block.Start && position <= block.End && strings.HasPrefix(block.Visible, visiblePrefix) {
			return true
		}
	}
	return false
}
