package markdownedit

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// These fixtures check source bytes, including syntax hidden or normalized by
// the display parser. Losing a delimiter or using rendered offsets breaks them.
func TestInlineRangesSourceBytes(t *testing.T) {
	for _, tc := range []struct {
		input, kind, open, body, close string
	}{
		{"**粗体**", "strong", "**", "粗体", "**"},
		{"_斜体_", "emphasis", "_", "斜体", "_"},
		{"~~删除~~", "strike", "~~", "删除", "~~"},
		{"==高亮==", "highlight", "==", "高亮", "=="},
		{"`` code ` span ``", "code", "``", " code ` span ", "``"},
		{"`   `", "code", "`", "   ", "`"},
		{"[**标签**](other.md \"a ) title\")", "link", "[", "**标签**", "](other.md \"a ) title\")"},
		{"[](a(b)c)", "link", "[", "", "](a(b)c)"},
		{"![==图==](pic.png)", "image", "![", "==图==", "](pic.png)"},
		{"![](pic.png)", "image", "![", "", "](pic.png)"},
		{"$x^2$", "math", "$", "x^2", "$"},
		{"H~2~O", "subscript", "~", "2", "~"},
		{"x^2^", "superscript", "^", "2", "^"},
		{"<sub>二</sub>", "subscript", "<sub>", "二", "</sub>"},
		{"<sup>二</sup>", "superscript", "<sup>", "二", "</sup>"},
		{"<u>线</u>", "underline", "<u>", "线", "</u>"},
		{"**<https://example.com>**", "strong", "**", "<https://example.com>", "**"},
		{"<https://example.com>", "link", "<", "https://example.com", ">"},
		{"~~www.example.com~~", "strike", "~~", "www.example.com", "~~"},
		{"**[](other.md)**", "strong", "**", "[](other.md)", "**"},
		{"https://example.com", "link", "", "https://example.com", ""},
		{"www.example.com", "link", "", "www.example.com", ""},
		{"user@example.com", "link", "", "user@example.com", ""},
		{"(https://example.com)", "link", "", "https://example.com", ""},
	} {
		t.Run(tc.input, func(t *testing.T) {
			for _, prefix := range []string{"前文 ", "\xef\xbb\xbf# "} {
				input := []byte(prefix + tc.input + " 后文\r\n")
				original := bytes.Clone(input)
				ranges := ParseInlines(input)
				found := false
				for _, in := range ranges {
					if in.Kind != tc.kind || string(input[in.Content.Start:in.Content.End]) != tc.body {
						continue
					}
					found = true
					if string(input[in.MarkerOpen.Start:in.MarkerOpen.End]) != tc.open || string(input[in.MarkerClose.Start:in.MarkerClose.End]) != tc.close {
						t.Fatalf("wrong marker bytes: %+v in %q", in, input)
					}
					if in.Span.Start != in.MarkerOpen.Start || in.MarkerOpen.End != in.Content.Start || in.Content.End != in.MarkerClose.Start || in.MarkerClose.End != in.Span.End {
						t.Fatalf("ranges do not partition syntax: %+v", in)
					}
				}
				if !found {
					t.Fatalf("missing %s (%q): %+v", tc.kind, tc.body, ranges)
				}
				if !bytes.Equal(input, original) {
					t.Fatal("range extraction changed source bytes")
				}
			}
		})
	}
}

