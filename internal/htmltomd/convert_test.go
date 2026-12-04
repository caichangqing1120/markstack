package htmltomd

import (
	"strings"
	"testing"
)

func TestConvertRichClipboardHTML(t *testing.T) {
	cfHTML := "Version:0.9\r\nStartHTML:00000097\r\nEndHTML:00000500\r\n" +
		"<html><body><!--StartFragment-->" +
		"<h2>设计概览</h2>" +
		"<p>包含 <strong>加粗</strong>、<em>斜体</em>、`inline` 与 <a href=\"https://example.com\">链接</a>。</p>" +
		"<ul><li>第一项<ul><li>子项</li></ul></li><li><input type=\"checkbox\" checked> 已完成</li></ul>" +
		"<blockquote><p>引用说明</p></blockquote>" +
		"<pre><code class=\"language-go\">func hi() {}\n</code></pre>" +
		"<table><tr><th>模块</th><th>状态</th></tr><tr><td>A|B</td><td>完成</td></tr></table>" +
		"<!--EndFragment--></body></html>"

	md, ok := Convert(cfHTML)
	if !ok {
		t.Fatal("Convert returned ok=false for rich CF_HTML")
	}
	for _, want := range []string{
		"## 设计概览",
		"**加粗**",
		"*斜体*",
		"[链接](https://example.com)",
		"- 第一项",
		"  - 子项",
		"- [x] 已完成",
		"> 引用说明",
		"```go\nfunc hi() {}\n```",
		"| 模块 | 状态 |",
		"| A\\|B | 完成 |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("converted Markdown missing %q\ngot:\n%s", want, md)
		}
	}

	if _, ok := Convert("<span>just plain words</span>"); ok {
		t.Fatal("plain unstyled HTML should decline rich conversion")
	}
}

func TestConvertTSVToGFMTable(t *testing.T) {
	tsv := "姓名\t得分\r\n张三\t98\r\n李四|组\t95\r\n"
	md, ok := ConvertTSV(tsv)
	if !ok {
		t.Fatal("expected TSV table conversion")
	}
	for _, want := range []string{"| 姓名 | 得分 |", "| --- | --- |", "| 张三 | 98 |", "| 李四\\|组 | 95 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("TSV table missing %q\ngot:\n%s", want, md)
		}
	}
	if _, ok := ConvertTSV("single\trow"); ok {
		t.Fatal("single-row TSV should not convert to table")
	}
}
