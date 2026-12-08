package exportpng

import (
	"bytes"
	"image/png"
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
