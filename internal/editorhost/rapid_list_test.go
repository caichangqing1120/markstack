package editorhost

import (
	"strings"
	"testing"
)

func TestListRapidInput(t *testing.T) {
	for _, tc := range []struct {
		name, src, input, want string
		row, focus, caret      int
	}{
		{"typed before enter", "- 1", "1123\nesa", "- 1123\n- esa", 0, 1, 3},
		{"new empty item", "- a\n- ", "1123\n", "- a\n- 1123\n- ", 1, 2, 0},
		{"two returns", "- 1123", "1123\nesa\n余", "- 1123\n- esa\n- 余", 0, 2, 3},
		{"ordered", "9) 1", "1123\nesa\n余", "9) 1123\n10) esa\n11) 余", 0, 2, 3},
		{"task", "- [x] 1", "1123\nesa\n余", "- [x] 1123\n- [ ] esa\n- [ ] 余", 0, 2, 3},
		{"parent", "- a\n  - 子\n- b", "a1\nesa", "- a1\n  - 子\n- esa\n- b", 0, 2, 3},
		{"nested", "- a\n  + x\n- b", "x1\nesa", "- a\n  + x1\n  + esa\n- b", 1, 2, 3},
		{"middle", "- abc", "a😀\n中bc", "- a😀\n- 中bc", 0, 1, 3},
		{"double enter exits", "- 1123", "1123\n\n正文", "- 1123\n\n正文", 0, 1, 6},
		{"nested enter outdents", "- a\n  + x", "x\n\n新", "- a\n  + x\n- 新", 1, 2, 3},
	} {
		for _, nl := range []string{"\n", "\r\n"} {
			t.Run(tc.name, func(t *testing.T) {
				normalize := func(text string) string {
					return "\ufeff# 标题" + nl + nl + strings.ReplaceAll(text, "\n", nl) + nl + nl + "末尾\n"
				}
				b := Buffer{Source: normalize(tc.src)}
				e, err := b.Change(Change{Index: tc.row + 1, Text: tc.input})
				if err != nil || e.Next != normalize(tc.want) || e.Focus == nil || e.Focus.Index != tc.focus+1 || e.Focus.Caret != tc.caret || e.Focus.Trailing != 0 {
					t.Fatalf("got %q, focus %+v err=%v, want %q", e.Next, e.Focus, err, normalize(tc.want))
				}
				if got := b.Source[:e.From] + e.Text + b.Source[e.To:]; got != e.Next {
					t.Fatalf("non-atomic patch %q", got)
				}
			})
		}
	}
}

// Incoming Markdown can already contain the correct markers. Keep unrelated
// formatting and blank lines in the pasted text.
func TestListPasteMarkdown(t *testing.T) {
	b := Buffer{Source: "- foo\n\n正文\n"}
	for _, text := range []string{"foo\n- one\n- two", "foo\n1. one\n2. two", "foo\n- [ ] one\n- [x] two", "foo\n\n标题\n正文"} {
		e, err := b.Change(Change{Text: text})
		if err != nil || e.Next != "- "+text+"\n\n正文\n" {
			t.Errorf("paste %q -> %q err %v", text, e.Next, err)
		}
	}
}

func BenchmarkListPaste(b *testing.B) {
	buf := Buffer{Source: "- foo\n\n正文\n"}
	text := "foo" + strings.Repeat("\n中文", 64)
	for b.Loop() {
		e, err := buf.Change(Change{Text: text})
		if err != nil || e.Next != "- foo"+strings.Repeat("\n- 中文", 64)+"\n\n正文\n" {
			b.Fatalf("unexpected %q, err=%v", e.Next, err)
		}
	}
}

func TestExitSingleListAndContinue(t *testing.T) {
	for _, src := range []string{"- ", "\ufeff- ", "- \n", "- \r\n"} {
		b := Buffer{Source: src}
		exit, err := b.Change(Change{Text: "\n", Start: 1, End: 1})
		if err != nil || exit.Focus == nil || exit.Focus.Trailing != 0 || exit.Focus.Caret != 0 {
			t.Errorf("%q exit: %q focus=%+v err=%v", src, exit.Next, exit.Focus, err)
			continue
		}
		e, err := (Buffer{Source: exit.Next}).Change(Change{Index: exit.Focus.Index, Trailing: exit.Focus.Trailing, Text: "续写"})
		want := strings.Replace(src, "- ", "续写", 1)
		if err != nil || e.Next != want {
			t.Errorf("after exit %q -> %q err=%v want=%q", src, e.Next, err, want)
		}
	}
}

func TestStartingList(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, c := range []struct {
			src, text, want     string
			index, focus, caret int
		}{
			{"", "- 1123\nesa", "- 1123\n- esa", 0, 1, 3},
			{"", "1. 1123\nesa", "1. 1123\n2. esa", 0, 1, 3},
			{"old", "- 1123\n", "- 1123\n- ", 0, 1, 0},
			{"- ", "- one\n- two", "- one\n- two", 0, 1, 3},
			{"- 1123\n  + 新", "新\n下一个\n\n第三", "- 1123\n  + 新\n  + 下一个\n- 第三", 1, 3, 6},
			{"- 1123\n  + 新", "新\n下一个\n\n", "- 1123\n  + 新\n  + 下一个\n- ", 1, 3, 0},
		} {
			norm := func(s string) string { return "\ufeff" + strings.ReplaceAll(s, "\n", nl) + nl }
			b := Buffer{Source: norm(c.src)}
			e, err := b.Change(Change{Index: c.index, Text: c.text, Start: len(c.text), End: len(c.text)})
			if err != nil || e.Next != norm(c.want) || e.Focus == nil || e.Focus.Index != c.focus || e.Focus.Caret != c.caret {
				t.Errorf("before %q text %q got %q focus=%+v err=%v want %q", b.Source, c.text, e.Next, e.Focus, err, norm(c.want))
			}
		}
	}
}
