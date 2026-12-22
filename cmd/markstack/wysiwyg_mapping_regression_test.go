package main

import (
	"testing"

	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestRenderedMappingDoesNotConsumeAtTouchingBoundary(t *testing.T) {
	// Source spans are half-open. The tail starts exactly where the unmatched
	// render block ends; scanning that block must not consume the tail. This
	// pins the old cursor-before-match bug independently of parser granularity.
	document := markdown.Document{Blocks: []markdown.Block{
		{Kind: markdown.Paragraph, Start: 0, End: 5},
		{Kind: markdown.Paragraph, Start: 5, End: 10},
	}}
	blocks := []markdownedit.Block{
		{Kind: markdownedit.Raw, Start: 0, End: 5},
		{Kind: markdownedit.Paragraph, Start: 5, End: 10, Visible: "tail", Editable: true},
	}
	got := markdownview.Mapping(&document, blocks)
	if got[0] != -1 || got[1] != 1 {
		t.Fatalf("unmatched block consumed the following boundary: %v", got)
	}
}

func TestRenderedMappingDoesNotConsumeAfterUnmatchedBlock(t *testing.T) {
	for _, source := range []string{
		"[ref]: target.md\n\n# same\n\nsame\n",
		"<!-- first\n\nstill hidden -->\n\n# same\n\nsame\n",
		"    indented\n\n    code\n\n# same\n\nsame\n",
		"```go\ncode\n```\n\n# same\n\nsame\n",
		"<div>\n\none\n\ntwo\n</div>\n\n# same\n\nsame\n",
	} {
		t.Run(source, func(t *testing.T) {
			var document markdown.Document
			document.Parse(source)
			blocks := markdownedit.Parse([]byte(source))
			got := markdownview.Mapping(&document, blocks)
			last := len(got) - 1
			if last < 1 || got[last-1] != len(blocks)-2 || got[last] != len(blocks)-1 {
				t.Fatalf("unmatched/read-only block swallowed following heading/paragraph: %v", got)
			}
		})
	}
}
