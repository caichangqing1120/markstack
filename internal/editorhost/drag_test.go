package editorhost

import "testing"

func TestReplaceAcrossParagraphs(t *testing.T) {
	for _, tc := range []struct {
		src, want  string
		last, a, z int
	}{
		{"\ufeff**中文**正文\r\n\r\n下一**段落**\n\n保留\n", "\ufeff**中文**新**段落**\n\n保留\n", 1, 6, 6},
		{"中文正文\r\n\r\n中段\r\n\r\n下一段落\n\n保留", "中文新段落\n\n保留", 2, 6, 6},
		{"😀test\n\nhello", "😀新llo", 1, 4, 2},
	} {
		b := Buffer{Source: tc.src}
		e, err := b.Change(Change{Index: 0, Last: tc.last, Start: tc.a, End: tc.z, Text: "新", Action: "selection"})
		if err != nil || e.Next != tc.want || tc.src[:e.From]+e.Text+tc.src[e.To:] != tc.want {
			t.Errorf("edit %+v err %v want %q", e, err, tc.want)
		}
	}
}
func TestRejectUnsafeParagraphSelections(t *testing.T) {
	for _, c := range []Change{
		{Index: 0, Last: 1, Start: 1, End: 0}, {Index: 0, Last: 0}, {Index: 0, Last: 5}, {Index: 0, Last: 1, End: 20}, {Index: 0, Last: 2, End: 0},
	} {
		c.Action = "selection"
		c.Text = "新"
		if _, err := (Buffer{Source: "中文\n\n正文\n\n![图](test.png)"}).Change(c); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestReplaceAcrossStructuredBlocks(t *testing.T) {
	for _, tc := range []struct {
		src, want  string
		last, a, z int
	}{
		{"\ufeff# 中文标题\r\n\r\n下文段落\r\n\r\n保留", "\ufeff# 中文新段落\r\n\r\n保留", 1, 6, 6},
		{"- 中文列表\n- 下文条目\n- 保留", "- 中文新条目\n- 保留", 1, 6, 6},
		{"7. 中文列表\n8. 下文条目\n9. 保留", "7. 中文新条目\n9. 保留", 1, 6, 6},
		{"- [x] 中文列表\n- [ ] 下文条目\n- [ ] 保留", "- [x] 中文新条目\n- [ ] 保留", 1, 6, 6},
		{"中文正文\n\n# 中间标题\n\n- 下文条目\n\n保留", "中文新条目\n\n保留", 2, 6, 6},
		{"> 中文引用\n\n下文段落\n\n保留", "> 中文新段落\n\n保留", 1, 6, 6},
		{"# 中文\n\n- 文字", "# 新", 1, 0, 6},
		{"**中文**\n\n**下文**", "**中**新**文**", 1, 3, 3},
		{"- **中文**\n- **下文**", "- **中**新**文**", 1, 3, 3},
		{"😀test\r\n\r\n# hello", "😀新llo", 1, 4, 2},
	} {
		b := Buffer{Source: tc.src}
		e, err := b.Change(Change{Index: 0, Last: tc.last, Start: tc.a, End: tc.z, Action: "selection", Text: "新"})
		if err != nil || e.Next != tc.want || tc.src[:e.From]+e.Text+tc.src[e.To:] != tc.want || e.Focus == nil || e.Focus.Caret != tc.a+3 {
			t.Errorf("src %q -> %+v err %v want %q", tc.src, e, err, tc.want)
		}
	}
}

func TestDeleteWholeStructuredSelection(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"\ufeff# 中文\r\n\r\n- 文字\r\n\r\n保留", "\ufeff\r\n\r\n保留"},
		{"- 中文\n- 文字\n- 保留", "\n- 保留"},
		{"> 中文\n\n文字", ""},
	} {
		e, err := (Buffer{Source: tc.src}).Change(Change{Index: 0, Last: 1, Start: 0, End: 6, Action: "selection"})
		if err != nil || e.Next != tc.want {
			t.Errorf("src %q -> %q err %v want %q", tc.src, e.Next, err, tc.want)
		}
	}
}

func TestRejectUnsafeStructuredSelections(t *testing.T) {
	for _, src := range []string{"aa\n\n- bb\n  - child", "- aa\n  - nested\n- end", "aa\n\n> $x$", "aa\n\n# ![photo](p.jpg)", "aa\n\n[ref]: https://example.com\n\nbb", "aa\n\n<!-- secret -->\n\n- bb", "aa\n\nHeading\n===\n\nend", "aa\n\n- bb\n\n    keep paragraph"} {
		b := Buffer{Source: src}
		if e, err := b.Change(Change{Index: 0, Last: 1, Start: 1, End: 1, Action: "selection", Text: "新"}); err == nil {
			t.Errorf("unsafe edit %q -> %q", src, e.Next)
		}
	}
}
