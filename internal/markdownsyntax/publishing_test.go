package markdownsyntax

import (
	"bytes"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

func TestPublishingCJKDelimiterBoundaries(t *testing.T) {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM, Markdown{}))
	for _, tt := range []struct{ src, body string }{
		{"这里**「示例」**后面", "这里<strong>「示例」</strong>后面"},
		{"任务*（待定）*继续", "任务<em>（待定）</em>继续"},
		{"用**「版本」**2.0", "用<strong>「版本」</strong>2.0"},
		{"App*（测试）*继续", "App<em>（测试）</em>继续"},
		{"价格~~「原价」~~已调整", "价格<del>「原价」</del>已调整"},
		{"读__《中文》__时", "读<strong>《中文》</strong>时"},
		{"再_“读”_一遍", "再<em>“读”</em>一遍"},
		{"这是**重点。**后面", "这是<strong>重点。</strong>后面"},
		{"引**「前 `go ** test` 后」**完", "引<strong>「前 <code>go ** test</code> 后」</strong>完"},
		{"用**「[链接](a**b)」**后", `用<strong>「<a href="a**b">链接</a>」</strong>后`},
		{"由**「甲」**到**「乙」**止", "由<strong>「甲」</strong>到<strong>「乙」</strong>止"},
		{"先**加粗**，再*斜体*。", "先<strong>加粗</strong>，再<em>斜体</em>。"},
		{"注意，**中文**后面", "注意，<strong>中文</strong>后面"},
		{"后面**文字**“提示”", "后面<strong>文字</strong>“提示”"},
		{"后面“强调”**文字**结束", "后面“强调”<strong>文字</strong>结束"},
		{"中**「甲*（乙）*」**文", "中<strong>「甲<em>（乙）</em>」</strong>文"},
		{"a**(b)**c and snake_case_ok", "a**(b)**c and snake_case_ok"},
		{"中** 「空格」 **文", "中** 「空格」 **文"},
		{"中\\*\\*「转义」\\*\\*文", "中**「转义」**文"},
		{"`这里**「示例」**后面`", "<code>这里**「示例」**后面</code>"},
		{"a~下标~b", "a<sub>下标</sub>b"},
	} {
		var rendered bytes.Buffer
		src := []byte(tt.src)
		if err := md.Convert(src, &rendered); err != nil {
			t.Fatal(err)
		}
		if rendered.String() != "<p>"+tt.body+"</p>\n" || string(src) != tt.src {
			t.Errorf("%q produced %q, want %q", src, rendered.String(), tt.body)
		}
	}
}

func TestPublishingOnlyBareLineBreaksAreRendered(t *testing.T) {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM, Markdown{}))
	for _, tt := range []struct{ src, body string }{
		{"<br />", "<br>"},
		{"甲<br>乙<br/>丙<br />丁", "甲<br>乙<br>丙<br>丁"},
		{"甲`<br>`\\<br>乙", "甲<code>&lt;br&gt;</code>&lt;br&gt;乙"},
		{"甲<br onload='f()'>乙<break>丙", "甲<!-- raw HTML omitted -->乙<!-- raw HTML omitted -->丙"},
	} {
		var rendered bytes.Buffer
		if err := md.Convert([]byte(tt.src), &rendered); err != nil {
			t.Fatal(err)
		}
		if rendered.String() != "<p>"+tt.body+"</p>\n" {
			t.Errorf("%q produced %q, want %q", tt.src, rendered.String(), tt.body)
		}
	}
}
