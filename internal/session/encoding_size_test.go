package session

import (
	"bytes"
	"errors"
	"testing"

	"markstack/internal/workspace"
)

func TestEncodedReplacementSizePreservesGB18030RawAliases(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	_, document, _ := legacyDocument(t, raw)
	size, err := document.EncodedReplacementSize(3, 4, "\ufffd")
	if err != nil || size != 7 {
		t.Fatalf("prospective bytes=%d want=7 err=%v", size, err)
	}
	if document.Dirty() || document.Editor.CanUndo() {
		t.Fatal("size preflight changed source/history")
	}
	got, err := document.EncodeCurrent()
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("preflight changed original aliases: %x err=%v", got, err)
	}
	if err := document.EditRange(3, 4, "\ufffd"); err != nil {
		t.Fatal(err)
	}
	got, err = document.EncodeCurrent()
	if err != nil || len(got) != size || got[0] != 0x80 || !bytes.Equal(got[len(got)-2:], []byte{0xa2, 0xe3}) {
		t.Fatalf("predicted %d actual %x err=%v", size, got, err)
	}
}

func TestEncodedReplacementSizeAllowsRemovingUnrepresentableDraft(t *testing.T) {
	s, document, _ := legacyDocument(t, []byte{0x80, '|', 0xa2, 0xe3})
	if err := s.ReopenEncoding(s.Active, workspace.EncodingGBK); err != nil {
		t.Fatal(err)
	}
	if err := document.EditRange(3, 4, "😀"); err != nil {
		t.Fatal(err)
	}
	if _, err := document.EncodeCurrent(); !errors.Is(err, workspace.ErrUnrepresentableEncoding) {
		t.Fatalf("fixture encoding=%v", err)
	}
	size, err := document.EncodedReplacementSize(3, 7, "|")
	if err != nil || size != 4 {
		t.Fatalf("repair size=%d err=%v", size, err)
	}
}
