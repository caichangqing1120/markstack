package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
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
	sel.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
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
	fragment, ok := renderedContextMarkdown(state, menu)
	if !ok || fragment == "" {
		t.Fatalf("renderedContextMarkdown failed: ok=%v fragment=%q", ok, fragment)
	}
	menu.markdown = fragment
	state.renderedContext = menu

	res := performRenderedContextAction(state, menu, renderedContextCopyRichHTML)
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

func TestPublishAndRichCopyUseSpecialEditorSelection(t *testing.T) {
	for _, tc := range []struct {
		name, source, fragment, wantTag string
		target                          gfx.ID
	}{
		{"fenced code", "```go\nleft pick right\n```\n\noutside\n", "```go\npick\n```", "<pre", renderedRows.At(0)},
		{"table cell", "| A |\n| --- |\n| left **pick** right |\n\noutside\n", "**pick**", "<strong", renderedTableCells.At(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := testDriver(t)
			doc := state.session.Current()
			doc.Replace(tc.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, tc.target)
			if err := driver.SelectText(5, 9); err != nil {
				t.Fatal(err)
			}
			if got := selectedMarkdownForCopy(state, doc); got != tc.fragment {
				t.Errorf("selected Markdown = %q, want %q", got, tc.fragment)
			}
			verifyClipboard := func(t *testing.T) {
				t.Helper()
				if plain := driver.Clipboard(); !strings.Contains(plain, "pick") || strings.Contains(plain, "left") || strings.Contains(plain, "right") || strings.Contains(plain, "outside") {
					t.Errorf("expected only selected content on the clipboard, got %q", plain)
				}
				if html := driver.ClipboardHTML(); !strings.Contains(html, tc.wantTag) {
					t.Errorf("clipboard HTML lacks %q: %s", tc.wantTag, html)
				}
			}
			for _, action := range []struct {
				name string
				id   gfx.ID
			}{
				{"rich HTML", topExportRichHTMLID},
				{"WeChat", topExportWeChatID},
				{"Zhihu", topExportZhihuID},
				{"generic", topExportRichGenericID},
			} {
				t.Run(action.name, func(t *testing.T) {
					driver.SetClipboard("")
					clickID(t, driver, topExportMenuID)
					clickID(t, driver, action.id)
					verifyClipboard(t)
				})
			}
			if doc.Text() != tc.source {
				t.Fatal("copy changed the document")
			}
		})
	}
}
