package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

func TestRenderedStructuralPasteReplacesSelectedTextAtomically(t *testing.T) {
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
	if got := state.session.Current().Text(); got != "Alpha \n\n# New heading\n\nBody\n\nTail\n" || state.mode != renderedMode {
		t.Fatalf("paste %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.rich.input.Selection() != selection {
		t.Fatal("paste Undo did not restore source and selected text")
	}

}

func TestRenderedCRLFPastePreservesBOMAndUndo(t *testing.T) {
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
	if state.mode != renderedMode || state.session.Current().Text() != "# Title\r\n\r\nAlpha \r\n\r\nOne\r\nTwo\r\n\r\nTail\r\n" {
		t.Fatalf("CRLF paste %q", state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(saved, []byte{0xef, 0xbb, 0xbf}) || bytes.Contains(bytes.ReplaceAll(saved, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatalf("encoding changed %q %v", saved, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != string(original[3:]) || state.rich.input.Selection() != selection {
		t.Fatal("CRLF paste Undo lost bytes or selection")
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
