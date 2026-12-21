package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/exporthtml"
	"markstack/internal/markdownsyntax"
)

func TestFootnoteRoundTripJumpAndExport(t *testing.T) {
	source := "# Title\n\nBody mentions a concept[^note1].\n\n" + strings.Repeat("Filler paragraph line.\n\n", 10) + "[^note1]: Detailed footnote text.\n"
	htmlOut, err := exporthtml.RenderMarkdown([]byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(htmlOut)
	if !strings.Contains(htmlStr, `class="footnotes"`) || !strings.Contains(htmlStr, `href="#fn:1"`) || !strings.Contains(htmlStr, `Detailed footnote text.`) {
		t.Fatalf("missing footnote HTML output: %s", htmlStr)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(path, []byte(source), 0640); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.cmdReg().setViewMode(editMode)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	refPos := strings.Index(source, "[^note1].") + 2
	defDest := markdownsyntax.FootnoteDestinationAt(source, refPos)
	if defDest != "#fn:note1" {
		t.Fatalf("footnoteDestinationAt ref = %q, want #fn:note1", defDest)
	}
	if res := state.followMarkdownLink(defDest); !res.Handled || state.viewport.PendingSourceAnchor < 0 {
		t.Fatalf("followMarkdownLink(%q) failed: %+v anchor=%d", defDest, res, state.viewport.PendingSourceAnchor)
	}
	if state.session.Current().Text() != source {
		t.Fatal("footnote navigation altered source bytes")
	}
	if !state.navigateBack() {
		t.Fatal("back navigation failed after footnote jump")
	}
}
