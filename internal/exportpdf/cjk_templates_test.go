package exportpdf

import (
	"bytes"
	"fmt"
	"math"
	"testing"

	"github.com/go-pdf/fpdf"

	"markstack/internal/cjktype"
	"markstack/internal/editorcore"
)

func TestPDFOfficialGBT9704AndAllPresets20Docs(t *testing.T) {
	// Verify GB/T 9704 exact text box dimensions: 156 mm x 225 mm on A4 (210 x 297 mm).
	off := layoutForPreset("official")
	if math.Abs(off.width()-156.0) > 1e-6 || math.Abs(off.height()-225.0) > 1e-6 {
		t.Fatalf("official preset text box = %.2f x %.2f mm, want 156 x 225 mm", off.width(), off.height())
	}
	acad := layoutForPreset("academic")
	if acad.firstLineIndentEM != 2.0 || acad.lineScale < 1.3 {
		t.Fatalf("academic preset unexpected: %+v", acad)
	}
	tech := layoutForPreset("tech")
	if tech.bodySize != 10.5 || tech.lineScale <= 1.0 {
		t.Fatalf("tech preset unexpected: %+v", tech)
	}

	font, err := BundledFont()
	if err != nil {
		t.Fatal(err)
	}
	presets := []string{"standard", "compact", "tech", "academic", "official"}
	for _, preset := range presets {
		for i := range 20 {
			var src []byte
			if i%2 == 0 {
				src = []byte(fmt.Sprintf("# 中文报告模板测试 %d\n\n「引文开始。」在Go1.26中渲染第%d份中文文档，测试标点挤压、避头尾与首行缩进。\n\n## 二、数据概览\n\n| 指标 | 数值 |\n| :--- | ---: |\n| 延迟 | 0.3ms |\n", i+1, i+1))
			} else {
				src = []byte(fmt.Sprintf("# English Report Sample %d\n\nLong-form technical writing with exact typography, headers, and page numbers.\n\n## Findings\n\nParagraph text in English variant %d.\n", i+1, i+1))
			}
			out, err := RenderMarkdownWithOptions(src, nil, font, Options{
				Title:             fmt.Sprintf("Sample %d", i+1),
				Header:            true,
				FooterPageNumbers: true,
				IncludeTOC:        i == 0,
				Preset:            preset,
				CJKVisualSpacing:  true,
				PunctCompression:  "all",
			})
			if err != nil {
				t.Fatalf("preset=%s doc=%d err=%v", preset, i, err)
			}
			if !bytes.HasPrefix(out, []byte("%PDF-")) || !bytes.Contains(out, []byte("%%EOF")) {
				t.Fatalf("preset=%s doc=%d malformed PDF", preset, i)
			}
		}
	}
}

func TestPDFInlineFlowKinsokuAndCJKMicroSpacing(t *testing.T) {
	font, err := BundledFont()
	if err != nil {
		t.Fatal(err)
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Unicode", "", bytes.Clone(font))
	pdf.SetFont("Unicode", "", 11)
	pdf.AddPage()

	printer := &pageRenderer{
		pdf:              pdf,
		pdfLayout:        layoutForPreset("standard"),
		cjkVisualSpacing: true,
		punctOpts:        cjktype.OptionsForMode("all"),
	}

	// Narrow width forcing frequent wraps across CJK punctuation.
	flow := inlineFlow{
		printer:     printer,
		x:           18,
		limit:       28, // ~7 CJK chars per line
		size:        11,
		measureOnly: true,
	}
	sample := "中文测试，排版检验。这是「引文」（注释）《标题》：继续前行！问号？结束。"
	for _, r := range sample {
		flow.add(r, inlineStyle{})
	}
	flow.flush(false)

	if len(flow.lines) < 3 {
		t.Fatalf("expected >= 3 wrapped lines, got %d", len(flow.lines))
	}
	for li, line := range flow.lines {
		if len(line) == 0 {
			continue
		}
		if li > 0 && cjktype.IsLineStartForbidden(line[0].value) {
			t.Errorf("line %d starts with forbidden punctuation %q", li, line[0].value)
		}
		if li < len(flow.lines)-1 && cjktype.IsLineEndForbidden(line[len(line)-1].value) {
			t.Errorf("line %d ends with forbidden punctuation %q", li, line[len(line)-1].value)
		}
	}

	// Verify 0.12em micro-spacing matches editorcore.MicroGapEM within 0.02em tolerance.
	gapFlow := inlineFlow{printer: printer, x: 18, limit: 150, size: 12, measureOnly: true}
	for _, r := range "在Go中" {
		gapFlow.add(r, inlineStyle{})
	}
	gapFlow.flush(false)
	if len(gapFlow.lines) != 1 || len(gapFlow.lines[0]) != 4 {
		t.Fatalf("unexpected lines: %+v", gapFlow.lines)
	}
	emMM := 12.0 * 0.352778
	gotEM := gapFlow.lines[0][0].adjustMM / emMM // gap after '在' before 'G'
	if math.Abs(gotEM-editorcore.MicroGapEM) > 0.02 {
		t.Fatalf("PDF CJK-Latin gap = %.4fem, want %.2fem (±0.02em)", gotEM, editorcore.MicroGapEM)
	}
	gotEM2 := gapFlow.lines[0][2].adjustMM / emMM // gap after 'o' before '中'
	if math.Abs(gotEM2-editorcore.MicroGapEM) > 0.02 {
		t.Fatalf("PDF Latin-CJK gap = %.4fem, want %.2fem (±0.02em)", gotEM2, editorcore.MicroGapEM)
	}
}
