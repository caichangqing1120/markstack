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

func TestH49LintTypographyWithOptionsDefaultsPanguOffAndQuotesAndTerms(t *testing.T) {
	// Default zero options: Pangu spacing is OFF so "使用Go语言" is untouched.
	defaultRep := LintTypographyWithOptions("使用Go语言写桌面应用。\n", TypographyLintOptions{})
	if defaultRep.Changed || defaultRep.FixedText != "使用Go语言写桌面应用。\n" {
		t.Fatalf("default options must not insert Pangu spaces: changed=%v fixed=%q", defaultRep.Changed, defaultRep.FixedText)
	}

	// Explicit PanguSpacing: true adds spaces.
	panguRep := LintTypographyWithOptions("使用Go语言写桌面应用。\n", TypographyLintOptions{PanguSpacing: true})
	if !panguRep.Changed || panguRep.FixedText != "使用 Go 语言写桌面应用。\n" {
		t.Fatalf("explicit PanguSpacing=true failed: %q", panguRep.FixedText)
	}

	// Paired quotes: corner <-> curly, skipping protected code and unbalanced quotes.
	quoteSrc := "他说“使用 `“Go”` 和‘嵌套’语言”。\n未闭合“引号不改。\n"
	cornerRep := LintTypographyWithOptions(quoteSrc, TypographyLintOptions{QuoteStyle: "corner"})
	wantCorner := "他说「使用 `“Go”` 和『嵌套』语言」。\n未闭合“引号不改。\n"
	if cornerRep.FixedText != wantCorner {
		t.Fatalf("corner quote conversion got:\n%q\nwant:\n%q", cornerRep.FixedText, wantCorner)
	}
	curlyRep := LintTypographyWithOptions(wantCorner, TypographyLintOptions{QuoteStyle: "curly"})
	if curlyRep.FixedText != quoteSrc {
		t.Fatalf("curly quote conversion got:\n%q\nwant:\n%q", curlyRep.FixedText, quoteSrc)
	}

	// Terminology normalization skips code, math, URLs, and respects word boundaries.
	termSrc := "在Github上搜索 `Github` 与 $Github$ 和 https://Github.com/repo 以及 MyGithubRepo。\n"
	termRep := LintTypographyWithOptions(termSrc, TypographyLintOptions{
		Terms: []TypographyTerm{{Original: "Github", Replacement: "GitHub"}},
	})
	wantTerm := "在GitHub上搜索 `Github` 与 $Github$ 和 https://Github.com/repo 以及 MyGithubRepo。\n"
	if termRep.FixedText != wantTerm {
		t.Fatalf("term normalization got:\n%q\nwant:\n%q", termRep.FixedText, wantTerm)
	}
}
