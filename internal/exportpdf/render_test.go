package exportpdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"markstack/internal/markdownsyntax"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"unicode"
)

func TestCenteredHeadingPDFOmitsMetadata(t *testing.T) {
	data, err := RenderMarkdown([]byte("# 文件标题"+markdownsyntax.CenterHeadingMarker+"\n\n正文\n"), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	visible := pdfText(t, data)
	if !strings.Contains(visible, "文件标题") || !strings.Contains(visible, "正文") || strings.Contains(visible, "markstack:heading-center") {
		t.Fatalf("centered PDF text = %q", visible)
	}
}

func testFont(t *testing.T) []byte {
	t.Helper()
	path := os.Getenv("MARKSTACK_PDF_FONT")
	if path == "" {
		font, err := BundledFont()
		if err != nil {
			t.Fatal(err)
		}
		return font
	}
	font, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if os.Getenv("MARKSTACK_PDF_ARTIFACT_DIR") != "" {
			t.Fatalf("PDF acceptance requires a Unicode font: %s", path)
		}
		t.Skipf("Unicode PDF font unavailable: %s", path)
	}
	if err != nil {
		t.Fatal(err)
	}
	return font
}

func pdfText(t *testing.T, data []byte) string {
	t.Helper()
	var command *exec.Cmd
	if _, err := exec.LookPath("pdftotext"); err == nil {
		input := filepath.Join(t.TempDir(), "input.pdf")
		if err := os.WriteFile(input, data, 0600); err != nil {
			t.Fatalf("write temporary PDF: %v", err)
		}
		command = exec.Command("pdftotext", "-enc", "UTF-8", "-layout", input, "-")
	} else if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath("swift"); err != nil {
			t.Skip("PDF text extractor unavailable")
		}
		command = exec.Command("swift", "-e", `import Foundation; import PDFKit
guard let document = PDFDocument(data: FileHandle.standardInput.readDataToEndOfFile()) else { exit(2) }
for index in 0..<document.pageCount {
    if index > 0 { print("\u{000C}", terminator: "") }
    print(document.page(at: index)?.string ?? "")
}`)
		command.Stdin = bytes.NewReader(data)
	} else {
		t.Skip("PDF text extractor unavailable")
	}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("PDF text extraction: %v: %s", err, output)
	}
	// PDF text extraction uses platform-native line endings on Windows.
	// All render comparisons are about document text, so normalize them here.
	text := strings.ReplaceAll(string(output), "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

func savePDFArtifact(t *testing.T, name string, data []byte) {
	t.Helper()
	if directory := os.Getenv("MARKSTACK_PDF_ARTIFACT_DIR"); directory != "" {
		if err := os.MkdirAll(directory, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenderRejectsUnsupportedSupplementaryText(t *testing.T) {
	t.Setenv("MARKSTACK_PDF_SUPPLEMENTARY_FONT", "none")
	font, err := BundledFont()
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		name, source, codepoint string
		render                  func([]byte, func(string) ([]byte, error), []byte) ([]byte, error)
	}{
		{"markdown-inline", "# Heading\n\nBefore **\U0001f642** after.\n", "U+1F642", RenderMarkdown},
		{"first-supplementary-rune", "First **\U00010000**", "U+10000", RenderMarkdown},
		{"markdown-code", "```text\n\U0002000b\n```\n", "U+2000B", RenderMarkdown},
		{"rich-entity", "<p>Before &#x1F642; after.</p>", "U+1F642", RenderRichHTML},
		{"rich-table", "<table><tr><td>\U0002000b</td><td>tail</td></tr></table>", "U+2000B", RenderRichHTML},
		{"rich-literal", "<p>Lead</p><script>\U0001f642</script>", "U+1F642", RenderRichHTML},
		{"missing-image-label", "<p><img src='missing.png' alt='&#x1F642;'></p>", "U+1F642", RenderRichHTML},
		{"heading", "# Heading \U0001f642", "U+1F642", RenderMarkdown},
		{"list", "- Item \U0001f642", "U+1F642", RenderMarkdown},
		{"quote", "> Quote \U0001f642", "U+1F642", RenderMarkdown},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			data, err := fixture.render([]byte(fixture.source), nil, font)
			if len(data) != 0 || err == nil || !strings.Contains(err.Error(), fixture.codepoint) {
				t.Fatalf("expected refusal with %s and no PDF bytes, got %d bytes and %v", fixture.codepoint, len(data), err)
			}
		})
	}
}

func TestRenderAllowsSupplementaryTextOutsidePDFLayout(t *testing.T) {
	font, err := BundledFont()
	if err != nil {
		t.Fatal(err)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	loadImage := func(path string) ([]byte, error) {
		if path == "local.png" {
			return pngData.Bytes(), nil
		}
		return nil, os.ErrNotExist
	}
	for _, fixture := range []struct{ name, source string }{
		{"link-destination", "<p><a href='https://example.test/\U0001f642'>safe label</a></p>"},
		{"root-text", "<p>safe label</p>\U0001f642"},
		{"standalone-inline", "<strong>\U0001f642</strong><p>safe label</p>"},
		{"standalone-unavailable-image", "<img src='missing.png' alt='\U0001f642'><p>safe label</p>"},
		{"loaded-image-alternative", "<p>safe label <img src='local.png' alt='\U0001f642'></p>"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			data, err := RenderRichHTML([]byte(fixture.source), loadImage, font)
			if err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) {
				t.Fatalf("text outside PDF layout prevented export: %v", err)
			}
			if output := pdfText(t, data); !strings.Contains(output, "safe label") {
				t.Fatalf("PDF omitted supported text: %q", output)
			}
		})
	}
}

func TestRenderMarkdownChineseTextFlowsAcrossPages(t *testing.T) {
	source := "# 墨栈导出\n\n第一段中文可选中。\n\n" + strings.Repeat("后续段落应该完整分页。\n\n", 100) + "最后一段。\n"
	data, err := RenderMarkdown([]byte(source), nil, testFont(t))
	if err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("PDF header=%q, error=%v", data[:min(len(data), 12)], err)
	}
	savePDFArtifact(t, "Markdown.pdf", data)
	text := pdfText(t, data)
	for _, value := range []string{"墨栈导出", "第一段中文可选中。", "最后一段。"} {
		if !strings.Contains(text, value) {
			t.Fatalf("PDF omitted %q from selectable text: %q", value, text[:min(len(text), 200)])
		}
	}
	if !strings.Contains(text, "\f") {
		t.Fatal("long PDF did not contain a page boundary")
	}
}

