package main

import (
	"archive/zip"
	"bytes"
	"context"
	"image/color"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"markstack/assets"
	"markstack/internal/publication"
)

func h100PresentLocal(cache *publicationIRCache) int {
	present := 0
	for _, dep := range cache.localDeps {
		if dep.present {
			present++
		}
	}
	return present
}

func TestH100PublicationIRCacheRealtimeFont(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n\nHello font world.\n"
	h100Write(t, docPath, []byte(doc))
	h100Write(t, filepath.Join(root, "assets", "a.png"), h100PNG(t, color.RGBA{60, 120, 220, 255}, 24, 16))
	fonts := assets.BundledOpenSansFonts()
	if len(fonts) < 2 || len(fonts[0]) == 0 || len(fonts[1]) == 0 {
		t.Fatal("bundled Open Sans fonts unavailable")
	}
	fontPath := filepath.Join(root, "font.ttf")
	h100Write(t, fontPath, fonts[0])
	t.Setenv("MARKSTACK_PDF_FONT", fontPath)
	calls, totalBytes, probes := h100InstallCounters(t)
	r := h100Request(root, docPath, nil, doc, publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	if out.irCache == nil || *calls == 0 {
		t.Fatalf("first render did not build cache: calls=%d cache=%v", *calls, out.irCache)
	}
	r.irCache = out.irCache
	presentLocal := h100PresentLocal(r.irCache)
	if presentLocal < 1 {
		t.Fatalf("expected local image dep, got %+v", r.irCache.localDeps)
	}
	*calls, *totalBytes, *probes = 0, 0, 0
	r.options.Paper = "Letter"
	before, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != presentLocal {
		t.Fatalf("font cache hit read image content: calls=%d bytes=%d probes=%d want %d", *calls, *totalBytes, *probes, presentLocal)
	}
	// Modify the font file; the next layout must use the new font even on cache hit.
	h100Write(t, fontPath, fonts[1])
	*calls, *totalBytes, *probes = 0, 0, 0
	after, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != presentLocal {
		t.Fatalf("font change read image content: calls=%d bytes=%d probes=%d want %d", *calls, *totalBytes, *probes, presentLocal)
	}
	if after.irCache != before.irCache || bytes.Equal(after.data, before.data) {
		t.Fatal("font file modification did not affect the next layout output")
	}
}

func h100DOCXTemplate(t *testing.T, fontName string) []byte {
	t.Helper()
	const ns = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	styles := `<w:styles xmlns:w="` + ns + `"><w:style w:type="paragraph" w:default="1" w:styleId="a"><w:name w:val="Normal"/><w:rPr><w:rFonts w:eastAsia="` + fontName + `"/></w:rPr></w:style></w:styles>`
	document := `<w:document xmlns:w="` + ns + `"><w:body><w:p/></w:body></w:document>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"word/styles.xml": styles, "word/document.xml": document} {
		part, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func h100DOCXStyles(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range zr.File {
		if file.Name != "word/styles.xml" {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	t.Fatal("docx missing word/styles.xml")
	return ""
}

func TestH100PublicationIRCacheRealtimeDOCXTemplate(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	doc := "![a](assets/a.png)\n\nHello template world.\n"
	h100Write(t, docPath, []byte(doc))
	h100Write(t, filepath.Join(root, "assets", "a.png"), h100PNG(t, color.RGBA{30, 90, 180, 255}, 24, 16))
	templatePath := filepath.Join(root, "template.docx")
	h100Write(t, templatePath, h100DOCXTemplate(t, "Template Font A"))
	calls, totalBytes, probes := h100InstallCounters(t)
	r := h100Request(root, docPath, nil, doc, publication.DOCX, "")
	r.profile.File = templatePath
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	if out.irCache == nil || *calls == 0 {
		t.Fatalf("first render did not build cache: calls=%d cache=%v", *calls, out.irCache)
	}
	if !strings.Contains(h100DOCXStyles(t, out.data), "Template Font A") {
		t.Fatal("first DOCX output did not use template A")
	}
	r.irCache = out.irCache
	presentLocal := h100PresentLocal(r.irCache)
	*calls, *totalBytes, *probes = 0, 0, 0
	hit, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != presentLocal || hit.irCache != r.irCache {
		t.Fatalf("docx cache hit read image content: calls=%d bytes=%d probes=%d want %d", *calls, *totalBytes, *probes, presentLocal)
	}
	h100Write(t, templatePath, h100DOCXTemplate(t, "Template Font B"))
	*calls, *totalBytes, *probes = 0, 0, 0
	changed, err := r.render(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 0 || *totalBytes != 0 || *probes != presentLocal {
		t.Fatalf("docx template change read image content: calls=%d bytes=%d probes=%d want %d", *calls, *totalBytes, *probes, presentLocal)
	}
	styles := h100DOCXStyles(t, changed.data)
	if !strings.Contains(styles, "Template Font B") || strings.Contains(styles, "Template Font A") || bytes.Equal(changed.data, hit.data) {
		t.Fatal("DOCX template modification did not affect the next output")
	}
}
