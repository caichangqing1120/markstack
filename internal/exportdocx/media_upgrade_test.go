package exportdocx

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestImageFormatsDOCXEmbedsVerifiedWebPAndStaticSVGAsPNG(t *testing.T) {
	encoded, err := os.ReadFile(filepath.Join("..", "imagecodec", "testdata", "alpha-webp.base64"))
	if err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	fixtures := map[string][]byte{"alpha.webp": webp, "static.svg": []byte(`<svg viewBox="0 0 100 50"><rect width="100" height="50" fill="#1199ee"/><text x="4" y="28">Hi</text></svg>`), "unsafe.svg": []byte(`<svg><script>active()</script></svg>`)}
	data, err := RenderMarkdown([]byte("![webp](alpha.webp)\n\n![static](static.svg)\n\n![unsafe fallback](unsafe.svg)\n"), func(path string) ([]byte, error) { return fixtures[path], nil })
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	if bytes.Count(parts["word/document.xml"], []byte("<w:drawing>")) != 2 || !bytes.Contains(parts["word/document.xml"], []byte("unsafe fallback")) {
		t.Fatalf("DOCX omitted supported media or activated unsafe SVG: %s", parts["word/document.xml"])
	}
	for name, raw := range parts {
		if !strings.HasPrefix(name, "word/media/") {
			continue
		}
		if !strings.HasSuffix(name, ".png") {
			t.Fatalf("untrusted source format embedded directly: %s", name)
		}
		if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
			t.Fatalf("invalid PNG %s: %v", name, err)
		}
	}
}

func TestImageAttributesDOCXWidthAndStandaloneAlignment(t *testing.T) {
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewNRGBA(image.Rect(0, 0, 320, 160))); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, source string
		pixels       int64
		align        string
	}{
		{"legacy-natural", `<p><img src="p.png" title="markstack-width=50%"></p>`, 160, ""},
		{"pixels-right", `<p><img src="p.png" width="280" align="right"></p>`, 280, "right"},
		{"bare-center", `<img src="p.png" width="280" align="center">`, 280, "center"},
		{"clamped", `<p><img src="p.png" width="4096" align="left"></p>`, 0, "left"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := RenderRichHTML([]byte(test.source), func(string) ([]byte, error) { return buffer.Bytes(), nil })
			if err != nil {
				t.Fatal(err)
			}
			doc := readParts(t, data)["word/document.xml"]
			wantWidth := test.pixels * emuPerPixel
			if test.pixels == 0 {
				wantWidth = pageWidth * emuPerTwip
			}
			if width := firstImageExtent(t, doc); width != wantWidth {
				t.Fatalf("width=%d, want %d; %s", width, wantWidth, doc)
			}
			if test.align != "" && !bytes.Contains(doc, []byte(`<w:jc w:val="`+test.align+`"/>`)) {
				t.Fatalf("standalone alignment lost: %s", doc)
			}
		})
	}
	data, err := RenderRichHTML([]byte(`<p>before <img src="p.png" width="160" align="right"> after</p>`), func(string) ([]byte, error) { return buffer.Bytes(), nil })
	if err != nil {
		t.Fatal(err)
	}
	if doc := readParts(t, data)["word/document.xml"]; bytes.Contains(doc, []byte(`<w:jc w:val="right"/>`)) {
		t.Fatalf("inline image aligned the entire text paragraph: %s", doc)
	}
}

func firstImageExtent(t *testing.T, document []byte) int64 {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(document))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			t.Fatal("drawing extent missing")
		}
		if err != nil {
			t.Fatal(err)
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "extent" {
			for _, attribute := range start.Attr {
				if attribute.Name.Local == "cx" {
					value, err := strconv.ParseInt(attribute.Value, 10, 64)
					if err != nil {
						t.Fatal(err)
					}
					return value
				}
			}
		}
	}
}
