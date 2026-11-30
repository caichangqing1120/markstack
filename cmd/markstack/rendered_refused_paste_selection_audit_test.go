package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

func TestRenderedRefusedStructuralPasteKeepsSelectedText(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	selection := state.rich.input.Selection()
	if selection != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("fixture selection: %+v", selection)
	}
	driver.SetClipboard("# New heading\n\nBody")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode || !strings.Contains(state.message, "源码") {
		t.Fatalf("unsafe paste changed source or mode without guidance: %q, mode=%v, message=%q", got, state.mode, state.message)
	}
	if got := state.rich.input.Selection(); got != selection || state.rich.input.String() != "Alpha beta" {
		t.Fatalf("unsafe paste lost original selection: %+v, value=%q, want=%+v", got, state.rich.input.String(), selection)
	}
}

func TestRenderedRefusedCRLFPastePreservesDiskAndSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "draft.md")
	original := []byte("\xef\xbb\xbf# Title\r\n\r\nAlpha beta\r\n\r\nTail\r\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	selection := state.rich.input.Selection()
	driver.SetClipboard("One\r\nTwo")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || state.session.Current().Text() != string(original[3:]) ||
		state.rich.input.Selection() != selection || !strings.Contains(state.message, "源码") {
		t.Fatalf("CRLF paste changed rendered draft: mode=%v source=%q selection=%+v message=%q",
			state.mode, state.session.Current().Text(), state.rich.input.Selection(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("refused CRLF paste changed disk: %q, err=%v", got, err)
	}
}

func TestRenderedPlainPasteDoesNotConsultUnrelatedMultilineClipboard(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("unrelated\nclipboard")
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "safe"}); err != nil {
		t.Fatal(err)
	}
	state.syncRendered(state.session.Current())
	if got := state.session.Current().Text(); got != "Alpha safe\n" || state.mode != renderedMode {
		t.Fatalf("programmatic plain paste was refused: %q, mode=%v, message=%q", got, state.mode, state.message)
	}
}
