package editorhost

import (
	"strings"
	"testing"
)

func TestWritingAtStyleBoundary(t *testing.T) {
	const tail = "\r\n\r\n第二段😀\n"
	for _, tt := range []struct{ source, text, want string }{
		{"欢迎 **中文写作**", "欢迎 中文写作新", "欢迎 **中文写作**新"},
		{"欢迎 **中文写作**", "欢迎 中文新写作", "欢迎 **中文新写作**"},
		{"欢迎 **中文写作**", "欢迎 中文新", "欢迎 **中文新**"},
		{"欢迎 **中文写作**", "欢迎 新", "欢迎 **新**"},
		{"## 中文标题", "中文标题新", "## 中文标题新"},
		{"## **中文标题**", "中文标题新", "## **中文标题**新"},
		{"*中文*", "中文新", "*中文*新"},
		{"~~中文~~", "中文新", "~~中文~~新"},
		{"`中文`", "中文新", "`中文`新"},
		{"[中文](a.md)", "中文新", "[中文](a.md)新"},
		{"- **中文**", "中文新", "- **中文**新"},
		{"> **中文**", "中文新", "> **中文**新"},
	} {
		t.Run(tt.source+tt.text, func(t *testing.T) {
			b := Buffer{Source: "\ufeff" + tt.source + tail}
			e, err := b.Change(Change{Text: tt.text, Start: len(tt.text), End: len(tt.text)})
			want := "\ufeff" + tt.want + tail
			if err != nil || e.Next != want || b.Source[:e.From]+e.Text+b.Source[e.To:] != want {
				t.Fatalf("got %q (%v), want %q", e.Next, err, want)
			}
		})
	}
}

func TestStyleEndRetainsProjection(t *testing.T) {
	for _, src := range []string{"中文 **中文**", "__中文__", "==中文==", "- **中文**", "> **中文**", "## **中文**", "[中文](a.md)"} {
		b := Buffer{Source: src + "\n\n尾声\n"}
		rows, err := b.Canvas(false)
		if err != nil || len(rows) != 2 || !rows[0].Editable {
			t.Fatal(src, err, rows)
		}
		text := rows[0].Text + "新"
		e, err := b.Change(Change{Text: text, Start: len(text), End: len(text)})
		if err != nil {
			t.Errorf("%s append: %v", src, err)
			continue
		}
		after, err := (Buffer{Source: e.Next}).Canvas(false)
		if err != nil || len(after) != 2 || after[0].Text != text || len(after[0].Styles) != 1 || !after[0].Editable {
			t.Errorf("%q -> %q rows %+v => %+v err=%v", src, e.Next, rows, after, err)
		}
	}
}

func TestTypingRepeatedCharacterWithinStyle(t *testing.T) {
	b := Buffer{Source: "**一一**"}
	e, err := b.Change(Change{Text: "一一一", Start: len("一一"), End: len("一一")})
	if err != nil || e.Next != "**一一一**" {
		t.Fatalf("got %q (%v)", e.Next, err)
	}
}

func TestUndoStyleEndInsertion(t *testing.T) {
	for _, src := range []string{"欢迎 **中文**", "**中文**", "__中文__", "==中文==", "- **中文**", "> **中文**", "## **中文**", "[中文](a.md)"} {
		b := Buffer{Source: src + "\n\n尾声\n"}
		rows, err := b.Canvas(false)
		if err != nil || len(rows) != 2 || !rows[0].Editable {
			t.Fatal(err, rows)
		}
		base := rows[0].Text
		e, err := b.Change(Change{Text: base + "新", Start: len(base + "新"), End: len(base + "新")})
		if err != nil {
			t.Fatalf("append: %s %v", src, err)
		}
		back, err := (Buffer{Source: e.Next}).Change(Change{Text: base, Start: len(base), End: len(base)})
		if err != nil || back.Next != b.Source {
			t.Errorf("%s -> %s undo: %q (%v)", src, e.Next, back.Next, err)
		}
	}
}

func TestStyledListAndQuoteReturn(t *testing.T) {
	for _, prefix := range []string{"- ", "> "} {
		src := prefix + "**中文**" + "\r\n\r\n末尾\n"
		text := "中文\n新"
		e, err := (Buffer{Source: src}).Change(Change{Text: text, Start: len(text), End: len(text)})
		if err != nil || e.Next != prefix+"**中文**\r\n"+prefix+"新\r\n\r\n末尾\n" {
			t.Errorf("got %q %v", e.Next, err)
		}
	}
}

func TestStyledListAndQuoteContinuation(t *testing.T) {
	for _, prefix := range []string{"- ", "> "} {
		src := prefix + "**中文**" + "\r\n\r\n末尾\n"
		text := "中文\n"
		e, err := (Buffer{Source: src}).Change(Change{Text: text, Start: len(text), End: len(text)})
		if err != nil || e.Focus == nil {
			t.Fatalf("got %q %v", e.Next, err)
		}
		rows, err := (Buffer{Source: e.Next}).Canvas(false)
		if err != nil || e.Focus.Index < 0 || len(rows) <= e.Focus.Index || !rows[e.Focus.Index].Editable {
			t.Errorf("rows=%+v focus=%+v err=%v", rows, e.Focus, err)
			continue
		}
		next := rows[e.Focus.Index].Text + strings.Repeat("\n", e.Focus.Trailing) + "新"
		e, err = (Buffer{Source: e.Next}).Change(Change{Index: e.Focus.Index, Text: next, Start: len(next), End: len(next), Trailing: e.Focus.Trailing})
		if err != nil || e.Next != prefix+"**中文**\r\n"+prefix+"新\r\n\r\n末尾\n" {
			t.Errorf("got %q %v", e.Next, err)
		}
	}
}
