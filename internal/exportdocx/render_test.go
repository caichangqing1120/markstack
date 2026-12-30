package exportdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"reflect"
	"strings"
	"testing"

	"markstack/internal/markdownsyntax"
)

func TestCenteredMarkdownHeadingKeepsDOCXAlignment(t *testing.T) {
	source := []byte("# Center" + markdownsyntax.CenterHeadingMarker + "\n\n## Normal\n")
	data, err := RenderMarkdown(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	part := readParts(t, data)["word/document.xml"]
	if !bytes.Contains(part, []byte(`<w:pPr><w:pStyle w:val="Heading1"/><w:jc w:val="center"/>`)) ||
		!bytes.Contains(part, []byte(`<w:pPr><w:pStyle w:val="Heading2"/></w:pPr>`)) ||
		bytes.Count(part, []byte(`<w:jc w:val="center"/>`)) != 1 || bytes.Contains(part, []byte("markstack:heading-center")) {
		t.Fatalf("DOCX heading justification or metadata is wrong: %s", part)
	}
}

func readParts(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := make(map[string][]byte)
	for _, file := range archive.File {
		if _, exists := parts[file.Name]; exists {
			t.Fatalf("duplicate ZIP part %q", file.Name)
		}
		payload, err := io.ReadAll(mustOpen(t, file))
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name] = payload
		if strings.HasSuffix(file.Name, ".xml") || strings.HasSuffix(file.Name, ".rels") {
			var root struct{ XMLName xml.Name }
			decoder := xml.NewDecoder(bytes.NewReader(payload))
			if err := decoder.Decode(&root); err != nil || root.XMLName.Space == "" {
				t.Fatalf("%s: root=%v, error=%v", file.Name, root.XMLName, err)
			}
			if _, err := decoder.Token(); err != io.EOF {
				t.Fatalf("%s: trailing data or invalid XML: %v", file.Name, err)
			}
		}
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml", "word/styles.xml", "word/numbering.xml", "word/_rels/document.xml.rels"} {
		if len(parts[name]) == 0 {
			t.Errorf("missing part %q", name)
		}
	}
	return parts
}

func mustOpen(t *testing.T, file *zip.File) io.Reader {
	t.Helper()
	reader, err := file.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reader.Close() })
	return reader
}

func requireXML(t *testing.T, part []byte, expected ...string) {
	t.Helper()
	for _, value := range expected {
		if !bytes.Contains(part, []byte(value)) {
			t.Errorf("XML missing %q", value)
		}
	}
}

