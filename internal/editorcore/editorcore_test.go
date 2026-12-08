package editorcore

import (
	"strings"
	"testing"
)

func TestWordStatsBilingual(t *testing.T) {
	src := "墨栈 MarkStack v1.2 — 打造 don't 丢字的 Markdown-first 编辑器！\n\nSecond paragraph with 123 numbers."
	st := CountStats(src)
	if st.CJKChars != 10 {
		t.Fatalf("CJKChars = %d, want 10", st.CJKChars)
	}
	// MarkStack, v1, 2, don't, Markdown-first, Second, paragraph, with, 123, numbers
	if st.LatinWords != 10 {
		t.Fatalf("LatinWords = %d, want 10", st.LatinWords)
	}
	if st.TotalWords != st.CJKChars+st.LatinWords {
		t.Fatalf("TotalWords = %d, want %d", st.TotalWords, st.CJKChars+st.LatinWords)
	}
	if st.Lines != 3 || st.Paragraphs != 2 || st.ReadingMinutes != 1 {
		t.Fatalf("unexpected layout counts: %+v", st)
	}
	if empty := CountStats(""); empty.Lines != 0 || empty.ReadingMinutes != 0 || empty.TotalWords != 0 {
		t.Fatalf("unexpected empty stats: %+v", empty)
	}
	w, c := CountLineWords("你好 world!")
	if w != 3 || c != 2 {
		t.Fatalf("CountLineWords = (%d,%d), want (3,2)", w, c)
	}
}

