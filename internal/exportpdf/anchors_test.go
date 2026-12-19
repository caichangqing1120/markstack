package exportpdf

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"markstack/internal/exporthtml"
)

func TestH34InternalPDFAnchorsHeadingsFootnotesAndDanglingFallback(t *testing.T) {
	font := testFont(t)
	var src strings.Builder
	src.WriteString("# 目录与索引\n\n")
	src.WriteString("请查看 [跳转](#第二章-设计)、[重名](#节-1) 以及 [不存在](#not-exist)。\n\n")
	src.WriteString("正文引用脚注[^1]。\n\n")
	// Push headings and footnotes onto subsequent pages so page numbers >= 2.
	for i := range 36 {
		src.WriteString("段落填充文本用于推动分页验证跨页锚点坐标准确性 " + strconv.Itoa(i) + "。\n\n")
	}
	src.WriteString("## 第二章 设计\n\n章节内容。\n\n")
	src.WriteString("## 节\n\n第一节内容。\n\n")
	src.WriteString("## 节\n\n第二节内容。\n\n")
	src.WriteString("[^1]: 这是脚注正文内容。\n")

	data, err := RenderMarkdownWithOptions([]byte(src.String()), nil, font, Options{
		IncludeTOC:        true,
		FooterPageNumbers: true,
	})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions failed: %v", err)
	}
	doc := inspectPDF(t, data)
	if len(doc.pages) < 2 {
		t.Fatalf("expected multi-page PDF, got %d pages", len(doc.pages))
	}

	destRe := regexp.MustCompile(`/Subtype /Link[^>]*/Dest \[(\d+) 0 R /XYZ 0 (-?\d+(?:\.\d+)?) null\]`)
	matches := destRe.FindAllSubmatch(data, -1)
	if len(matches) < 4 {
		t.Fatalf("expected at least 4 internal /Link /Dest annotations (heading, duplicate heading, fnref->fn, fn->fnref), got %d", len(matches))
	}
	pageTargets := make(map[int]int)
	for _, m := range matches {
		objNum, err := strconv.Atoi(string(m[1]))
		if err != nil {
			t.Fatalf("invalid Dest object number %q: %v", m[1], err)
		}
		// fpdf assigns page k to object number 1 + 2*k (page 0 would be object 1 -> malformed!).
		if objNum == 1 || objNum < 3 || (objNum-1)%2 != 0 {
			t.Fatalf("malformed internal link /Dest object number %d (page 0 or non-page object)", objNum)
		}
		targetPage := (objNum - 1) / 2
		if targetPage < 1 || targetPage > len(doc.pages) {
			t.Fatalf("internal link targets out-of-range page %d (total %d)", targetPage, len(doc.pages))
		}
		yPt, err := strconv.ParseFloat(string(m[2]), 64)
		if err != nil || yPt < 0 || yPt > 1000 {
			t.Fatalf("invalid internal link Y coordinate %q", m[2])
		}
		pageTargets[targetPage]++
	}
	// Must have internal links pointing to both page 1 (or early page for [back]) and later pages (headings/fn).
	if len(pageTargets) < 2 {
		t.Fatalf("expected bidirectional links spanning multiple pages, got targets %v", pageTargets)
	}

	// Verify exporthtml allows safe markdown fragments and blocks unsafe or rich HTML fragments.
	mdHTML, err := exporthtml.RenderMarkdown([]byte("[ok](#第二章-设计) [bad](#bad<tag>) [space](#a b)"), nil)
	if err != nil {
		t.Fatalf("exporthtml.RenderMarkdown failed: %v", err)
	}
	if !strings.Contains(string(mdHTML), `href="#%E7%AC%AC%E4%BA%8C%E7%AB%A0-%E8%AE%BE%E8%AE%A1"`) && !strings.Contains(string(mdHTML), `href="#第二章-设计"`) {
		t.Fatalf("exporthtml stripped valid markdown heading fragment:\n%s", mdHTML)
	}
	if strings.Contains(string(mdHTML), `href="#bad`) || strings.Contains(string(mdHTML), `href="#a b"`) {
		t.Fatalf("exporthtml allowed unsafe fragment:\n%s", mdHTML)
	}
	richHTML, err := exporthtml.RenderRichHTML([]byte(`<p><a href="#heading">stay strict</a></p>`), nil)
	if err != nil {
		t.Fatalf("exporthtml.RenderRichHTML failed: %v", err)
	}
	if strings.Contains(string(richHTML), `href="#heading"`) {
		t.Fatalf("exporthtml.RenderRichHTML must keep strict policy rejecting #fragment:\n%s", richHTML)
	}
}

func TestH34InternalAnchorsWithMixedLandscapePages(t *testing.T) {
	font := testFont(t)
	src := "# 封面\n\n跳到 [宽表章节](#宽表章节) 和 [结尾](#结尾)。\n\n## 宽表章节\n\n| Name |" +
		strings.Repeat(" V |", 11) + "\n|---|" + strings.Repeat("---|", 11) + "\n| R1 |" + strings.Repeat(" 88 |", 11) + "\n\n## 结尾\n\n结束。\n"
	data, err := RenderMarkdownWithOptions([]byte(src), nil, font, Options{
		Repairs: Repairs{Blocks: map[int]BlockRepair{4: {LandscapeTable: true}}},
	})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions failed: %v", err)
	}
	doc := inspectPDF(t, data)
	destRe := regexp.MustCompile(`/Subtype /Link[^>]*/Dest \[(\d+) 0 R /XYZ 0 (-?\d+(?:\.\d+)?) null\]`)
	matches := destRe.FindAllSubmatch(data, -1)
	if len(matches) < 2 {
		t.Fatalf("expected >= 2 internal links on mixed-orientation document, got %d", len(matches))
	}
	for _, m := range matches {
		objNum, _ := strconv.Atoi(string(m[1]))
		page := (objNum - 1) / 2
		if objNum == 1 || page < 1 || page > len(doc.pages) {
			t.Fatalf("bad mixed-orientation link target obj=%d page=%d total=%d", objNum, page, len(doc.pages))
		}
	}
}
