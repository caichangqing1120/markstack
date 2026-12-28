package exportpdf

import (
	"strings"
	"testing"
)

func TestMarkversePaginationAllowsLongCodeAndQuoteToCrossPages(t *testing.T) {
	var code strings.Builder
	code.WriteString("```go\n")
	for i := 0; i < 140; i++ {
		code.WriteString("func step")
		code.WriteString(string(rune('A' + i%26)))
		code.WriteString("() { println(\"line")
		code.WriteString(string(rune('0' + i%10)))
		code.WriteString("\") }\n")
	}
	code.WriteString("```\n\n")
	var quote strings.Builder
	for i := 0; i < 70; i++ {
		quote.WriteString("> 跨页引用段落 ")
		quote.WriteString(string(rune('甲' + i%20)))
		quote.WriteString("，保留正文。\n")
	}
	source := code.String() + "\n" + quote.String() + "\n尾部正文。\n"
	data, err := RenderMarkdown([]byte(source), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	parsed := inspectPDF(t, data)
	if len(parsed.pages) < 2 {
		t.Fatalf("expected long code and quote to span pages, got %d", len(parsed.pages))
	}
	var pages []string
	for _, page := range parsed.pageTexts {
		pages = append(pages, strings.Join(page, " "))
	}
	text := strings.Join(pages, " ")
	compact := strings.ReplaceAll(strings.ReplaceAll(text, " ", ""), "\u00a0", "")
	for _, want := range []string{"step", "跨页引用段落", "尾部正文。"} {
		if !strings.Contains(compact, want) {
			t.Fatalf("PDF lost %q across page breaks, pages=%v", want, pages)
		}
	}
	codePages, quotePages := 0, 0
	for _, page := range pages {
		compactPage := strings.ReplaceAll(strings.ReplaceAll(page, " ", ""), "\u00a0", "")
		if strings.Contains(compactPage, "step") {
			codePages++
		}
		if strings.Contains(compactPage, "跨页引用段落") {
			quotePages++
		}
	}
	if codePages < 2 || quotePages < 2 {
		t.Fatalf("expected code and quote to cross page boundaries, code pages=%d quote pages=%d", codePages, quotePages)
	}
}
