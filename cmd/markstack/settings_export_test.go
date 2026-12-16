package main

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/session"
)

func TestManageExportProfilesInSettings(t *testing.T) {
	s, d := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "config", "settings.json")}
	if err := s.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if err := d.Resize(1100, 830); err != nil {
		t.Fatal(err)
	}
	s.openSettings()
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, settingsExportID)
	clickID(t, d, templateFormats.At(1))
	add := func(name string) {
		t.Helper()
		clickID(t, d, templateNewID)
		clickID(t, d, templateNameID)
		if err := d.Type(name); err != nil {
			t.Fatal(err)
		}
		clickID(t, d, templateHeaderID)
		if err := d.Type("报告 {{title}}"); err != nil {
			t.Fatal(err)
		}
		clickID(t, d, templateBreakID)
		clickID(t, d, templateSaveID)
		got, err := store.Load()
		if err != nil || got.ExportTemplates.Set("pdf").Current().Name != name {
			t.Fatalf("could not save %s: %v %s", name, err, s.settings.feedback)
		}
	}
	add("年报")
	add("季报")
	clickID(t, d, templateUse.At(0))
	current := s.preferences.ExportTemplates.Set("pdf").Current()
	if !current.BreakH1 || current.Name != "年报" || current.Header != "报告 {{title}}" {
		t.Fatalf("selected %+v", current)
	}
	clickID(t, d, templateEdit.At(0))
	clickID(t, d, templateNameID)
	if err := d.SelectText(0, 2); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("年度"); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, templateSaveID)
	if s.preferences.ExportTemplates.Set("pdf").Current().Name != "年度" {
		t.Fatal("rename did not persist")
	}
	clickID(t, d, templateDefaultID)
	clickID(t, d, templateDelete.At(0))
	clickID(t, d, templateDelete.At(0))
	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	set := got.ExportTemplates.Set("pdf")
	if set.Active != "" || len(set.Items) != 1 || set.Items[0].Name != "季报" {
		t.Fatalf("after delete: %+v", set)
	}
	clickID(t, d, templateFormats.At(2))
	clickID(t, d, templateNewID)
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !s.settingsOpen || !m3HasHit(d, templateNewID) {
		t.Fatal("Escape did not return to library")
	}
}
