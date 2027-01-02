package main

import (
	"markstack/internal/editorhost/protocol"
	"testing"
)

func TestMixedParagraphPicture(t *testing.T) {
	const target = "![图](pic.png \"保持\")"
	pic := protocol.Picture{Markup: target, TargetOffset: len("![图]"), Data: []byte{1}, Width: 160, Height: 80}
	for _, tc := range []struct {
		text string
		at   int
	}{
		{"**前** " + target + " 后", len("前 ")},
		{target + " 后", 0},
		{"前 " + target, len("前 ")},
		{target, -1},
		{target + target, -1},
		{"前 ![图](else.png) 后", -1},
		{"前 ![图](https://test.invalid/a.png) 后", -1},
	} {
		p := canvasPanel(t, tc.text)
		p.doc.Pictures = []protocol.Picture{pic}
		b := p.doc.Blocks[0]
		in, ok := p.flowPicture(b, b.Text)
		if ok != (tc.at >= 0) || ok && (in.at != tc.at || in.w != 160 || in.h != 80 || in.index != 0) {
			t.Errorf("%q inline=%+v ok=%v", tc.text, in, ok)
		}
		if ok && p.pictureHeight(b) != 0 {
			t.Fatal("duplicate picture before inline content")
		}
	}
}
func TestInlinePictureDraftAndLimits(t *testing.T) {
	const src = "**前** ![图](pic.png) 后"
	p := canvasPanel(t, src)
	pic := protocol.Picture{Markup: "![图](pic.png)", TargetOffset: len("![图]"), Data: []byte{1}, Width: 440, Height: 220}
	p.doc.Pictures = []protocol.Picture{pic}
	b := p.doc.Blocks[0]
	for _, tc := range []struct {
		text string
		at   int
	}{
		{"文本前 图 后", len("文本前 ")},
		{"前 拼音 后", len("前 ")},
		{"前 图 后文", len("前 ")},
		{"前 图 后\n文本", -1},
	} {
		in, ok := p.flowPicture(b, tc.text)
		if ok != (tc.at >= 0) || ok && (in.at != tc.at || in.w != 224 || in.h != 112) {
			t.Errorf("%q inline=%+v ok=%v", tc.text, in, ok)
		}
	}
	p.doc.Pictures[0].Data = nil
	if _, ok := p.flowPicture(b, b.Text); ok {
		t.Fatal("missing picture must retain visible text")
	}
}
