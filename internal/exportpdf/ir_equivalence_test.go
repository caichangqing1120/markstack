package exportpdf

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"

	"markstack/internal/exporthtml"
	"markstack/internal/imagecodec"
)

func encodeTestImage(t *testing.T, format string, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(20 + x*7), G: uint8(40 + y*9), B: 130, A: 255})
		}
	}
	var buf bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buf, img)
	case "jpeg":
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	case "gif":
		err = gif.Encode(&buf, img, nil)
	default:
		t.Fatalf("unsupported format %s", format)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func h98Images(t *testing.T) map[string][]byte {
	t.Helper()
	images := map[string][]byte{
		"img/a.png":     encodeTestImage(t, "png", 48, 32),
		"img/b.jpg":     encodeTestImage(t, "jpeg", 48, 32),
		"img/c.gif":     encodeTestImage(t, "gif", 48, 32),
		"img/adam7.png": adam7TestPNG(t, image.NewGray(image.Rect(0, 0, 64, 32)), 8, 0),
	}
	webpPath := filepath.Join("..", "imagecodec", "testdata", "alpha-webp.base64")
	raw, err := os.ReadFile(webpPath)
	if err != nil {
		t.Fatalf("read webp fixture: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("decode webp fixture base64: %v", err)
	}
	if _, format, err := imagecodec.Decode(decoded); err != nil || format != "webp" {
		t.Fatalf("decode webp fixture: format=%q err=%v", format, err)
	}
	images["img/d.webp"] = decoded
	return images
}

func h98Markdown() string {
	return strings.Join([]string{
		"# 主标题",
		"",
		"> [!NOTE] 提示块",
		"",
		"正文 **加粗** *斜体* `code` [链接](https://example.com) $a^2+b^2=c^2$ 与 {nb}。",
		"",
		"$$",
		"\\sum_{i=1}^{n} i^2 = \\frac{n(n+1)(2n+1)}{6}",
		"$$",
		"",
		"![png](img/a.png)",
		"![jpg](img/b.jpg)",
		"![gif](img/c.gif)",
		"![webp](img/d.webp)",
		"![adam7](img/adam7.png)",
		"",
		"```go",
		"func main() { fmt.Println(\"hi\") }",
		"```",
		"",
		"```mermaid",
		"graph TD; A-->B;",
		"```",
		"",
		"| 列一 | 列二 | 列三 | 列四 | 列五 |",
		"| --- | --- | --- | --- | --- |",
		"| 很宽的内容 " + strings.Repeat("字", 30) + " | 数据 | 数据 | 数据 | 数据 |",
		"",
		"<details><summary>展开</summary><p>细节内容</p></details>",
		"",
		"<span style=\"color:#dc2626\">红色</span> 与 <script>alert(1)</script>",
		"",
		"[TOC]",
		"",
		"居中标题 <!-- markstack:heading-center -->",
		"===",
		"",
		"## 居中二级 <!-- markstack:heading-center -->",
		"",
		"脚注引用[^1]。",
		"",
		"[^1]: 脚注正文。",
	}, "\n")
}

func normalizeProof(p Proof) Proof {
	p.pageAlias = ""
	if len(p.Images) > 0 {
		images := make(map[string][]byte, len(p.Images))
		for name, data := range p.Images {
			images[name] = append([]byte(nil), data...)
		}
		p.Images = images
	}
	return p
}

func compareProofs(t *testing.T, label string, got, want Proof) {
	t.Helper()
	got, want = normalizeProof(got), normalizeProof(want)
	if len(got.Pages) != len(want.Pages) {
		t.Fatalf("%s: page count %d != %d", label, len(got.Pages), len(want.Pages))
	}
	if !reflect.DeepEqual(got.Starts, want.Starts) || !reflect.DeepEqual(got.BlockTags, want.BlockTags) ||
		!reflect.DeepEqual(got.Tables, want.Tables) || !reflect.DeepEqual(got.WrappedCode, want.WrappedCode) ||
		!reflect.DeepEqual(got.Diagrams, want.Diagrams) || got.Truncated != want.Truncated || got.TotalPages != want.TotalPages {
		t.Fatalf("%s: metadata mismatch got starts=%v want=%v tags=%v tables=%v diagrams=%v", label, got.Starts, want.Starts, got.BlockTags, got.Tables, got.Diagrams)
	}
	for i := range want.Pages {
		if len(got.Pages[i]) != len(want.Pages[i]) {
			t.Fatalf("%s: page %d item count %d != %d", label, i, len(got.Pages[i]), len(want.Pages[i]))
		}
		for j := range want.Pages[i] {
			a, b := got.Pages[i][j], want.Pages[i][j]
			if a.X != b.X || a.Y != b.Y || a.W != b.W || a.H != b.H || a.Size != b.Size ||
				a.Text != b.Text || a.Image != b.Image || a.Bold != b.Bold || a.Italic != b.Italic ||
				a.Serif != b.Serif || a.Mono != b.Mono || a.TrueBold != b.TrueBold ||
				a.Ink != b.Ink || a.Fill != b.Fill || a.Block != b.Block || a.Heading != b.Heading || a.Running != b.Running {
				t.Fatalf("%s: page %d item %d mismatch\n got=%+v\nwant=%+v", label, i, j, a, b)
			}
			if (a.Scene == nil) != (b.Scene == nil) || a.Scene != nil && !reflect.DeepEqual(*a.Scene, *b.Scene) {
				t.Fatalf("%s: page %d item %d scene mismatch", label, i, j)
			}
		}
	}
	if len(got.Images) != len(want.Images) {
		t.Fatalf("%s: image count %d != %d", label, len(got.Images), len(want.Images))
	}
	for name, data := range want.Images {
		if !bytes.Equal(got.Images[name], data) {
			t.Fatalf("%s: image %s bytes mismatch", label, name)
		}
	}
}

func TestH98DocIRPDFEquivalence(t *testing.T) {
	font := testFont(t)
	source := []byte(h98Markdown())
	images := h98Images(t)
	load := func(name string) ([]byte, error) {
		data, ok := images[name]
		if !ok {
			return nil, os.ErrNotExist
		}
		return data, nil
	}
	options := Options{Preset: "academic", Header: true, FooterPageNumbers: false, IncludeTOC: true, Title: "等价测试"}

	// Legacy path: sanitized HTML -> renderDocument.
	var legacyProof Proof
	legacyOpts := options
	legacyOpts.Proof = &legacyProof
	var blocks []exporthtml.PDFBlock
	encodes, decodes, parses, renders := installH98Hooks(t)
	var irLegacySize int
	exporthtml.TestLegacyOutputSizeHook = func(size int) { irLegacySize = size }
	t.Cleanup(func() { exporthtml.TestLegacyOutputSizeHook = nil })
	safe, vectors, err := exporthtml.MarkdownForPDFSourcesOnly(source, load, &blocks)
	if err != nil {
		t.Fatal(err)
	}
	legacySize := len(safe)
	legacyOpts.sourceBlocks = blocks
	legacyData, err := renderDocument(safe, font, vectors, legacyOpts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(safe), "data:image/") {
		t.Fatal("legacy sanitized HTML did not use base64 data URIs")
	}
	if *encodes == 0 || *decodes == 0 || *parses != 1 || *renders == 0 {
		t.Fatalf("legacy counters: encodes=%d decodes=%d parses=%d renders=%d, want >0/>0/1/>0", *encodes, *decodes, *parses, *renders)
	}

	// IR path: shared docir document -> RenderIR, no base64 data URIs.
	*encodes, *decodes, *parses, *renders = 0, 0, 0, 0
	irLegacySize = 0
	doc, err := exporthtml.CompileMarkdownForPDF(source, load, true)
	if err != nil {
		t.Fatal(err)
	}
	if irLegacySize != legacySize {
		t.Fatalf("IR legacy quota size = %d, want legacy serialized length %d", irLegacySize, legacySize)
	}
	if len(doc.Images) != len(images) {
		t.Fatalf("IR image assets = %d, want %d", len(doc.Images), len(images))
	}
	webpPNG, webpFormat, err := imagecodec.ForExport(images["img/d.webp"])
	if err != nil || webpFormat != "png" {
		t.Fatalf("webp export: format=%q err=%v", webpFormat, err)
	}
	webpInIR := false
	for _, asset := range doc.Images {
		if bytes.Equal(asset.Data, webpPNG) {
			webpInIR = true
			break
		}
	}
	if !webpInIR {
		t.Fatal("WebP fixture did not enter IR image assets")
	}
	if domContainsSubstring(doc.DocRoot, "data:image/") || domContainsSubstring(doc.DocRoot, "base64,") {
		t.Fatal("IR DOM contains base64 image URIs")
	}
	if !allImagesUseDirectAssets(doc.Main) {
		t.Fatal("IR DOM images do not all reference direct assets")
	}
	var irProof Proof
	irOpts := options
	irOpts.Proof = &irProof
	irData, err := RenderIR(doc, font, irOpts)
	if err != nil {
		t.Fatal(err)
	}
	if !h98ProofHasImage(irProof.Images, webpPNG) {
		t.Fatal("WebP fixture did not enter output image assets")
	}
	if *encodes != 0 || *decodes != 0 || *parses != 0 || *renders != 0 {
		t.Fatalf("IR path counters: encodes=%d decodes=%d parses=%d renders=%d, want 0/0/0/0", *encodes, *decodes, *parses, *renders)
	}
	if len(legacyProof.Images) != len(images) || len(irProof.Images) != len(images) {
		t.Fatalf("output image assets legacy=%d ir=%d, want %d", len(legacyProof.Images), len(irProof.Images), len(images))
	}
	compareProofs(t, "markdown IR vs legacy", irProof, legacyProof)
	irText, legacyText := pdfText(t, irData), pdfText(t, legacyData)
	if len(irText) == 0 || irText != legacyText {
		t.Fatalf("PDF text mismatch: ir=%d bytes legacy=%d bytes equal=%v", len(irText), len(legacyText), irText == legacyText)
	}
	// Original master document must remain unmutated across renders.
	before := doc.Main.FirstChild.Data
	for _, opts := range []Options{{FallbackEmoji: true}, {Repairs: Repairs{CodepointLabels: true}}, {}} {
		if _, err := RenderIR(doc, font, opts); err != nil {
			t.Fatal(err)
		}
	}
	if *encodes != 0 || *decodes != 0 || *parses != 0 || *renders != 0 {
		t.Fatalf("IR isolation renders used legacy paths: encodes=%d decodes=%d parses=%d renders=%d", *encodes, *decodes, *parses, *renders)
	}
	if doc.Main.FirstChild.Data != before {
		t.Fatal("RenderIR mutated the master docir document")
	}

	// Rich HTML IR equivalence.
	richSource := []byte(`<h1>标题</h1><p>正文 <strong>粗</strong> <img src="img/a.png" alt="a"></p><table><tr><th>a</th><th>b</th></tr><tr><td>1</td><td>2</td></tr></table>`)
	*encodes, *decodes, *parses, *renders = 0, 0, 0, 0
	var richLegacyProof Proof
	richLegacyOpts := options
	richLegacyOpts.Proof = &richLegacyProof
	richSafe, err := exporthtml.RenderRichHTML(richSource, load)
	if err != nil {
		t.Fatal(err)
	}
	richLegacySize := len(richSafe)
	if _, err := renderDocument(richSafe, font, nil, richLegacyOpts); err != nil {
		t.Fatal(err)
	}
	if *encodes == 0 || *decodes == 0 || *parses != 1 || *renders == 0 {
		t.Fatalf("rich legacy counters: encodes=%d decodes=%d parses=%d renders=%d", *encodes, *decodes, *parses, *renders)
	}
	*encodes, *decodes, *parses, *renders = 0, 0, 0, 0
	irLegacySize = 0
	richDoc, err := exporthtml.CompileRichHTMLForPDF(richSource, load)
	if err != nil {
		t.Fatal(err)
	}
	if irLegacySize != richLegacySize {
		t.Fatalf("rich IR legacy quota size = %d, want legacy serialized length %d", irLegacySize, richLegacySize)
	}
	if domContainsSubstring(richDoc.DocRoot, "data:image/") || domContainsSubstring(richDoc.DocRoot, "base64,") || !allImagesUseDirectAssets(richDoc.Main) {
		t.Fatal("rich IR DOM contains base64 image URIs")
	}
	var richIRProof Proof
	richIROpts := options
	richIROpts.Proof = &richIRProof
	if _, err := RenderIR(richDoc, font, richIROpts); err != nil {
		t.Fatal(err)
	}
	if *encodes != 0 || *decodes != 0 || *parses != 0 || *renders != 0 {
		t.Fatalf("rich IR counters: encodes=%d decodes=%d parses=%d renders=%d, want 0/0/0/0", *encodes, *decodes, *parses, *renders)
	}
	compareProofs(t, "rich IR vs legacy", richIRProof, richLegacyProof)

	// Input size boundary stays identical.
	if _, err := exporthtml.CompileMarkdownForPDF(bytes.Repeat([]byte("a"), 16<<20+1), load, false); !errors.Is(err, exporthtml.ErrTooLarge) {
		t.Fatalf("oversized markdown err = %v", err)
	}
	if _, err := exporthtml.CompileRichHTMLForPDF(bytes.Repeat([]byte("a"), 16<<20+1), load); !errors.Is(err, exporthtml.ErrTooLarge) {
		t.Fatalf("oversized rich html err = %v", err)
	}
	// DOCX and PNG RenderIR consume the same fragment IR.
	frag, err := exporthtml.CompileFragmentIR(source, true)
	if err != nil || frag.Main == nil || len(frag.Vectors) == 0 {
		t.Fatalf("fragment IR = %+v, %v", frag, err)
	}
}

func installH98Hooks(t *testing.T) (encodes, decodes, parses, renders *int) {
	t.Helper()
	e, d, p, r := 0, 0, 0, 0
	exporthtml.TestBase64EncodeHook = func() { e++ }
	testBase64DecodeHook = func() { d++ }
	testHTMLParseHook = func() { p++ }
	exporthtml.TestHTMLRenderHook = func() { r++ }
	t.Cleanup(func() {
		exporthtml.TestBase64EncodeHook = nil
		testBase64DecodeHook = nil
		testHTMLParseHook = nil
		exporthtml.TestHTMLRenderHook = nil
	})
	return &e, &d, &p, &r
}

func domContainsSubstring(node *htmlnode.Node, needle string) bool {
	if node == nil {
		return false
	}
	if strings.Contains(node.Data, needle) {
		return true
	}
	for _, attr := range node.Attr {
		if strings.Contains(attr.Val, needle) {
			return true
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if domContainsSubstring(child, needle) {
			return true
		}
	}
	return false
}

func allImagesUseDirectAssets(node *htmlnode.Node) bool {
	if node == nil {
		return false
	}
	count := 0
	var walk func(*htmlnode.Node) bool
	walk = func(current *htmlnode.Node) bool {
		if current.Type == htmlnode.ElementNode && strings.EqualFold(current.Data, "img") {
			count++
			hasAsset, hasSrc := false, false
			for _, attr := range current.Attr {
				if strings.EqualFold(attr.Key, "data-ms-asset") && attr.Val != "" {
					hasAsset = true
				}
				if strings.EqualFold(attr.Key, "src") {
					hasSrc = true
				}
			}
			if !hasAsset || hasSrc {
				return false
			}
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			if !walk(child) {
				return false
			}
		}
		return true
	}
	return walk(node) && count > 0
}

const h98CorpusImageBytes = 512 << 10

func h98CorpusPNG(seed byte) []byte {
	raw := makeBenchmarkPNG(352, 352, seed)
	if len(raw)+12+len("Comment\x00") > h98CorpusImageBytes {
		panic("corpus base PNG unexpectedly large")
	}
	need := h98CorpusImageBytes - len(raw) - 12
	payload := make([]byte, 0, need)
	payload = append(payload, "Comment\x00"...)
	for len(payload) < need {
		payload = append(payload, 'x')
	}
	chunk := make([]byte, 0, 12+len(payload))
	chunk = binary.BigEndian.AppendUint32(chunk, uint32(len(payload)))
	chunk = append(chunk, 't', 'E', 'X', 't')
	chunk = append(chunk, payload...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	out := make([]byte, 0, h98CorpusImageBytes)
	out = append(out, raw[:len(raw)-12]...)
	out = append(out, chunk...)
	out = append(out, raw[len(raw)-12:]...)
	return out
}

func h98AssertCorpus(tb testing.TB, images map[string][]byte) {
	tb.Helper()
	if len(images) != 8 {
		tb.Fatalf("corpus image count = %d, want 8", len(images))
	}
	for name, data := range images {
		if len(data) != h98CorpusImageBytes {
			tb.Fatalf("corpus image %s = %d bytes, want %d (512 KiB)", name, len(data), h98CorpusImageBytes)
		}
	}
}

func h98LargeCorpus(count int) ([]byte, map[string][]byte) {
	var b strings.Builder
	images := make(map[string][]byte)
	for i := 0; i < 8; i++ {
		name := fmt.Sprintf("img/p%d.png", i)
		images[name] = h98CorpusPNG(byte(i * 31))
		fmt.Fprintf(&b, "## 章节 %d\n\n![图](%s)\n\n", i+1, name)
		b.WriteString("这是一段用于验证导出管线性能的正文内容，包含 **加粗**、*斜体*、`code` 与 [链接](https://example.com)。\n\n")
		b.WriteString("| A | B | C |\n| --- | --- | --- |\n| 1 | 2 | 3 |\n\n")
	}
	for i := 8; i < count; i++ {
		fmt.Fprintf(&b, "## 章节 %d\n\n段落内容 %d $x^2+y^2=z^2$。\n\n", i+1, i)
	}
	return []byte(b.String()), images
}

func makeBenchmarkPNG(w, h int, seed byte) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	state := uint32(seed)*2654435761 + 12345
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			state ^= state << 13
			state ^= state >> 17
			state ^= state << 5
			img.SetRGBA(x, y, color.RGBA{R: byte(state), G: byte(state >> 8), B: byte(state >> 16), A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func h98BenchLoad(images map[string][]byte, reads, readBytes *int64) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		data, ok := images[name]
		if !ok {
			return nil, os.ErrNotExist
		}
		if reads != nil {
			*reads = *reads + 1
		}
		if readBytes != nil {
			*readBytes = *readBytes + int64(len(data))
		}
		return data, nil
	}
}

// BenchmarkExportPDFPipelineLegacy measures the legacy front-end preparation
// plus DOM construction stage (safeHTML serialization, base64 round-trip and a
// second html.Parse), excluding PDF layout and fpdf font subsetting.
func BenchmarkExportPDFPipelineLegacy(b *testing.B) {
	source, images := h98LargeCorpus(20)
	h98AssertCorpus(b, images)
	load := h98BenchLoad(images, nil, nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var blocks []exporthtml.PDFBlock
		safe, vectors, err := exporthtml.MarkdownForPDFSourcesOnly(source, load, &blocks)
		if err != nil {
			b.Fatal(err)
		}
		if len(blocks) == 0 || len(vectors) == 0 {
			b.Fatal("legacy preparation produced no blocks or vectors")
		}
		parsed, err := htmlnode.Parse(bytes.NewReader(safe))
		if err != nil || parsed == nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkExportPDFPipelineIR measures the IR front-end preparation plus DOM
// construction stage (direct image assets, no base64 round-trip and no second
// HTML serialization/parse), excluding PDF layout and fpdf font subsetting.
func BenchmarkExportPDFPipelineIR(b *testing.B) {
	source, images := h98LargeCorpus(20)
	h98AssertCorpus(b, images)
	load := h98BenchLoad(images, nil, nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := exporthtml.CompileMarkdownForPDF(source, load, true)
		if err != nil || doc == nil || doc.Main == nil {
			b.Fatal(err)
		}
		if len(doc.PDFBlocks) == 0 || len(doc.Images) == 0 || len(doc.Vectors) == 0 {
			b.Fatal("IR preparation produced incomplete document")
		}
	}
}

// BenchmarkExportPDFPipelineLegacyFull measures the full legacy export
// (preparation + DOM construction + PDF layout) as the end-to-end baseline for
// LayoutReuse.
func BenchmarkExportPDFPipelineLegacyFull(b *testing.B) {
	font, err := BundledFont()
	if err != nil {
		b.Skip(err)
	}
	source, images := h98LargeCorpus(20)
	h98AssertCorpus(b, images)
	load := h98BenchLoad(images, nil, nil)
	options := Options{Preset: "standard", Title: "bench"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var blocks []exporthtml.PDFBlock
		safe, vectors, err := exporthtml.MarkdownForPDFSourcesOnly(source, load, &blocks)
		if err != nil {
			b.Fatal(err)
		}
		var proof Proof
		opts := options
		opts.Proof = &proof
		opts.sourceBlocks = blocks
		if _, err := renderDocument(safe, font, vectors, opts); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkExportPDFPipelineLayoutReuse measures end-to-end preview relayout
// from a compiled docir master document, asserting zero image asset reads.
func BenchmarkExportPDFPipelineLayoutReuse(b *testing.B) {
	font, err := BundledFont()
	if err != nil {
		b.Skip(err)
	}
	source, images := h98LargeCorpus(20)
	h98AssertCorpus(b, images)
	var reads, readBytes int64
	load := h98BenchLoad(images, &reads, &readBytes)
	doc, err := exporthtml.CompileMarkdownForPDF(source, load, true)
	if err != nil {
		b.Fatal(err)
	}
	options := Options{Preset: "standard", Title: "bench"}
	b.ReportAllocs()
	b.ResetTimer()
	reads, readBytes = 0, 0
	for i := 0; i < b.N; i++ {
		var proof Proof
		opts := options
		opts.Proof = &proof
		if _, err := RenderIR(doc.CloneDOM(), font, opts); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	if reads != 0 || readBytes != 0 {
		b.Fatalf("LayoutReuse read %d images (%d bytes)", reads, readBytes)
	}
	b.ReportMetric(float64(reads)/float64(b.N), "img-calls/op")
	b.ReportMetric(float64(readBytes)/float64(b.N), "img-B/op")
}
