package editorhost

import (
	"strings"
	"testing"
)

func TestCanvasEdits(t *testing.T) {
	for _, tt := range []struct {
		src  string
		c    Change
		want string
	}{
		{"- 中文\n", Change{Action: "**", End: 6}, "- **中文**\n"},
		{"> hello\n", Change{Action: "*", End: 5}, "> *hello*\n"},
		{"- hello\n", Change{Action: "body"}, "hello\n"},
		{"> hello\n", Change{Action: "h2"}, "## hello\n"},
		{"- hello\n", Change{Action: "link", Text: "https://example.org", End: 5}, "- [hello](https://example.org)\n"},
		{"# A\r\n\r\n中文\r\n", Change{Index: 1, Action: "before", Text: "B"}, "# A\r\n\r\nB\r\n\r\n中文\r\n"},
		{"one\n\ntwo\n", Change{Action: "after", Text: "new"}, "one\n\nnew\n\ntwo\n"},
		{"one\n\ntwo\n", Change{Action: "down"}, "two\n\none\n"},
		{"one\n\ntwo\n", Change{Index: 1, Action: "up"}, "two\n\none\n"},
		{"one\n\ntwo\n\nthree\n", Change{Index: 1, Action: "delete"}, "one\n\nthree\n"},
		{"| A | B |\n|---|---|\n| a | b |\n", Change{Action: "cell", Row: 1, Column: 1, Text: "中|文"}, "| A | B |\n|---|---|\n| a | 中\\|文 |\n"},
		{"前 ![图](img.png) 后\n", Change{Text: "改 ![图](img.png) 后"}, "改 ![图](img.png) 后\n"},
	} {
		t.Run(tt.c.Action+tt.src, func(t *testing.T) {
			b := Buffer{Source: tt.src}
			e, err := b.Change(tt.c)
			if err != nil || e.Next != tt.want || b.Source[:e.From]+e.Text+b.Source[e.To:] != tt.want {
				t.Fatalf("got %q %v, want %q", e.Next, err, tt.want)
			}
		})
	}
}
func TestCanvasRejectsUnsafeEdits(t *testing.T) {
	for _, c := range []Change{{Action: "link", Text: "javascript:alert", End: 3}, {Action: "link", Text: "https://example.org", End: 1}, {Action: "cell", Row: -1}, {Action: "up"}, {Action: "down"}, {Action: "before", Text: "   "}, {Action: "delete", Index: -1}} {
		if _, err := (Buffer{Source: "中文\n"}).Change(c); err == nil {
			t.Fatal(c)
		}
	}
}
func TestCanvasLongDocument(t *testing.T) {
	b := Buffer{Source: strings.Repeat("one\n\n", 300) + "**尾段**\n"}
	rows, err := b.Canvas(false)
	if err != nil || len(rows) != 301 || rows[300].Text != "尾段" || len(rows[300].Styles) != 1 {
		t.Fatal(len(rows), err)
	}
}

func TestCanvasStyledContainersRemainEditable(t *testing.T) {
	for _, src := range []string{"- 中文\n", "> 中文\n", "## 中文\n"} {
		e, err := (Buffer{Source: src}).Change(Change{Action: "**", End: 6})
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		b := Buffer{Source: e.Next}
		rows, err := b.Canvas(false)
		if err != nil || len(rows) != 1 || !rows[0].Editable || rows[0].Text != "中文" {
			t.Errorf("lost visible text %q: %+v %v", e.Next, rows, err)
			continue
		}
		edit, editErr := b.Change(Change{Text: "换字"})
		if editErr != nil || edit.Next != strings.Replace(e.Next, "中文", "换字", 1) {
			t.Errorf("typing in %q: %q %v", e.Next, edit.Next, editErr)
		}
		undo, err := b.Change(Change{Action: "**", End: 6})
		if err != nil || undo.Next != src {
			t.Errorf("cannot toggle off %q: %+v %v", src, undo, err)
		}
	}
}
func TestMiddleListItemToBody(t *testing.T) {
	b := Buffer{Source: "- one\n- two\n- three\n"}
	e, err := b.Change(Change{Action: "body", Index: 1})
	if err != nil || e.Next != "- one\n\ntwo\n- three\n" {
		t.Fatal(e.Next, err)
	}
}
