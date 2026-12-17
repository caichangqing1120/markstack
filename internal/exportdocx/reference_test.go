package exportdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"strings"
	"testing"
)

func wordFixture(t *testing.T, styles, document string) []byte {
	t.Helper()
	var output bytes.Buffer
	w := zip.NewWriter(&output)
	for name, body := range map[string]string{"word/styles.xml": styles, "word/document.xml": document, "word/vbaProject.bin": "macro-private", "word/header1.xml": "header-private"} {
		part, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestWordReferenceStylesAndMargins(t *testing.T) {
	styles := `<w:styles xmlns:w="` + wordNS + `"><w:style w:type="paragraph" w:default="1" w:styleId="a"><w:name w:val="Normal"/><w:rPr><w:rFonts w:eastAsia="测试宋体"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="1"><w:name w:val="heading 1"/><w:basedOn w:val="a"/><w:pPr><w:spacing w:before="777"/></w:pPr><w:rPr><w:color w:val="AA1122"/></w:rPr></w:style><w:style w:type="table" w:styleId="ReportTable"><w:name w:val="表格样式"/><w:tblPr><w:shd w:fill="FFCC44"/></w:tblPr></w:style></w:styles>`
	doc := `<w:document xmlns:w="` + wordNS + `"><w:body><w:p><w:r><w:t>private text</w:t></w:r></w:p><w:tbl><w:tblPr><w:tblStyle w:val="ReportTable"/></w:tblPr></w:tbl><w:sectPr><w:pgSz w:w="12000" w:h="16500"/><w:pgMar w:top="1313" w:left="1200" w:right="1800" w:bottom="1500"/></w:sectPr></w:body></w:document>`
	var preview Preview
	data, err := RenderMarkdownWithOptions([]byte("# 标题\n\n正文可编辑\n\n|甲|乙|\n|---|---|\n|1|2|"), nil, Options{Reference: wordFixture(t, styles, doc), Preview: &preview})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Font != "测试宋体" || preview.PageWidth != 12000 || preview.Top != 1313 || preview.Left != 1200 || preview.Right != 1800 || preview.Ink != "" {
		t.Fatalf("preview mismatch %+v", preview)
	}
	parts := readParts(t, data)
	for name, part := range parts {
		if strings.Contains(string(part), "private") || strings.Contains(name, "vbaProject") {
			t.Fatalf("copied private source %s", name)
		}
	}
	for name, wants := range map[string][]string{
		"word/document.xml": {"正文可编辑", "标题", `w:pStyle w:val="1"`, `w:tblStyle w:val="ReportTable"`, `w:tblW w:w="9000"`, `w:top="1313"`, `w:left="1200"`},
		"word/styles.xml":   {"测试宋体", "AA1122", "FFCC44", `w:before="777"`, `w:styleId="CodeBlock"`},
	} {
		var v struct{}
		if err := xml.Unmarshal([]byte(parts[name]), &v); err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(parts[name]), want) {
				t.Errorf("%s missing %s", name, want)
			}
		}
	}
}

func TestWordReferenceNoStyledTableKeepsBorders(t *testing.T) {
	styles := `<w:styles xmlns:w="` + wordNS + `">
		<w:docDefaults><w:rPrDefault/></w:docDefaults>
		<w:style w:type="paragraph" w:styleId="a" w:default="1"><w:name w:val="正文"/></w:style>
		<w:style w:type="paragraph" w:styleId="1"><w:name w:val="标题 1"/><w:pPr><w:numPr><w:numId w:val="2"/></w:numPr></w:pPr></w:style>
		<w:style w:type="table" w:default="1" w:styleId="a1"><w:name w:val="普通表格"/></w:style>
		<w:style w:type="table" w:styleId="Unused"><w:name w:val="Unused"/></w:style>
	</w:styles>`
	doc := `<w:document xmlns:w="` + wordNS + `"><w:body><w:p/></w:body></w:document>`
	data, err := RenderMarkdownWithOptions([]byte("# 章\n\n|甲|乙|\n|---|---|\n|1|2|"), nil, Options{Reference: wordFixture(t, styles, doc)})
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	body := string(parts["word/document.xml"])
	if !strings.Contains(body, "<w:tblBorders>") || !strings.Contains(body, "<w:shd ") {
		t.Error("unused reference table styles displaced built-in borders or header fill")
	}
	styleXML := string(parts["word/styles.xml"])
	if strings.Count(styleXML, "<w:docDefaults>") != 1 || !strings.Contains(styleXML, `<w:next w:val="a"`) {
		t.Error("missing or duplicate document defaults or dangling next style")
	}
	for _, unwanted := range []string{`w:styleId="Normal"`, `w:styleId="Heading1"`, "<w:numPr>"} {
		if strings.Contains(styleXML, unwanted) {
			t.Errorf("unexpected style fragment %s", unwanted)
		}
	}
}

func TestWordReferenceUsesCurrentMargins(t *testing.T) {
	body := `<w:document xmlns:w="` + wordNS + `"><w:body><w:sectPr>
		<w:pgMar w:left="1270"/>
		<w:sectPrChange><w:sectPr><w:pgMar w:left="2400"/></w:sectPr></w:sectPrChange>
	</w:sectPr></w:body></w:document>`
	ref, err := readReference(wordFixture(t, renderStyles(nil), body), renderStyles(nil))
	if err != nil || ref.left != 1270 {
		t.Fatalf("export should ignore historical margins: %v", err)
	}
}

func TestWordReferenceRejectsEmptyOrBrokenArchive(t *testing.T) {
	for _, raw := range [][]byte{[]byte("broken"), wordFixture(t, "<broken/>", "<no/>")} {
		if data, err := RenderMarkdownWithOptions([]byte("text"), nil, Options{Reference: raw}); err == nil || len(data) != 0 {
			t.Fatal("corrupt template exported")
		}
	}
}
