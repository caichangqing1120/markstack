package editorhost

import (
	"errors"
	"strings"
	"testing"
)

func TestHostTextCoordinates(t *testing.T) {
	s := "\ufeff甲\r\n😀中文\r\nnext"
	for _, tc := range []struct {
		at   int
		want Position
	}{
		{0, Position{1, 1}}, {6, Position{1, 3}}, {8, Position{2, 1}}, {12, Position{2, 3}}, {15, Position{2, 4}}, {len(s), Position{3, 5}},
	} {
		pos, err := position(s, tc.at)
		if err != nil || pos != tc.want {
			t.Fatalf("position(%d)=%v %v", tc.at, pos, err)
		}
	}
	for _, at := range []int{-1, 1, 7, 10, len(s) + 1} {
		if _, err := position(s, at); !errors.Is(err, ErrInvalidRange) {
			t.Fatalf("accepted %d", at)
		}
	}
}

func TestHostCoordinatesTreatBareCRAsOneColumn(t *testing.T) {
	const before = "😀\r甲\r\n\n"
	for _, point := range []struct {
		off int
		pos Position
	}{
		{len("😀\r"), Position{1, 4}},
		{len("😀\r甲"), Position{1, 5}},
		{len(before), Position{3, 1}},
	} {
		if got, err := position(before, point.off); err != nil || got != point.pos {
			t.Errorf("offset %d got %v, %v, want %v", point.off, got, err, point.pos)
		}
	}
	source := before + "- [ ] 原文\n# 后一行别动\r\n"
	b := Buffer{Source: source}
	for i, part := range b.Blocks() {
		if !part.Task {
			continue
		}
		e, err := b.Change(Change{Index: i, Action: "task"})
		if err != nil || e.Start != (Position{3, 4}) || e.End != (Position{3, 5}) ||
			e.Next != strings.Replace(source, "[ ]", "[x]", 1) {
			t.Fatalf("unexpected task edit %+v %v", e, err)
		}
		return
	}
	t.Fatal("no task block")
}

func TestMarkStackVisibleTextEditsPreserveOtherBytes(t *testing.T) {
	const source = "# 标题\r\n\r\n😀中文 **加粗** [链接](a.md)\r\n\r\n> 末尾\r\n"
	b := Buffer{Source: source}
	pieces := b.Blocks()
	if len(pieces) != 3 || pieces[1].Text != "😀中文 加粗 链接" || !pieces[1].Editable {
		t.Fatalf("%+v", pieces)
	}
	edit, err := b.Change(Change{Index: 1, Text: "😀新文 加粗 链接"})
	if err != nil {
		t.Fatal(err)
	}
	if edit.Start != (Position{3, 3}) || edit.End != (Position{3, 4}) || edit.Text != "新" || edit.Next != strings.Replace(source, "中文", "新文", 1) {
		t.Fatalf("%+v", edit)
	}
}

func TestCheckedActionsPreserveSyntax(t *testing.T) {
	const source = "## 计划\n\n- [ ] 读文档\n\n你好 world\n"
	b := Buffer{Source: source}
	for _, tc := range []struct {
		change Change
		want   string
	}{
		{Change{Index: 0, Text: "明天"}, "## 明天\n\n- [ ] 读文档\n\n你好 world\n"},
		{Change{Index: 1, Action: "task"}, "## 计划\n\n- [x] 读文档\n\n你好 world\n"},
		{Change{Index: 2, Action: "**", Start: 0, End: 6}, "## 计划\n\n- [ ] 读文档\n\n**你好** world\n"},
	} {
		e, err := b.Change(tc.change)
		if err != nil || e.Next != tc.want {
			t.Fatalf("%+v got %q %v", tc.change, e.Next, err)
		}
	}
	for _, bad := range []Change{{Index: -1}, {Index: 5}, {Index: 0, Action: "task"}, {Index: 2, Action: "**", Start: 1, End: 6}, {Index: 2, Text: "\x00"}, {Index: 2, Text: "\xff"}, {Index: 2, Action: "?"}, {Index: 2, Text: strings.Repeat("a", 65537)}} {
		if _, err := b.Change(bad); err == nil {
			t.Errorf("accepted %d %s", bad.Index, bad.Action)
		}
	}
}

func TestNoSplitOrPartialOversizeEdits(t *testing.T) {
	b := Buffer{Source: strings.Repeat("a", 65537) + "\n\n小段落"}
	blocks := b.Blocks()
	if len(blocks) != 2 || blocks[0].Editable || !blocks[1].Editable {
		t.Fatalf("wrong eligibility")
	}
	if _, err := b.Change(Change{Index: 0, Text: "short"}); err == nil {
		t.Fatal("replaced oversized block")
	}
	b = Buffer{Source: ""}
	if len(b.Blocks()) != 1 {
		t.Fatal("empty file has no writing area")
	}
	e, err := b.Change(Change{Text: "第一行"})
	if err != nil || e.Next != "第一行" {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestStructureAndParagraphAppend(t *testing.T) {
	const initial = "# 开始\r\n\r\n一段 **文字**\r\n"
	b := Buffer{Source: initial, LineEnding: "crlf"}
	for _, tc := range []struct{ action, prefix string }{{"h1", "# "}, {"h2", "## "}, {"quote", "> "}, {"bullet", "- "}, {"todo", "- [ ] "}} {
		e, err := b.Change(Change{Index: 1, Action: tc.action})
		if err != nil || e.Next != strings.Replace(initial, "一段", tc.prefix+"一段", 1) {
			t.Errorf("%s: %q %v", tc.action, e.Next, err)
		}
	}
	e, err := b.Change(Change{Index: 0, Action: "body"})
	if err != nil || e.Next != strings.TrimPrefix(initial, "# ") {
		t.Fatalf("paragraph %q %v", e.Next, err)
	}
	for _, tc := range []struct{ source, want string }{
		{"# A", "# A\n\n末尾"}, {"# A\n", "# A\n\n末尾\n"}, {initial, initial + "\r\n末尾\r\n"}, {"# A\r\n\r\n", "# A\r\n\r\n末尾\r\n"},
	} {
		e, err := (Buffer{Source: tc.source}).Change(Change{Action: "append", Text: "末尾"})
		if err != nil || e.Next != tc.want || e.From != len(tc.source) || e.To != len(tc.source) {
			t.Errorf("append %#v %v", e, err)
		}
	}
}

func TestMixedLineEndingAppendUsesFirstSeparator(t *testing.T) {
	for _, pair := range [][2]string{{"one\ntwo\r\nend", "\n"}, {"one\r\ntwo\nend", "\r\n"}} {
		b := Buffer{Source: pair[0]}
		e, err := b.Change(Change{Action: "append", Text: "三"})
		if err != nil || e.Next != pair[0]+pair[1]+pair[1]+"三" {
			t.Fatalf("unexpected line separator: %q %v", e.Next, err)
		}
	}
}
