package editorhost

import (
	"strings"
	"testing"
)

func TestWritingInExistingParagraph(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, bom := range []string{"", "\ufeff"} {
			tail := "world" + nl + "\n> 保持😀\r\n"
			b := Buffer{Source: bom + "hello" + nl + nl + tail}
			for _, input := range []string{"hello\n", "hel\nlo", "hello\n\nnew", "", "**hello**", "use `x` ok", "[a](http://b.c)", "# hello", "- hello", "1. x"} {
				want := bom + strings.ReplaceAll(input, "\n", nl) + nl + nl + tail
				if input == "" {
					want = bom + tail
				}
				e, err := b.Change(Change{Index: 0, Text: input})
				if err != nil || e.Next != want || b.Source[:e.From]+e.Text+b.Source[e.To:] != want {
					t.Errorf("input %q: got %q (%v), want %q", input, e.Next, err, want)
				}
			}
		}
	}
}

func TestWritingContainers(t *testing.T) {
	for _, tc := range []struct{ src, input, want string }{
		{"# hello", "hel\nlo", "# hel\r\nlo"},
		{"> hello", "hel\nlo", "> hel\r\n> lo"},
		{"- hello", "hel\nlo", "- hel\r\n- lo"},
		{"1. hello", "hello\n", "1. hello\r\n2. "},
		{"- [x] hello", "hello\n", "- [x] hello\r\n- [ ] "},
		{"- ", "new", "- new"},
		{"- hello", "hello\nnew", "- hello\r\n- new"},
		{"> hello", "hello\nnew", "> hello\r\n> new"},
		{"**hello**", "hel\nlo", "**hel**\r\n\r\n**lo**"},
		{"```go\r\nhello\r\n```", "hel\nlo", "```go\r\nhel\r\nlo\r\n```"},
		{"**hello**", "", ""},
		{"😀hello", "😀hel\nlo", "😀hel\r\nlo"},
		{"abc\r\ndef", "abc\ndef\nghi", "abc\r\ndef\r\nghi"},
	} {
		b := Buffer{Source: tc.src + "\r\n\r\nworld\n"}
		e, err := b.Change(Change{Text: tc.input})
		want := tc.want + "\r\n\r\nworld\n"
		if tc.input == "" {
			want = "world\n"
		}
		if err != nil || e.Next != want {
			t.Errorf("%q + %q => %q %v, want %q", tc.src, tc.input, e.Next, err, want)
		}
	}
}

func TestWritingFocus(t *testing.T) {
	for _, tc := range []struct {
		src, input             string
		index, caret, trailing int
	}{
		{"hello", "hello\n", 0, 6, 1},
		{"hello", "hello\n\n", 0, 7, 2},
		{"hello", "hello\n\nnew", 1, 3, 0},
		{"hello", "**hello**", 0, 5, 0},
		{"hello", "# hello", 0, 0, 0},
		{"hello", "[a](http://b.c)", 0, 1, 0},
		{"hello", "", 0, 0, 0},
		{"- hello", "hel\nlo", 1, 0, 0},
		{"- hello", "hello\n", 1, 0, 0},
		{"# hello", "hel\nlo", 1, 0, 0},
	} {
		b := Buffer{Source: tc.src + "\r\n\r\nworld\n"}
		e, err := b.Change(Change{Text: tc.input})
		f := e.Focus
		if err != nil || f == nil || f.Index != tc.index || f.Caret != tc.caret || f.Trailing != tc.trailing {
			t.Errorf("%q + %q => %q focus %+v err %v", tc.src, tc.input, e.Next, f, err)
		}
	}
}

func TestWritingContinuesAfterEnter(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, n := range []int{1, 2} {
			b := Buffer{Source: "hello" + nl + nl + "world" + nl}
			text := "hello" + strings.Repeat("\n", n)
			e, err := b.Change(Change{Text: text})
			if err != nil || e.Focus == nil {
				t.Fatal(e, err)
			}
			b.Source = e.Next
			e, err = b.Change(Change{Text: text + "新", Trailing: e.Focus.Trailing})
			if err != nil || e.Next != "hello"+strings.Repeat(nl, n)+"新"+nl+nl+"world"+nl {
				t.Errorf("got %q %v", e.Next, err)
			}
		}
	}
}

