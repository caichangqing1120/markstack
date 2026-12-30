package liststyle

import (
	"markstack/internal/markdownedit"
	"strings"
	"testing"
)

func outline(src string) Index { return Build(src, markdownedit.Parse([]byte(src))) }

func TestListGroupsUseParentsNotChildNumbers(t *testing.T) {
	src := "1. 早班\r\n   1. 问一\r\n   1. 问二\r\n1. 老街\r\n   1. 追问\r\n\r\n访谈结束。\r\n\r\n1. 夜班\r\n   1. 第一班\r\n"
	idx := outline(src)
	if len(idx.Groups) != 2 || len(idx.Items) != 7 {
		t.Fatalf("bad groups: %+v", idx)
	}
	for i, want := range []string{"1.", "1.1", "1.2", "2.", "2.1", "1.", "1.1"} {
		if got := idx.Marker(i, "ordered-dot"); got != want {
			t.Errorf("item %d=%q, want %q", i, got, want)
		}
	}
	if idx.Groups[1].Prior != 0 || idx.Next(1) != 3 {
		t.Fatalf("wrong continuation: %+v", idx)
	}
	if idx.At(strings.Index(src, "追问")) != 4 || idx.At(strings.Index(src, "访谈")) != -1 || idx.At(-1) != -1 {
		t.Fatal("caret not resolved")
	}
	if got := idx.Marker(4, "chinese"); got != "（一）" {
		t.Fatal(got)
	}
}

func TestListGroupsDoNotJumpAcrossSections(t *testing.T) {
	for _, barrier := range []string{"## 标题", "- [x] 已办", "* 清单", "> 引用", "---", "~~~\n1. literal\n~~~"} {
		idx := outline("5. A\n6. B\n\n" + barrier + "\n\n1. C")
		if len(idx.Groups) < 2 || idx.Next(len(idx.Groups)-1) != -1 {
			t.Errorf("crossed %q: %+v", barrier, idx)
		}
	}
	idx := outline("7) A\n8) B\n   1. child\n\n正文\n\n1. C")
	if idx.Next(1) != 9 {
		t.Fatalf("unexpected explicit start: %+v", idx)
	}
}

func TestListGroupHandlesEmptyAndMixedItems(t *testing.T) {
	idx := outline("1. A\n   - child\n   - next\n2. ")
	if len(idx.Items) != 4 || idx.Items[1].Ordered || idx.At(len("1. A\n   - child\n   - next\n2. ")) != 3 {
		t.Fatalf("%+v", idx)
	}
	if idx.Marker(3, "ordered-dot") != "2." {
		t.Fatal(idx)
	}
}
