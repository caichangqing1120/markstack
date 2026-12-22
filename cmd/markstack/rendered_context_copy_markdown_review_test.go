package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func copyMarkdownReviewSelection(t *testing.T, source string, first, last, firstOffset, lastOffset int) (*model, renderedContextMenu) {
	t.Helper()
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	blocks := markdownedit.Parse([]byte(source))
	selection := renderedSelection{
		active: true, documentID: state.session.Current().ID, source: source,
		first: first, last: last, firstOffset: firstOffset, lastOffset: lastOffset,
		anchorIndex: first, anchorOffset: firstOffset,
	}
	selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
	if !selection.editable || selection.start >= selection.end || selection.visible == "" {
		t.Fatalf("fixture requires a mapped selection: %+v", selection)
	}
	state.selection = selection
	menu := renderedContextMenu{
		open: true, target: renderedSelectionID, documentID: selection.documentID,
		source: source, value: selection.visible,
		selection: text.Range{Start: selection.start, End: selection.end},
	}
	state.renderedContext = menu
	return state, menu
}

func TestCopyMarkdownCrossBlockDoesNotIncludeUnselectedHeadingMarker(t *testing.T) {
	const source = "Before\n\n## Heading\n\nAfter\n"
	state, menu := copyMarkdownReviewSelection(t, source, 0, 1, 1, 0)
	if !strings.HasSuffix(source[:state.selection.end], "## ") || state.selection.visible != "efore\n" {
		t.Fatalf("fixture did not end before the heading label: %+v", state.selection)
	}
	if fragment, ok := renderedContextMarkdown(state, menu); ok || fragment != "" {
		t.Fatalf("unselected heading marker copied as Markdown: %q (ok=%v)", fragment, ok)
	}
}

func TestCopyMarkdownCrossBlockPreservesSelectedHeadingMarker(t *testing.T) {
	const source = "## Heading\n\nAfter\n"
	state, menu := copyMarkdownReviewSelection(t, source, 0, 1, 0, 1)
	if state.selection.visible != "Heading\nA" {
		t.Fatalf("fixture did not select full heading and next prefix: %+v", state.selection)
	}
	fragment, ok := renderedContextMarkdown(state, menu)
	if ok && !strings.HasPrefix(fragment, "## Heading\n") {
		t.Fatalf("copied full heading without its Markdown marker: %q", fragment)
	}
}

func TestCopyMarkdownCrossBlockDoesNotIncludeUnselectedStructureMarkers(t *testing.T) {
	for _, scenario := range []struct {
		name, line string
	}{
		{"list", "- Item"},
		{"quote", "> Quote"},
		{"task", "- [ ] Task"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			source := "Before\n\n" + scenario.line + "\n\nAfter\n"
			state, menu := copyMarkdownReviewSelection(t, source, 0, 1, 1, 0)
			if state.selection.visible != "efore\n" || state.selection.end <= strings.Index(source, scenario.line) {
				t.Fatalf("fixture did not end before second block's label: %+v", state.selection)
			}
			if fragment, ok := renderedContextMarkdown(state, menu); ok || fragment != "" {
				t.Fatalf("unselected %s marker copied as Markdown: %q (ok=%v)", scenario.name, fragment, ok)
			}
		})
	}
}

func TestCopyMarkdownCrossBlockRejectsInterveningReferenceDefinition(t *testing.T) {
	const source = "Before\n\n[id]: https://example.com\n\nAfter\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	blocks := markdownedit.Parse([]byte(source))
	if len(state.parsed.Blocks) != 3 || len(blocks) != 3 || blocks[1].Kind != markdownedit.Raw {
		t.Fatalf("fixture requires an intervening read-only definition: rendered=%d source kinds=%v", len(state.parsed.Blocks), blocks)
	}
	selection := renderedSelection{
		active: true, documentID: state.session.Current().ID, source: source,
		first: 0, last: 2, firstOffset: 1, lastOffset: 2,
		anchorIndex: 0, anchorOffset: 1,
	}
	selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
	if selection.editable || !strings.HasPrefix(selection.visible, "efore\n") || !strings.HasSuffix(selection.visible, "\nAf") {
		t.Fatalf("fixture requires an unmapped reference definition: %+v", selection)
	}
	state.selection = selection
	menu := renderedContextMenu{
		open: true, target: renderedSelectionID, documentID: selection.documentID,
		source: source, value: selection.visible,
		selection: text.Range{Start: selection.start, End: selection.end},
	}
	state.renderedContext = menu
	if fragment, ok := renderedContextMarkdown(state, menu); ok || fragment != "" {
		t.Fatalf("hidden reference definition copied: %q (ok=%v)", fragment, ok)
	}
}

