package exportpng

import (
	"bytes"
	"image/png"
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