func TestNeedsCJKLatinGap(t *testing.T) {
	cases := []struct {
		a, b rune
		want bool
	}{
		{'中', 'A', true},
		{'A', '中', true},
		{'第', '1', true},
		{'2', '章', true},
		{'中', '文', false},
		{'a', 'b', false},
		{'中', '，', false},
		{0, 'A', false},
	}
	for _, tc := range cases {
		if got := NeedsCJKLatinGap(tc.a, tc.b); got != tc.want {
			t.Errorf("NeedsCJKLatinGap(%q,%q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestParseWikilinkLineTrigger(t *testing.T) {
	prefix := strings.Repeat("filler line without links\n", 1000)
	doc := prefix + "See [[jgsj#核心"
	q, start, end, ok := ParseWikilinkLineTrigger(doc, len(doc))
	if !ok || q != "jgsj#核心" || start != len(prefix)+4 || end != len(doc) {
		t.Fatalf("got (%q,%d,%d,%v)", q, start, end, ok)
	}
	// Closed link does not trigger.
	closed := "See [[done]] tail"
	if _, _, _, ok := ParseWikilinkLineTrigger(closed, len(closed)); ok {
		t.Fatal("closed link should not trigger")
	}
	// Escaped link does not trigger.
	esc := `See \[[escaped`
	if _, _, _, ok := ParseWikilinkLineTrigger(esc, len(esc)); ok {
		t.Fatal("escaped link should not trigger")
	}
	// Newline breaks trigger.
	nl := "[[first\nsecond"
	if _, _, _, ok := ParseWikilinkLineTrigger(nl, len(nl)); ok {
		t.Fatal("newline should stop wikilink trigger")
	}
	// Out-of-range caret safe.
	if _, _, _, ok := ParseWikilinkLineTrigger("[[a", 99); ok {
		t.Fatal("out-of-range caret should return false")
	}
}

func TestSplitAndParseFrontMatter(t *testing.T) {
	doc := "\xef\xbb\xbf---\r\ntitle: 测试文档\r\npublished: true\r\ndraft: false\r\n# comment\r\n  nested: skip\r\n---\r\n# Body\r\n"
	ym, rest, ok := SplitFrontMatter(doc)
	if !ok || !strings.HasPrefix(rest, "# Body") {
		t.Fatalf("SplitFrontMatter failed: ok=%v rest=%q", ok, rest)
	}
	fields := ParseFrontMatterFields(ym)
	if len(fields) != 3 {
		t.Fatalf("fields = %+v, want 3", fields)
	}
	if !fields[1].IsBool || !fields[1].Bool || !fields[2].IsBool || fields[2].Bool {
		t.Fatalf("bool parsing mismatch: %+v", fields)
	}
	if _, _, ok := SplitFrontMatter("# No FM"); ok {
		t.Fatal("unexpected front matter match")
	}
	if _, _, ok := SplitFrontMatter("---\nunclosed: true\n"); ok {
		t.Fatal("unclosed front matter should not match")
	}
	if fields := ParseFrontMatterFields("   "); fields != nil {
		t.Fatalf("expected nil for blank yaml, got %+v", fields)
	}
}

func TestTransformSmartPunct(t *testing.T) {
	// CJK ellipsis & curly quotes
	if r := TransformSmartPunct("你好..", ".", true); !r.Matched || r.DeleteBeforeBytes != 2 || r.Insert != "……" {
		t.Fatalf("zh ellipsis = %+v", r)
	}
	if r := TransformSmartPunct("他说：", `"`, true); !r.Matched || r.Insert != "“" {
		t.Fatalf("open quote after zh colon = %+v", r)
	}
	if r := TransformSmartPunct("他说：“你好", `"`, true); !r.Matched || r.Insert != "”" {
		t.Fatalf("close quote after zh text = %+v", r)
	}
	if r := TransformSmartPunct("他说 ", `"`, true); !r.Matched || r.Insert != "“" {
		t.Fatalf("open quote after space = %+v", r)
	}
	if r := TransformSmartPunct("", `'`, false); !r.Matched || r.Insert != "‘" {
		t.Fatalf("open single quote = %+v", r)
	}
	if r := TransformSmartPunct("don", `'`, false); !r.Matched || r.Insert != "’" {
		t.Fatalf("close single quote = %+v", r)
	}
	// English ellipsis, en-dash, em-dash
	if r := TransformSmartPunct("wait..", ".", false); !r.Matched || r.DeleteBeforeBytes != 2 || r.Insert != "…" {
		t.Fatalf("en ellipsis = %+v", r)
	}
	if r := TransformSmartPunct("2020-", "-", false); !r.Matched || r.DeleteBeforeBytes != 1 || r.Insert != "–" {
		t.Fatalf("en dash = %+v", r)
	}
	if r := TransformSmartPunct("word–", "-", false); !r.Matched || r.DeleteBeforeBytes != len("–") || r.Insert != "—" {
		t.Fatalf("em dash = %+v", r)
	}
	// Skip markdown horizontal rule prefix "-" and inline code spans.
	if r := TransformSmartPunct("-", "-", false); r.Matched {
		t.Fatalf("should not turn leading -- into dash: %+v", r)
	}
	if r := TransformSmartPunct("`code..", ".", true); r.Matched {
		t.Fatalf("should skip inline code span: %+v", r)
	}
	// Multi-backtick code span: ``a ` b`` must block inside and resume after closing ``.
	if r := TransformSmartPunct("``a ` b..", ".", false); r.Matched {
		t.Fatalf("should skip unclosed double-backtick span: %+v", r)
	}
	if r := TransformSmartPunct("``a ` b`` wait..", ".", false); !r.Matched || r.Insert != "…" {
		t.Fatalf("should resume SmartPunct after closed double-backtick span: %+v", r)
	}
	// GFM pipe-table separator lines must never turn -- / --- into en-dash / em-dash.
	for _, prefix := range []string{
		"| -",
		"| --",
		"  | :-",
		"| --- | -",
		"| :---: | ---: | -",
		":-",
		"--- | -",
		"> | -",
	} {
		if r := TransformSmartPunct(prefix, "-", false); r.Matched {
			t.Fatalf("GFM table separator prefix %q must not transform '-': %+v", prefix, r)
		}
	}
	// Markdown link destinations/titles, reference defs, and autolinks must skip SmartPunct.
	for _, sample := range []struct {
		before, ch string
	}{
		{`[docs](https://example.com/my-`, `-`},
		{`[docs](https://example.com/my--page `, `"`},
		{`[docs](https://example.com/my--page "Docs`, `"`},
		{`[wiki](https://en.wikipedia.org/wiki/Foo_(bar)-`, `-`},
		{`![img](assets/pic-`, `-`},
		{`[ref]: https://example.com/my-`, `-`},
		{`[ref]: https://example.com/my--page "Title`, `"`},
		{`<https://example.com/my-`, `-`},
		{`<http://example.com/a..`, `.`},
	} {
		if r := TransformSmartPunct(sample.before, sample.ch, false); r.Matched {
			t.Fatalf("link/autolink context (%q + %q) should not match SmartPunct: %+v", sample.before, sample.ch, r)
		}
	}
	// After link closes with ')', normal prose SmartPunct resumes.
	if r := TransformSmartPunct(`[docs](https://example.com/my--page "Docs") -`, `-`, false); !r.Matched || r.Insert != "–" {
		t.Fatalf("expected SmartPunct to resume after closed link: %+v", r)
	}
	// Footnote definition [^1]: prose IS prose, not a link ref definition.
	if r := TransformSmartPunct(`[^1]: `, `"`, false); !r.Matched || r.Insert != "“" {
		t.Fatalf("expected SmartPunct inside footnote prose: %+v", r)
	}
}

func TestDetectDocumentLanguage(t *testing.T) {
	if got := DetectDocumentLanguage("# 中文技术文档\n\n使用 Go 编写。"); got != "zh" {
		t.Fatalf("got %q, want zh", got)
	}
	if got := DetectDocumentLanguage("# Native Markdown Editor\n\nWritten in pure Go for writers."); got != "en" {
		t.Fatalf("got %q, want en", got)
	}
}
