package exporthtml

import (
	"errors"
	"github.com/yuin/goldmark/text"
	"strings"
	"testing"
)

func TestMarkdownExportsOnlyGeneratedStaticSVG(t *testing.T) {
	input := "\xef\xbb\xbfPrice \\$100, $$10 and $$20; inline $x_1$ and `$notMath$`.\r\n\r\n" +
		"$$\r\n\\frac{a}{b}\r\n$$\r\n\r\n" +
		"```mermaid\r\ngraph LR\r\nA[\"<script>alert(1)</script>\"] --> B{结束}\r\n```\r\n\r\n" +
		"```mermaid\ngantt\ntitle Roadmap\n```\n\nUnsupported $\\custom{x}$.\n\n" +
		"<svg onload=alert(1)><script>alert(1)</script></svg>\n\n<markstack-vector data-index=\"1\"></markstack-vector>"
	data, err := RenderMarkdown([]byte(input), nil)
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	if strings.Count(output, "<svg ") != 3 || strings.Contains(output, "<script>") || strings.Contains(output, "<markstack-vector") || strings.Contains(output, "<svg onload") {
		t.Fatalf("unsafe or missing vectors: %s", output)
	}
	for _, expected := range []string{"Price $100, $$10 and $$20", "<code>$notMath$</code>", "<polyline", "<polygon", "&lt;script&gt;", "<pre><code>gantt", "不支持的公式"} {
		if !strings.Contains(output, expected) {
			t.Errorf("missing %q in %s", expected, output)
		}
	}
}

func TestMathContourBudgetIncludesGlyphPoints(t *testing.T) {
	source := []byte("$$\\mathscr{" + strings.Repeat("B", 128) + "}$$\n")
	root := markdownParser.Parser().Parse(text.NewReader(source))
	if _, err := collectVectors(root, source, 16<<10); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("contour-rich math exceeded 16KiB budget without rejection: %v", err)
	}
	if _, _, err := MarkdownFragmentWithVectors([]byte(strings.Repeat(string(source)+"\n", 64))); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("many contours exceeded export budget without rejection: %v", err)
	}
	if _, _, err := MarkdownFragmentWithVectors([]byte("$\\mathscr{B}$\n")); err != nil {
		t.Fatalf("ordinary math failed: %v", err)
	}
}
