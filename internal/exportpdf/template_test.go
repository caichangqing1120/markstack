package exportpdf

import (
	"strings"
	"testing"
)

func TestCustomPDFTemplate(t *testing.T) {
	options := Options{Title: "项目", Template: PageTemplate{Header: "{{title}} · {{author}}", Footer: "第 {{page}} 页 / 共 {{pages}} 页", Author: "小明", BreakH1: true, ExtraHTML: "<p>额外内容</p><script>bad()</script>", CSS: "@page{margin: 20mm} body {color:#112233; font-size:13pt; line-height:1.6} h1 {color:#334455}"}}
	data, err := RenderMarkdownWithOptions([]byte("# 第一章\n\n保留 {nb}\n\n# 第二章\n\n末尾"), nil, testFont(t), options)
	if err != nil {
		t.Fatal(err)
	}
	pdf := inspectPDF(t, data)
	if len(pdf.pages) != 2 {
		t.Fatalf("printed %d pages: %v", len(pdf.pages), pdf.pageTexts)
	}
	for i, texts := range pdf.pageTexts {
		got := strings.Join(texts, " ")
		for _, want := range []string{"项目 · 小明", []string{"第 1 页 / 共 2 页", "第 2 页 / 共 2 页"}[i], []string{"第一章", "第二章"}[i]} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q from %q", want, got)
			}
		}
		if strings.Contains(got, "bad()") || strings.Contains(got, "额外内容") != (i == 1) {
			t.Errorf("unexpected extra content %q", got)
		}
	}
	if !strings.Contains(strings.Join(pdf.pageTexts[0], ""), "{nb}") {
		t.Fatal("page alias overwrote source")
	}
}

func TestPDFTemplateLongHeadersKeepPageCountIntact(t *testing.T) {
	line := strings.Repeat("字", 48) + " {{pages}}"
	options := Options{Template: PageTemplate{Header: line, Footer: line}}
	data, err := RenderMarkdownWithOptions([]byte("Keep {nb}"), nil, testFont(t), options)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(inspectPDF(t, data).pageTexts[0], " ")
	if !strings.Contains(text, "Keep {nb}") || strings.Count(text, strings.Repeat("字", 48)+" 1") != 2 || strings.Contains(text, "{nb:") {
		t.Fatalf("page counter was clipped or replaced source content: %s", text)
	}
}

func TestPDFTemplateBoundsRepeatedFields(t *testing.T) {
	tpl := PageTemplate{Author: strings.Repeat("A", 4096), Footer: strings.Repeat("{{author}}", 512)}
	if err := tpl.Validate(); err != ErrTooLarge {
		t.Fatalf("unbounded substitution: %v", err)
	}
}

func TestPDFTemplateContentsWithChapterBreaks(t *testing.T) {
	options := Options{IncludeTOC: true, Template: PageTemplate{BreakH1: true, Footer: "{{page}} / {{pages}}"}}
	data, err := RenderMarkdownWithOptions([]byte("# 第一章\n\n起点\n\n# 第二章\n\n结束"), nil, testFont(t), options)
	if err != nil {
		t.Fatal(err)
	}
	pdf := inspectPDF(t, data)
	if len(pdf.pageTexts) != 3 {
		t.Fatalf("expected contents and two chapters, got %v", pdf.pageTexts)
	}
	for i, wants := range [][]string{{"第一章", "第二章", "1 / 3"}, {"第一章", "起点", "2 / 3"}, {"第二章", "结束", "3 / 3"}} {
		got := strings.Join(pdf.pageTexts[i], " ")
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("page %d missing %q in %q", i+1, want, got)
			}
		}
	}
}

func TestPDFTemplateStyleValues(t *testing.T) {
	var p pageRenderer
	p.pdfLayout = layoutForPreset("standard")
	if err := p.applyCSS("/* report */ @page {margin: 2cm;} body{font-size:16px;line-height:1.5;color:#123456;background-color:#f8faff} h1{font-size: 23pt; page-break-before:always}"); err != nil {
		t.Fatal(err)
	}
	if p.margin != 20 || p.bodySize != 12 || p.headingSize(1) != 23 || p.baseColor != [3]uint8{18, 52, 86} || !p.breakH1 {
		t.Fatalf("CSS did not apply: %+v", p.pdfLayout)
	}
	for _, css := range []string{"@import 'unsafe';", "@page{margin:200mm}", "body {font-size:NaNpx}", "not CSS"} {
		if err := p.applyCSS(css); err == nil {
			t.Fatalf("accepted %q", css)
		}
	}
}
