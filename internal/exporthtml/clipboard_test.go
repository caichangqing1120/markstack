package exporthtml

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestRenderClipboardHTMLProducesInlineStyledHTMLAndAssets(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	pngBytes := pngBuf.Bytes()

	source := []byte("# Title\n\n## Section\n\n" +
		"Paragraph with **bold** and `inline`.\n\n" +
		"> Quote text\n\n" +
		"> [!NOTE]\n> Callout body\n\n" +
		"| ColA | ColB |\n| --- | --- |\n| 1 | 2 |\n\n" +
		"```go\nfunc main() { fmt.Println(\"hi\") }\n```\n\n" +
		"```mermaid\nflowchart TD\n  A --> B\n```\n\n" +
		"Inline $a+b$ math.\n\n" +
		"![sample](sample.png)\n")

	richHTML, plainAlt, err := RenderClipboardHTML(source, func(rel string) ([]byte, error) {
		if rel == "sample.png" {
			return pngBytes, nil
		}
		return nil, nil
	})
	if err != nil {
		t.Fatalf("RenderClipboardHTML: %v", err)
	}

	if strings.ContainsRune(richHTML, '\x00') || strings.ContainsRune(plainAlt, '\x00') {
		t.Fatal("output contains NUL byte")
	}
	if strings.Contains(richHTML, "<style>") || strings.Contains(richHTML, "<script") {
		t.Fatalf("richHTML should use inline style instead of <style>/<script>: %s", richHTML)
	}
	wantB64 := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	for _, needle := range []string{
		`style="`,
		`border-collapse:collapse`,
		`border-left:4px solid #d0d7de`,
		`background:#f6f8fa`,
		`<span style="color:#CF222E;"`,
		`<svg`,
		wantB64,
		`Title`,
		`ColA`,
	} {
		if !strings.Contains(richHTML, needle) {
			t.Errorf("richHTML missing %q", needle)
		}
	}
	for _, needle := range []string{"Title", "Paragraph with bold", "Quote text", "Callout body", "ColA"} {
		if !strings.Contains(plainAlt, needle) {
			t.Errorf("plainAlt missing %q; got:\n%s", needle, plainAlt)
		}
	}

	for _, theme := range []ClipboardTheme{ClipboardThemeWechatBlue, ClipboardThemeEditorial, ClipboardThemeDarkCode} {
		themed, _, err := RenderClipboardHTMLWithTheme(source, theme, nil)
		if err != nil {
			t.Fatalf("theme %q failed: %v", theme, err)
		}
		if theme == ClipboardThemeDarkCode && !strings.Contains(themed, "background:#0d1117") {
			t.Fatalf("dark-code theme missing dark pre background: %s", themed)
		}
		if theme == ClipboardThemeWechatBlue && !strings.Contains(themed, "#2563eb") {
			t.Fatalf("wechat-blue theme missing blue accent: %s", themed)
		}
		if theme == ClipboardThemeEditorial && !strings.Contains(themed, "#b91c1c") {
			t.Fatalf("editorial theme missing editorial accent: %s", themed)
		}
	}
}

func TestWeChatClipboardPreservesInlineSVGVectorsAndAppendsFootnotes(t *testing.T) {
	source := []byte("# 公众号文章\n\n" +
		"行内公式 $E=mc^2$ 与链接 [墨栈仓库](https://github.com/caichangqing1120/markstack) 以及重复链接 [同链接](https://github.com/caichangqing1120/markstack) 与 [Go 官网](https://go.dev/)。\n\n" +
		"```mermaid\nflowchart LR\n  Start --> Publish\n```\n")

	richHTML, plainAlt, err := RenderClipboardHTMLWithTheme(source, ClipboardThemeWechatBlue, nil)
	if err != nil {
		t.Fatalf("RenderClipboardHTMLWithTheme(wechat-blue): %v", err)
	}
	if strings.Count(richHTML, "<svg") < 2 {
		t.Fatalf("wechat-blue theme must preserve inline <svg> vectors (inline math + mermaid) consistent with RenderPublishHTML:\n%s", richHTML)
	}
	if strings.Contains(richHTML, "data:image/png;base64,") {
		t.Fatalf("wechat-blue theme must not emit data:image/png URIs for vectors (stripped by WeChat on paste):\n%s", richHTML)
	}
	for _, needle := range []string{
		`class="markstack-wechat-refs"`,
		`参考链接`,
		`>[1]</sup>`,
		`>[2]</sup>`,
		`[1] 墨栈仓库: https://github.com/caichangqing1120/markstack`,
		`[2] Go 官网: https://go.dev/`,
	} {
		if !strings.Contains(richHTML, needle) {
			t.Errorf("wechat-blue richHTML missing %q:\n%s", needle, richHTML)
		}
	}
	if strings.Contains(richHTML, "[3]") {
		t.Errorf("duplicate URL should reuse footnote index [1], got [3] in:\n%s", richHTML)
	}
	if !strings.Contains(plainAlt, "参考链接") {
		t.Errorf("plainAlt should include reference links section, got:\n%s", plainAlt)
	}
}
