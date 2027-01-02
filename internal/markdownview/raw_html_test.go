package markdownview

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"
	"markstack/internal/markdownedit"
)

func TestRawHTMLRemainsAddressable(t *testing.T) {
	for _, raw := range []string{"<!--未识别 **原文** -->", "<unknown>编辑</unknown>", "<script>foo()</script>", "<!-- a\r\nb -->"} {
		src := "# 标题\r\n\r\n" + raw + "\r\n\r\n## 后面\r\n"
		for _, cached := range []bool{false, true} {
			var d markdown.Document
			if cached {
				Project(&d, src, markdownedit.ParseProjection([]byte(src)).Technical)
			} else {
				Parse(&d, src, true)
			}
			if len(d.Blocks) != 3 || d.Blocks[1].Start != strings.Index(src, raw) || d.Blocks[2].Start != strings.Index(src, "##") || Plain(&d, 1) != strings.ReplaceAll(raw, "\r\n", "\n") {
				t.Errorf("raw %q cached=%v blocks=%+v text=%q", raw, cached, d.Blocks, Plain(&d, 1))
			}
		}
	}
}