func TestWritingDoesNotSwallowTail(t *testing.T) {
	for _, tc := range []Change{{Text: "```go\nunclosed"}, {Text: "<script>bad"}, {Text: "x", Trailing: 3}, {Text: "x", Trailing: -1}, {Text: "x", Trailing: MaxInput + 1}} {
		if e, err := (Buffer{Source: "hello\n\nworld\n"}).Change(tc); err == nil {
			t.Errorf("unsafe %+v -> %q", tc, e.Next)
		}
	}
}

func TestWritingDeleteAndResume(t *testing.T) {
	for _, tc := range []struct {
		src   string
		index int
		want  string
	}{
		{"\ufeffhello\r\n", 0, "\ufeff"},
		{"A\n\nB\n\nC\n", 1, "A\n\nC\n"},
		{"A\n\nB\n", 1, "A\n"},
		{"A\n\nB", 1, "A"},
		{"A\r\n\nB\n", 1, "A\r\n"},
		{"A\r\n\r\nB\r\nC\r\n\r\nD", 1, "A\r\n\r\nD"},
	} {
		b := Buffer{Source: tc.src}
		e, err := b.Change(Change{Index: tc.index, Text: ""})
		if err != nil || e.Next != tc.want {
			t.Errorf("%q: %q %v, want %q", tc.src, e.Next, err, tc.want)
		}
		if tc.want == "\ufeff" {
			b.Source = e.Next
			e, err = b.Change(Change{Text: "新"})
			if err != nil || e.Next != "\ufeff新" {
				t.Errorf("%q %v", e.Next, err)
			}
		}
	}
}

func TestContinueAfterQuoteBreak(t *testing.T) {
	e, err := (Buffer{Source: "> hello\r\n\r\nworld\n"}).Change(Change{Text: "hello\n"})
	if err != nil || e.Focus == nil || e.Focus.Trailing != 1 {
		t.Fatal(e, err)
	}
	e, err = (Buffer{Source: e.Next}).Change(Change{Text: "hello\n新", Trailing: 1})
	if err != nil || e.Next != "> hello\r\n> 新\r\n\r\nworld\n" {
		t.Fatal(e, err)
	}
}

func TestWritingInEmptyDocument(t *testing.T) {
	for _, src := range []string{"", "\ufeff", "\ufeff\r\n"} {
		b := Buffer{Source: src}
		e, err := b.Change(Change{Text: "\n"})
		if err != nil || e.Focus == nil || e.Focus.Trailing != 1 {
			t.Fatal(e, err)
		}
		b.Source = e.Next
		e, err = b.Change(Change{Text: "\n新", Trailing: 1})
		if err != nil || e.Next != strings.TrimSuffix(src, "\r\n")+b.Newline()+"新"+strings.TrimPrefix(src, "\ufeff") {
			t.Fatal(e, err)
		}
	}
}

func TestWritingInNewListItem(t *testing.T) {
	for _, tc := range []struct{ first, second string }{{"- ", "- "}, {"1. ", "2. "}, {"- [x] ", "- [ ] "}} {
		for _, nl := range []string{"\n", "\r\n"} {
			src := tc.first + "hello" + nl + nl + "world\n"
			split, err := (Buffer{Source: src}).Change(Change{Text: "hello\n"})
			if err != nil || split.Focus == nil || split.Focus.Index != 1 {
				t.Fatalf("%q: %+v %v", src, split, err)
			}
			b := Buffer{Source: split.Next}
			e, err := b.Change(Change{Index: split.Focus.Index, Text: "新"})
			if err != nil || e.Next != tc.first+"hello"+nl+tc.second+"新"+nl+nl+"world\n" {
				t.Errorf("blocks=%+v got %q %v", b.Blocks(), e.Next, err)
			}
		}
	}
}
