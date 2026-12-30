package exporthtml

import (
	"bytes"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"
)

func TestPublishingHTMLClipboardAndExportIR(t *testing.T) {
	src := []byte("\ufeff## 小标题<br>第二行\r\n\r\n这里**「示例」**后面*（待定）*继续~~《原价》~~结束<br/>正文\r\n\r\n可以**直接运行 `go test` 命令**再保存。\r\n\r\n| 项目 | 操作 |\r\n| --- | --- |\r\n| 说明 | 第一行<br />第二行 |\r\n\r\n`这里**「示例」**后面`\r\n")
	original := bytes.Clone(src)
	check := func(name, rendered string) {
		t.Helper()
		rendered = strings.ReplaceAll(rendered, "<br/>", "<br>")
		for _, part := range []string{"小标题<br>第二行", "第一行<br>第二行", "结束<br>正文", "<strong>「示例」</strong>", "<em>（待定）</em>", "<del>《原价》</del>", "<strong>直接运行 <code>go test</code> 命令</strong>", "<code>这里**「示例」**后面</code>"} {
			if !strings.Contains(rendered, part) {
				t.Errorf("%s missing %q", name, part)
			}
		}
		if strings.Contains(rendered, "原始 HTML（未执行）") {
			t.Errorf("%s appended safe line breaks as raw HTML", name)
		}
	}
	full, err := RenderMarkdown(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	check("HTML", string(full))
	if !strings.Contains(string(full), ">小标题 第二行</a>") {
		t.Error("missing readable HTML outline title")
	}
	frag, err := MarkdownFragment(src)
	if err != nil {
		t.Fatal(err)
	}
	check("fragment", string(frag))
	pdf, err := CompileMarkdownForPDF(src, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	word, err := CompileFragmentIR(src, true)
	if err != nil {
		t.Fatal(err)
	}
	for name, root := range map[string]*htmlnode.Node{"PDF": pdf.Main, "DOCX": word.Main} {
		var b bytes.Buffer
		if err := htmlnode.Render(&b, root); err != nil {
			t.Fatal(err)
		}
		check(name, b.String())
	}
	rich, plain, err := RenderClipboardHTML(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(rich, "<br") != 3 || !strings.Contains(plain, "小标题\n第二行") || !strings.Contains(plain, "这里「示例」后面（待定）继续《原价》结束\n正文") || !strings.Contains(plain, "第一行\n第二行") {
		t.Errorf("clipboard plain text %q breaks=%d", plain, strings.Count(rich, "<br"))
	}
	if !bytes.Equal(src, original) {
		t.Fatal("export mutated source")
	}
}

func TestPublishingProtectedHTMLRemainsInert(t *testing.T) {
	src := []byte("甲<br>乙<br onclick=\"do()\">丙<unknown>丁\n\n`<br>` \\<br>\n")
	frag, err := MarkdownFragment(src)
	if err != nil {
		t.Fatal(err)
	}
	text := string(frag)
	if strings.Count(text, "<br>") != 1 || strings.Contains(text, "<br onclick") ||
		!strings.Contains(text, "&lt;br onclick") || !strings.Contains(text, "&lt;unknown&gt;") ||
		!strings.Contains(text, "<code>&lt;br&gt;</code> &lt;br&gt;") {
		t.Fatalf("incorrect raw HTML handling: %s", text)
	}
}

func TestPublishingPlainFragmentKeepsMathMarkupLiteral(t *testing.T) {
	const src = "公式 $x<br>y$ 和 $这里**「星号」**后面$，正文<br>继续"
	frag, err := MarkdownFragment([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(frag); got != "<p>公式 $x&lt;br&gt;y$ 和 $这里**「星号」**后面$，正文<br>继续</p>\n" {
		t.Fatalf("math was parsed as markdown: %s", got)
	}
}