func TestCopyMarkdownCrossBlockDoesNotFlattenNestedListStart(t *testing.T) {
	const source = "- Parent\n    - Child\n\nAfter\n"
	state, menu := copyMarkdownReviewSelection(t, source, 1, 2, 0, 1)
	if state.selection.visible != "Child\nA" {
		t.Fatalf("fixture did not select child item then next prefix: %+v", state.selection)
	}
	fragment, ok := renderedContextMarkdown(state, menu)
	if !ok || fragment != "- Child\n\nA" {
		t.Fatalf("selected nested list item = %q (ok=%v); want standalone list", fragment, ok)
	}
	copied := markdownedit.Parse([]byte(fragment + "\n"))
	if len(copied) != 2 || copied[0].Kind != markdownedit.ListItem || copied[0].Visible != "Child" || copied[1].Visible != "A" {
		t.Fatalf("selected nested list item changed semantics: %q -> %+v", fragment, copied)
	}
}

func TestCopyMarkdownCrossBlockPreservesNestedTaskCRLF(t *testing.T) {
	const source = "\xef\xbb\xbf+ Parent\r\n    - [x] Child\r\n\r\nAfter\r\n"
	state, menu := copyMarkdownReviewSelection(t, source, 1, 2, 0, 1)
	if state.selection.visible != "Child\nA" {
		t.Fatalf("fixture did not select task and next prefix: %+v", state.selection)
	}
	fragment, ok := renderedContextMarkdown(state, menu)
	if !ok || fragment != "- [x] Child\r\n\r\nA" {
		t.Fatalf("nested task = %q (ok=%v); want standalone list with CRLF", fragment, ok)
	}
	copied := markdownedit.Parse([]byte(fragment + "\r\n"))
	if len(copied) != 2 || copied[0].Kind != markdownedit.ListItem || !copied[0].Task || !copied[0].Checked || copied[1].Visible != "A" {
		t.Fatalf("nested task changed semantics: %q -> %+v", fragment, copied)
	}
}

func TestCopyMarkdownCrossBlockPreservesNestedRelativeIndent(t *testing.T) {
	const source = "- Parent\n    - Child\n        - Grandchild\n    - Sibling\n\nAfter\n"
	state, menu := copyMarkdownReviewSelection(t, source, 1, 3, 0, len("Sibling"))
	if state.selection.visible != "Child\nGrandchild\nSibling" {
		t.Fatalf("fixture did not select nested branch: %+v", state.selection)
	}
	fragment, ok := renderedContextMarkdown(state, menu)
	const want = "- Child\n    - Grandchild\n- Sibling"
	if !ok || fragment != want {
		t.Fatalf("nested branch = %q (ok=%v); want %q", fragment, ok, want)
	}
	copied := markdownedit.Parse([]byte(fragment + "\n"))
	if len(copied) != 3 || copied[0].Kind != markdownedit.ListItem || copied[1].Kind != markdownedit.ListItem || copied[2].Kind != markdownedit.ListItem ||
		copied[0].List.Depth != 0 || copied[1].List.Depth != 1 || copied[2].List.Depth != 0 {
		t.Fatalf("nested branch changed relative hierarchy: %q -> %+v", fragment, copied)
	}
}

func TestCopyMarkdownCrossBlockPartialParentDoesNotTurnChildIntoCode(t *testing.T) {
	const source = "- Parent\n    - Child\n        - Grandchild\n\nAfter\n"
	state, menu := copyMarkdownReviewSelection(t, source, 1, 2, 1, len("Grandchild"))
	if state.selection.visible != "hild\nGrandchild" {
		t.Fatalf("fixture did not select child suffix and nested item: %+v", state.selection)
	}
	fragment, ok := renderedContextMarkdown(state, menu)
	if !ok {
		return
	}
	copied := markdownedit.Parse([]byte(fragment + "\n"))
	for _, block := range copied {
		if block.Kind == markdownedit.ListItem && block.Visible == "Grandchild" {
			return
		}
	}
	t.Fatalf("partial parent copied nested child as plain text or code: %q -> %+v", fragment, copied)
}
