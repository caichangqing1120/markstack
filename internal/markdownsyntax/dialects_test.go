package markdownsyntax_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

func TestDialectContainersMkDocsShortcodesAndHeadingAnchors(t *testing.T) {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM, mathrender.Markdown{}, markdownsyntax.Markdown{}))

	src := strings.Join([]string{
		"# 开始 {#getting-started}",
		"",
		":trophy: 获奖 https://localhost:8080/a:star:b `std::vector` std::chrono::seconds :not_a_shortcode:",
		"",
		"::: tip 兼容性注意",
		"内部代码块不提前闭合容器：",
		"```md",
		":::",
		"```",
		":::",
		"",
		"::: details 点击查看",
		"折叠正文",
		":::",
		"",
		"::: code-group",
		"```sh [npm]",
		"npm i",
		"```",
		":::",
		"",
		`!!! warning "注意"`,
		"    缩进警告正文",
		"",
		`???+ note "证明"`,
		"    缩进证明正文",
		"",
		`=== "Go"`,
		"    ```go",
		"    package main",
		"    ```",
		"",
		"::: unclosed-unknown",
		"保持普通段落",
	}, "\n") + "\n"

	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		t.Fatal(err)
	}
	html := buf.String()

	for _, want := range []string{
		"<h1>开始 </h1>",
		"🏆 获奖 https://localhost:8080/a:star:b <code>std::vector</code> std::chrono::seconds :not_a_shortcode:",
		`<div class="callout callout-tip"><p class="callout-title"><strong>TIP 技巧 · 兼容性注意</strong></p>`,
		`<div class="callout callout-note"><p class="callout-title"><strong>点击查看</strong></p>`,
		`<div class="callout callout-warning"><p class="callout-title"><strong>WARNING 警告 · 注意</strong></p>`,
		`<div class="callout callout-note"><p class="callout-title"><strong>ⓘ 证明</strong></p>`,
		`<p><strong>Go</strong></p>`,
		"npm i",
		"package main",
		"::: unclosed-unknown",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered HTML missing %q in:\n%s", want, html)
		}
	}
	if strings.Contains(html, "{#getting-started}") {
		t.Fatalf("heading anchor {#getting-started} leaked into HTML:\n%s", html)
	}
}

func TestHasDialectOrShortcodePrecision(t *testing.T) {
	for _, plain := range []string{
		"Visit https://example.com:8080/api and https://docs.example.com",
		"Meeting at 12:30:45 with std::chrono::seconds and std::vector<int>",
		"Unknown :not_a_real_shortcode: should not trigger dialect parse",
		"Key: value\nAnother: value",
	} {
		if markdownsyntax.HasDialectOrShortcode(plain) {
			t.Errorf("HasDialectOrShortcode(%q) = true, want false", plain)
		}
	}
	for _, positive := range []string{
		"Ship fast :rocket:",
		"Check :white_check_mark: done",
		"::: tip\nhi\n:::",
		"# Title {#custom-id}",
		"=== \"Go\"\n    hi",
	} {
		if !markdownsyntax.HasDialectOrShortcode(positive) {
			t.Errorf("HasDialectOrShortcode(%q) = false, want true", positive)
		}
	}
}
