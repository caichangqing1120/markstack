package session

import (
	"path/filepath"
	"testing"
)

func TestExportTemplatesRoundTrip(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "app", "prefs.json")}
	prefs := DefaultPreferences()
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	old, err := store.Load()
	if err != nil || old.ExportTemplates != nil {
		t.Fatal("legacy settings changed")
	}
	pdf := ExportTemplate{Name: "报告", Header: "{{title}}", Footer: "{{page}} / {{pages}}", Author: "作者", BreakH1: true, ExtraHTML: "<p>附件</p>"}
	prefs.ExportTemplates = &ExportLibrary{PDF: TemplateSet{Active: pdf.Name, Items: []ExportTemplate{pdf, {Name: "简报"}}}, HTML: TemplateSet{Active: "网站", Items: []ExportTemplate{{Name: "网站", File: "site.html"}}}}
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.ExportTemplates.Set("pdf").Current() != pdf || loaded.ExportTemplates.Set("html").Current().File != "site.html" {
		t.Fatalf("roundtrip: %v", err)
	}
	prefs.ExportTemplates.PDF.Active = "missing"
	if err := store.Save(prefs); err == nil {
		t.Fatal("missing profile became active")
	}
	prefs.ExportTemplates.PDF.Active = ""
	prefs.ExportTemplates.PDF.Items = append(prefs.ExportTemplates.PDF.Items, pdf)
	if err := store.Save(prefs); err == nil {
		t.Fatal("duplicate profiles saved")
	}
}
