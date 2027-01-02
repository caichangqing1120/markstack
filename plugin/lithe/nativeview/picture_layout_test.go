package main

import (
	"testing"

	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
)

func TestPictureAfterCaptionEdit(t *testing.T) {
	const markup = "![旧](pic.png \"图注\")"
	pic := protocol.Picture{Markup: markup, TargetOffset: len("![旧]"), Data: []byte{1}, Width: 160, Height: 80}
	p := newPanel()
	p.doc.Pictures = []protocol.Picture{pic}
	for _, tc := range []struct {
		src  string
		want int
	}{
		{markup, 83},
		{"![新](pic.png \"图注\")", 83},
		{"![新](other.png \"图注\")", 0},
		{"![新](pic.png \"其他\")", 0},
		{"新段落", 0},
	} {
		rows, err := (editorhost.Buffer{Source: tc.src}).Canvas(false)
		if err != nil || len(rows) != 1 || p.pictureHeight(rows[0]) != tc.want {
			t.Errorf("%q got %+v err=%v", tc.src, rows, err)
		}
	}
}
