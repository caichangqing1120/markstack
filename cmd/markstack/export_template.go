package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/session"
)

// Files are reopened at export time, so editing a local CSS file takes effect
// immediately. A missing reference fails before asking for an output path.
func readTemplateFile(path string, limit int64, extensions ...string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	valid := false
	for _, ext := range extensions {
		if strings.EqualFold(filepath.Ext(path), ext) {
			valid = true
			break
		}
	}
	if !valid || !filepath.IsAbs(path) {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), os.ErrInvalid)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > limit {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), os.ErrInvalid)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, actual) {
		return nil, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() {
		return nil, os.ErrInvalid
	}
	if !strings.EqualFold(filepath.Ext(path), ".docx") {
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || len(bytes.TrimSpace(data)) == 0 {
			return nil, exporthtml.ErrTemplate
		}
	}
	return data, nil
}

func loadWordTemplate(t session.ExportTemplate) ([]byte, error) {
	if t.Name != "" && t.File == "" {
		return nil, exportdocx.ErrReference
	}
	return readTemplateFile(t.File, 32<<20, ".docx")
}

func loadHTMLTemplate(t session.ExportTemplate) (exporthtml.PageTemplate, error) {
	layout, err := readTemplateFile(t.File, 1<<20, ".html", ".htm")
	if err != nil {
		return exporthtml.PageTemplate{}, err
	}
	css, err := readTemplateFile(t.CSSFile, 1<<20, ".css")
	return exporthtml.PageTemplate{Layout: string(layout), CSS: string(css), Before: t.Header, After: t.Footer}, err
}

func loadPDFTemplate(t session.ExportTemplate) (exportpdf.PageTemplate, error) {
	css, err := readTemplateFile(t.CSSFile, 1<<20, ".css")
	return exportpdf.PageTemplate{CSS: string(css), Header: t.Header, Footer: t.Footer, ExtraHTML: t.ExtraHTML, Author: t.Author, BreakH1: t.BreakH1}, err
}

func validateTemplate(format string, item session.ExportTemplate) error {
	switch format {
	case "docx":
		data, err := loadWordTemplate(item)
		if err != nil {
			return err
		}
		return exportdocx.ValidateReference(data)
	case "html":
		template, err := loadHTMLTemplate(item)
		if err != nil {
			return err
		}
		return template.Validate()
	case "pdf":
		template, err := loadPDFTemplate(item)
		if err != nil {
			return err
		}
		return template.Validate()
	}
	return os.ErrInvalid
}

func checkTemplateOutput(state *model, output string) error {
	library := state.preferences.ExportTemplates
	if library == nil {
		return nil
	}
	info, _ := os.Stat(output)
	for _, format := range []string{"docx", "html", "pdf"} {
		for _, profile := range library.Set(format).Items {
			for _, file := range []string{profile.File, profile.CSSFile} {
				if file == "" {
					continue
				}
				if filepath.Clean(output) == filepath.Clean(file) || info != nil && sameTemplateFile(info, file) {
					return fmt.Errorf("%s: %s", templateText(state, "protect"), filepath.Base(file))
				}
			}
		}
	}
	return nil
}

func sameTemplateFile(info os.FileInfo, path string) bool {
	target, err := os.Stat(path)
	return err == nil && os.SameFile(info, target)
}
