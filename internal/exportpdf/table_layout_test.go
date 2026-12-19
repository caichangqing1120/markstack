package exportpdf

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"
)

func makeTinyTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: 60, G: 120, B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestH35AdaptiveTableColumnWidthsAndSplitRows(t *testing.T) {
	font := testFont(t)

	// 1. Uneven 3-column table: ID | 名称 | 200-char description.
	desc := strings.Repeat("详细设计说明文档用于验证按内容自适应分配列宽的算法效果，", 8)
	unevenMD := fmt.Sprintf("| ID | 名称 | 说明 |\n| --- | --- | --- |\n| 1 | 引擎 | %s |\n| 2 | 排版 | %s |\n", desc, desc)
	var proof Proof
	data, err := RenderMarkdownWithOptions([]byte(unevenMD), nil, font, Options{Proof: &proof})
	if err != nil {
		t.Fatalf("uneven table render failed: %v", err)
	}
	_ = inspectPDF(t, data)

	// Extract column widths from the header row cell frames (same Y, 3 adjacent rects).
	var headerRects []ProofItem
	for _, item := range proof.Pages[0] {
		if item.Text == "" && item.Scene == nil && item.Image == "" && item.Fill != 0 && item.Ink != 0 && item.H >= 8 {
			headerRects = append(headerRects, item)
		}
	}
	if len(headerRects) < 3 {
		t.Fatalf("expected 3 header cell rects, got %d", len(headerRects))
	}
	colW := []float64{headerRects[0].W, headerRects[1].W, headerRects[2].W}
	sumW := colW[0] + colW[1] + colW[2]
	wantTotalW := pageWidth - 2*18.0
	if math.Abs(sumW-wantTotalW) > 0.01 {
		t.Fatalf("sum(colW) = %.4f, want %.4f (cols=%v)", sumW, wantTotalW, colW)
	}
	if colW[2] <= colW[0]*2.0 {
		t.Fatalf("expected colW[2] > colW[0]*2.0 for uneven table, got colW=%v", colW)
	}

	// 2. Equal columns degrade to exact equal division.
	equalMD := "| ColA | ColB | ColC |\n| --- | --- | --- |\n| ABCD | ABCD | ABCD |\n"
	var equalProof Proof
	if _, err := RenderMarkdownWithOptions([]byte(equalMD), nil, font, Options{Proof: &equalProof}); err != nil {
		t.Fatalf("equal table render failed: %v", err)
	}
	var eqRects []ProofItem
	for _, item := range equalProof.Pages[0] {
		if item.Text == "" && item.Scene == nil && item.Image == "" && item.Fill != 0 && item.Ink != 0 && item.H >= 8 {
			eqRects = append(eqRects, item)
		}
	}
	if len(eqRects) != 3 {
		t.Fatalf("expected 3 equal header rects, got %d", len(eqRects))
	}
	expectedEach := wantTotalW / 3.0
	for i, r := range eqRects {
		if math.Abs(r.W-expectedEach) > 0.05 {
			t.Fatalf("equal column %d width = %.3f, want %.3f", i, r.W, expectedEach)
		}
	}

	// 3. Multi-page split tall row preserves exact column widths and frame X coordinates across pages.
	hugeDesc := strings.Repeat("跨页长单元格正文内容不断延续用于强制触发表格行内跨页拆分验证边框对齐。", 120)
	splitMD := fmt.Sprintf("| ID | 名称 | 超长说明 |\n| --- | --- | --- |\n| 1 | 长行 | %s |\n", hugeDesc)
	var splitProof Proof
	if _, err := RenderMarkdownWithOptions([]byte(splitMD), nil, font, Options{Proof: &splitProof}); err != nil {
		t.Fatalf("split tall row render failed: %v", err)
	}
	if len(splitProof.Pages) < 2 {
		t.Fatalf("expected split tall row to span >= 2 pages, got %d", len(splitProof.Pages))
	}
	collectRowFrames := func(items []ProofItem) [][2]float64 {
		var out [][2]float64
		for _, it := range items {
			if it.Text == "" && it.Scene == nil && it.Image == "" && it.Fill == 0 && it.Ink != 0 && it.H >= 8 {
				out = append(out, [2]float64{it.X, it.W})
			}
		}
		return out
	}
	p0Frames := collectRowFrames(splitProof.Pages[0])
	p1Frames := collectRowFrames(splitProof.Pages[1])
	if len(p0Frames) < 3 || len(p1Frames) < 3 {
		t.Fatalf("expected 3 cell frames on both split pages, got p0=%d p1=%d", len(p0Frames), len(p1Frames))
	}
	for c := range 3 {
		if math.Abs(p0Frames[c][0]-p1Frames[c][0]) > 0.01 || math.Abs(p0Frames[c][1]-p1Frames[c][1]) > 0.01 {
			t.Fatalf("column %d frame mismatch across split pages: p0=%v p1=%v", c, p0Frames[c], p1Frames[c])
		}
	}

	// 4. Super-long unbreakable URL does not blow up minW (table still renders cleanly).
	urlMD := "| ID | 链接 | 备注 |\n| --- | --- | --- |\n| 1 | https://example.com/" + strings.Repeat("verylongsegment", 20) + " | 正常说明文字 |\n"
	if _, err := RenderMarkdownWithOptions([]byte(urlMD), nil, font, Options{}); err != nil {
		t.Fatalf("table with long URL should not fail layout: %v", err)
	}
}

