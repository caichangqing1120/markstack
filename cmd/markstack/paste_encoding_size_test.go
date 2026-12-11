package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/workspace"
)

func TestPlainSourcePasteRejectsUTF16RawByteOverflow(t *testing.T) {
	state := syncSafetyModel(t)
	state.preferences.Language = "en"
	state.mode = editMode
	raw := append([]byte{0xff, 0xfe}, bytes.Repeat([]byte{'a', 0}, (workspace.MaxDocumentSize-2)/2)...)
	path := filepath.Join(state.session.Root, "boundary.md")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	document, err := state.session.Open(path)
	if err != nil || document.ReadOnly() {
		t.Fatalf("boundary fixture: %v", err)
	}
	before := document.Text()
	document.Editor.MoveTo(document.Editor.RuneCount(), false)
	selection := document.Editor.Selection()
	pastePlainText(state, "x")
	if document.Text() != before || document.Editor.Selection() != selection || document.Dirty() {
		t.Fatal("paste changed a UTF-16 document beyond its raw byte limit")
	}
	if state.message != "Content exceeds the document size limit; source unchanged" {
		t.Fatalf("missing overflow feedback: %q", state.message)
	}
}

func TestPlainSourcePasteRejectsUnrepresentableGBKText(t *testing.T) {
	state := syncSafetyModel(t)
	state.mode = editMode
	path := filepath.Join(state.session.Root, "legacy.md")
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	document, err := state.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.session.ReopenEncoding(state.session.Active, workspace.EncodingGBK); err != nil {
		t.Fatal(err)
	}
	document.Editor.MoveTo(1, false)
	before, selection := document.Text(), document.Editor.Selection()
	pastePlainText(state, "😀")
	if document.Text() != before || document.Editor.Selection() != selection || document.Dirty() {
		t.Fatal("unrepresentable GBK paste changed the document")
	}
	if !strings.Contains(state.message, "cannot be represented") {
		t.Fatalf("missing encoding feedback: %q", state.message)
	}
}
