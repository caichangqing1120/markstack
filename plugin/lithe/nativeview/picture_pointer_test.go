//go:build litheplugin && cgo

package main

import (
	"testing"

	"markstack/internal/editorhost/protocol"
)

func TestPictureCaretAndPointerUseVisibleBytes(t *testing.T) {
	// The picture takes 160 logical pixels, with a 4px gap on each side.
	// Both edges denote exactly the same UTF-8 position in "前 图 后".
	v := visualLine{pictureX: 30, stops: []stop{{0, 5}, {3, 21}, {4, 26}, {4, 194}, {7, 210}, {8, 215}, {11, 231}}}
	r := richLine{lines: []visualLine{v}, lineHeight: 88}
	for _, tc := range []struct {
		x  float32
		at int
	}{
		{5, 0}, {21, 3}, {25, 4}, {75, 4}, {152, 4}, {194, 4}, {210, 7}, {215, 8}, {231, 11},
	} {
		if got := r.hitAt(tc.x, 44); got != tc.at {
			t.Errorf("x=%v hit %d, want %d", tc.x, got, tc.at)
		}
	}
	if v.offset(4) != 194 || v.offset(7) != 210 {
		t.Fatal("drag selection includes the bitmap instead of the alt text")
	}
}

func TestPictureExtentFollowsNativeWrap(t *testing.T) {
	const target = "![图](pic.png)"
	p := canvasPanel(t, "前 "+target+" 后")
	p.doc.Pictures = []protocol.Picture{{Markup: target, TargetOffset: len("![图]"), Data: []byte{1}, Width: 160, Height: 80}}
	b := p.doc.Blocks[0]
	line := &richLine{}
	p.rows = map[int]*writingRow{0: {rich: line}}
	if p.extent(0) != 88+rowGap || p.pictureSpace(0, b) != 0 {
		t.Fatalf("mixed paragraph height %f", p.extent(0))
	}
	// When wrapping moves the bitmap out of the text field, spacers must
	// count the standalone preview exactly once, including column spacing.
	line.stackPicture = true
	if p.extent(0) != 34+83+rowGap || p.pictureSpace(0, b) != 83 {
		t.Fatalf("wrapped paragraph height %f", p.extent(0))
	}
	line.stackPicture = false
	p.selectBlock(0)
	p.input("前 图 后\n文本", false, 15, 15)
	if p.pictureSpace(0, b) != 83 {
		t.Fatal("multiline editing hid the preview")
	}
	p.doc.Pictures = nil
	if p.pictureSpace(0, b) != 0 {
		t.Fatal("missing picture reserved empty space")
	}
}