func TestMarkdownSemantics(t *testing.T) {
	source := "\xef\xbb\xbf# Heading one\r\n\r\n## 二级\n\n### Three\n\n#### Four\n\n##### Five\n\n###### Six\n\n" +
		"中文 & English **bold** *italic* ~~strike~~ `x < y` [site](https://example.com/?a=1&b=2)  \nnext line\n\n" +
		"3. Ordered\n   - Nested bullet\n4. Next number\n\n- Bullet\n  1. Nested number\n\n> Quoted\n\n```go\n  first\n\t second\n```\n\n" +
		"| Head | 标题 |\n|---|---|\n| **Cell** | `内联` |\n\n---\n"
	data, err := RenderMarkdown([]byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	document, styles := parts["word/document.xml"], parts["word/styles.xml"]
	var stylesheet struct {
		Styles []struct {
			ID      string `xml:"styleId,attr"`
			Outline *struct {
				Level int `xml:"val,attr"`
			} `xml:"pPr>outlineLvl"`
		} `xml:"style"`
	}
	if err := xml.Unmarshal(styles, &stylesheet); err != nil {
		t.Fatal(err)
	}
	levels := make(map[string]int)
	for _, style := range stylesheet.Styles {
		if style.Outline != nil {
			levels[style.ID] = style.Outline.Level
		}
	}
	for level := range 6 {
		id := fmt.Sprintf("Heading%d", level+1)
		requireXML(t, document, `<w:pStyle w:val="`+id+`"/>`)
		if actual, exists := levels[id]; !exists || actual != level {
			t.Errorf("%s outline level=%d, present=%v; want %d", id, actual, exists, level)
		}
	}
	requireXML(t, document, "中文 &amp; English", "二级", "Nested bullet", "Nested number",
		`<w:b/>`, `<w:i/>`, `<w:strike/>`, `<w:rStyle w:val="InlineCode"/>`, `x &lt; y`,
		`<w:hyperlink r:id=`, `<w:br/>`, `<w:pStyle w:val="Quote"/>`, `<w:ilvl w:val="1"/>`,
		`<w:pStyle w:val="CodeBlock"/>`, `xml:space="preserve">  first</w:t>`, `<w:tab/>`, `xml:space="preserve"> second</w:t>`,
		`<w:tbl>`, `<w:tblHeader/>`, `<w:shd`, `<w:tblBorders>`, `>Cell</w:t>`, `>内联</w:t>`, `<w:bottom`)
	requireXML(t, styles, `w:styleId="Normal"`, `w:styleId="Hyperlink"`, `<w:left`, `Courier New`)
	requireXML(t, parts["word/numbering.xml"], `w:val="bullet"`, `w:val="decimal"`, `<w:startOverride w:val="3"/>`)
	requireXML(t, parts["word/_rels/document.xml.rels"], `TargetMode="External"`, `https://example.com/?a=1&amp;b=2`)
}

func TestRichHTMLImagesAndSafeLinks(t *testing.T) {
	fixtures := make(map[string][]byte)
	for _, format := range []struct {
		path   string
		encode func(io.Writer, image.Image) error
	}{
		{"wide.png", png.Encode},
		{"photo.jpg", func(out io.Writer, img image.Image) error { return jpeg.Encode(out, img, nil) }},
		{"icon.gif", func(out io.Writer, img image.Image) error { return gif.Encode(out, img, nil) }},
	} {
		var buffer bytes.Buffer
		if err := format.encode(&buffer, image.NewRGBA(image.Rect(0, 120, 960, 360))); err != nil {
			t.Fatal(err)
		}
		fixtures[format.path] = buffer.Bytes()
	}
	loads := map[string]int{}
	source := `<h1>文档</h1><div><p><b>Bold</b> <i>Italic</i> <s>Strike</s>` +
		` <a href="jav&#x61;script:alert(1)">unsafe link</a>` +
		` <a href="mailto:hello@example.net">Mail</a><a href="http://example.net/">HTTP</a>` +
		` <a href="//example.net/">relative link</a></p></div>` +
		`<p><img src="wide.png" alt="Wide &amp; tall"><img src="photo.jpg" alt="Photo"><img src="wide.png" alt="Again">` +
		`<img src="missing.png" alt="Missing"><img src="missing.png" alt="Still missing"><img src="corrupt.png" alt="Corrupt">` +
		`<img src="https://example.net/remote.png" alt="Remote"><img src="/secret.png" alt="Absolute">` +
		`<img src="../secret.png" alt="Traversal"><img src="%2e%2e%2fsecret.png" alt="Encoded traversal"><img src="file:///secret.png" alt="File URL">` +
		`<img src="icon.gif" alt="Icon"></p><script>hidden</script>` + "<p>clean\x01文字\ufffe</p>"
	data, err := RenderRichHTML([]byte(source), func(name string) ([]byte, error) {
		loads[name]++
		return fixtures[name], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := (map[string]int{"wide.png": 1, "photo.jpg": 1, "missing.png": 1, "corrupt.png": 1, "icon.gif": 1, "%2e%2e%2fsecret.png": 1}); !reflect.DeepEqual(loads, want) {
		t.Errorf("loaded paths %v; want %v", loads, want)
	}
	parts := readParts(t, data)
	doc, rels := parts["word/document.xml"], parts["word/_rels/document.xml.rels"]
	requireXML(t, doc, `<w:b/>`, `<w:i/>`, `<w:strike/>`, `unsafe link`, `relative link`, `clean文字`,
		`Missing`, `Still missing`, `Corrupt`, `Remote`, `Absolute`, `Traversal`, `File URL`,
		`<wp:extent cx="5274310" cy="1318577"/>`, `descr="Wide &amp; tall"`)
	if got := bytes.Count(doc, []byte("<w:drawing>")); got != 4 {
		t.Errorf("drawings = %d; want 4", got)
	}
	if bytes.Count(doc, []byte("<w:hyperlink ")) != 2 || bytes.Contains(doc, []byte("hidden")) || bytes.Contains(rels, []byte("javascript")) {
		t.Fatal("unsafe content exported as active content")
	}
	requireXML(t, rels, `mailto:hello@example.net`, `http://example.net/`, `media/image1.png`, `media/image2.jpg`, `media/image3.gif`)
	for name, fixture := range map[string]string{"image1.png": "wide.png", "image2.jpg": "photo.jpg", "image3.gif": "icon.gif"} {
		if !bytes.Equal(parts["word/media/"+name], fixtures[fixture]) {
			t.Errorf("embedded %s does not match %s", name, fixture)
		}
	}
}

func TestImageLiteralPercentAndEscapedPaths(t *testing.T) {
	var fixture bytes.Buffer
	if err := png.Encode(&fixture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct{ source, file string }{
		{"a%20b.png", "a%20b.png"},
		{"a%20b.png", "a b.png"},
		{"%2e%2fa%20b.png", "a b.png"},
		{"a%.png", "a%.png"},
	} {
		t.Run(sample.source+"/"+sample.file, func(t *testing.T) {
			output, err := RenderMarkdown([]byte("![picture]("+sample.source+")"), func(name string) ([]byte, error) {
				if name == sample.file {
					return fixture.Bytes(), nil
				}
				return nil, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := readParts(t, output)["word/media/image1.png"]; !bytes.Equal(got, fixture.Bytes()) {
				t.Fatalf("image %q not embedded from %q", sample.source, sample.file)
			}
		})
	}
}

func TestOutputBudget(t *testing.T) {
	data := make([]byte, maxOutput/64)
	doc := document{}
	for index := range 64 {
		doc.media = append(doc.media, part{fmt.Sprintf("word/media/image%d.png", index+1), data})
	}
	if output, err := doc.pack(); !errors.Is(err, ErrTooLarge) || output != nil {
		t.Fatalf("oversize package emitted %d bytes, error=%v", len(output), err)
	}
}

func TestMarkdownRawHTMLStaysInert(t *testing.T) {
	source := []byte("# Heading\n\n<table><tr><td>保留内容</td></tr></table>\n\n" +
		`<script>example()</script><img src="local.png" alt="photo">`)
	data, err := RenderMarkdown(source, func(path string) ([]byte, error) {
		t.Fatalf("raw HTML tried to load %q", path)
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	document := readParts(t, data)["word/document.xml"]
	requireXML(t, document, `w:val="Heading1"`, `&lt;td&gt;保留内容&lt;/td&gt;`, `&lt;script&gt;example()&lt;/script&gt;`)
	if bytes.Contains(document, []byte("<w:drawing>")) || bytes.Contains(document, []byte("<w:tbl>")) {
		t.Fatal("raw HTML was interpreted as document markup")
	}
}

func TestM14MarkdownCalloutsInlineAndMetadata(t *testing.T) {
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewNRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	source := []byte("\ufeff---\r\ntitle: HiddenMetadata\r\n---\r\n# Visible\r\n\r\n" +
		"> [!NOTE] Custom <b>\n> ==Highlight== <u>Underline</u> ~Sub~ ^Super^ <sub>TagSub</sub> <sup>TagSuper</sup> ~~Strike~~\n\n" +
		"> [!TIP]\n> Tip body\n\n> [!IMPORTANT]\n> Important body\n\n> [!WARNING]\n> Warning body\n\n> [!CAUTION]\n> Caution body\n\n" +
		`<u onclick="example()">Raw</u><img src="local.png" alt="Safe"><img src="unsafe.png" onclick="example()"><script>example()<img src="script.png"></script>` +
		"\n\n```html\n<img src=\"fenced.png\">\n```\n")
	loads := map[string]int{}
	data, err := RenderMarkdown(source, func(path string) ([]byte, error) {
		loads[path]++
		if path != "local.png" {
			t.Fatalf("unsafe or fenced image accessed: %s", path)
		}
		return imageData.Bytes(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	part := parts["word/document.xml"]
	requireXML(t, part, `NOTE 提示 · Custom &lt;b&gt;`, `TIP 技巧`, `IMPORTANT 重要`, `WARNING 警告`, `CAUTION 注意`,
		`<w:left w:val="single"`, `<w:color w:val="1E5FA6"/>`, `<w:color w:val="1A7344"/>`, `<w:color w:val="7142A4"/>`,
		`<w:color w:val="8E580A"/>`, `<w:color w:val="AE3037"/>`, `<w:ind w:left="360"/>`,
		`<w:u w:val="single"/>`, `<w:highlight w:val="yellow"/>`, `<w:vertAlign w:val="subscript"/>`,
		`<w:vertAlign w:val="superscript"/>`, `<w:strike/>`, `TagSub`, `TagSuper`, `Visible`, `Raw`, `&lt;script&gt;`)
	if !reflect.DeepEqual(loads, map[string]int{"local.png": 1}) || bytes.Count(part, []byte("<w:drawing>")) != 1 || !bytes.Equal(parts["word/media/image1.png"], imageData.Bytes()) {
		t.Fatalf("safe image was not embedded exactly once: loads=%v document=%s", loads, part)
	}
	if bytes.Contains(part, []byte("HiddenMetadata")) || bytes.Count(part, []byte(`<w:u w:val="single"/>`)) != 1 {
		t.Fatalf("unsafe or unexpected markup: %s", part)
	}
}

func TestDOCXEmbedsMermaidAlongsideEditableMath(t *testing.T) {
	source := []byte("# Diagrams and Math\n\n" +
		"```go\npackage main\nfunc main() { return }\n```\n\n" +
		"```mermaid\nflowchart TD\n    开始[用户下单] --> 完成[支付成功]\n```\n\n" +
		"$$\nE = mc^2\n$$\n\n" +
		"Inline formula $a + b$ in paragraph.\n")
	data, err := RenderMarkdown(source, nil)
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	parts := readParts(t, data)
	requireXML(t, parts["[Content_Types].xml"], `<Default Extension="svg" ContentType="image/svg+xml"/>`)
	doc := parts["word/document.xml"]
	rels := parts["word/_rels/document.xml.rels"]
	requireXML(t, doc, `<w:drawing>`, `<a:blip r:embed=`, `<asvg:svgBlip xmlns:asvg="http://schemas.microsoft.com/office/drawing/2016/SVG/main" r:embed=`, `<w:color w:val="CF222E"/>`)

	var pngCount, svgCount int
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	for name, body := range parts {
		if !strings.HasPrefix(name, "word/media/") {
			continue
		}
		relTarget := strings.TrimPrefix(name, "word/")
		if !bytes.Contains(rels, []byte(relTarget)) {
			t.Errorf("rels missing media target %q", relTarget)
		}
		switch {
		case strings.HasSuffix(name, ".png"):
			pngCount++
			if !bytes.HasPrefix(body, pngHeader) {
				t.Errorf("%s missing PNG header", name)
			}
		case strings.HasSuffix(name, ".svg"):
			svgCount++
			if !bytes.Contains(body, []byte("<svg")) {
				t.Errorf("%s missing <svg element", name)
			}
		}
	}
	if pngCount != 1 || svgCount != 1 || bytes.Count(doc, []byte(`<m:oMath>`)) != 2 {
		t.Fatalf("expected one Mermaid PNG/SVG pair and two editable equations, got png=%d svg=%d", pngCount, svgCount)
	}
	if got := bytes.Count(doc, []byte(`<asvg:svgBlip`)); got != svgCount {
		t.Errorf("<asvg:svgBlip count = %d, want %d", got, svgCount)
	}
}

func TestDOCXA4PageSizeAndCJKStyleProperties(t *testing.T) {
	data, err := RenderMarkdown([]byte("# 中文文档\n\n在Go1.26中测试A4与东亚排版属性。\n\n```go\nvar x = 1\n```\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	doc := parts["word/document.xml"]
	styles := parts["word/styles.xml"]
	requireXML(t, doc, `<w:pgSz w:w="11906" w:h="16838"/>`)
	if bytes.Contains(doc, []byte(`w:w="12240"`)) {
		t.Fatalf("DOCX still contains US Letter width 12240")
	}
	requireXML(t, styles,
		`w:eastAsia="Noto Sans SC"`,
		`<w:kinsoku/>`,
		`<w:autoSpaceDE/>`,
		`<w:autoSpaceDN/>`,
		`<w:autoSpaceDE w:val="0"/>`,
		`<w:autoSpaceDN w:val="0"/>`,
	)
	// Verify ECMA-376 CT_PPrBase element order: in CodeBlock, w:shd must precede w:autoSpaceDE/DN and w:spacing.
	stylesStr := string(styles)
	cbStart := strings.Index(stylesStr, `w:styleId="CodeBlock"`)
	if cbStart < 0 {
		t.Fatal("missing CodeBlock style")
	}
	cbChunk := stylesStr[cbStart:]
	shdIdx := strings.Index(cbChunk, "<w:shd ")
	deIdx := strings.Index(cbChunk, `<w:autoSpaceDE w:val="0"/>`)
	dnIdx := strings.Index(cbChunk, `<w:autoSpaceDN w:val="0"/>`)
	spIdx := strings.Index(cbChunk, "<w:spacing ")
	if !(shdIdx > 0 && shdIdx < deIdx && deIdx < dnIdx && dnIdx < spIdx) {
		t.Fatalf("invalid CT_PPrBase order in CodeBlock: shd=%d autoSpaceDE=%d autoSpaceDN=%d spacing=%d", shdIdx, deIdx, dnIdx, spIdx)
	}
}

func TestDOCXSupports5K8192ImageAndSingleBlockDetailsMath(t *testing.T) {
	var wide5K, tooWide bytes.Buffer
	if err := png.Encode(&wide5K, image.NewRGBA(image.Rect(0, 0, 5120, 10))); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&tooWide, image.NewRGBA(image.Rect(0, 0, 9000, 10))); err != nil {
		t.Fatal(err)
	}
	md := []byte("![fivek](assets/5k.png)\n\n![oversized](assets/9k.png)\n\n<details><summary>公式 $E=mc^2$</summary><p>结果 $a+b$</p></details>\n")
	data, err := RenderMarkdown(md, func(p string) ([]byte, error) {
		switch p {
		case "assets/5k.png":
			return wide5K.Bytes(), nil
		case "assets/9k.png":
			return tooWide.Bytes(), nil
		default:
			return nil, errors.New("missing")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	if !bytes.Equal(parts["word/media/image1.png"], wide5K.Bytes()) {
		t.Fatalf("expected 5120x10 PNG embedded as word/media/image1.png")
	}
	for name, content := range parts {
		if strings.HasPrefix(name, "word/media/") && bytes.Equal(content, tooWide.Bytes()) {
			t.Fatalf("9000x10 oversized PNG should not be embedded (%s)", name)
		}
	}
	if got := bytes.Count(parts["word/document.xml"], []byte(`<m:oMath>`)); got != 2 {
		t.Fatalf("expected two editable equations inside single-block <details>, got %d", got)
	}
}
