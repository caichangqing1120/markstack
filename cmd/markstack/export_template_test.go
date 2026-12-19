package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"markstack/internal/exportdocx"
	"markstack/internal/session"
)

func TestExportTemplatePickerAndProtection(t *testing.T) {
	s, d := testDriver(t)
	root := t.TempDir()
	reference := filepath.Join(root, "参考.docx")
	data, err := exportdocx.RenderMarkdown([]byte("# 私有正文\n\n保密"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reference, data, 0600); err != nil {
		t.Fatal(err)
	}
	layout := filepath.Join(root, "网站.html")
	if err := os.WriteFile(layout, []byte("<article class=\"report\">{{content}}</article>"), 0600); err != nil {
		t.Fatal(err)
	}
	css := filepath.Join(root, "样式.css")
	if err := os.WriteFile(css, []byte("body{color:#998800}"), 0600); err != nil {
		t.Fatal(err)
	}
	s.preferences.ExportTemplates = &session.ExportLibrary{
		DOCX: session.TemplateSet{Active: "office", Items: []session.ExportTemplate{{Name: "office", File: reference}}},
		HTML: session.TemplateSet{Active: "web", Items: []session.ExportTemplate{{Name: "web", File: layout, CSSFile: css, Header: "<header>前导</header>", Footer: "<footer>尾注</footer>"}}},
		PDF:  session.TemplateSet{Active: "print", Items: []session.ExportTemplate{{Name: "print", Header: "{{title}}", Footer: "{{page}} / {{pages}}", CSSFile: css, BreakH1: true}}},
	}
	s.session.Current().Replace("# 正文\n\n文字\n\n# 第二章\n")
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	pick := func(path string) func(app.SaveFileOptions) (string, error) {
		return func(app.SaveFileOptions) (string, error) { return path, nil }
	}
	s.exportDOCXWithPicker(pick(reference))
	waitForDirectExport(t, s, d)
	if got, err := os.ReadFile(reference); err != nil || !bytes.Equal(got, data) {
		t.Fatal("overwrote source reference")
	}
	out := filepath.Join(root, "out.docx")
	s.exportDOCXWithPicker(pick(out))
	waitForDirectExport(t, s, d)
	reader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err, s.message)
	}
	defer reader.Close()
	part, err := reader.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer part.Close()
	doc, err := io.ReadAll(part)
	if err != nil || !bytes.Contains(doc, []byte("正文")) || bytes.Contains(doc, []byte("保密")) {
		t.Fatal("unexpected DOCX contents")
	}
	out = filepath.Join(root, "out.html")
	s.exportHTMLWithPicker(pick(out))
	waitForDirectExport(t, s, d)
	html, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err, s.message)
	}
	for _, want := range []string{"正文", "前导", "尾注", "#998800", `class="report"`} {
		if !strings.Contains(string(html), want) {
			t.Errorf("missing %s", want)
		}
	}
	out = filepath.Join(root, "out.pdf")
	s.exportPDFWithPicker(pick(out))
	waitForDirectExport(t, s, d)
	if got, err := os.ReadFile(out); err != nil || !bytes.HasPrefix(got, []byte("%PDF")) {
		t.Fatalf("export %s", s.message)
	}
	if err := os.Rename(css, css+".old"); err != nil {
		t.Fatal(err)
	}
	for _, export := range []func(func(app.SaveFileOptions) (string, error)){s.exportHTMLWithPicker, s.exportPDFWithPicker} {
		export(func(app.SaveFileOptions) (string, error) {
			t.Error("opened picker despite missing CSS")
			return "", app.ErrCanceled
		})
	}
}
