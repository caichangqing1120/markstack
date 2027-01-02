package markdownview

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"
)

func TestOutlineOwnsHeadingOffsetsWithoutRetainingBorrowedBlocks(t *testing.T) {
	source := "# One\r\n\r\n甲\r\n乙\r\n\r\n## Two\r\n\r\n# One\r\n"
	var parsed markdown.Document
	Parse(&parsed, source, false)
	var o Outline
	o.Rebuild(source, &parsed)
	if len(o.Entries) != 3 || o.Entries[0].Anchor == o.Entries[2].Anchor || o.Anchors[o.Entries[1].Anchor] != 1 {
		t.Fatal(o.Entries)
	}
	parsed.Parse("another document")
	a, b := o.FocusRange(strings.Index(source, "乙"))
	if source[a:b] != "甲\r\n乙" {
		t.Fatalf("focus span %q", source[a:b])
	}
	at := strings.Index(source, "甲")
	next := strings.Replace(source, "甲", "测试", 1)
	if !o.ApplyTypingShift(source, next, at, at+3, false) {
		t.Fatal("missed body edit")
	}
	if o.Entries[1].Start != strings.Index(next, "## Two") || o.Entries[1].End != strings.Index(next, "Two")+3 {
		t.Fatalf("byte offsets %+v", o.Entries)
	}
	a, b = o.FocusRange(strings.Index(next, "乙"))
	if next[a:b] != "测试\r\n乙" {
		t.Fatalf("stale focus %q", next[a:b])
	}
	o.Folded = map[string]bool{o.Entries[0].Anchor: true}
	if rows := o.VisibleRows("", nil); len(rows) != 2 || rows[1] != 2 {
		t.Fatal(rows)
	}
	if rows := o.VisibleRows("TWO", nil); len(rows) != 1 || rows[0] != 1 {
		t.Fatal(rows)
	}
}

func TestOutlineSetextAndFolds(t *testing.T) {
	before := "章一\n===\n\n段落\n\n## 章二\n\n另段"
	var o Outline
	o.Rebuild(before, nil)
	if len(o.Entries) != 2 || o.Entries[0].Level != 1 || o.Entries[0].Title != "章一" {
		t.Fatal(o.Entries)
	}
	sec := o.Section(0)
	if sec.End != len(before) || sec.Body <= 0 || !sec.Intersects(sec.Body, sec.Body, len(before)) {
		t.Fatal(sec)
	}
	shifted := MatchSectionFolds(before, "# 其他\n\n"+before, []int{0})
	if len(shifted) != 1 || shifted[0] != len("# 其他\n\n") {
		t.Fatal(shifted)
	}
}
