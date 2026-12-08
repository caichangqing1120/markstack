package exportpng

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
)

func TestRenderMarkdownProducesLongPNGWithCJKCodeTableAndMermaid(t *testing.T) {
	source := []byte("# 年度技术总结\n\n" +
		"这是一段包含中文和 `inline` 样式的说明文字。\n\n" +
		"> [!TIP]\n> 支持完整代码块高亮、表格、公式与 Mermaid。\n\n" +
		"```go\npackage main\nfunc main() { return }\n```\n\n" +
		"| 模块 | 状态 |\n| --- | --- |\n| 矢量图 | 已就绪 |\n\n" +
		"```mermaid\nflowchart TD\n  开始[需求评审] --> 上线[正式发布]\n```\n")

	data, err := RenderMarkdown(source, nil)
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png.DecodeConfig: %v", err)
	}
	if cfg.Width != 1760 || cfg.Height < 800 {
		t.Fatalf("unexpected PNG dims %dx%d", cfg.Width, cfg.Height)
	}
}

func TestRenderMarkdownResultReportsTruncation(t *testing.T) {
	shortRes, err := RenderMarkdownResult([]byte("# Short\n\nOne paragraph.\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if shortRes.Truncated || shortRes.LogicalHeight != shortRes.RenderedHeight || shortRes.RenderedHeight >= MaxLogicalHeight {
		t.Fatalf("unexpected short result metadata: %+v", shortRes)
	}

	// ~300 paragraphs * 33px > 8192 logical px clamp.
	longMD := []byte(strings.Repeat("这是一段用于验证超长图导出截断标记的测试文本。\n\n", 300))
	longRes, err := RenderMarkdownResult(longMD, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !longRes.Truncated || longRes.LogicalHeight <= MaxLogicalHeight || longRes.RenderedHeight != MaxLogicalHeight {
		t.Fatalf("expected Truncated=true for >8192px doc, got: truncated=%v logical=%.1f rendered=%.1f", longRes.Truncated, longRes.LogicalHeight, longRes.RenderedHeight)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(longRes.PNG))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Height != maxPNGHeight {
		t.Fatalf("clamped PNG height = %d, want %d", cfg.Height, maxPNGHeight)
	}
}

func TestRenderPNGSupports5KImageDetailsDisclosureAndTaskList(t *testing.T) {
	img5K := image.NewRGBA(image.Rect(0, 0, 5120, 10))
	for y := range 10 {
		for x := range 5120 {
			img5K.SetRGBA(x, y, color.RGBA{R: 220, G: 30, B: 40, A: 255})
		}
	}
	var wide5K, tooWide bytes.Buffer
	if err := png.Encode(&wide5K, img5K); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&tooWide, image.NewRGBA(image.Rect(0, 0, 9000, 10))); err != nil {
		t.Fatal(err)
	}
	loader := func(p string) ([]byte, error) {
		switch p {
		case "assets/5k.png":
			return wide5K.Bytes(), nil
		case "assets/9k.png":
			return tooWide.Bytes(), nil
		default:
			return nil, os.ErrNotExist
		}
	}
	md := []byte(
		"<details><summary>折叠摘要 $E=mc^2$</summary><p>内文 $a+b$</p></details>\n\n" +
			"<details open>\n<summary>展开摘要</summary>\n\n- [ ] 待办任务\n- [x] 已完成任务\n\n</details>\n\n" +
			"![fivek](assets/5k.png)\n\n![oversized](assets/9k.png)\n",
	)
	outPNG, err := RenderMarkdown(md, loader)
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(outPNG))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	sawRed5K := false
	b := decoded.Bounds()
	for y := b.Min.Y; y < b.Max.Y && !sawRed5K; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := decoded.At(x, y).RGBA()
			if r>>8 > 200 && g>>8 < 50 && bl>>8 < 60 {
				sawRed5K = true
				break
			}
		}
	}
	if !sawRed5K {
		t.Fatalf("expected 5120x10 red PNG to render onto exported long PNG")
	}
	cardPNG, err := RenderShareCard(md, loader, ShareCardOptions{Theme: ShareThemePaper, ShowFooter: true})
	if err != nil || len(cardPNG) == 0 {
		t.Fatalf("RenderShareCard with 5120x10 PNG failed: %v", err)
	}
}
