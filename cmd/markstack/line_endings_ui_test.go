package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDocumentInfoLineEndingConversionIsExplicitAndUndoable(t *testing.T) {
	path := filepath.Join(canonicalTestDir(t), "mixed.md")
	raw := append([]byte{0xef, 0xbb, 0xbf}, []byte("# Heading\r\nsecond\nlast\r")...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	state.cmdReg().execute(cmdIDFileEncoding)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	id := controlTree.ID(page, "convert-eol-lf")
	if _, ok := findHitBounds(driver, id); !ok {
		t.Fatal("document info offers no explicit line-ending conversion")
	}
	clickID(t, driver, id)
	document := state.session.Current()
	if document.Text() != "# Heading\nsecond\nlast\n" || document.Newline() != "\n" || !document.Dirty() {
		t.Fatalf("explicit LF conversion=%q, newline=%q, message=%q", document.Text(), document.Newline(), state.message)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("conversion implicitly saved the document")
	}
	if !document.Editor.Undo() {
		t.Fatal("conversion left no Undo action")
	}
	if got, err := document.EncodeCurrent(); err != nil || !bytes.Equal(got, raw) || document.Newline() != "\r\n" {
		t.Fatalf("one Undo did not restore the original bytes and choice: %v", err)
	}
}
