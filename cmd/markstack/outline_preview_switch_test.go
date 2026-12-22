package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownview"
)

func TestSourceFocusAfterBorrowedPreviewOutlineUsesWholeParagraph(t *testing.T) {
	state := newModel()
	defer state.shutdownBackground()
	const source = "# 标题\n\n第一行\n第二行\n\n尾段"
	current := state.session.Current()
	current.ResetCleanContent("focus.md", source)
	state.stats.Update(source)
	var parsed markdown.Document
	markdownview.Parse(&parsed, source, false)
	state.outlinePanel.indexParsed(current.ID, source, &parsed)
	start, end := state.sourceFocusLines(strings.Index(source, "第二行"))
	if start != 2 || end < 3 {
		t.Fatalf("source focus lost the paragraph after preview: %d..%d, blocks=%+v", start, end, parsed.Blocks)
	}
}
