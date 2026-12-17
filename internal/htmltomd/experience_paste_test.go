package htmltomd

import (
	"strings"
	"testing"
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
	if s, _ := Convert("<p><b>note</b><img src='https://outside.test/pixel'></p>"); strings.Contains(s, "outside.test") {
		t.Fatal("automatic paste inserted external image")
	}
}
