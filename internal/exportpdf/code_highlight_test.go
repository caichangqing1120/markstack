package exportpdf

import (
	"bytes"
	"strings"
	"testing"
)

func TestRenderMarkdownHighlightsCodeBlockInPDF(t *testing.T) {
	source := "# Code PDF\n\n```go\npackage main\n\nfunc main() {\n\t// 注释很长很长" + strings.Repeat("A", 95) + "\n\tprintln(\"hello\")\n}\n```\n"
	data, err := RenderMarkdown([]byte(source), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) {
		t.Fatalf("invalid PDF envelope (%d bytes)", len(data))
	}
}
