package exporthtml

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func TestExportThemeSnapshotAndExplicitFontFamiliesAreSafe(t *testing.T) {
	theme := ThemeSnapshot{Paper: 0xf6f0e4, Text: 0x31291f, Muted: 0x766758, Accent: 0x845c36, Code: 0xe8dfd0, Rule: 0xd7c8b4, Quote: 0xeee5d6, QuoteBar: 0xa97745, TableHead: 0xe8dfd0, BodySize: 18, LineHeight: 1.8, ColumnWidth: 620}
	data, err := RenderMarkdownWithOptions([]byte("# 标题\n\nBody and `code`.\n"), nil, Options{Theme: &theme, BodyFontFamily: `Body "Name" </style><script>bad()</script>`, CodeFontFamily: "Fira Code"})
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	for _, want := range []string{"background:#f6f0e4", "color:#31291f", "max-width:620px", "font-size:18px", "line-height:1.8", "Fira Code"} {
		if !strings.Contains(output, want) {
			t.Errorf("snapshot is missing %q", want)
		}
	}
	if strings.Contains(output, "<script>bad()") || strings.Contains(output, "prefers-color-scheme:dark") {
		t.Fatal("font name escaped the style element or the immutable snapshot still follows later system dark mode")
	}
	if !strings.Contains(output, "@media print") || !strings.Contains(output, "background:#fff!important") || !strings.Contains(output, "color:#000!important") {
		t.Fatal("printing a reading theme is not fixed to white paper and black text")
	}
	ordinary, err := RenderMarkdown([]byte("body"), nil)
	if err != nil || !strings.Contains(string(ordinary), "prefers-color-scheme:dark") {
		t.Fatal("default HTML export lost its existing automatic dark behavior")
	}
}

func TestSafeHTMLImageAttributesAndStaticSVGReachExport(t *testing.T) {
	bitmap := image.NewNRGBA(image.Rect(0, 0, 320, 80))
	bitmap.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, bitmap); err != nil {
		t.Fatal(err)
	}
	loader := func(path string) ([]byte, error) {
		if path == "image.svg" {
			return []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="10"><rect width="20" height="10" fill="#f00"/></svg>`), nil
		}
		return encoded.Bytes(), nil
	}
	source := []byte("<img src=\"image.png\" alt=\"中文 &amp; label\" title=\"quoted &quot;title&quot;\" width=\"280\" align=\"right\">\n\n![svg](image.svg)\n")
	data, err := RenderMarkdown(source, loader)
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	for _, want := range []string{`width="280"`, `align="right"`, `title="quoted &#34;title&#34;"`, `data:image/png;base64,`} {
		if !strings.Contains(output, want) {
			t.Errorf("safe image export lost %q", want)
		}
	}
	if strings.Contains(output, "onerror") || strings.Contains(output, "data:image/svg") {
		t.Fatal("active/raw SVG content escaped image export validation")
	}
	unsafe, err := RenderRichHTML([]byte(`<img src="image.png" width="280" onerror="bad()">`), loader)
	if err != nil || bytes.Contains(unsafe, []byte("onerror")) || !bytes.Contains(unsafe, []byte(`width="280"`)) {
		t.Fatal("rich HTML image attributes were not sanitized")
	}
}

func TestSafeHTMLImagePromotionSkipsRawTextContainers(t *testing.T) {
	source := []byte(`Inline <img src="safe.png"> <script>ignored<img src="script.png"></script> <style><img src="style.png"></style> <iframe><img src="frame.png"></iframe> <img src="after.png">` + "\n\n```html\n<img src=\"code.png\">\n```\n")
	for _, render := range []struct {
		name string
		run  func([]byte, func(string) ([]byte, error)) ([]byte, error)
	}{{"html", RenderMarkdown}, {"fragment", func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
		result, _, err := RenderClipboardHTML(source, load)
		return []byte(result), err
	}}} {
		t.Run(render.name, func(t *testing.T) {
			var loaded []string
			_, err := render.run(source, func(path string) ([]byte, error) {
				loaded = append(loaded, path)
				return smallPNG(t), nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(loaded, ",") != "safe.png,after.png" {
				t.Fatalf("raw-text/code images activated: %v", loaded)
			}
		})
	}
}

func TestExportThemeMarkUsesReadableInkHTML(t *testing.T) {
	theme := ThemeSnapshot{Paper: 0x22221f, Text: 0xeeeae1, BodySize: 16, LineHeight: 1.6, ColumnWidth: 800}
	data, err := RenderMarkdownWithOptions([]byte("Ordinary <mark>Readable highlight</mark>.\n"), nil, Options{Theme: &theme})
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	if !strings.Contains(output, "mark{color:#293238}") || !strings.Contains(output, "color:#eeeae1") {
		t.Fatal("themed mark still inherits pale document ink over its pale yellow highlight")
	}
	ordinary, err := RenderMarkdown([]byte("Ordinary <mark>Readable highlight</mark>.\n"), nil)
	if err != nil || strings.Contains(string(ordinary), "mark{color:#293238}") {
		t.Fatal("publication defaults changed while fixing the reading theme")
	}
}

func TestFootnoteBacklinksOnlyNormalizeGeneratedPublicationNodes(t *testing.T) {
	source := []byte("Author arrow ↩︎ stays. A note[^one].\n\n[^one]: Footnote proof.\n")
	data, _, err := MarkdownForPDF(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	if !strings.Contains(output, `class="footnote-backref"`) || !strings.Contains(output, `href="#fnref:1"`) || !strings.Contains(output, `>[back]</a>`) || !strings.Contains(output, "Author arrow ↩︎ stays.") {
		t.Fatalf("publication backlink lost readable text, its target, or the author's arrow: %s", output)
	}
	html, err := RenderMarkdown(source, nil)
	if err != nil || strings.Contains(string(html), ">[back]</a>") {
		t.Fatal("HTML's existing supported backlink was changed")
	}
}
