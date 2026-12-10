package exportdocx

import (
	"bytes"
	"encoding/xml"
	"math"
	"reflect"
	"strings"
	"testing"

	"markstack/internal/exporthtml"
)

func TestExportThemeDOCXConsumesSnapshotInStylesAndDocument(t *testing.T) {
	theme := exporthtml.ThemeSnapshot{Paper: 0x20252a, Text: 0xe1e2e3, Muted: 0xa1a2a3, Accent: 0x64b5f6, Code: 0x30353a, Rule: 0x50555a, Quote: 0x353a40, QuoteBar: 0x5a9abc, TableHead: 0x40454a, BodySize: 18, LineHeight: 1.8, ColumnWidth: 400}
	source := []byte("# 中英文 Heading\n\nText `inline` [link](https://example.com).\n\n> Quote\n\n```\nplain code\n```\n\n| H | Head |\n|---|---|\n| A | B |\n\n---\n")
	data, err := RenderMarkdownWithOptions(source, nil, Options{Theme: &theme})
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	styles, document := parts["word/styles.xml"], parts["word/document.xml"]
	var sheet struct {
		Styles []struct {
			ID         string `xml:"styleId,attr"`
			Properties struct {
				Color struct {
					Value string `xml:"val,attr"`
				} `xml:"color"`
				Size struct {
					Value int `xml:"val,attr"`
				} `xml:"sz"`
			} `xml:"rPr"`
			Paragraph struct {
				Spacing struct {
					Line int    `xml:"line,attr"`
					Rule string `xml:"lineRule,attr"`
				} `xml:"spacing"`
			} `xml:"pPr"`
		} `xml:"style"`
	}
	if err := xml.Unmarshal(styles, &sheet); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, style := range sheet.Styles {
		if style.ID == "Normal" {
			found = true
			if style.Properties.Color.Value != "E1E2E3" || style.Properties.Size.Value != 27 || style.Paragraph.Spacing.Line != 432 || style.Paragraph.Spacing.Rule != "auto" {
				t.Fatalf("Normal did not consume text/px size/line multiple: %+v", style)
			}
		}
	}
	if !found {
		t.Fatal("Normal missing")
	}
	requireXML(t, styles, `w:fill="30353A"`, `w:fill="353A40"`, `w:color="5A9ABC"`, `w:val="A1A2A3"`, `w:val="64B5F6"`, bodyFonts, monoFonts)
	requireXML(t, document, `<w:background w:color="20252A"/>`, `w:color="50555A"`, `w:fill="40454A"`, `<w:tblW w:w="6000" w:type="dxa"/>`, `w:right="2953"`, `w:left="2953"`)
	for _, part := range [][]byte{styles, document} {
		if bytes.Contains(part, []byte("ThemeSnapshot")) || bytes.Contains(part, []byte("UIFont")) {
			t.Fatal("output leaked application implementation details")
		}
	}
}

func TestExportThemeDOCXNilPreservesEveryLegacyPackagePart(t *testing.T) {
	for _, rich := range []bool{false, true} {
		source := []byte("# Heading\n\nbody **bold** [link](https://example.com)\n\n> quote\n\n```\ncode\n```\n")
		var old, next []byte
		var err error
		if rich {
			source = []byte(`<h1>Heading</h1><p>body <b>bold</b> <a href="https://example.com">link</a></p><blockquote>quote</blockquote><pre>code</pre>`)
			old, err = RenderRichHTML(source, nil)
		} else {
			old, err = RenderMarkdown(source, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		if rich {
			next, err = RenderRichHTMLWithOptions(source, nil, Options{})
		} else {
			next, err = RenderMarkdownWithOptions(source, nil, Options{})
		}
		if err != nil || !bytes.Equal(old, next) || !reflect.DeepEqual(readParts(t, old), readParts(t, next)) {
			t.Fatalf("nil theme changed legacy package: rich=%v err=%v", rich, err)
		}
	}
}

func TestExportThemeDOCXSnapshotIsCopiedAndInvalidMetricsStayFinite(t *testing.T) {
	theme := exporthtml.ThemeSnapshot{Paper: 0x112233, Text: 0x445566, BodySize: 16, LineHeight: 1.6, ColumnWidth: 400}
	initial := theme
	data, err := RenderRichHTMLWithOptions([]byte(`<p><img src="missing.png" alt="fallback"></p>`), func(string) ([]byte, error) { theme.Paper, theme.Text = 0xffffff, 0xffffff; return nil, nil }, Options{Theme: &theme})
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	requireXML(t, parts["word/document.xml"], `w:color="112233"`)
	requireXML(t, parts["word/styles.xml"], `w:val="445566"`)
	if initial.Paper == theme.Paper {
		t.Fatal("loader did not exercise caller mutation")
	}
	theme.BodySize, theme.LineHeight, theme.ColumnWidth = math.NaN(), math.Inf(1), math.Inf(-1)
	data, err = RenderMarkdownWithOptions([]byte("Text"), nil, Options{Theme: &theme})
	if err != nil {
		t.Fatal(err)
	}
	for name, part := range readParts(t, data) {
		if strings.HasSuffix(name, ".xml") && (bytes.Contains(part, []byte("NaN")) || bytes.Contains(part, []byte("Inf")) || bytes.Contains(part, []byte("-922337"))) {
			t.Fatalf("invalid metrics escaped to %s: %s", name, part)
		}
	}
}

func TestExportThemeMarkUsesReadableInkDOCX(t *testing.T) {
	theme := &exporthtml.ThemeSnapshot{Paper: 0x22221f, Text: 0xeeeae1}
	data, err := RenderMarkdownWithOptions([]byte("Ordinary <mark>Readable highlight</mark>.\n"), nil, Options{Theme: theme})
	if err != nil {
		t.Fatal(err)
	}
	parts := readParts(t, data)
	requireXML(t, parts["word/document.xml"], `<w:color w:val="293238"/><w:highlight w:val="yellow"/>`)
	requireXML(t, parts["word/styles.xml"], `<w:color w:val="EEEAE1"/>`)
}
