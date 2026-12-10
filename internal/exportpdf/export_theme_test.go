package exportpdf

import (
	"image"
	"math"
	"strings"
	"testing"

	"markstack/internal/exporthtml"
	"markstack/internal/markdownmedia"
)

func TestExportThemeControlsPDFLayoutAndPageColors(t *testing.T) {
	theme := &exporthtml.ThemeSnapshot{Paper: 0x221f1c, Text: 0xf0eae1, Muted: 0xa69b8c, Accent: 0xf49d84, Code: 0x1a1815, Rule: 0x968979, Quote: 0x2b2723, QuoteBar: 0x998c7c, TableHead: 0x2c2824, BodySize: 18, LineHeight: 1.8, ColumnWidth: 520}
	data, err := RenderMarkdownWithOptions([]byte("# Reading theme\n\n"+strings.Repeat("body text repeated to cover pages. ", 1300)), nil, testFont(t), Options{Theme: theme})
	if err != nil {
		t.Fatal(err)
	}
	parsed := inspectPDF(t, data)
	if len(parsed.pageTexts) < 2 {
		t.Fatal("fixture did not span pages")
	}
	for index, content := range parsed.pages {
		if !strings.Contains(string(content), "0.133 0.122 0.110 rg") {
			t.Errorf("page %d lost captured paper color", index)
		}
	}
}

func TestExportThemeKeepsPDFContentsReadableOnDarkPaper(t *testing.T) {
	theme := &exporthtml.ThemeSnapshot{Paper: 0x221f1c, Text: 0xf0eae1, Muted: 0xa69b8c, Accent: 0xf49d84, Rule: 0x968979, BodySize: 16, LineHeight: 1.6, ColumnWidth: 800}
	data, err := RenderMarkdownWithOptions([]byte("# First heading\n\nBody.\n\n## Second heading\n\nTail.\n"), nil, testFont(t), Options{Theme: theme, IncludeTOC: true})
	if err != nil {
		t.Fatal(err)
	}
	parsed := inspectPDF(t, data)
	if !strings.Contains(strings.Join(parsed.pageTexts[0], "\n"), "目录 / Table of Contents") {
		t.Fatal("fixture did not render a contents section")
	}
	contents := string(parsed.pages[0])
	for _, oldInk := range []string{"0.161 0.196 0.220 rg", "0.161 0.267 0.325 rg", "0.388 0.431 0.459 rg"} {
		if strings.Contains(contents, oldInk) {
			t.Errorf("contents retained dark ink on dark paper: %s", oldInk)
		}
	}
	for _, captured := range []string{"0.941 0.918 0.882 rg", "0.957 0.616 0.518 rg", "0.651 0.608 0.549 rg", "0.588 0.537 0.475 RG"} {
		if !strings.Contains(contents, captured) {
			t.Errorf("contents did not use captured text, link, number or rule color: %s", captured)
		}
	}
}

func TestImageAttributesUseSharedNaturalScaleAndAlignment(t *testing.T) {
	registered := registeredImage{size: image.Pt(320, 80)}
	for _, entry := range []struct {
		attrs           markdownmedia.ImageAttrs
		available, want float64
	}{
		{markdownmedia.ImageAttrs{WidthPercent: 50, LegacyWidth: true}, 800, 160},
		{markdownmedia.ImageAttrs{WidthPercent: 50, LegacyWidth: true}, 200, 100},
		{markdownmedia.ImageAttrs{WidthPercent: 50}, 800, 400},
		{markdownmedia.ImageAttrs{WidthPx: 280, Align: "right"}, 800, 280},
	} {
		got := registered.fitAttrs(entry.available*.2646, 1000, entry.attrs)
		if math.Abs(got.width-entry.want*.2646) > .001 || got.align != entry.attrs.Align {
			t.Fatalf("%+v: got %+v", entry, got)
		}
	}
}

func TestExportThemeMarkUsesReadableInkPDF(t *testing.T) {
	theme := &exporthtml.ThemeSnapshot{Paper: 0x22221f, Text: 0xeeeae1, BodySize: 16, LineHeight: 1.6, ColumnWidth: 800}
	data, err := RenderMarkdownWithOptions([]byte("Ordinary <mark>Readable highlight</mark>.\n\n<span style=\"color:#123456\"><mark>Author color</mark></span>\n"), nil, testFont(t), Options{Theme: theme})
	if err != nil {
		t.Fatal(err)
	}
	content := string(inspectPDF(t, data).pages[0])
	for _, color := range []string{"0.161 0.196 0.220 rg", "0.933 0.918 0.882 rg", "0.071 0.204 0.337 rg"} {
		if !strings.Contains(content, color) {
			t.Fatalf("PDF highlight, ordinary ink or author color missing: %s\n%s", color, content)
		}
	}
}

func TestFootnoteBacklinkPDFRetainsAuthorArrow(t *testing.T) {
	data, err := RenderMarkdown([]byte("Author arrow ↩︎ stays. A note[^one].\n\n[^one]: Footnote proof.\n"), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, page := range inspectPDF(t, data).pageTexts {
		text.WriteString(strings.Join(page, "\n"))
	}
	if !strings.Contains(text.String(), "[back]") || !strings.Contains(text.String(), "Author arrow ↩︎ stays.") {
		t.Fatalf("automatic backlink stayed as missing glyphs or author text was replaced: %q", text.String())
	}
}
