package exportdocx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"image/png"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"

	"markstack/internal/exporthtml"
)

type parsedRel struct {
	ID         string `xml:"Id,attr"`
	Type       string `xml:"Type,attr"`
	Target     string `xml:"Target,attr"`
	TargetMode string `xml:"TargetMode,attr"`
}

func parseRelsPart(t *testing.T, raw []byte) map[string]parsedRel {
	t.Helper()
	var doc struct {
		Rels []parsedRel `xml:"Relationship"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse rels XML: %v\n%s", err, raw)
	}
	out := make(map[string]parsedRel, len(doc.Rels))
	for _, r := range doc.Rels {
		if _, dup := out[r.ID]; dup {
			t.Fatalf("duplicate relationship ID %q", r.ID)
		}
		out[r.ID] = r
	}
	return out
}

func collectRelRefs(t *testing.T, raw []byte) []string {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var refs []string
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("decode XML: %v", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		for _, attr := range start.Attr {
			if attr.Name.Space == relsNS && (attr.Name.Local == "id" || attr.Name.Local == "embed") {
				refs = append(refs, attr.Value)
			}
		}
	}
	return refs
}

// H39: Native bottom-of-page footnotes (word/footnotes.xml) and external link relationship isolation.
func TestH39DOCXNativeFootnotesAndRelIsolation(t *testing.T) {
	source := []byte("# 出版测试[^1]\n\n" +
		"正文引用第一条[^1]，正文链接 [Main](https://main.example.com) 与第二条[^note]。\n\n" +
		"重复引用第一条[^1] 应分配独立 ID。\n\n" +
		"[^1]: 第一条脚注说明，含外链 [FootnoteOnly](https://fn-only.example.com/path?a=1&b=2) 与共享链 [Shared](https://main.example.com)。\n\n" +
		"[^note]: 第二条脚注，保留作者箭头 ↩︎ 与 **加粗**、`code`。\n\n" +
		"    第二段内容。\n")

	data, err := RenderMarkdown(source, nil)
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	parts := readParts(t, data)

	// 1. [Content_Types].xml & word/_rels/document.xml.rels declare footnotes.xml.
	requireXML(t, parts["[Content_Types].xml"],
		`<Override PartName="/word/footnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"/>`,
	)
	docRels := parseRelsPart(t, parts["word/_rels/document.xml.rels"])
	foundFootnotesRel := false
	for _, rel := range docRels {
		if rel.Target == "footnotes.xml" && rel.Type == relsNS+"/footnotes" && rel.TargetMode == "" {
			foundFootnotesRel = true
		}
		if strings.Contains(rel.Target, "fn-only.example.com") {
			t.Fatalf("footnote-only external link leaked into document.xml.rels: %+v", rel)
		}
	}
	if !foundFootnotesRel {
		t.Fatalf("document.xml.rels missing footnotes.xml relationship: %s", parts["word/_rels/document.xml.rels"])
	}

	// 2. word/footnotes.xml contains separators (-1, 0), strips [back], has <w:footnoteRef/>, and matches all references.
	footnotesXML := parts["word/footnotes.xml"]
	if len(footnotesXML) == 0 {
		t.Fatal("missing word/footnotes.xml")
	}
	requireXML(t, footnotesXML,
		`w:type="separator"`,
		`w:id="-1"`,
		`<w:separator/>`,
		`w:type="continuationSeparator"`,
		`w:id="0"`,
		`<w:continuationSeparator/>`,
		`<w:footnoteRef/>`,
		`w:pStyle w:val="FootnoteText"`,
		`w:rStyle w:val="FootnoteReference"`,
		`第一条脚注说明`,
		`第二条脚注，保留作者箭头 ↩︎`,
		`第二段内容。`,
	)
	if bytes.Contains(footnotesXML, []byte("[back]")) || bytes.Contains(footnotesXML, []byte("footnote-backref")) {
		t.Fatalf("footnotes.xml still contains stripped backref: %s", footnotesXML)
	}

	// Verify 1:1 unique positive IDs between document.xml <w:footnoteReference> and footnotes.xml <w:footnote>.
	docXML := parts["word/document.xml"]
	if bytes.Contains(docXML, []byte("第一条脚注说明")) || bytes.Contains(docXML, []byte("第二条脚注，保留作者箭头")) || bytes.Contains(docXML, []byte("第二段内容。")) {
		t.Fatalf("document.xml duplicated footnote body from <div class=\"footnotes\">: %s", docXML)
	}
	if bytes.Contains(docXML, []byte("[back]")) {
		t.Fatalf("document.xml still contains backref text: %s", docXML)
	}

	docRefIDs := extractFootnoteRefIDs(t, docXML)
	// Heading [^1], body [^1], body [^note], duplicate body [^1] => 4 unique IDs: 1, 2, 3, 4.
	if len(docRefIDs) != 4 {
		t.Fatalf("expected 4 <w:footnoteReference> elements, got %v", docRefIDs)
	}
	for i, id := range docRefIDs {
		if id != i+1 {
			t.Fatalf("expected monotonic footnoteReference IDs 1..4, got %v", docRefIDs)
		}
	}
	fnDefIDs := extractFootnoteDefIDs(t, footnotesXML)
	if len(fnDefIDs) != 6 || fnDefIDs[0] != -1 || fnDefIDs[1] != 0 || fnDefIDs[2] != 1 || fnDefIDs[3] != 2 || fnDefIDs[4] != 3 || fnDefIDs[5] != 4 {
		t.Fatalf("unexpected footnote definition IDs in footnotes.xml: %v", fnDefIDs)
	}

	// 3. Footnote external hyperlinks live exclusively in word/_rels/footnotes.xml.rels.
	fnRelsRaw := parts["word/_rels/footnotes.xml.rels"]
	if len(fnRelsRaw) == 0 {
		t.Fatal("missing word/_rels/footnotes.xml.rels for footnote external hyperlinks")
	}
	fnRels := parseRelsPart(t, fnRelsRaw)
	foundFNOnly, foundShared := false, false
	for _, rel := range fnRels {
		if rel.Type == relsNS+"/hyperlink" && rel.TargetMode == "External" {
			if rel.Target == "https://fn-only.example.com/path?a=1&b=2" {
				foundFNOnly = true
			}
			if rel.Target == "https://main.example.com" {
				foundShared = true
			}
		}
	}
	if !foundFNOnly || !foundShared {
		t.Fatalf("footnotes.xml.rels missing expected external hyperlinks: %+v", fnRels)
	}

	// Every r:id / r:embed in document.xml resolves in document.xml.rels, and every r:id / r:embed in footnotes.xml resolves in footnotes.xml.rels.
	for _, ref := range collectRelRefs(t, docXML) {
		if _, ok := docRels[ref]; !ok {
			t.Errorf("document.xml references unknown rel %q", ref)
		}
	}
	for _, ref := range collectRelRefs(t, footnotesXML) {
		if _, ok := fnRels[ref]; !ok {
			t.Errorf("footnotes.xml references unknown rel %q", ref)
		}
	}

	// Styles register FootnoteText and FootnoteReference.
	requireXML(t, parts["word/styles.xml"],
		`w:styleId="FootnoteText"`,
		`w:styleId="FootnoteReference"`,
	)
}

func TestDOCXFootnoteWithoutExternalLinksOmitsEmptyFootnoteRels(t *testing.T) {
	source := []byte("正文[^1]。\n\n[^1]: 纯文本脚注无外链。\n")
	data, err := RenderMarkdown(source, nil)
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	parts := readParts(t, data)
	if len(parts["word/footnotes.xml"]) == 0 {
		t.Fatal("missing word/footnotes.xml")
	}
	if _, exists := parts["word/_rels/footnotes.xml.rels"]; exists {
		t.Fatal("empty word/_rels/footnotes.xml.rels should not be emitted when footnote has no relationships")
	}
	requireXML(t, parts["word/footnotes.xml"], `纯文本脚注无外链。`)
	if bytes.Contains(parts["word/footnotes.xml"], []byte("\u00a0")) {
		t.Fatalf("trailing NBSP before stripped backref was not trimmed: %s", parts["word/footnotes.xml"])
	}
}

func TestDOCXFootnoteNestedReferenceDoesNotRecurse(t *testing.T) {
	source := []byte("正文[^a]。\n\n[^a]: 脚注 A 引用[^b]。\n\n[^b]: 脚注 B。\n")
	data, err := RenderMarkdown(source, nil)
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	parts := readParts(t, data)
	if bytes.Contains(parts["word/footnotes.xml"], []byte("<w:footnoteReference")) {
		t.Fatalf("nested <w:footnoteReference> must not be emitted inside footnotes.xml: %s", parts["word/footnotes.xml"])
	}
}

func TestDOCXFootnoteSupportsMediaAndCodeBlock(t *testing.T) {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	source := []byte("正文图 ![body](pic.png) 与脚注[^m]。\n\n" +
		"[^m]: 脚注内嵌图 ![fn](pic.png) 与公式 $x+1$。\n\n" +
		"    ```go\n    var v = 1\n    ```\n")
	loads := 0
	data, err := RenderMarkdown(source, func(path string) ([]byte, error) {
		loads++
		if path == "pic.png" {
			return pngBuf.Bytes(), nil
		}
		return nil, errors.New("missing")
	})
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	if loads != 1 {
		t.Fatalf("expected shared image to be loaded once, got %d", loads)
	}
	parts := readParts(t, data)
	docRels := parseRelsPart(t, parts["word/_rels/document.xml.rels"])
	fnRels := parseRelsPart(t, parts["word/_rels/footnotes.xml.rels"])
	for _, ref := range collectRelRefs(t, parts["word/document.xml"]) {
		if _, ok := docRels[ref]; !ok {
			t.Errorf("document.xml dangling rel %q", ref)
		}
	}
	for _, ref := range collectRelRefs(t, parts["word/footnotes.xml"]) {
		if _, ok := fnRels[ref]; !ok {
			t.Errorf("footnotes.xml dangling rel %q", ref)
		}
	}
	requireXML(t, parts["word/footnotes.xml"], `<w:drawing>`, `CodeBlock`)
}

func TestDOCXRichHTMLDoesNotExtractMarkdownFootnotes(t *testing.T) {
	raw := []byte(`<p>Text<sup id="fnref:1"><a class="footnote-ref" href="#fn:1">1</a></sup></p><div class="footnotes"><ol><li id="fn:1"><p>Keep as HTML</p></li></ol></div>`)
	data, err := RenderRichHTML(raw, nil)
	if err != nil {
		t.Fatalf("RenderRichHTML: %v", err)
	}
	parts := readParts(t, data)
	if _, exists := parts["word/footnotes.xml"]; exists {
		t.Fatal("Rich HTML must not trigger Markdown footnote extraction")
	}
	requireXML(t, parts["word/document.xml"], `Keep as HTML`)
}

// H40: Native PAGE / NUMPAGES footer fields and CT_SectPr Schema order (default & reference template paths).
func TestH40DOCXFooterPageNumbersAndSectPrOrder(t *testing.T) {
	t.Run("default-enabled", func(t *testing.T) {
		theme := &exporthtml.ThemeSnapshot{Paper: 0xffffff, Text: 0x222222, Muted: 0x707880, BodySize: 16}
		data, err := RenderMarkdownWithOptions([]byte("# 第一章\n\n正文内容。\n"), nil, Options{
			Theme:             theme,
			FooterPageNumbers: true,
		})
		if err != nil {
			t.Fatalf("RenderMarkdownWithOptions: %v", err)
		}
		parts := readParts(t, data)
		verifyFooterPartAndSectPrOrder(t, parts)
		requireXML(t, parts["word/footer1.xml"], `w:color w:val="707880"`)
	})

	t.Run("reference-template-enabled", func(t *testing.T) {
		styles := `<w:styles xmlns:w="` + wordNS + `">` +
			`<w:style w:type="paragraph" w:default="1" w:styleId="BodyA"><w:name w:val="Normal"/></w:style>` +
			`<w:style w:type="paragraph" w:styleId="FnBodyCustom"><w:name w:val="footnote text"/></w:style>` +
			`<w:style w:type="character" w:styleId="FnRefCustom"><w:name w:val="footnote reference"/></w:style>` +
			`</w:styles>`
		refDoc := `<w:document xmlns:w="` + wordNS + `"><w:body><w:p/><w:sectPr><w:pgSz w:w="12000" w:h="16500"/><w:pgMar w:top="1313" w:left="1200" w:right="1800" w:bottom="1500"/></w:sectPr></w:body></w:document>`
		source := []byte("# 模板章节\n\n带脚注正文[^1]。\n\n[^1]: 模板脚注含链 [Ref](https://ref.example.com)。\n")
		data, err := RenderMarkdownWithOptions(source, nil, Options{
			Reference:         wordFixture(t, styles, refDoc),
			FooterPageNumbers: true,
		})
		if err != nil {
			t.Fatalf("RenderMarkdownWithOptions(reference): %v", err)
		}
		parts := readParts(t, data)
		verifyFooterPartAndSectPrOrder(t, parts)

		// Verify reference template footnote style deduplication & remapping.
		stylesStr := string(parts["word/styles.xml"])
		if strings.Contains(stylesStr, `w:styleId="FootnoteText"`) || strings.Contains(stylesStr, `w:styleId="FootnoteReference"`) {
			t.Fatalf("default FootnoteText/FootnoteReference duplicated custom reference styles: %s", stylesStr)
		}
		requireXML(t, parts["word/document.xml"], `w:rStyle w:val="FnRefCustom"`)
		requireXML(t, parts["word/footnotes.xml"], `w:pStyle w:val="FnBodyCustom"`, `w:rStyle w:val="FnRefCustom"`)
	})

	t.Run("disabled-by-default-preserves-legacy", func(t *testing.T) {
		data, err := RenderMarkdownWithOptions([]byte("# 标题\n\n正文。\n"), nil, Options{FooterPageNumbers: false})
		if err != nil {
			t.Fatalf("RenderMarkdownWithOptions: %v", err)
		}
		parts := readParts(t, data)
		if _, exists := parts["word/footer1.xml"]; exists {
			t.Fatal("word/footer1.xml should not be emitted when FooterPageNumbers is false")
		}
		if bytes.Contains(parts["word/document.xml"], []byte("footerReference")) {
			t.Fatal("document.xml must not contain footerReference when FooterPageNumbers is false")
		}
		if bytes.Contains(parts["[Content_Types].xml"], []byte("footer1.xml")) {
			t.Fatal("[Content_Types].xml must not declare footer1.xml when FooterPageNumbers is false")
		}
		if bytes.Contains(parts["word/_rels/document.xml.rels"], []byte("footer1.xml")) {
			t.Fatal("document.xml.rels must not declare footer1.xml when FooterPageNumbers is false")
		}
	})
}

func TestDOCXFootnotesAndFooterBudgetAndConcurrentRace(t *testing.T) {
	// Verify new parts count toward maxOutput (64 MiB).
	doc := document{
		footerPageNumbers: true,
		footerRelID:       3,
		pendingFootnotes:  []pendingFootnote{{id: 1}},
	}
	doc.footnotesBody.data.Write(make([]byte, maxOutput))
	if out, err := doc.pack(); !errors.Is(err, ErrTooLarge) || out != nil {
		t.Fatalf("oversized footnotes part did not enforce ErrTooLarge: len=%d err=%v", len(out), err)
	}

	// Concurrent rendering safety under -race.
	source := []byte("# 并发\n\n段[^1] 与 [^2]。\n\n[^1]: 一 [A](https://a.example.com)。\n\n[^2]: 二。\n")
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := RenderMarkdownWithOptions(source, nil, Options{FooterPageNumbers: true})
			if err != nil {
				errs <- err
				return
			}
			if len(out) == 0 {
				errs <- errors.New("empty docx output")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent render error: %v", err)
	}
}

func verifyFooterPartAndSectPrOrder(t *testing.T, parts map[string][]byte) {
	t.Helper()
	footerXML := parts["word/footer1.xml"]
	if len(footerXML) == 0 {
		t.Fatal("missing word/footer1.xml")
	}
	requireXML(t, parts["[Content_Types].xml"],
		`<Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>`,
	)
	docRels := parseRelsPart(t, parts["word/_rels/document.xml.rels"])
	footerRelID := ""
	for _, rel := range docRels {
		if rel.Target == "footer1.xml" && rel.Type == relsNS+"/footer" && rel.TargetMode == "" {
			footerRelID = rel.ID
		}
	}
	if footerRelID == "" {
		t.Fatalf("document.xml.rels missing footer1.xml relationship: %s", parts["word/_rels/document.xml.rels"])
	}

	// Verify footer1.xml has centered paragraph and well-formed PAGE & NUMPAGES complex fields.
	requireXML(t, footerXML,
		`<w:jc w:val="center"/>`,
		`<w:fldChar w:fldCharType="begin"/>`,
		`> PAGE </w:instrText>`,
		`<w:fldChar w:fldCharType="separate"/>`,
		`<w:fldChar w:fldCharType="end"/>`,
		`> NUMPAGES </w:instrText>`,
	)
	if got := bytes.Count(footerXML, []byte(`w:fldCharType="begin"`)); got != 2 {
		t.Fatalf("expected 2 complex field begin markers, got %d", got)
	}
	if got := bytes.Count(footerXML, []byte(`w:fldCharType="separate"`)); got != 2 {
		t.Fatalf("expected 2 complex field separate markers, got %d", got)
	}
	if got := bytes.Count(footerXML, []byte(`w:fldCharType="end"`)); got != 2 {
		t.Fatalf("expected 2 complex field end markers, got %d", got)
	}

	// Verify CT_SectPr child order via XML decoder: footerReference strictly precedes pgSz and pgMar.
	var sectChildren []string
	var footerRefAttrID, footerRefAttrType string
	decoder := xml.NewDecoder(bytes.NewReader(parts["word/document.xml"]))
	inSectPr := false
	sectDepth := 0
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("decode document.xml: %v", err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if e.Name.Space == wordNS && e.Name.Local == "sectPr" {
				inSectPr = true
				sectDepth = 1
				continue
			}
			if inSectPr {
				if sectDepth == 1 && e.Name.Space == wordNS {
					sectChildren = append(sectChildren, e.Name.Local)
					if e.Name.Local == "footerReference" {
						for _, a := range e.Attr {
							if a.Name.Space == relsNS && a.Name.Local == "id" {
								footerRefAttrID = a.Value
							}
							if a.Name.Space == wordNS && a.Name.Local == "type" {
								footerRefAttrType = a.Value
							}
						}
					}
				}
				sectDepth++
			}
		case xml.EndElement:
			if inSectPr {
				sectDepth--
				if sectDepth == 0 {
					inSectPr = false
				}
			}
		}
	}
	footerIdx, pgSzIdx, pgMarIdx := -1, -1, -1
	for i, child := range sectChildren {
		switch child {
		case "footerReference":
			footerIdx = i
		case "pgSz":
			pgSzIdx = i
		case "pgMar":
			pgMarIdx = i
		}
	}
	if footerIdx < 0 || pgSzIdx < 0 || pgMarIdx < 0 || !(footerIdx < pgSzIdx && pgSzIdx < pgMarIdx) {
		t.Fatalf("invalid CT_SectPr child order: %v (want footerReference < pgSz < pgMar)", sectChildren)
	}
	if footerRefAttrID != footerRelID || footerRefAttrType != "default" {
		t.Fatalf("footerReference attrs mismatch: id=%q (want %q), type=%q (want default)", footerRefAttrID, footerRelID, footerRefAttrType)
	}
}

func extractFootnoteRefIDs(t *testing.T, raw []byte) []int {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var ids []int
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("decode XML: %v", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Space != wordNS || start.Name.Local != "footnoteReference" {
			continue
		}
		id, err := strconv.Atoi(wordAttr(start, "id"))
		if err != nil {
			t.Fatalf("invalid footnoteReference id: %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}

func extractFootnoteDefIDs(t *testing.T, raw []byte) []int {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var ids []int
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("decode XML: %v", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Space != wordNS || start.Name.Local != "footnote" {
			continue
		}
		id, err := strconv.Atoi(wordAttr(start, "id"))
		if err != nil {
			t.Fatalf("invalid footnote id: %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}