func FuzzInlineRangesPreserveSource(f *testing.F) {
	for _, input := range []string{
		"***nested*** [![alt](a.png)](a(b)c)",
		"==highlight== $x^2$ ~2~ <sup>x</sup>",
		"[a `]` b](a.md 'title )')\r\n\r\n[id]: a.md\r\n",
		"\xef\xbb\xbf# **中文**\r\n\r\n- [x] `a\r\nb`\r\n",
		"[![image][id]](other.md) [id][] [id]\n\n[id]: a.png\n",
	} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 8192 {
			t.Skip()
		}
		data := []byte(input)
		original := bytes.Clone(data)
		ranges := ParseInlines(data)
		previous := 0
		for _, in := range ranges {
			if in.Span.Start < previous || in.Span.End > len(data) || in.Span.Start != in.MarkerOpen.Start || in.MarkerOpen.End != in.Content.Start || in.Content.End != in.MarkerClose.Start || in.MarkerClose.End != in.Span.End || in.Span.Start > in.Content.Start || in.Content.Start > in.Content.End || in.Content.End > in.Span.End {
				t.Fatalf("out-of-order or invalid range in %q: %+v", input, in)
			}
			if utf8.ValidString(input) {
				for _, at := range []int{in.Span.Start, in.Content.Start, in.Content.End, in.Span.End} {
					if !utf8.Valid(data[:at]) {
						t.Fatalf("range splits a UTF-8 character: %+v", in)
					}
				}
			}
			previous = in.Span.Start
		}
		if !bytes.Equal(data, original) {
			t.Fatalf("inline extraction changed source for %q", input)
		}
	})
}

func TestInlineRangesNestedAndReferences(t *testing.T) {
	input := []byte("***nested*** [![alt](p.png)](a(b)c) [**ref**][id] [id][] [id]\r\n\r\n[id]: other.md\r\n")
	var got []string
	for _, in := range ParseInlines(input) {
		got = append(got, in.Kind+":"+string(input[in.Span.Start:in.Span.End]))
	}
	want := []string{"emphasis:***nested***", "strong:**nested**", "link:[![alt](p.png)](a(b)c)", "image:![alt](p.png)", "link:[**ref**][id]", "strong:**ref**", "link:[id][]", "link:[id]"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("nested source ranges\ngot  %q\nwant %q", got, want)
	}
}

func TestInlineRangesContainersAndOpaqueSyntax(t *testing.T) {
	input := []byte("---\r\ntitle: '**metadata**'\r\n---\r\n\r\n> [!NOTE]\r\n> ==note==\r\n\r\n- [ ] **task**\r\n\r\n| A | B |\r\n|---|---|\r\n| $x$ | ~2~ |\r\n\r\n```\r\n**opaque**\r\n```\r\n\r\n`**literal**` \\*plain\\*\r\n")
	var got []string
	for _, in := range ParseInlines(input) {
		got = append(got, in.Kind+":"+string(input[in.Content.Start:in.Content.End]))
	}
	want := []string{"highlight:note", "strong:task", "math:x", "subscript:2", "code:**literal**"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("container/opaque ranges got %q want %q", got, want)
	}
	for _, input := range [][]byte{nil, {0xff}, []byte("**unclosed $bad ==open\n")} {
		if ranges := ParseInlines(input); len(ranges) != 0 {
			t.Fatalf("unpaired/invalid input has inline ranges: %+v", ranges)
		}
	}
}

func TestInlineRangesMultilineAndEscapedLinks(t *testing.T) {
	for _, input := range []string{
		"[a\\]b](a\\(b\\).md)",
		"[a `]` b](<other.md> 'title )')",
		"[a\r\nb](other.md\r\n \"title\")",
		"` a\r\nb `",
		"**a\r\nb**",
	} {
		ranges := ParseInlines([]byte(input))
		wantCount := 1
		if strings.Contains(input, "`]`") {
			wantCount = 2 // Both the enclosing link and its inline code label.
		}
		if len(ranges) != wantCount {
			t.Fatalf("missing multiline/escaped range in %q: %+v", input, ranges)
		}
		in := ranges[0]
		if in.Span != (Span{0, len(input)}) {
			t.Fatalf("wrong full source range in %q: %+v", input, in)
		}
		if strings.HasPrefix(input, "[") && string([]byte(input)[in.MarkerClose.Start:in.MarkerClose.Start+2]) != "](" {
			t.Fatalf("escaped bracket or code ended link early: %+v", in)
		}
	}
}
