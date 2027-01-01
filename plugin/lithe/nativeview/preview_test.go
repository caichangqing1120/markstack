package main

import (
	"testing"

	"markstack/internal/editorhost/protocol"
)

func TestLongPreviewRetainsEscapedText(t *testing.T) {
	p := newPanel()
	p.pending = &protocol.Request{Op: "preview", Canvas: true}
	p.complete(protocol.Reply{Markdown: []byte("😀&<原文>\r\n")})
	if !p.preview || p.doc.Source != "😀&<原文>\r\n" || len(p.doc.Markdown) != 0 {
		t.Fatalf("lost preview: %+v", p.doc)
	}
}
