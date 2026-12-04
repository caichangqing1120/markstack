package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
	"markstack/internal/markdownedit"
)

func TestCopyRichHTMLFromDocumentAndSelection(t *testing.T) {
	state, driver := testDriver(t)
	const source = "# Report\n\nParagraph with **bold** text.\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n```mermaid\nflowchart TD\n  Start --> End\n```\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)

	state.copyActiveAsRichHTML()
	gotHTML := driver.ClipboardHTML()
	gotPlain := driver.Clipboard()
	for _, needle := range []string{`style="`, `<svg`, `border-collapse:collapse`, `Report`} {
		if !strings.Contains(gotHTML, needle) {
			t.Fatalf("ClipboardHTML missing %q; got:\n%s", needle, gotHTML)
		}
	}
	if !strings.Contains(gotPlain, "Report") || !strings.Contains(gotPlain, "Paragraph with bold text.") {
		t.Fatalf("Clipboard plain fallback missing expected text; got: %q", gotPlain)
	}

	// Verify context menu copy preserves HTML clipboard without overriding ClipboardText.
	driver.SetClipboard("")
	const partial = "## Section\n\n**Selected**\n"
	state.session.Current().Replace(partial + "\nTail\n")
	clickID(t, driver, renderedModeID)
	blocks := markdownedit.Parse([]byte(state.session.Current().Text()))
	sel := renderedSelection{
		active: true, documentID: state.session.Current().ID, source: state.session.Current().Text(),
		first: 0, last: 1, firstOffset: 0, lastOffset: 8,
		anchorIndex: 0, anchorOffset: 0,
	}
	sel.refresh(&state.parsed, blocks, renderedMapping(&state.parsed, blocks))
	if !sel.editable || sel.visible == "" {
		t.Fatalf("expected mapped selection, got %+v", sel)
	}
	state.selection = sel
	menu := renderedContextMenu{
		open:       true,
		target:     renderedSelectionID,
		documentID: sel.documentID,
		source:     sel.source,
		value:      sel.visible,
		selection:  text.Range{Start: sel.start, End: sel.end},
	}
	state.renderedContext = menu
	fragment, ok := state.renderedContextMarkdown(menu)
	if !ok || fragment == "" {
		t.Fatalf("renderedContextMarkdown failed: ok=%v fragment=%q", ok, fragment)
	}
	menu.markdown = fragment
	state.renderedContext = menu

	res := state.performRenderedContextAction(menu, renderedContextCopyRichHTML)
	if !res.Handled {
		t.Fatal("performRenderedContextAction did not handle renderedContextCopyRichHTML")
	}
	if res.ClipboardText != "" {
		t.Fatalf("result.ClipboardText = %q, want empty so ClipboardHTML is preserved", res.ClipboardText)
	}
	if htmlOut := driver.ClipboardHTML(); !strings.Contains(htmlOut, `style="`) || !strings.Contains(htmlOut, `Selected`) {
		t.Fatalf("context copy ClipboardHTML unexpected: %s", htmlOut)
	}
	if plainOut := driver.Clipboard(); !strings.Contains(plainOut, "Selected") {
		t.Fatalf("context copy Clipboard plain text unexpected: %q", plainOut)
	}
}
