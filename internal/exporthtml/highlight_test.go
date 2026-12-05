package exporthtml

import (
	"bytes"
	"strings"
	"testing"
)

func TestRenderMarkdownSyntaxHighlightsDynamicTitleAndDarkMode(t *testing.T) {
	source := []byte("# 架构设计 & Draft\n\n```go\nfunc main() {\n\treturn\n}\n```\n")
	out, err := RenderMarkdown(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "<title>架构设计 &amp; Draft</title>") {
		t.Fatalf("expected dynamic escaped title, got: %s", s[:min(len(s), 400)])
	}
	if !strings.Contains(s, "@media(prefers-color-scheme:dark)") {
		t.Fatal("expected dark-mode stylesheet rules in HTML export")
	}
	if !strings.Contains(s, "var(--tok-cf222e,#CF222E)") {
		t.Fatalf("expected highlighted keyword span inside code block, got: %s", s)
	}
	if bytes.Contains(out, []byte("<script")) {
		t.Fatal("HTML export must never emit script tags")
	}
}
