package markdownedit

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLocatorIncludesEditableSpacesAfterClosingMarker(t *testing.T) {
	const text = "**重点**  "
	l := NewLocator([]byte(text + "\r\n"))
	if got := l.Blocks[0].Visible; got != "重点  " {
		t.Fatalf("lost trailing spaces: %q", got)
	}
	if l.VisibleToSourceUpstream(0, len("重点")) != len("**重点") || l.VisibleToSource(0, len("重点")) != len("**重点**") || l.SourceToVisible(0, len(text)) != len("重点  ") {
		t.Fatal("trailing spaces broke inline affinity")
	}
}

func TestLocatorSourcePositions(t *testing.T) {
	for _, tc := range []struct {
		source, needle string
		kind           Kind
	}{
		{"# heading\n", "heading", Heading},
		{"- parent\n  - [x] child\n", "child", ListItem},
		{"> quote\n", "quote", Quote},
		{"> [!NOTE]\n> callout\n", "callout", Callout},
		{"| a | b |\n| - | - |\n| c | d |\n", "c", Table},
		{"```go\nbody\n```\n", "body", FencedCode},
		{"$$\nx+y\n$$\n", "x+y", FencedCode},
		{"---\ntitle: hidden\n---\n\nbody\n", "hidden", FrontMatter},
		{"<!-- hidden -->\n\nbody\n", "hidden", Raw},
		{"\xef\xbb\xbf# 中文\r\n\r\nbody\r\n", "中文", Heading},
	} {
		t.Run(tc.needle, func(t *testing.T) {
			l := NewLocator([]byte(tc.source))
			b := l.BlockAt(strings.Index(tc.source, tc.needle))
			if b < 0 || l.Blocks[b].Kind != tc.kind {
				t.Fatalf("BlockAt(%q)=%d blocks=%+v", tc.needle, b, l.Blocks)
			}
		})
	}
}

func TestLocatorInlineSpans(t *testing.T) {
	const source = "a **bold** *em* [link](url) `code` &amp; \\* end\n"
	l := NewLocator([]byte(source))
	if got := l.Blocks[0].Visible; got != "a bold em link code & * end" {
		t.Fatalf("visible=%q", got)
	}
	for _, token := range []string{"**bold**", "*em*", "[link](url)", "`code`"} {
		found := false
		for _, in := range l.Blocks[0].Inlines {
			if source[in.Span.Start:in.Span.End] == token {
				found = true
				if in.MarkerOpen.End != in.Content.Start || in.MarkerClose.Start != in.Content.End {
					t.Fatalf("invalid markers: %+v", in)
				}
			}
		}
		if !found {
			t.Errorf("missing inline %q: %+v", token, l.Blocks[0].Inlines)
		}
	}
	pos := strings.Index(source, "&amp;")
	if got := l.SourceToVisible(0, pos+3); got != 20 {
		t.Fatalf("entity interior=%d want 20", got)
	}
}

func TestLocatorVisibleRoundTrip(t *testing.T) {
	for _, source := range []string{"plain 中文\n", "# **bold** tail\n", "- [ ] task\n", "> quote\n", "a &amp; \\* &#20013;\n", "`code` and [link](url)\n", "one\r\ntwo\n", "\xef\xbb\xbf# BOM\r\n", "***nested*** [**label**](url)\n"} {
		l := NewLocator([]byte(source))
		for b, block := range l.Blocks {
			for v := 0; v <= len(block.Visible); v++ {
				if !utf8.ValidString(block.Visible[:v]) {
					continue
				}
				s := l.VisibleToSource(b, v)
				if got := l.SourceToVisible(b, s); got != v {
					t.Fatalf("%q block %d vis %d -> src %d -> vis %d", source, b, v, s, got)
				}
			}
		}
	}
}

func TestSelectionDirection(t *testing.T) {
	s := Selection{Anchor: 20, Head: 4, Affinity: Upstream, Card: -1}
	if a, b := s.Range(); a != 4 || b != 20 {
		t.Fatalf("range=%d,%d", a, b)
	}
}

func TestLocatorNestedMarkersAndAffinity(t *testing.T) {
	const source = "# ***nested*** [**label**](https://x/a(b)) and `` code ``\n"
	l := NewLocator([]byte(source))
	for _, token := range []string{"***nested***", "**nested**", "[**label**](https://x/a(b))", "**label**", "`` code ``"} {
		found := false
		for _, in := range l.Blocks[0].Inlines {
			if source[in.Span.Start:in.Span.End] == token {
				found = true
			}
		}
		if !found {
			t.Errorf("missing nested marker %q: %+v", token, l.Blocks[0].Inlines)
		}
	}
	l = NewLocator([]byte("a **bold** z\n"))
	if got := l.VisibleToSource(0, 2); got != 4 {
		t.Fatalf("downstream=%d", got)
	}
	if got := l.VisibleToSourceUpstream(0, 2); got != 2 {
		t.Fatalf("upstream=%d", got)
	}
}

func FuzzLocatorRoundTrip(f *testing.F) {
	for _, source := range []string{"# 标题\r\n\r\n正文\n", "- parent\n  - [x] task\n", "> quote\n> next\n", "a &amp; \\* &#20013; &fjlig;\n", "***nested*** [link](url) `code`\n", "---\ntitle: hidden\n---\n", "<!-- hidden -->\n", "| A | B |\n|---|---|\n| 1 | 2 |\n", "```go\r\ncode\r\n```\r\n", "> [!NOTE]\n> body\n", "$$\nx+y\n$$\n", "\xef\xbb\xbf# BOM\r\n"} {
		f.Add(source)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if !utf8.ValidString(source) || len(source) > 8192 {
			t.Skip()
		}
		l := NewLocator([]byte(source))
		for i, b := range l.Blocks {
			for v := 0; v <= len(b.Visible); v++ {
				if !utf8.ValidString(b.Visible[:v]) {
					continue
				}
				s := l.VisibleToSource(i, v)
				if s < 0 || s > len(source) || l.SourceToVisible(i, s) != v {
					t.Fatalf("%q block=%d visible=%d source=%d text=%q parts=%+v cells=%+v", source, i, v, s, b.Visible, l.parts[i], b.Cells)
				}
			}
		}
	})
}

func TestLocatorTableProjection(t *testing.T) {
	const source = "| Name | **Status** |\r\n| --- | --- |\r\n| item | |\r\n"
	l := NewLocator([]byte(source))
	if got := l.Blocks[0].Visible; got != "Name\tStatus\nitem\t" {
		t.Fatalf("table projection=%q cells=%+v", got, l.Blocks[0].Cells)
	}
	for v := 0; v <= len(l.Blocks[0].Visible); v++ {
		s := l.VisibleToSource(0, v)
		if got := l.SourceToVisible(0, s); got != v {
			t.Fatalf("table visible %d -> source %d -> visible %d", v, s, got)
		}
	}
}
