package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

func TestPasteHTMLAndTSVToMarkdown(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Hello\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))

	prevReader := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = prevReader })

	readNativeClipboardHTML = func() string {
		return "<!--StartFragment--><h2>小节</h2><p>包含<strong>重点</strong>与<code>v1</code>。</p><!--EndFragment-->"
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "小节\n包含重点与v1。"}); err != nil {
		t.Fatal(err)
	}
	got := state.session.Current().Text()
	if !strings.Contains(got, "## 小节") || !strings.Contains(got, "**重点**") || !strings.Contains(got, "`v1`") {
		t.Fatalf("smart HTML paste did not convert to Markdown: %q", got)
	}

	// Verify explicit Paste as Markdown converts TSV table when no HTML is present.
	readNativeClipboardHTML = func() string { return "" }
	state.session.Current().Replace("Before\n\nTail\n")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("ColA\tColB\n1\t2\n")
	clickID(t, driver, renderedRows.At(1))
	res := state.pasteClipboardAsMarkdown()
	if !res.Handled {
		t.Fatal("pasteClipboardAsMarkdown not handled")
	}
	if gotTSV := state.session.Current().Text(); !strings.Contains(gotTSV, "| ColA | ColB |") || !strings.Contains(gotTSV, "| 1 | 2 |") {
		t.Fatalf("Paste as Markdown did not convert TSV: %q", gotTSV)
	}
}
