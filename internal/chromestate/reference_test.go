package chromestate

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReferenceAnchorRebase(t *testing.T) {
	before := "# 前言\r\n\r\n## 参考答案\r\n\r\n第十八题\r\n"
	for _, tc := range []struct {
		next, want string
		lost       bool
	}{
		{strings.Repeat("上方新增\r\n", 20) + before, "## 参考答案", false},
		{strings.Replace(before, "前言", "序", 1), "## 参考答案", false},
		{strings.Replace(before, "## 参考答案\r\n\r\n", "", 1), "第十八题", true},
		{before + "新段落", "## 参考答案", false},
		{"", "", true},
	} {
		a := ReferenceAnchor{Byte: strings.Index(before, "##"), Fraction: .25}
		if lost := a.Rebase(before, tc.next); lost != tc.lost || !strings.HasPrefix(tc.next[a.Byte:], tc.want) || !utf8.ValidString(tc.next[:a.Byte]) {
			t.Errorf("rebase to %q: got %+v lost %v", tc.next, a, lost)
		}
	}
}
func TestReferenceGeometry(t *testing.T) {
	var layout ReferenceLayout
	g := layout.Geometry(1000, 640)
	if g.Stacked || g.Divider != 500 || g.MainStart != 0 || g.RefStart <= 500 {
		t.Fatalf("wide: %+v", g)
	}
	layout.Resize(g, -50)
	if got := layout.Geometry(1000, 640).Divider; got < 300 || got >= 500 {
		t.Fatalf("drag %v", got)
	}
	narrow := layout.Geometry(470, 380)
	if !narrow.Stacked || narrow.MainSize < 100 || narrow.RefSize < 100 || narrow.RefStart+narrow.RefSize != 380 {
		t.Fatalf("narrow: %+v", narrow)
	}
	layout.Leading = true
	if back := layout.Geometry(1000, 640); back.MainStart <= 0 || back.RefStart != 0 || back.Divider >= 500 {
		t.Fatalf("leading: %+v", back)
	}
	layout.Stacked = true
	if !layout.Geometry(1600, 600).Stacked {
		t.Fatal("lost user layout")
	}
}
