package chromestate

import "testing"

func TestPaletteSearchScoresWordBoundariesAndAdjacentRunes(t *testing.T) {
	if PaletteScore(nil, "text") != 0 || PaletteScore([]rune("不存在"), "text") != 0 {
		t.Fatal("unexpected match")
	}
	if PaletteScore([]rune("md"), "MD") <= PaletteScore([]rune("md"), "aMarkdown") {
		t.Fatal("boundary and adjacency lost")
	}
	if PaletteScore([]rune("笔记"), "最近笔记") <= 0 {
		t.Fatal("CJK query missed")
	}
}