func TestRenderRichHTMLKeepsUnknownContentInert(t *testing.T) {
	source := `<p>正文 &amp; 中文</p><x-unknown>未知</x-unknown><script>alert(1)</script><p><a href="javascript:alert(2)">危险链接</a></p>`
	data, err := RenderRichHTML([]byte(source), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	savePDFArtifact(t, "Rich.pdf", data)
	text := pdfText(t, data)
	for _, value := range []string{"正文 & 中文", "未知", "危险链接", "<script>alert(1)</script>"} {
		if !strings.Contains(text, value) {
			t.Fatalf("PDF omitted inert content %q: %q", value, text)
		}
	}
	if bytes.Contains(data, []byte("/JavaScript")) || bytes.Contains(data, []byte("/URI (javascript:")) {
		t.Fatal("PDF retained an active script or dangerous link")
	}
}

func TestRenderMarkdownTableAndLocalImage(t *testing.T) {
	var imageBytes bytes.Buffer
	bitmap := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for row := range 180 {
		for column := range 320 {
			if column < 160 {
				bitmap.Set(column, row, color.RGBA{R: 215, G: 66, B: 55, A: 255})
			} else {
				bitmap.Set(column, row, color.RGBA{R: 28, G: 141, B: 168, A: 255})
			}
		}
	}
	if err := png.Encode(&imageBytes, bitmap); err != nil {
		t.Fatal(err)
	}
	loads := 0
	load := func(path string) ([]byte, error) {
		loads++
		if path != "assets/p.png" {
			t.Fatalf("unexpected asset path: %q", path)
		}
		return imageBytes.Bytes(), nil
	}
	source := "| 列 | 值 |\n| --- | --- |\n| A | 中文 |\n\n![本地图](assets/p.png)\n\n![远程](https://example.org/p.png)\n"
	data, err := RenderMarkdown([]byte(source), load, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	if loads != 1 || !bytes.Contains(data, []byte("/Subtype /Image")) {
		t.Fatalf("local image missing or remote fetched: loads=%d image=%v", loads, bytes.Contains(data, []byte("/Subtype /Image")))
	}
	savePDFArtifact(t, "Table-Image.pdf", data)
	text := pdfText(t, data)
	for _, value := range []string{"列", "值", "中文", "图片不可用"} {
		if !strings.Contains(text, value) {
			t.Fatalf("PDF omitted %q: %q", value, text)
		}
	}
}

func TestRenderRichHTMLTableCellRetainsLocalImage(t *testing.T) {
	var imageBytes bytes.Buffer
	bitmap := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for row := range 180 {
		for column := range 320 {
			bitmap.Set(column, row, color.RGBA{R: 30, G: 156, B: 127, A: 255})
		}
	}
	if err := png.Encode(&imageBytes, bitmap); err != nil {
		t.Fatal(err)
	}
	loads := 0
	load := func(path string) ([]byte, error) {
		loads++
		if path != "assets/cell.png" {
			t.Fatalf("unexpected table asset: %q", path)
		}
		return imageBytes.Bytes(), nil
	}
	source := `<table><tbody><tr><th>列</th><td>说明 <img src="assets/cell.png" alt="单元格图"></td></tr></tbody></table>`
	data, err := RenderRichHTML([]byte(source), load, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	if loads != 1 || !bytes.Contains(data, []byte("/Subtype /Image")) {
		t.Fatalf("table image omitted: loads=%d embedded=%v", loads, bytes.Contains(data, []byte("/Subtype /Image")))
	}
	if text := pdfText(t, data); !strings.Contains(text, "说明") || !strings.Contains(text, "列") {
		t.Fatalf("table text lost: %q", text)
	}
	savePDFArtifact(t, "Table-Cell-Image.pdf", data)
}

func TestRenderLongMixedParagraphUsesAvailableWidth(t *testing.T) {
	lead := strings.Repeat("甲", 30)
	tail := strings.Repeat("丙", 25)
	font := testFont(t)
	plain, err := RenderMarkdown([]byte(lead+" 乙 "+tail), nil, font)
	if err != nil {
		t.Fatal(err)
	}
	mixed, err := RenderMarkdown([]byte(lead+" **乙** "+tail), nil, font)
	if err != nil {
		t.Fatal(err)
	}
	savePDFArtifact(t, "Mixed-Long.pdf", mixed)
	firstLine := func(data []byte) string {
		return strings.SplitN(strings.TrimSpace(pdfText(t, data)), "\n", 2)[0]
	}
	plainLine, mixedLine := firstLine(plain), firstLine(mixed)
	if len([]rune(mixedLine))+3 < len([]rune(plainLine)) {
		t.Fatalf("mixed paragraph wraps early: plain first line=%q, mixed first line=%q", plainLine, mixedLine)
	}
	text := pdfText(t, mixed)
	if strings.Count(text, "甲") != 30 || strings.Count(text, "乙") != 1 || strings.Count(text, "丙") != 25 {
		t.Fatalf("mixed paragraph lost source glyphs: %q", text)
	}
}

func TestRenderMarkdownOrderedListKeepsNumberAndText(t *testing.T) {
	source := "9. 第九项\n10. 第十项\n"
	data, err := RenderMarkdown([]byte(source), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, data)
	if first, second := strings.Index(text, "9. 第九项"), strings.Index(text, "10. 第十项"); first < 0 || second <= first {
		t.Fatalf("ordered list number/order lost: %q", text)
	}
}

func TestRenderMarkdownQuoteDoesNotExposeBorderAsText(t *testing.T) {
	data, err := RenderMarkdown([]byte("> 引用中文\n"), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, data)
	if !strings.Contains(text, "引用中文") || strings.Contains(text, "│") {
		t.Fatalf("blockquote border became text: %q", text)
	}
}

func TestRenderWelcomePDFArtifact(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "examples", "Welcome.md"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := RenderMarkdown(source, nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	savePDFArtifact(t, "Welcome-renderer.pdf", data)
	text := pdfText(t, data)
	if !strings.Contains(text, "墨栈") || !strings.Contains(text, "你的文字留在本机") || !strings.Contains(text, "Markdown 文档") || strings.Contains(text, "│") {
		t.Fatalf("Welcome PDF lost content or exposed quote border: %q", text)
	}
}

func TestRenderMarkdownInlineStylesAndSafeLink(t *testing.T) {
	source := "常规 **加粗** *斜体* `代码` [链接](https://example.org) [危险](javascript:alert(1))\n"
	data, err := RenderMarkdown([]byte(source), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, data)
	for _, value := range []string{"常规", "加粗", "斜体", "代码", "链接", "危险"} {
		if !strings.Contains(text, value) {
			t.Fatalf("styled PDF lost %q: %q", value, text)
		}
	}
	if !bytes.Contains(data, []byte("/URI (https://example.org)")) || bytes.Contains(data, []byte("/URI (javascript:")) {
		t.Fatal("PDF lost a safe link or activated an unsafe URL")
	}
}

func TestM14MarkdownCalloutsInlineAndMetadata(t *testing.T) {
	source := []byte("\ufeff---\r\ntitle: HiddenMetadata\r\n---\r\n# Visible\r\n\r\n" +
		"> [!NOTE] Custom\n> ==Highlight== <u>Underline</u> ~Sub~ ^Super^ <sub>TagSub</sub> <sup>TagSuper</sup> ~~Strike~~\n\n" +
		"> [!TIP]\n> Tip body\n\n> [!IMPORTANT]\n> Important body\n\n> [!WARNING]\n> Warning body\n\n> [!CAUTION]\n> Caution body\n\n" +
		`<table><tr><td>Raw</td></tr></table><img src="local.png"><script>example()</script>`)
	data, err := RenderMarkdown(source, func(path string) ([]byte, error) {
		t.Fatalf("raw image accessed: %s", path)
		return nil, nil
	}, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	parsed := inspectPDF(t, data)
	var text strings.Builder
	for _, page := range parsed.pageTexts {
		text.WriteString(strings.Join(page, " "))
	}
	for _, expected := range []string{"NOTE 提示 · Custom", "TIP 技巧", "IMPORTANT 重要", "WARNING 警告", "CAUTION 注意", "Highlight", "Underline", "Sub", "Super", "TagSub", "TagSuper", "Strike", "Visible", "<td>Raw</td>"} {
		if !strings.Contains(text.String(), expected) {
			t.Errorf("missing %q in %q", expected, text.String())
		}
	}
	if strings.Contains(text.String(), "HiddenMetadata") {
		t.Fatal("metadata leaked into reader-facing PDF")
	}
	page := bytes.Join(parsed.pages, nil)
	for _, operator := range []string{"0.118 0.373 0.651 RG", "0.102 0.451 0.267 RG", "0.443 0.259 0.643 RG", "0.557 0.345 0.039 RG", "0.682 0.188 0.216 RG", "1.000 0.922 0.667 rg", "0.62 w"} {
		if !bytes.Contains(page, []byte(operator)) {
			t.Errorf("PDF stream missing %q", operator)
		}
	}
	fontSize := regexp.MustCompile(`/F\S+\s+8\.58\s+Tf`)
	if len(fontSize.FindAll(page, -1)) < 4 {
		t.Fatal("PDF did not use reduced inline script size")
	}
}

func TestRenderPDFRejectsInvalidSourceAndMissingFont(t *testing.T) {
	if _, err := RenderMarkdown([]byte{0xff}, nil, testFont(t)); err == nil {
		t.Fatal("invalid UTF-8 exported")
	}
	if _, err := RenderMarkdown([]byte("# Title"), nil, nil); err == nil {
		t.Fatal("missing Unicode font exported")
	}
}

func TestRenderRichHTMLSplitsTallTableRowAcrossPagesAndRejectsUnfitColumns(t *testing.T) {
	const repeats = 1800
	source := "<table><tr><td>" + strings.Repeat("超长内容", repeats) + "</td></tr></table>"
	data, err := RenderRichHTML([]byte(source), nil, testFont(t))
	if err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("tall table row failed to split gracefully: len=%d err=%v", len(data), err)
	}
	parsed := inspectPDF(t, data)
	if len(parsed.pages) < 2 {
		t.Fatalf("expected tall table row to span multiple pages, got %d", len(parsed.pages))
	}
	var all strings.Builder
	for _, runs := range parsed.pageTexts {
		all.WriteString(strings.Join(runs, ""))
	}
	if got := strings.Count(all.String(), "超长内容"); got != repeats {
		t.Fatalf("split tall table row preserved %d repeats, want %d", got, repeats)
	}

	// Truly unlayoutable table (60 columns => width <= 4mm padding) still returns ErrLayout.
	tooWide := "<table><tr>" + strings.Repeat("<td>x</td>", 60) + "</tr></table>"
	if bad, err := RenderRichHTML([]byte(tooWide), nil, testFont(t)); !errors.Is(err, ErrLayout) || bad != nil {
		t.Fatalf("60-column table produced len=%d err=%v, want ErrLayout", len(bad), err)
	}
}

// The PDF inspector parses the bytes the renderer produced instead of calling
// an external tool: poppler is not part of the test environment, every page has
// to be checked, and text runs have to be proven present in the real content
// streams. go-pdf/fpdf writes UTF-16BE literal strings for the embedded UTF-8
// font, so the page text decodes without font glyph tables.

type pdfObject struct {
	dictionary string
	stream     []byte
	decoded    []byte
}

type pdfImagePlacement struct {
	name       string
	x, y, w, h float64
}

type inspectedPDF struct {
	mediaWidth, mediaHeight float64
	objects                 map[int]pdfObject
	pages                   [][]byte
	pageTexts               [][]string
	images                  [][]pdfImagePlacement
	fontFile                []byte
	toUnicode               bool
	typeZero                bool
}

var (
	pdfObjectStart = regexp.MustCompile(`(?s)(\d+)\s+0\s+obj\b`)
	pdfPageType    = regexp.MustCompile(`/Type\s*/Page\b`)
	pdfPagesType   = regexp.MustCompile(`/Type\s*/Pages\b`)
	pdfCount       = regexp.MustCompile(`/Count\s+(\d+)`)
	pdfMediaBox    = regexp.MustCompile(`/MediaBox\s*\[\s*([\d.]+)\s+([\d.]+)\s+([\d.]+)\s+([\d.]+)\s*\]`)
	pdfContentsRef = regexp.MustCompile(`/Contents\s+(\d+)\s+0\s+R`)
	pdfContentsArr = regexp.MustCompile(`/Contents\s*\[([^\]]*)\]`)
	pdfKids        = regexp.MustCompile(`/Kids\s*\[([^\]]*)\]`)
	pdfFontFile2   = regexp.MustCompile(`/FontFile2\s+(\d+)\s+0\s+R`)
	pdfImagePlace  = regexp.MustCompile(`q\s+([\d.]+)\s+0\s+0\s+([\d.]+)\s+([\d.]+)\s+([\d.]+)\s+cm\s+/(\S+)\s+Do\s+Q`)
	pdfXObjectDict = regexp.MustCompile(`/XObject\s*<<([^>]*)>>`)
	pdfXObjectRef  = regexp.MustCompile(`/(\S+)\s+\d+\s+0\s+R\b`)
)

func inspectPDF(t *testing.T, data []byte) inspectedPDF {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) {
		t.Fatal("not a complete PDF")
	}
	objects := map[int]pdfObject{}
	var order []int
	starts := pdfObjectStart.FindAllSubmatchIndex(data, -1)
	for index, match := range starts {
		number := 0
		fmt.Sscanf(string(data[match[2]:match[3]]), "%d", &number)
		start := match[1]
		end := len(data)
		if index+1 < len(starts) {
			end = starts[index+1][0]
		}
		chunk := data[start:end]
		dictionary := string(chunk)
		object := pdfObject{dictionary: dictionary}
		if marker := bytes.Index(chunk, []byte("stream\r\n")); marker >= 0 {
			object.dictionary = string(chunk[:marker])
			rawStart := marker + len("stream\r\n")
			if raw := chunk[rawStart:]; bytes.Contains(raw, []byte("endstream")) {
				raw = raw[:bytes.LastIndex(raw, []byte("endstream"))]
				raw = bytes.TrimSuffix(raw, []byte("\r\n"))
				object.stream = raw
			}
		} else if marker := bytes.Index(chunk, []byte("stream\n")); marker >= 0 {
			object.dictionary = string(chunk[:marker])
			rawStart := marker + len("stream\n")
			if raw := chunk[rawStart:]; bytes.Contains(raw, []byte("endstream")) {
				raw = raw[:bytes.LastIndex(raw, []byte("endstream"))]
				raw = bytes.TrimSuffix(raw, []byte("\n"))
				object.stream = raw
			}
		}
		if bytes.Contains([]byte(object.dictionary), []byte("/FlateDecode")) && len(object.stream) > 0 {
			reader, err := zlib.NewReader(bytes.NewReader(object.stream))
			if err == nil {
				object.decoded, _ = io.ReadAll(reader)
				reader.Close()
				if object.decoded == nil {
					t.Fatalf("object %d stream did not inflate", number)
				}
			}
		}
		objects[number] = object
		order = append(order, number)
		for _, resources := range pdfXObjectDict.FindAllStringSubmatch(object.dictionary, -1) {
			names := make(map[string]bool)
			for _, reference := range pdfXObjectRef.FindAllStringSubmatch(resources[1], -1) {
				name := reference[1]
				if names[name] {
					t.Errorf("PDF object %d repeats XObject resource /%s", number, name)
				}
				names[name] = true
			}
		}
	}
	if len(objects) == 0 || len(order) != len(starts) {
		t.Fatalf("parsed %d of %d PDF objects", len(objects), len(starts))
	}
	inspected := inspectedPDF{objects: objects, toUnicode: bytes.Contains(data, []byte("/ToUnicode")), typeZero: bytes.Contains(data, []byte("/Subtype /Type0"))}
	// Page order and media box come from the page tree.
	pageNumbers := func() []int {
		for _, number := range order {
			dictionary := objects[number].dictionary
			if pdfPagesType.MatchString(dictionary) {
				if kids := pdfKids.FindStringSubmatch(dictionary); kids != nil {
					var numbers []int
					for _, reference := range regexp.MustCompile(`(\d+)\s+0\s+R`).FindAllStringSubmatch(kids[1], -1) {
						value := 0
						fmt.Sscanf(reference[1], "%d", &value)
						numbers = append(numbers, value)
					}
					return numbers
				}
			}
		}
		return nil
	}()
	if kids := pageNumbers; len(kids) > 0 {
		children := 0
		for _, number := range order {
			if pdfPageType.MatchString(objects[number].dictionary) && !pdfPagesType.MatchString(objects[number].dictionary) {
				children++
			}
		}
		if children != len(kids) {
			t.Fatalf("page tree children=%d page objects=%d", len(kids), children)
		}
		var declared int
		for _, number := range order {
			if pdfPagesType.MatchString(objects[number].dictionary) {
				if count := pdfCount.FindStringSubmatch(objects[number].dictionary); count != nil {
					fmt.Sscanf(count[1], "%d", &declared)
				}
			}
		}
		if declared != len(kids) {
			t.Fatalf("page tree /Count=%d kids=%d", declared, len(kids))
		}
	}
	var pages []int
	for _, number := range order {
		dictionary := objects[number].dictionary
		if pdfPageType.MatchString(dictionary) && !pdfPagesType.MatchString(dictionary) {
			pages = append(pages, number)
		}
	}
	if len(pages) == 0 {
		t.Fatal("PDF has no page object")
	}
	if len(pageNumbers) > 0 && len(pageNumbers) != len(pages) {
		t.Fatalf("page tree lists %d pages but %d page objects exist", len(pageNumbers), len(pages))
	}
	// Use the page-tree order when fpdf wrote one; object order otherwise.
	if len(pageNumbers) > 0 {
		pages = pageNumbers
	}
	if box := pdfMediaBox.FindStringSubmatch(objects[pages[0]].dictionary); box == nil {
		for _, number := range order {
			if match := pdfMediaBox.FindStringSubmatch(objects[number].dictionary); match != nil {
				box = match
				break
			}
		}
		if box == nil {
			t.Fatal("PDF has no MediaBox")
		}
		inspected.mediaWidth, inspected.mediaHeight = parseFloat(box[3]), parseFloat(box[4])
	} else {
		inspected.mediaWidth, inspected.mediaHeight = parseFloat(box[3]), parseFloat(box[4])
	}
	for _, number := range pages {
		dictionary := objects[number].dictionary
		var content []byte
		for _, reference := range pdfContentsRef.FindAllStringSubmatch(dictionary, -1) {
			id := 0
			fmt.Sscanf(reference[1], "%d", &id)
			content = append(content, objects[id].decoded...)
		}
		if array := pdfContentsArr.FindStringSubmatch(dictionary); array != nil {
			for _, reference := range regexp.MustCompile(`(\d+)\s+0\s+R`).FindAllStringSubmatch(array[1], -1) {
				id := 0
				fmt.Sscanf(reference[1], "%d", &id)
				content = append(content, objects[id].decoded...)
			}
		}
		texts := pdfContentTexts(content)
		inspected.pages = append(inspected.pages, content)
		inspected.pageTexts = append(inspected.pageTexts, texts)
		inspected.images = append(inspected.images, pdfContentImages(content))
	}
	if file := pdfFontFile2.FindStringSubmatch(dataToDictionary(data, objects, order)); file != nil {
		id := 0
		fmt.Sscanf(file[1], "%d", &id)
		inspected.fontFile = objects[id].decoded
	}
	return inspected
}

func parseFloat(value string) float64 {
	result := 0.0
	fmt.Sscanf(value, "%f", &result)
	return result
}

// dataToDictionary concatenates the object dictionaries so the font descriptor
// reference can be found without another full walk.
func dataToDictionary(_ []byte, objects map[int]pdfObject, order []int) string {
	var output strings.Builder
	for _, number := range order {
		output.WriteString(objects[number].dictionary)
		output.WriteByte('\n')
	}
	return output.String()
}

// pdfContentTexts extracts the literal strings FPDF draws with Tj, unescaping
// PDF literal-string escapes and decoding the UTF-16BE bytes of the UTF-8 font.
func pdfContentTexts(content []byte) []string {
	var texts []string
	for index := 0; index < len(content); index++ {
		if content[index] != '(' {
			continue
		}
		value, next, ok := pdfLiteral(content, index)
		if !ok {
			continue
		}
		index = next
		if runes, ok := utf16BE(value); ok {
			texts = append(texts, string(runes))
		}
	}
	return texts
}

// pdfLiteral reads one PDF literal string starting at the opening parenthesis.
func pdfLiteral(content []byte, start int) ([]byte, int, bool) {
	var output []byte
	for index := start + 1; index < len(content); index++ {
		switch content[index] {
		case '(':
			depth := 1
			for index++; index < len(content) && depth > 0; index++ {
				switch content[index] {
				case '\\':
					index++
				case '(':
					depth++
				case ')':
					depth--
				}
			}
			return nil, index, false
		case ')':
			return output, index, true
		case '\\':
			index++
			if index >= len(content) {
				return nil, index, false
			}
			escaped := content[index]
			switch escaped {
			case 'n':
				output = append(output, '\n')
			case 'r':
				output = append(output, '\r')
			case 't':
				output = append(output, '\t')
			case 'b':
				output = append(output, '\b')
			case 'f':
				output = append(output, '\f')
			case '(', ')', '\\':
				output = append(output, escaped)
			case '\r':
				if index+1 < len(content) && content[index+1] == '\n' {
					index++
				}
			case '\n':
				// Line continuation contributes nothing.
			default:
				if escaped >= '0' && escaped <= '7' {
					value := int(escaped - '0')
					for count := 0; count < 2 && index+1 < len(content) && content[index+1] >= '0' && content[index+1] <= '7'; count++ {
						index++
						value = value*8 + int(content[index]-'0')
					}
					output = append(output, byte(value))
				} else {
					output = append(output, escaped)
				}
			}
		default:
			output = append(output, content[index])
		}
	}
	return nil, len(content), false
}

func utf16BE(value []byte) ([]rune, bool) {
	if len(value) == 0 || len(value)%2 != 0 {
		return nil, false
	}
	runes := make([]rune, 0, len(value)/2)
	for index := 0; index < len(value); index += 2 {
		runes = append(runes, rune(value[index])<<8|rune(value[index+1]))
	}
	return runes, true
}

func pdfContentImages(content []byte) []pdfImagePlacement {
	var placements []pdfImagePlacement
	for _, match := range pdfImagePlace.FindAllSubmatch(content, -1) {
		placements = append(placements, pdfImagePlacement{
			name: string(match[5]),
			w:    parseFloat(string(match[1])),
			h:    parseFloat(string(match[2])),
			x:    parseFloat(string(match[3])),
			y:    parseFloat(string(match[4])),
		})
	}
	return placements
}

// TestRenderLongChineseMixedDocumentCoversEveryPage builds one controlled long
// Chinese sample with mixed inline styles, both list kinds, a quote, a six
// column wide table, an image inside a table cell, a standalone image, a code
// fence and inert unknown/malicious HTML, then inspects every page of the PDF
// with the Go parser above: page count, per-page extractable Chinese text,
// section order, font embedding, image placement and inert output.
func TestRenderLongChineseMixedDocumentCoversEveryPage(t *testing.T) {
	var imageBytes bytes.Buffer
	bitmap := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for row := range 360 {
		for column := range 640 {
			value := color.RGBA{R: 215, G: 66, B: 55, A: 255}
			if column >= 320 {
				value = color.RGBA{R: 28, G: 141, B: 168, A: 255}
			}
			bitmap.Set(column, row, value)
		}
	}
	if err := png.Encode(&imageBytes, bitmap); err != nil {
		t.Fatal(err)
	}
	loads := 0
	load := func(relative string) ([]byte, error) {
		loads++
		if relative != "assets/p.png" {
			t.Fatalf("unexpected asset %q", relative)
		}
		return imageBytes.Bytes(), nil
	}
	const sections = 30
	var source strings.Builder
	source.WriteString("# 墨栈长中文导出\n\n")
	for index := 1; index <= sections; index++ {
		fmt.Fprintf(&source, "第%02d段标记：这是中文混排段落，包含 **加粗**、*斜体*、`代码` 与 [链接](https://example.org/%d)。\n\n", index, index)
	}
	source.WriteString("- 无序列表第一项\n- 无序列表第二项\n\n1. 有序列表第一项\n2. 有序列表第二项\n\n> 引用中文段落继续\n\n")
	source.WriteString("| 第一列 | 第二列 | 第三列 | 第四列 | 第五列 | 第六列 |\n| --- | --- | --- | --- | --- | --- |\n")
	for row := 1; row <= 3; row++ {
		fmt.Fprintf(&source, "| 宽表单元%d | 数值%d | 说明%d | 数据%d | 内容%d | 备注%d |\n", row, row, row, row, row, row)
	}
	source.WriteString("| ![表格图](assets/p.png) | 表格图右 | 单元格三 | 单元格四 | 单元格五 | 单元格六 |\n\n")
	source.WriteString("![独立图](assets/p.png)\n\n```go\nfmt.Println(\"代码中文\")\n```\n\n")
	source.WriteString("<script>alert(1)</script>\n\n<x-widget onclick=\"alert(2)\">未知节点</x-widget>\n")
	data, err := RenderMarkdown([]byte(source.String()), load, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	savePDFArtifact(t, "Long-Mixed.pdf", data)
	if loads != 1 || !bytes.Contains(data, []byte("/Subtype /Image")) {
		t.Fatalf("table/standalone image loads=%d embedded=%v", loads, bytes.Contains(data, []byte("/Subtype /Image")))
	}
	pdf := inspectPDF(t, data)
	if len(pdf.pages) < 2 {
		t.Fatalf("long mixed sample rendered %d page(s), want multiple", len(pdf.pages))
	}
	if pdf.mediaWidth <= 0 || pdf.mediaHeight <= 0 {
		t.Fatalf("page media box=%vx%v", pdf.mediaWidth, pdf.mediaHeight)
	}
	if !pdf.typeZero || !pdf.toUnicode {
		t.Fatalf("font embedding: Type0=%v ToUnicode=%v", pdf.typeZero, pdf.toUnicode)
	}
	if len(pdf.fontFile) < 1024 || !bytes.HasPrefix(pdf.fontFile, []byte{0, 1, 0, 0}) {
		t.Fatalf("embedded font file=%d bytes, header=%x", len(pdf.fontFile), pdf.fontFile[:min(len(pdf.fontFile), 4)])
	}
	for _, forbidden := range []string{"/JavaScript", "/OpenAction", "/URI (javascript:", "/AA "} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Errorf("PDF contains active content %q", forbidden)
		}
	}
	compact := func(value string) string {
		return strings.Map(func(character rune) rune {
			if unicode.IsSpace(character) {
				return -1
			}
			return character
		}, value)
	}
	pages := make([]string, len(pdf.pageTexts))
	for index, runs := range pdf.pageTexts {
		pages[index] = compact(strings.Join(runs, ""))
		if pages[index] == "" {
			t.Errorf("page %d has no extractable text", index+1)
		}
	}
	headingPage, rawFirstLinePage := -1, -1
	for index, page := range pages {
		if strings.Contains(page, compact("原始 HTML（未执行）")) {
			headingPage = index
		}
		if strings.Contains(page, compact("<script>alert(1)</script>")) {
			rawFirstLinePage = index
		}
	}
	if headingPage < 0 || rawFirstLinePage < 0 || headingPage != rawFirstLinePage {
		t.Errorf("raw HTML heading page=%d first content page=%d, want the same page", headingPage+1, rawFirstLinePage+1)
	}
	all := compact(strings.Join(pages, ""))
	pageOfSection := map[int]int{}
	for index, page := range pages {
		for section := 1; section <= sections; section++ {
			marker := fmt.Sprintf("第%02d段标记", section)
			if !strings.Contains(page, marker) {
				continue
			}
			if previous, ok := pageOfSection[section]; ok {
				t.Errorf("section %d appears on pages %d and %d", section, previous+1, index+1)
			}
			pageOfSection[section] = index
		}
	}
	for section := 1; section <= sections; section++ {
		if _, ok := pageOfSection[section]; !ok {
			t.Errorf("section %d missing from every page", section)
		}
	}
	if pageOfSection[1] != 0 {
		t.Errorf("first section on page %d, want page 1", pageOfSection[1]+1)
	}
	if pageOfSection[sections] <= pageOfSection[1] {
		t.Errorf("sections did not flow across pages: first page %d last page %d", pageOfSection[1]+1, pageOfSection[sections]+1)
	}
	for _, lastPageText := range []string{"<script>alert(1)</script>", "</x-widget>"} {
		if !strings.Contains(pages[len(pages)-1], compact(lastPageText)) {
			t.Errorf("last page %d lost trailing inert content %q", len(pages), lastPageText)
		}
	}
	previous := -1
	for section := 1; section <= sections; section++ {
		page := pageOfSection[section]
		if page < previous {
			t.Errorf("section order went backwards at section %d", section)
		}
		previous = page
	}
	for _, expected := range []string{
		"墨栈长中文导出", "加粗", "斜体", "代码", "链接",
		"无序列表第一项", "无序列表第二项", "有序列表第一项", "有序列表第二项", "引用中文段落继续",
		"第一列", "第二列", "第三列", "第四列", "第五列", "第六列",
		"宽表单元1", "数值3", "说明3", "数据3", "内容3", "备注3",
		"表格图", "表格图右", "单元格三", "单元格四", "单元格五", "单元格六",
		"fmt.Println", "代码中文", "未知节点", "<script>alert(1)</script>",
	} {
		if !strings.Contains(all, compact(expected)) {
			t.Errorf("PDF text lost %q", expected)
		}
	}
	placed := 0
	for pageIndex, placements := range pdf.images {
		for _, placement := range placements {
			placed++
			if placement.w <= 0 || placement.h <= 0 {
				t.Errorf("page %d image %q has empty rect %+v", pageIndex+1, placement.name, placement)
			}
			if placement.x < 0 || placement.y < 0 || placement.x+placement.w > pdf.mediaWidth+0.01 || placement.y+placement.h > pdf.mediaHeight+0.01 {
				t.Errorf("page %d image %q is cropped by the page: %+v media=%vx%v", pageIndex+1, placement.name, placement, pdf.mediaWidth, pdf.mediaHeight)
			}
		}
	}
	if placed != 2 {
		t.Errorf("image placements=%d want the table cell and standalone image", placed)
	}
}

func TestRenderRichHTMLDoesNotReserveSpaceForOrdinaryHeadingAndPre(t *testing.T) {
	for _, separator := range []string{"", "\n"} {
		source := strings.Repeat("<p>A</p>", 27) + "<h2> </h2>" + separator + "<pre>line</pre>"
		data, err := RenderRichHTML([]byte(source), nil, testFont(t))
		if err != nil {
			t.Fatal(err)
		}
		pages := inspectPDF(t, data).pageTexts
		if len(pages) != 1 || !strings.Contains(strings.Join(pages[0], ""), "line") {
			t.Fatalf("separator %q: ordinary pre ended up on %d pages, want 1", separator, len(pages))
		}
	}
}

func TestRenderLongRawHTMLPreContinuesAcrossPages(t *testing.T) {
	var source strings.Builder
	source.WriteString(`<html><body><main><p>正文</p></main><section class="unsupported"><h2>原始 HTML（未执行）</h2><pre>`)
	for line := 1; line <= 150; line++ {
		fmt.Fprintf(&source, "raw-line-%03d\n", line)
	}
	source.WriteString(`</pre></section></body></html>`)
	data, err := render([]byte(source.String()), testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	pages := inspectPDF(t, data).pageTexts
	if len(pages) < 2 {
		t.Fatalf("long raw HTML rendered %d page(s), want multiple", len(pages))
	}
	first := strings.Join(pages[0], "")
	if !strings.Contains(first, "原始 HTML（未执行）") || !strings.Contains(first, "raw-line-001") {
		t.Errorf("raw HTML heading and first line split: %q", first)
	}
	all := make([]string, 0, len(pages))
	for _, page := range pages {
		all = append(all, strings.Join(page, ""))
	}
	text := strings.Join(all, "")
	for line := 1; line <= 150; line++ {
		marker := fmt.Sprintf("raw-line-%03d", line)
		if count := strings.Count(text, marker); count != 1 {
			t.Errorf("raw HTML %q occurs %d times, want once", marker, count)
		}
	}
	if !strings.Contains(all[len(all)-1], "raw-line-150") {
		t.Error("last page lost the final raw HTML line")
	}
}

type pdfOutlineEntry struct {
	title    string
	page     int
	children []pdfOutlineEntry
}

func parsePDFOutlines(t *testing.T, data []byte) []pdfOutlineEntry {
	t.Helper()
	type rawObj struct {
		body string
	}
	objRe := regexp.MustCompile(`(?s)(\d+)\s+0\s+obj\b(.*?)endobj`)
	objects := make(map[int]rawObj)
	for _, match := range objRe.FindAllSubmatch(data, -1) {
		var id int
		fmt.Sscanf(string(match[1]), "%d", &id)
		objects[id] = rawObj{body: string(match[2])}
	}
	rootRefRe := regexp.MustCompile(`/Outlines\s+(\d+)\s+0\s+R`)
	rootMatch := rootRefRe.FindSubmatch(data)
	if rootMatch == nil {
		return nil
	}
	var rootID int
	fmt.Sscanf(string(rootMatch[1]), "%d", &rootID)

	refField := func(body, key string) int {
		re := regexp.MustCompile(key + `\s+(\d+)\s+0\s+R`)
		m := re.FindStringSubmatch(body)
		if m == nil {
			return 0
		}
		var id int
		fmt.Sscanf(m[1], "%d", &id)
		return id
	}
	destPage := func(body string) int {
		re := regexp.MustCompile(`/Dest\s*\[\s*(\d+)\s+0\s+R`)
		m := re.FindStringSubmatch(body)
		if m == nil {
			return 0
		}
		var pageObj int
		fmt.Sscanf(m[1], "%d", &pageObj)
		if pageObj < 3 || (pageObj-1)%2 != 0 {
			return 0
		}
		return (pageObj - 1) / 2
	}
	decodeTitle := func(body string) string {
		idx := strings.Index(body, "/Title (")
		if idx < 0 {
			return ""
		}
		var raw []byte
		escaped := false
		for i := idx + len("/Title ("); i < len(body); i++ {
			ch := body[i]
			if escaped {
				switch ch {
				case 'n':
					raw = append(raw, '\n')
				case 'r':
					raw = append(raw, '\r')
				case 't':
					raw = append(raw, '\t')
				default:
					raw = append(raw, ch)
				}
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == ')' {
				break
			}
			raw = append(raw, ch)
		}
		if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
			var runes []rune
			for i := 2; i+1 < len(raw); i += 2 {
				runes = append(runes, rune(uint16(raw[i])<<8|uint16(raw[i+1])))
			}
			return string(runes)
		}
		return string(raw)
	}

	visited := make(map[int]bool)
	var walk func(firstID, parentID int) []pdfOutlineEntry
	walk = func(firstID, parentID int) []pdfOutlineEntry {
		var entries []pdfOutlineEntry
		prevID := 0
		for id := firstID; id != 0; {
			if visited[id] {
				t.Fatalf("cycle detected in PDF outline object %d", id)
			}
			visited[id] = true
			obj, ok := objects[id]
			if !ok {
				t.Fatalf("missing PDF outline object %d", id)
			}
			if gotParent := refField(obj.body, `/Parent`); gotParent != parentID {
				t.Errorf("outline %d parent=%d want %d", id, gotParent, parentID)
			}
			if gotPrev := refField(obj.body, `/Prev`); gotPrev != prevID {
				t.Errorf("outline %d prev=%d want %d", id, gotPrev, prevID)
			}
			entry := pdfOutlineEntry{
				title: decodeTitle(obj.body),
				page:  destPage(obj.body),
			}
			if childFirst := refField(obj.body, `/First`); childFirst != 0 {
				entry.children = walk(childFirst, id)
			}
			entries = append(entries, entry)
			prevID = id
			id = refField(obj.body, `/Next`)
		}
		return entries
	}

	rootObj, ok := objects[rootID]
	if !ok {
		t.Fatalf("missing /Outlines root object %d", rootID)
	}
	return walk(refField(rootObj.body, `/First`), rootID)
}

func TestRenderMarkdownGeneratesHierarchicalPDFOutlines(t *testing.T) {
	source := strings.Join([]string{
		"# 第一章 概述",
		"",
		"开篇正文。",
		"",
		"## 1.1 背景",
		"",
		"背景说明。",
		"",
		"### 1.1.1 公式 $E=mc^2$",
		"",
		strings.Repeat("这是一段用于撑开分页的中文正文内容。\n\n", 45),
		"## 1.2 第二页章节",
		"",
		"第二页正文。",
		"",
		"# 第二章 总结",
		"",
		"收尾。",
	}, "\n")

	data, err := RenderMarkdown([]byte(source), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("/PageMode /UseOutlines")) {
		t.Fatalf("expected /PageMode /UseOutlines in PDF catalog")
	}

	outlines := parsePDFOutlines(t, data)
	if len(outlines) != 2 {
		t.Fatalf("top-level outlines=%d want 2: %+v", len(outlines), outlines)
	}
	if outlines[0].title != "第一章 概述" || outlines[0].page != 1 {
		t.Fatalf("outline[0]=%+v want 第一章 概述 on page 1", outlines[0])
	}
	if len(outlines[0].children) != 2 {
		t.Fatalf("chapter 1 children=%d want 2: %+v", len(outlines[0].children), outlines[0].children)
	}
	if outlines[0].children[0].title != "1.1 背景" || outlines[0].children[0].page != 1 {
		t.Fatalf("child[0]=%+v want 1.1 背景 on page 1", outlines[0].children[0])
	}
	if len(outlines[0].children[0].children) != 1 || outlines[0].children[0].children[0].title != "1.1.1 公式 E=mc^2" {
		t.Fatalf("grandchild=%+v want 1.1.1 公式 E=mc^2", outlines[0].children[0].children)
	}
	if outlines[0].children[1].title != "1.2 第二页章节" || outlines[0].children[1].page < 2 {
		t.Fatalf("child[1]=%+v want 1.2 第二页章节 on page >= 2", outlines[0].children[1])
	}
	if outlines[1].title != "第二章 总结" || outlines[1].page < outlines[0].children[1].page {
		t.Fatalf("outline[1]=%+v want 第二章 总结 on page >= %d", outlines[1], outlines[0].children[1].page)
	}

	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath("swift"); err == nil {
			cmd := exec.Command("swift", "-e", `import Foundation; import PDFKit
guard let doc = PDFDocument(data: FileHandle.standardInput.readDataToEndOfFile()),
      let root = doc.outlineRoot else { exit(2) }
func dump(_ node: PDFOutline, _ depth: Int) {
    for i in 0..<node.numberOfChildren {
        guard let child = node.child(at: i) else { continue }
        let page = child.destination?.page.map { doc.index(for: $0) + 1 } ?? 0
        print("\(depth)|\(child.label ?? "")|\(page)")
        dump(child, depth + 1)
    }
}
dump(root, 0)`)
			cmd.Stdin = bytes.NewReader(data)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("PDFKit outline verification failed: %v: %s", err, out)
			}
			got := strings.TrimSpace(string(out))
			for _, want := range []string{
				"0|第一章 概述|1",
				"1|1.1 背景|1",
				"2|1.1.1 公式 E=mc^2|1",
				"1|1.2 第二页章节|",
				"0|第二章 总结|",
			} {
				if !strings.Contains(got, want) {
					t.Errorf("PDFKit outline missing %q in:\n%s", want, got)
				}
			}
		}
	}
}

func TestRenderMarkdownNormalizesSkippedAndNonH1Outlines(t *testing.T) {
	source := "## 起始二级\n\n#### 跳级四级\n\n# 一级标题\n\n### 跳级三级\n\n## 回退二级\n"
	data, err := RenderMarkdown([]byte(source), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	outlines := parsePDFOutlines(t, data)
	if len(outlines) != 2 {
		t.Fatalf("top-level outlines=%d want 2: %+v", len(outlines), outlines)
	}
	if outlines[0].title != "起始二级" || len(outlines[0].children) != 1 || outlines[0].children[0].title != "跳级四级" {
		t.Fatalf("first branch=%+v", outlines[0])
	}
	if outlines[1].title != "一级标题" || len(outlines[1].children) != 2 ||
		outlines[1].children[0].title != "跳级三级" || outlines[1].children[1].title != "回退二级" {
		t.Fatalf("second branch=%+v", outlines[1])
	}
}

func TestRenderMarkdownWithoutHeadingsOmitsOutlines(t *testing.T) {
	data, err := RenderMarkdown([]byte("只有正文，没有标题。\n"), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("/Outlines")) {
		t.Fatalf("document without headings should not emit /Outlines")
	}
}

func TestRenderMarkdownEmojiFallbackAndMathAlphanumericSafety(t *testing.T) {
	t.Setenv("MARKSTACK_PDF_SUPPLEMENTARY_FONT", "none")
	font := testFont(t)

	// 1. \mathbb{E} (U+1D53C) and \mathcal{O} (U+1D4AA) must never crash fpdf even with FallbackEmoji=false.
	mathDoc := "# 复杂度分析 {#complexity}\n\n" +
		`设随机变量满足 \( \mathbb{E}[X] = \mu \)，收敛阶为 \( \mathcal{O}(1/\sqrt{T}) \)。` + "\n\n" +
		"\\[\nf(x) = \\mathbb{E}_{z}[g(x, z)]\n\\]\n\n" +
		"\\begin{equation}\n\\mathcal{L}(\\theta) = \\mathbb{E}[x] - \\big(a \\parallel b\\big) \\label{eq:loss} \\tag{1}\n\\end{equation}\n"
	strictMathPDF, err := RenderMarkdownWithOptions([]byte(mathDoc), nil, font, Options{IncludeTOC: true, FallbackEmoji: false})
	if err != nil || !bytes.HasPrefix(strictMathPDF, []byte("%PDF-")) {
		t.Fatalf("math alphanumeric / LaTeX delimiter PDF export failed: %v", err)
	}
	outlines := parsePDFOutlines(t, strictMathPDF)
	if len(outlines) != 1 || outlines[0].title != "复杂度分析" {
		t.Fatalf("expected heading {#id} stripped from PDF outline, got %+v", outlines)
	}

	// 2. Emoji & :shortcode: fail closed by default, succeed with FallbackEmoji=true.
	emojiDoc := "# 发布说明 {#release}\n\n" +
		":trophy: 获奖与 🚀 加速支持 💡 提示 ✅ 完成 🇨🇳 双语。\n\n" +
		"::: tip 部署提示\n支持 VitePress 容器与 `code-group`。\n:::\n\n" +
		"???+ note \"证明\"\n    设 $a \\equiv b \\pmod m$。\n"
	if _, err := RenderMarkdownWithOptions([]byte(emojiDoc), nil, font, Options{FallbackEmoji: false}); err == nil || !strings.Contains(err.Error(), "U+1F") {
		t.Fatalf("expected strict mode to reject emoji with U+1F*, got %v", err)
	}
	fallbackPDF, err := RenderMarkdownWithOptions([]byte(emojiDoc), nil, font, Options{Title: "🚀 发布", Header: true, IncludeTOC: true, FallbackEmoji: true})
	if err != nil || !bytes.HasPrefix(fallbackPDF, []byte("%PDF-")) {
		t.Fatalf("FallbackEmoji=true failed to export emoji/dialect markdown: %v", err)
	}
	text := pdfText(t, fallbackPDF)
	for _, want := range []string{"发布说明", "★", "→", "※", "✓", "CN", "TIP 技巧 · 部署提示", "ⓘ 证明"} {
		if !strings.Contains(text, want) {
			t.Errorf("fallback PDF text missing %q in %q", want, text)
		}
	}

	// 3. CJK Extension B+ ideographs (U+20000+) must still fail closed even when FallbackEmoji=true.
	cjkExtB := "生僻字保护：\U0002000b 不能静默丢失。\n"
	if _, err := RenderMarkdownWithOptions([]byte(cjkExtB), nil, font, Options{FallbackEmoji: true}); err == nil || !strings.Contains(err.Error(), "U+2000B") {
		t.Fatalf("FallbackEmoji=true must still reject CJK Ext-B U+2000B, got %v", err)
	}
}
