package markdownview

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"
	"markstack/internal/markdownedit"
)

func TestPublishingBreakPreviewMatchesEditingAndOutline(t *testing.T) {
	const src = "## 标题<br>第二行\r\n\r\n这里**「示例 `代码`」**后面<br/>正文\r\n\r\n|甲|乙|\r\n|---|---|\r\n|表格<br />另行|`<br>`|\r\n\r\n# 尾声"
	for _, mode := range []string{"parse", "project", "outline"} {
		t.Run(mode, func(t *testing.T) {
			var doc markdown.Document
			if mode == "project" {
				Project(&doc, src, markdownedit.ParseProjection([]byte(src)).Technical)
			} else {
				Parse(&doc, src, mode != "outline")
			}
			for index, want := range []string{"标题\n第二行", "这里「示例 代码」后面\n正文", "甲\t乙\n表格\n另行\t<br>", "尾声"} {
				if got := Plain(&doc, index); got != want {
					t.Errorf("block %d got %q want %q", index, got, want)
				}
			}
			var code bool
			for _, s := range doc.Spans(&doc.Blocks[1]) {
				if s.Text == "代码" && s.Style&(markdown.Bold|markdown.Mono) == markdown.Bold|markdown.Mono {
					code = true
				}
			}
			if !code {
				t.Error("missing nested bold code")
			}
			entries := outlineFrom(src, &doc)
			if len(entries) != 2 || entries[0].Title != "标题 第二行" || entries[0].Anchor != "标题-第二行" || entries[1].Start != strings.Index(src, "# 尾声") {
				t.Errorf("outline: %+v", entries)
			}
		})
	}
}

func TestPublishingBreakNeverRewritesProtectedSyntax(t *testing.T) {
	const src = "# `<br>`\\<br>和<br>换行\n\n`<br/>` 和 \\<br />，$x<br>y$\n\n```\n甲<br>乙\n```"
	var doc markdown.Document
	Parse(&doc, src, true)
	if got := Plain(&doc, 1); got != "<br/> 和 <br />，$x<br>y$" {
		t.Errorf("literal code, escape, or math changed: %q", got)
	}
	if got := Plain(&doc, 2); !strings.Contains(got, "甲<br>乙") {
		t.Errorf("fence changed: %q", got)
	}
	if got := OutlineOf(src); len(got) != 1 || got[0].Title != "<br><br>和 换行" {
		t.Errorf("outline: %+v", got)
	}
}

func TestPublishingSetextHeadingBreakAndCodeOutline(t *testing.T) {
	const src = "一级**「重点」**<br/>副标题`<br>`\r\n===\r\n\r\n## 另一节"
	entries := OutlineOf(src)
	if len(entries) != 2 || entries[0].Title != "一级「重点」 副标题<br>" || entries[1].Start != strings.Index(src, "##") {
		t.Fatalf("outline: %+v", entries)
	}
}

func TestPublishingBareLinksAndBreaksRemainSeparate(t *testing.T) {
	const src = "https://example.com/path<br>下行\n\n[链接<br/>下一行](https://example.com/a**b.md)\n\n<br />\n\n结尾"
	var doc markdown.Document
	Parse(&doc, src, true)
	tests := []struct{ text, link string }{
		{"https://example.com/path\n下行", "https://example.com/path"},
		{"链接\n下一行", "https://example.com/a**b.md"},
		{"\n", ""},
		{"结尾", ""},
	}
	if len(doc.Blocks) != len(tests) {
		t.Fatalf("wrong number of blocks: %+v", doc.Blocks)
	}
	for i, tt := range tests {
		ss := doc.Spans(&doc.Blocks[i])
		if len(ss) == 0 || ss[0].Link != tt.link || Plain(&doc, i) != tt.text {
			t.Errorf("block %d: %+v / %q", i, ss, Plain(&doc, i))
		}
	}
}
