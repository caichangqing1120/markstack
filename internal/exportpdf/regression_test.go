package exportpdf

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/go-pdf/fpdf"

	"markstack/internal/cjktype"
)

type pdfTextPlacement struct {
	x, y float64
	text string
}

var pdfBTBlockRe = regexp.MustCompile(`(?s)BT\s+(.*?)\s+ET`)
var pdfTDMoveRe = regexp.MustCompile(`([\d.-]+)\s+([\d.-]+)\s+Td`)

func extractPDFTextPlacements(t *testing.T, stream []byte) []pdfTextPlacement {
	t.Helper()
	var out []pdfTextPlacement
	for _, match := range pdfBTBlockRe.FindAllSubmatch(stream, -1) {
		body := match[1]
		td := pdfTDMoveRe.FindSubmatch(body)
		if len(td) != 3 {
			continue
		}
		x, err1 := strconv.ParseFloat(string(td[1]), 64)
		y, err2 := strconv.ParseFloat(string(td[2]), 64)
		if err1 != nil || err2 != nil {
			continue
		}
		texts := pdfContentTexts(body)
		if len(texts) > 0 {
			out = append(out, pdfTextPlacement{x: x, y: y, text: strings.Join(texts, "")})
		}
	}
	return out
}

func TestPDFInlineStylesInListsQuotesHeadingsAndTables(t *testing.T) {
	md := []byte(
		"# 标题含 **粗体** 与 [头链](https://example.org/head)\n\n" +
			"- 列表 **粗项** *斜项* `码项` <kbd>Esc</kbd> ~~删项~~ <span style=\"color:#dc2626\">红字</span> [列链](https://example.org/list)\n\n" +
			"> 引用 **粗引** 与 [引链](https://example.org/quote)\n\n" +
			"| 表头一 | 表头二 |\n| :--- | ---: |\n| **表粗** | [表链](https://example.org/table) |\n",
	)
	data, err := RenderMarkdownWithOptions(md, nil, testFont(t), Options{CJKVisualSpacing: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, uri := range []string{
		"/URI (https://example.org/head)",
		"/URI (https://example.org/list)",
		"/URI (https://example.org/quote)",
		"/URI (https://example.org/table)",
	} {
		if !bytes.Contains(data, []byte(uri)) {
			t.Errorf("PDF dropped hyperlink annotation %q", uri)
		}
	}
	parsed := inspectPDF(t, data)
	page := bytes.Join(parsed.pages, nil)
	// Faux-bold rendering mode 2 Tr used across heading, list, quote, th, and td.
	if got := bytes.Count(page, []byte("2 Tr")); got < 6 {
		t.Errorf("expected >= 6 faux-bold 2 Tr spans across heading/list/quote/th/td, got %d", got)
	}
	// Red span text color #dc2626 -> 0.863 0.149 0.149 rg.
	if !bytes.Contains(page, []byte("0.863 0.149 0.149 rg")) {
		t.Errorf("expected <span style=\"color:#dc2626\"> color operator in PDF stream")
	}
}

func TestPDFNestedListsMultiParaQuoteAndCrossPageBar(t *testing.T) {
	md := []byte(
		"- 外层项\n" +
			"  - 内层项甲\n" +
			"    - 三层项\n\n" +
			"> 第一引用段\n>\n> 第二引用段\n",
	)
	data, err := RenderMarkdown(md, nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	parsed := inspectPDF(t, data)
	placements := extractPDFTextPlacements(t, parsed.pages[0])
	find := func(sub string) (pdfTextPlacement, bool) {
		for _, p := range placements {
			if strings.Contains(p.text, sub) {
				return p, true
			}
		}
		return pdfTextPlacement{}, false
	}
	outer, ok1 := find("外层项")
	inner, ok2 := find("内层项甲")
	deep, ok3 := find("三层项")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing nested list items in placements: %+v", placements)
	}
	if !(outer.x < inner.x && inner.x < deep.x) {
		t.Errorf("nested list X coordinates did not indent: outer=%.2f inner=%.2f deep=%.2f", outer.x, inner.x, deep.x)
	}
	if !(outer.y > inner.y && inner.y > deep.y) {
		t.Errorf("nested list items were flattened onto same line: outer.y=%.2f inner.y=%.2f deep.y=%.2f", outer.y, inner.y, deep.y)
	}
	q1, okQ1 := find("第一引用段")
	q2, okQ2 := find("第二引用段")
	if !okQ1 || !okQ2 {
		t.Fatalf("missing quote paragraphs in placements: %+v", placements)
	}
	if q1.y <= q2.y {
		t.Errorf("multi-paragraph blockquote was flattened: q1.y=%.2f q2.y=%.2f", q1.y, q2.y)
	}

	// Cross-page blockquote under "official" preset (margin=27mm, effectiveTop=37mm).
	var longQuote strings.Builder
	for range 32 {
		longQuote.WriteString("> 跨页引用正文段落，检验续页左竖线起点是否避开页眉上边距。\n>\n")
	}
	offData, err := RenderMarkdownWithOptions([]byte(longQuote.String()), nil, testFont(t), Options{
		Preset: "official",
		Title:  "公文页眉",
		Header: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	offParsed := inspectPDF(t, offData)
	if len(offParsed.pages) < 2 {
		t.Fatalf("expected multi-page official blockquote, got %d page(s)", len(offParsed.pages))
	}
	// On page 2, A4 height = 297mm = 841.89pt.
	// effectiveTop = 37mm -> y = (297-37)*72/25.4 = 737.01pt.
	// Buggy margin = 27mm -> y = (297-27)*72/25.4 = 765.35pt.
	lineRe := regexp.MustCompile(`([\d.]+)\s+([\d.]+)\s+m\s+([\d.]+)\s+([\d.]+)\s+l\s+S`)
	wantBarX := (27.0 + 1.0) * 72.0 / 25.4
	wantTopY := (297.0 - 37.0) * 72.0 / 25.4
	foundBar := false
	for _, m := range lineRe.FindAllSubmatch(offParsed.pages[1], -1) {
		x1, _ := strconv.ParseFloat(string(m[1]), 64)
		y1, _ := strconv.ParseFloat(string(m[2]), 64)
		x2, _ := strconv.ParseFloat(string(m[3]), 64)
		if math.Abs(x1-wantBarX) < 1.0 && math.Abs(x2-wantBarX) < 1.0 {
			foundBar = true
			if math.Abs(y1-wantTopY) > 1.5 {
				t.Errorf("page-2 blockquote bar top y=%.2fpt, want %.2fpt (effectiveTop=37mm, not margin=27mm)", y1, wantTopY)
			}
		}
	}
	if !foundBar {
		t.Fatalf("could not locate page-2 blockquote vertical bar at x=%.2fpt", wantBarX)
	}
}

func TestPDFPunctOpenShiftDirectionWrapMeasurementAndNonCJKBreak(t *testing.T) {
	font := testFont(t)
	md := []byte("「（引文结束。」测试\n")
	data, err := RenderMarkdownWithOptions(md, nil, font, Options{PunctCompression: "all"})
	if err != nil {
		t.Fatal(err)
	}
	parsed := inspectPDF(t, data)
	placements := extractPDFTextPlacements(t, parsed.pages[0])
	// Standard preset margin = 18mm; fpdf CellFormat adds default 1mm horizontal cell margin.
	// bodySize = 11pt (1em = 11pt, 0.5em = 5.5pt).
	baseXPt := (18.0 + 1.0) * 72.0 / 25.4
	byText := map[string]float64{}
	for _, p := range placements {
		byText[p.text] = p.x
	}
	xOpen1, ok1 := byText["「"]
	xOpen2, ok2 := byText["（"]
	xBody, ok3 := byText["引文结束"]
	xStop, ok4 := byText["。"]
	xClose, ok5 := byText["」测试"]
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
		t.Fatalf("unexpected punctuation placements: %+v", placements)
	}
	// 「 shifts LEFT by 0.5em BEFORE drawing: xOpen1 ≈ baseXPt - 5.5pt.
	if math.Abs(xOpen1-(baseXPt-5.5)) > 0.5 {
		t.Errorf("line-start 「 x=%.2fpt, want ≈%.2fpt (shifted left by 0.5em before drawing)", xOpen1, baseXPt-5.5)
	}
	// Consecutive （ shifts LEFT by 0.5em BEFORE drawing: xOpen2 ≈ baseXPt (0.5em after xOpen1).
	if math.Abs(xOpen2-baseXPt) > 0.5 {
		t.Errorf("second opening （ x=%.2fpt, want ≈%.2fpt", xOpen2, baseXPt)
	}
	// 引文结束 starts full 1.0em after （ origin (NO overlap on opening glyph's right-half ink!).
	if math.Abs((xBody-xOpen2)-11.0) > 0.5 {
		t.Errorf("body after （ gap=%.2fpt, want 11.0pt (1.0em)", xBody-xOpen2)
	}
	// 。 before 」 compresses AFTER drawing: 」 starts 0.5em after 。 origin.
	if math.Abs((xClose-xStop)-5.5) > 0.5 {
		t.Errorf("」 after 。 gap=%.2fpt, want 5.5pt (0.5em post-draw shift)", xClose-xStop)
	}

	// Verify centered heading width incorporates punctDeltas (visual width of 「标题」 is 3.0em, not 4.0em).
	centerAll, err := RenderMarkdownWithOptions([]byte("# 「标题」<!-- markstack:heading-center -->\n"), nil, font, Options{PunctCompression: "all"})
	if err != nil {
		t.Fatal(err)
	}
	centerOff, err := RenderMarkdownWithOptions([]byte("# 「标题」<!-- markstack:heading-center -->\n"), nil, font, Options{PunctCompression: "off"})
	if err != nil {
		t.Fatal(err)
	}
	pAll := extractPDFTextPlacements(t, inspectPDF(t, centerAll).pages[0])
	pOff := extractPDFTextPlacements(t, inspectPDF(t, centerOff).pages[0])
	if len(pAll) == 0 || len(pOff) == 0 {
		t.Fatalf("missing centered heading placements: all=%+v off=%+v", pAll, pOff)
	}
	// With ModeAll, 「 visual ink starts at pAll[0].x + 0.5*24pt and heading is centered around pageWidth/2.
	// With ModeAll (3em visual), visual start is +0.5em right of ModeOff (4em visual), so glyph origin (shifted -0.5em) equals ModeOff's origin!
	if math.Abs(pAll[0].x-pOff[0].x) > 0.8 {
		t.Errorf("centered heading 「 origin all=%.2fpt off=%.2fpt (expected visual width 3em vs 4em centering)", pAll[0].x, pOff[0].x)
	}

	// Verify punctDeltas participates in wrap measurement (ModeAll fits tighter than ModeOff).
	makeLines := func(mode string, text string, limit float64) []string {
		pdf := fpdf.New("P", "mm", "A4", "")
		pdf.AddUTF8FontFromBytes("Unicode", "", bytes.Clone(font))
		pdf.SetFont("Unicode", "", 11)
		pdf.AddPage()
		printer := &pageRenderer{
			pdf:       pdf,
			pdfLayout: layoutForPreset("standard"),
			punctOpts: cjktype.OptionsForMode(mode),
		}
		flow := inlineFlow{printer: printer, x: 18, limit: limit, size: 11, measureOnly: true}
		for _, r := range text {
			flow.add(r, inlineStyle{})
		}
		flow.flush(false)
		var out []string
		for _, line := range flow.lines {
			var b strings.Builder
			for _, g := range line {
				b.WriteRune(g.value)
			}
			out = append(out, b.String())
		}
		return out
	}

	// 4 fullwidth chars 「引文」 = 4.0em uncompressed (15.52mm) vs 3.0em compressed (11.64mm).
	emMM := 11.0 * 0.352778
	if linesAll := makeLines("all", "「引文」", 3.2*emMM); len(linesAll) != 1 {
		t.Errorf("ModeAll wrapped 「引文」 into %v despite 3.0em visual width fitting inside 3.2em", linesAll)
	}
	if linesOff := makeLines("off", "「引文」", 3.2*emMM); len(linesOff) < 2 {
		t.Errorf("ModeOff should wrap 4.0em 「引文」 inside 3.2em limit, got %v", linesOff)
	}

	// Verify non-CJK -> CJK boundary records a break opportunity ("foo hello" / "中").
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Unicode", "", bytes.Clone(font))
	pdf.SetFont("Unicode", "", 11)
	pdf.AddPage()
	limit := pdf.GetStringWidth("foo hello") + 0.5
	lines := makeLines("all", "foo hello中", limit)
	if len(lines) != 2 || lines[0] != "foo hello" || lines[1] != "中" {
		t.Errorf("non-CJK->CJK wrap = %q, want [\"foo hello\", \"中\"]", lines)
	}
}

func TestPDFFauxBoldStrokeMatchesTextColor(t *testing.T) {
	md := []byte("[**粗体蓝链**](https://example.org/bold)\n")
	data, err := RenderMarkdown(md, nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	page := string(bytes.Join(inspectPDF(t, data).pages, nil))
	// Link color RGB(32, 119, 154) => 0.125 0.467 0.604
	if !strings.Contains(page, "0.125 0.467 0.604 rg") || !strings.Contains(page, "0.125 0.467 0.604 RG") {
		t.Fatalf("expected bold link stroke RG to match fill rg (0.125 0.467 0.604), stream:\n%s", page)
	}
}

func TestPDFTableHeaderStyleAndColumnAlignment(t *testing.T) {
	md := []byte("| L | C | R |\n| :--- | :---: | ---: |\n| a | b | c |\n")
	data, err := RenderMarkdown(md, nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	parsed := inspectPDF(t, data)
	page := string(bytes.Join(parsed.pages, nil))
	// Subtle <th> fill color RGB(243, 245, 246) => 0.953 0.961 0.965 rg.
	if !strings.Contains(page, "0.953 0.961 0.965 rg") {
		t.Errorf("expected subtle fill on <th> header cells")
	}
	placements := extractPDFTextPlacements(t, parsed.pages[0])
	pos := map[string]float64{}
	for _, p := range placements {
		pos[p.text] = p.x
	}
	colW := (210.0 - 36.0) / 3.0 * 72.0 / 25.4
	marginPt := 18.0 * 72.0 / 25.4
	leftOff := pos["a"] - marginPt
	centerOff := pos["b"] - (marginPt + colW)
	rightOff := pos["c"] - (marginPt + 2*colW)
	if !(leftOff < 15 && centerOff > colW*0.35 && centerOff < colW*0.65 && rightOff > colW*0.75) {
		t.Errorf("unexpected table column offsets within %.1fpt cols: left=%.1f center=%.1f right=%.1f", colW, leftOff, centerOff, rightOff)
	}
}

func TestPDFHeadingKeepWithNextOrphanProtection(t *testing.T) {
	// Place paragraphs until a heading fits near the bottom but heading + follow-up line does not.
	font := testFont(t)
	foundOrphanGuard := false
	for count := 20; count <= 35; count++ {
		src := strings.Repeat("填充段落。\n\n", count) + "## 孤行保护标题\n\n紧随正文第一行。\n"
		data, err := RenderMarkdown([]byte(src), nil, font)
		if err != nil {
			t.Fatal(err)
		}
		parsed := inspectPDF(t, data)
		headPage, bodyPage := -1, -1
		for pi, runs := range parsed.pageTexts {
			joined := strings.Join(runs, "")
			if strings.Contains(joined, "孤行保护标题") {
				headPage = pi
			}
			if strings.Contains(joined, "紧随正文第一行") {
				bodyPage = pi
			}
		}
		if headPage < 0 || bodyPage < 0 {
			t.Fatalf("count=%d missing heading or body", count)
		}
		if headPage != bodyPage {
			t.Fatalf("count=%d orphaned heading on page %d while following body is on page %d", count, headPage+1, bodyPage+1)
		}
		if headPage == 1 {
			foundOrphanGuard = true
			break
		}
	}
	if !foundOrphanGuard {
		t.Fatal("test never reached a page boundary to exercise keep-with-next")
	}
}

func TestPDFMetadataTitleUsesOptionsTitle(t *testing.T) {
	font := testFont(t)
	for _, tc := range []struct {
		name string
		src  string
		opts Options
		want string
	}{
		{"custom-ascii", "# 正文\n", Options{Title: "Custom Report 2026"}, "Custom Report 2026"},
		{"default-zh", "# 中文标题\n", Options{}, "墨栈导出"},
		{"default-en", "# English Title\n", Options{Language: "en"}, "MarkStack Export"},
		{"pdf-escapes", "# 正文\n", Options{Title: `Spec (v1.2) \ test`}, `Spec (v1.2) \ test`},
		{"non-bmp-emoji", "# 正文\n", Options{Title: "Report 🚀 发布"}, "Report 🚀 发布"},
		{"invalid-utf8", "# 正文\n", Options{Title: "Bad \xe4 title"}, "Bad \uFFFD title"},
		{"truncated-tail-utf8", "# 正文\n", Options{Title: "\xe4"}, "\uFFFD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := RenderMarkdownWithOptions([]byte(tc.src), nil, font, tc.opts)
			if err != nil {
				t.Fatalf("RenderMarkdownWithOptions: %v", err)
			}
			if got := decodePDFInfoTitle(t, data); got != tc.want {
				t.Fatalf("PDF /Title = %q, want %q", got, tc.want)
			}
		})
	}
}

func decodePDFInfoTitle(t *testing.T, data []byte) string {
	t.Helper()
	// Locate the PDF /Info dictionary (last /Title entry, after any outline bookmark /Title entries).
	idx := bytes.LastIndex(data, []byte("/Title ("))
	if idx < 0 {
		t.Fatalf("PDF missing /Title entry")
	}
	raw, _, ok := pdfLiteral(data, idx+len("/Title "))
	if !ok {
		t.Fatalf("PDF has malformed /Title literal")
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		b := raw[2:]
		u16 := make([]uint16, len(b)/2)
		for i := range u16 {
			u16[i] = binary.BigEndian.Uint16(b[i*2:])
		}
		return string(utf16.Decode(u16))
	}
	return string(raw)
}

func TestPDFBundledFontDisclosureTaskGlyphsSingleDetailsMathAnd5KImage(t *testing.T) {
	var wide5K bytes.Buffer
	if err := png.Encode(&wide5K, image.NewRGBA(image.Rect(0, 0, 5120, 10))); err != nil {
		t.Fatal(err)
	}
	md := []byte(
		"<details><summary>折叠项 $E=mc^2$</summary><p>折叠体 $a+b$</p></details>\n\n" +
			"<details open>\n<summary>展开项</summary>\n\n- [ ] 待办甲\n- [x] 完成乙\n\n</details>\n\n" +
			"![fivek](assets/5k.png)\n",
	)
	data, err := RenderMarkdown(md, func(p string) ([]byte, error) {
		if p == "assets/5k.png" {
			return wide5K.Bytes(), nil
		}
		return nil, os.ErrNotExist
	}, testFont(t))
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	if !bytes.Contains(data, []byte("/Subtype /Image")) {
		t.Fatalf("expected 5120x10 PNG embedded as /Subtype /Image in PDF")
	}
	parsed := inspectPDF(t, data)
	joined := strings.Join(parsed.pageTexts[0], "")
	for _, want := range []string{"▶", "▼", "[ ]", "[x]", "待办甲", "完成乙", "E", "a+b"} {
		if !strings.Contains(joined, want) {
			t.Errorf("PDF text missing %q in %q", want, joined)
		}
	}
	for _, forbidden := range []string{"\u25b8", "\u25be", "\u2610", "\u2611"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("PDF text still contains unmapped NotoSansSC glyph %q in %q", forbidden, joined)
		}
	}
}
