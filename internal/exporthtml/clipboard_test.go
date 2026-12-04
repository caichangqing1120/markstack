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

	source := []byte("# Title\n\n" +
		"Paragraph with **bold** and `inline`.\n\n" +
		"> Quote text\n\n" +
		"> [!NOTE]\n> Callout body\n\n" +
		"| ColA | ColB |\n| --- | --- |\n| 1 | 2 |\n\n" +
		"```go\nfmt.Println(\"hi\")\n```\n\n" +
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
}