func TestH36AutoCaptionNumbersCompatibilityAndSequence(t *testing.T) {
	font := testFont(t)
	pngBytes := makeTinyTestPNG(t, 120, 60)
	loadImg := func(name string) ([]byte, error) {
		return pngBytes, nil
	}

	zhSource := strings.Join([]string{
		"# 自动编号测试",
		"",
		"行内小图 ![小图标](icon.png) 与正文混排不应消耗编号。",
		"",
		"$$",
		"E = mc^2",
		"$$",
		"",
		"![系统架构](arch.png)",
		"",
		"![图 2 已手工编号架构](manual.png)",
		"",
		"```mermaid",
		"flowchart LR",
		"  A[输入] --> B[输出]",
		"```",
		"",
		"| 指标 | 图标 |",
		"| --- | --- |",
		"| 速度 | ![表内图](cell.png) |",
	}, "\n") + "\n"

	// 1. Standard preset defaults to autoCaptionNumbers = false.
	stdData, err := RenderMarkdownWithOptions([]byte(zhSource), loadImg, font, Options{Preset: "standard"})
	if err != nil {
		t.Fatalf("standard render failed: %v", err)
	}
	stdText := strings.Join(inspectPDF(t, stdData).pageTexts[0], "\n")
	if strings.Contains(stdText, "图 1") || strings.Contains(stdText, "表 1") {
		t.Fatalf("standard preset must not emit auto captions by default:\n%s", stdText)
	}

	// 2. Academic preset defaults to autoCaptionNumbers = true (zh -> 图 1 / 表 1).
	var academicProof Proof
	acadData, err := RenderMarkdownWithOptions([]byte(zhSource), loadImg, font, Options{
		Preset: "academic",
		Proof:  &academicProof,
	})
	if err != nil {
		t.Fatalf("academic render failed: %v", err)
	}
	var acadText strings.Builder
	for _, pg := range inspectPDF(t, acadData).pageTexts {
		acadText.WriteString(strings.Join(pg, "\n"))
		acadText.WriteByte('\n')
	}
	gotAcad := acadText.String()
	// Independent image 1 -> 图 1 系统架构
	// Independent image 2 (manual prefix) -> 图 2 已手工编号架构 (NOT 图 2 图 2 ...)
	// Mermaid diagram -> 图 3 (math display formula, inline image, and table image did NOT consume figureSeq!)
	// Table -> 表 1
	for _, want := range []string{"图 1 系统架构", "图 2 已手工编号架构", "图 3", "表 1"} {
		if !strings.Contains(gotAcad, want) {
			t.Errorf("academic PDF missing caption %q:\n%s", want, gotAcad)
		}
	}
	if strings.Contains(gotAcad, "图 2 图 2") {
		t.Fatalf("duplicate figure number prefix emitted:\n%s", gotAcad)
	}
	if strings.Contains(gotAcad, "图 4") {
		t.Fatalf("unexpected figure 4 (math or inline/table image consumed figureSeq):\n%s", gotAcad)
	}

	// ProofItems must carry the exact same caption texts.
	var proofText strings.Builder
	for _, pg := range academicProof.Pages {
		for _, item := range pg {
			proofText.WriteString(item.Text)
			proofText.WriteByte('\n')
		}
	}
	for _, want := range []string{"图 1 系统架构", "图 2 已手工编号架构", "图 3", "表 1"} {
		if !strings.Contains(proofText.String(), want) {
			t.Errorf("ProofItems missing caption %q", want)
		}
	}

	// 3. Explicit AutoCaptionNumbers = true on English standard doc -> Figure 1 / Table 1.
	enSource := "# English Report\n\n![Architecture](arch.png)\n\n| Metric | Value |\n| --- | --- |\n| Speed | Fast |\n"
	on := true
	enData, err := RenderMarkdownWithOptions([]byte(enSource), loadImg, font, Options{
		Preset:             "standard",
		Language:           "en",
		AutoCaptionNumbers: &on,
	})
	if err != nil {
		t.Fatalf("english explicit auto caption failed: %v", err)
	}
	var enText strings.Builder
	for _, pg := range inspectPDF(t, enData).pageTexts {
		enText.WriteString(strings.Join(pg, "\n"))
		enText.WriteByte('\n')
	}
	if !strings.Contains(enText.String(), "Figure 1: Architecture") || !strings.Contains(enText.String(), "Table 1") {
		t.Fatalf("expected English auto captions Figure 1 / Table 1, got:\n%s", enText.String())
	}

	// Explicit AutoCaptionNumbers = false overrides academic preset.
	off := false
	acadOffData, err := RenderMarkdownWithOptions([]byte(zhSource), loadImg, font, Options{
		Preset:             "academic",
		AutoCaptionNumbers: &off,
	})
	if err != nil {
		t.Fatalf("academic AutoCaptionNumbers=false failed: %v", err)
	}
	var offText strings.Builder
	for _, pg := range inspectPDF(t, acadOffData).pageTexts {
		offText.WriteString(strings.Join(pg, "\n"))
	}
	if strings.Contains(offText.String(), "图 1") || strings.Contains(offText.String(), "表 1") {
		t.Fatalf("explicit AutoCaptionNumbers=false still emitted captions")
	}
}
