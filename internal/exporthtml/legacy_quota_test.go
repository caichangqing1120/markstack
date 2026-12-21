package exporthtml

import (
	"bytes"
	"os"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func parseFragmentNodes(t *testing.T, source string) []*htmlnode.Node {
	t.Helper()
	context := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := htmlnode.ParseFragment(strings.NewReader(source), context)
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}

func TestLegacyRenderNodeMatchesHTMLRender(t *testing.T) {
	corpus := []string{
		`<p class="x" title="a&amp;b&quot;c">text &amp; &lt;tag&gt; 'q' "d" &#13;</p>`,
		"<pre>\n\nleading newline &amp; <span>child</span></pre>",
		`<p>line<br/>next<hr/></p>`,
		`<img src="x.png" alt="a&amp;b" width="10"/>`,
		`<!-- comment & > -->`,
		`<p>a<!-- a--b & > -->b</p>`,
		`<script>if (a < b && c > d) { return "&"; }</script>`,
		`<style>.a > .b { content: "x&y" }</style>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><desc>&amp; &lt;</desc><foreignObject><p>x</p></foreignObject></svg>`,
		`<table><thead><tr><th align="left">a</th></tr></thead><tbody><tr><td>1 &amp; 2</td></tr></tbody></table>`,
		`<p>中文与 emoji 😀 以及 &#13; 回车</p>`,
		`<textarea>` + "\n\nraw" + `</textarea>`,
	}
	for _, source := range corpus {
		for _, node := range parseFragmentNodes(t, source) {
			var rendered bytes.Buffer
			if err := htmlnode.Render(&rendered, node); err != nil {
				t.Fatalf("html.Render(%q): %v", source, err)
			}
			got, err := renderHTMLString(node)
			if err != nil {
				t.Fatalf("renderHTMLString(%q): %v", source, err)
			}
			if got != rendered.String() {
				t.Fatalf("renderHTMLString mismatch for %q:\n got=%q\nwant=%q", source, got, rendered.String())
			}
			count, err := renderedNodeLen(node)
			if err != nil {
				t.Fatalf("renderedNodeLen(%q): %v", source, err)
			}
			if count != rendered.Len() {
				t.Fatalf("renderedNodeLen(%q) = %d, want %d", source, count, rendered.Len())
			}
		}
	}
}

func TestLegacyOutputSizeMatchesSerializedDocument(t *testing.T) {
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, node := range parseFragmentNodes(t, `<h1>标题 &amp; "q"</h1><p class="lead">正文 &lt;x&gt; 'y' &#13;</p><pre>`+"\n"+`code &amp; more</pre><p><br/>tail</p>`) {
		clean.AppendChild(node)
	}
	headings := []htmlHeading{{level: 1, id: "h1", title: `标题 & "q" <x> 'y'`}}
	raw := []string{"<script>a & b</script>", "line\r\nwith & <chars> \"quoted\" 'single'"}
	theme := &ThemeSnapshot{Paper: 0xffffff, Text: 0x293238, Muted: 0x6e7781, Accent: 0x20779a, Code: 0xf3f5f6, Rule: 0xdce2e6, Quote: 0x58646a, QuoteBar: 0x76a2b6, TableHead: 0xf3f5f6, BodySize: 16, LineHeight: 1.65, ColumnWidth: 840}
	cases := []struct {
		name        string
		headings    []htmlHeading
		title       string
		templateCSS string
		pdf         bool
		opts        []Options
	}{
		{name: "pdf-default"},
		{name: "rich-default-headings", headings: headings, title: `标题 & "q" <x> 'y'`, pdf: false, opts: []Options{{}}},
		{name: "rich-en-fonts-outline", headings: headings, title: "Title & <x>", pdf: false, opts: []Options{{Language: "en", BodyFont: "serif", BodyFontFamily: "Noto Serif", CodeFontFamily: "JetBrains Mono", PunctCompression: "edges"}}, templateCSS: ".custom{color:red}"},
		{name: "rich-theme", headings: headings, title: "Title", pdf: false, opts: []Options{{Theme: theme}}},
		{name: "rich-no-headings", title: "Title", pdf: false, opts: []Options{{Language: "en"}}},
		{name: "pdf-with-headings", headings: headings, title: "Title", pdf: true, opts: []Options{{Language: "en"}}},
	}
	for _, tc := range cases {
		for _, rawSegments := range [][]string{nil, raw} {
			size, err := legacyOutputSize(clean, rawSegments, tc.headings, tc.title, tc.templateCSS, tc.pdf, tc.opts)
			if err != nil {
				t.Fatalf("%s: legacyOutputSize: %v", tc.name, err)
			}
			var out bytes.Buffer
			if err := writeHTMLDocument(&out, clean, rawSegments, tc.headings, tc.title, tc.templateCSS, tc.pdf, tc.opts); err != nil {
				t.Fatalf("%s: writeHTMLDocument: %v", tc.name, err)
			}
			if size != out.Len() {
				t.Fatalf("%s (raw=%d): legacyOutputSize = %d, serialized = %d", tc.name, len(rawSegments), size, out.Len())
			}
		}
	}
}

func TestLegacyQuotaCheckSkipsHTMLRender(t *testing.T) {
	clean := &htmlnode.Node{Type: htmlnode.ElementNode, DataAtom: atom.Div, Data: "div"}
	for _, node := range parseFragmentNodes(t, `<p>text</p><img src="a.png" alt="a"/>`) {
		clean.AppendChild(node)
	}
	renders := 0
	TestHTMLRenderHook = func() { renders++ }
	t.Cleanup(func() { TestHTMLRenderHook = nil })
	if err := checkLegacyOutputSize(clean, []string{"<script>x</script>"}, nil, "", "", true, nil, 10); err != nil {
		t.Fatal(err)
	}
	if renders != 0 {
		t.Fatalf("checkLegacyOutputSize invoked html.Render %d times, want 0", renders)
	}
	if err := checkLegacyOutputSize(clean, nil, nil, "", "", true, nil, 0); err != nil {
		t.Fatal(err)
	}
	if renders != 0 {
		t.Fatalf("checkLegacyOutputSize invoked html.Render %d times, want 0", renders)
	}
}

func TestCompileForPDFSkipsHTMLRenderAndMatchesLegacySize(t *testing.T) {
	noImages := func(string) ([]byte, error) { return nil, os.ErrNotExist }
	markdown := []byte("# 标题\n\n正文 & <script>alert(1)</script>\n")
	legacyMarkdown, _, err := MarkdownForPDFSourcesOnly(markdown, noImages, nil)
	if err != nil {
		t.Fatal(err)
	}
	rich := []byte(`<h1>标题</h1><p>正文 &amp; <script>alert(1)</script></p>`)
	legacyRich, err := RenderRichHTML(rich, noImages)
	if err != nil {
		t.Fatal(err)
	}
	renders := 0
	var size int
	TestHTMLRenderHook = func() { renders++ }
	TestLegacyOutputSizeHook = func(n int) { size = n }
	t.Cleanup(func() {
		TestHTMLRenderHook = nil
		TestLegacyOutputSizeHook = nil
	})
	if _, err := CompileMarkdownForPDF(markdown, noImages, false); err != nil {
		t.Fatal(err)
	}
	if renders != 0 {
		t.Fatalf("CompileMarkdownForPDF invoked html.Render %d times, want 0", renders)
	}
	if size != len(legacyMarkdown) {
		t.Fatalf("markdown IR quota size = %d, want %d", size, len(legacyMarkdown))
	}
	renders, size = 0, 0
	if _, err := CompileRichHTMLForPDF(rich, noImages); err != nil {
		t.Fatal(err)
	}
	if renders != 0 {
		t.Fatalf("CompileRichHTMLForPDF invoked html.Render %d times, want 0", renders)
	}
	if size != len(legacyRich) {
		t.Fatalf("rich IR quota size = %d, want %d", size, len(legacyRich))
	}
}
