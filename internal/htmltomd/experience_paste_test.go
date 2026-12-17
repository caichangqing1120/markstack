package htmltomd

import (
	"strings"
	"testing"

	"markstack/internal/markdownedit"
)

func TestExperiencePaste(t *testing.T) {
	for _, sample := range []string{
		"<div class='lark-editor'><ul><li><b>中文</b></li><li><i>English</i></li></ul></div>",
		"<div class='WordSection1'><table><tr><td><b>中文</b></td><td>English</td></tr></table></div>",
	} {
		raw := sample + "<script>secret()</script><img src='https://outside.test/pixel' alt='图片'>"
		for _, match := range []bool{true, false} {
			got, ok := ConvertForPaste(raw, match)
			if !ok || strings.Contains(got, "secret") || strings.Contains(got, "outside.test") || !strings.Contains(got, "中文") || strings.Contains(got, "**中文**") == match {
				t.Fatalf("match=%v got %q", match, got)
			}
		}
	}
}

func TestExperiencePasteClipboardStylesAndURLs(t *testing.T) {
	html := "<p class='MsoNormal'><span style='font-weight:700;color:red'>词条</span><span style='font-style:italic'>斜体</span></p><a href='https://example.com/x)![oops](q'>标签</a>"
	safe, _ := ConvertForPaste(html, false)
	match, _ := ConvertForPaste(html, true)
	if !strings.Contains(safe, "**词条**") || !strings.Contains(safe, "*斜体*") || strings.Contains(safe, "![oops](") || strings.Contains(match, "*") {
		t.Fatalf("safe=%q match=%q", safe, match)
	}
	if s, ok := Convert("<p><b>note</b><img alt='picture' src='https://outside.test/pixel'></p>"); !ok || !strings.Contains(s, "![picture](https://outside.test/pixel)") {
		t.Fatalf("Markdown conversion lost the original image reference: %q", s)
	}
}

func TestExperiencePasteSeparatesInlineWhitespace(t *testing.T) {
	for _, tc := range []struct{ html, want string }{
		{"<span style='font-weight:700'> 词 </span>", "**词**"},
		{"<span style='font-style:italic'> 词 </span>", "*词*"},
		{"<u> 词 </u>", "<u>词</u>"},
		{"<mark> 词 </mark>", "==词=="},
		{"<b> 词 </b>", "**词**"},
		{"<i> 词 </i>", "*词*"},
		{"<s> 词 </s>", "~~词~~"},
	} {
		got, ok := ConvertForPaste("<p>前"+tc.html+"后</p>", false)
		if !ok || got != "前 "+tc.want+" 后" {
			t.Errorf("paste %s = %q", tc.html, got)
		}
	}
}

func TestExperiencePasteTextCannotCreateMarkdown(t *testing.T) {
	for _, match := range []bool{false, true} {
		for _, value := range []string{"==重点==", "# 标题", "- 列表", "+ 列表", "1. 列表", "2) 列表", "x^y^", "a|b", "![图](x)", "**词**"} {
			got, ok := ConvertForPaste("<p>"+value+"</p>", match)
			projection := markdownedit.ParseProjection([]byte(got))
			if !ok || len(projection.Blocks) != 1 || projection.Blocks[0].Kind != markdownedit.Paragraph || projection.Blocks[0].Visible != value || len(projection.Inlines) != 0 || value == "a|b" && got != "a\\|b" {
				t.Errorf("match=%v value=%q got=%q", match, value, got)
			}
		}
		got, _ := ConvertForPaste("<table><tr><td>a|b</td><td>词</td></tr></table>", match)
		if got != "| a\\|b | 词 |\n| --- | --- |" {
			t.Errorf("table escaping = %q", got)
		}
	}
}

func TestExperiencePasteKeepsLiteralVersionAndPunctuation(t *testing.T) {
	for _, match := range []bool{false, true} {
		for _, value := range []string{"版本 1.2.3-beta", "C# e-mail 很好!", "1.2", "C++", "x = y", "1)2", "2 > 1"} {
			got, ok := ConvertForPaste("<p>"+value+"</p>", match)
			if !ok || got != value {
				t.Errorf("paste %q = %q", value, got)
			}
		}
		for _, value := range []string{"# 标题", "- 列表", "1. 列表", "2) 列表", "> 引用", "==重点=="} {
			got, ok := ConvertForPaste("<p>正文<br>"+value+"</p>", match)
			if !ok || strings.HasSuffix(got, "\n"+value) {
				t.Errorf("line after break became Markdown: %q", got)
			}
		}
	}
}

func TestExperiencePasteSetextMarkerAfterLineBreak(t *testing.T) {
	for _, match := range []bool{false, true} {
		for _, marker := range []string{"=", " = ", "<span>=</span>", " = <br>后文"} {
			got, ok := ConvertForPaste("<p>正文<br>"+marker+"</p>", match)
			blocks := markdownedit.Parse([]byte(got))
			if !ok || len(blocks) != 1 || blocks[0].Kind != markdownedit.Paragraph || !strings.Contains(got, "\\=") {
				t.Errorf("match=%v marker %q became %q", match, marker, got)
			}
		}
	}
}

func TestExperiencePasteCombinesAdjacentTextNodesBeforeEscaping(t *testing.T) {
	for _, match := range []bool{false, true} {
		for _, tc := range []struct{ html, want string }{
			{"<span>1</span><span>. 原文</span>", "1\\. 原文"},
			{"<span>1.</span><span>23</span>", "1.23"},
			{"<span>e</span><span>-mail</span>", "e-mail"},
			{"<span>C</span><span>#</span>", "C#"},
			{"<span>=</span><span>=重点=</span><span>=</span>", "\\=\\=重点\\=\\="},
			{"!<a href='https://example.org'>链接</a>", "\\![链接](https://example.org)"},
		} {
			got, ok := ConvertForPaste("<p>"+tc.html+"</p>", match)
			if !ok || got != tc.want {
				t.Errorf("paste %q = %q want %q", tc.html, got, tc.want)
			}
		}
	}
}

func TestExperiencePasteImageSourceSchemes(t *testing.T) {
	for _, convert := range []func(string) (string, bool){Convert, ConvertAutomaticPaste} {
		for _, src := range []string{"javascript:alert(1)", "data:image/png;base64,abc", "file:///private/image.png", "JAVASCRIPT:alert(1)"} {
			got, _ := convert("<p><b>标题</b><img alt='图片' src='" + src + "'></p>")
			if got != "**标题**图片" {
				t.Errorf("unsafe image %q became %q", src, got)
			}
		}
		got, ok := convert("<img src='.\\.imgs\\文 字.png' alt='例图'>")
		if !ok || got != "![例图](./.imgs/文%20字.png)" {
			t.Errorf("relative Windows path %q", got)
		}
	}
}
