package markdownsyntax

import (
	"strings"
	"testing"
)

func TestLintTypographyPanguPunctuationAndCodeSafety(t *testing.T) {
	src := "---\r\ntitle: 测试Go标题\r\n---\r\n\r\n在Go1.26中使用Viva渲染,体验非常丝滑!这是的的一个 the the 例子。\r\n\r\n保留代码 `在Go中,不改!` 与链接 [文档](docs/在Go中.md) 以及 [[架构设计Note]]。\r\n"
	rep := LintTypography(src)
	if !rep.Changed || len(rep.Issues) < 3 {
		t.Fatalf("expected >=3 issues and Changed=true, got %+v", rep)
	}
	if !strings.Contains(rep.FixedText, "title: 测试Go标题\r\n") {
		t.Fatalf("frontmatter must remain untouched:\n%s", rep.FixedText)
	}
	if !strings.Contains(rep.FixedText, "在 Go1.26 中使用 Viva 渲染，体验非常丝滑！这是的一个 the 例子。") {
		t.Fatalf("unexpected refined prose:\n%s", rep.FixedText)
	}
	if !strings.Contains(rep.FixedText, "`在Go中,不改!`") || !strings.Contains(rep.FixedText, "(docs/在Go中.md)") || !strings.Contains(rep.FixedText, "[[架构设计Note]]") {
		t.Fatalf("protected spans were altered:\n%s", rep.FixedText)
	}
}
