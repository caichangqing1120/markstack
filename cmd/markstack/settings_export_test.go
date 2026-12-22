package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/exportdocx"
	"markstack/internal/session"
)

func TestExportTemplateNameDigitsAndPicker(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	root := t.TempDir()
	store := session.PreferencesStore{Path: filepath.Join(root, "config", "settings.json")}
	if err := s.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if err := d.Resize(1100, 830); err != nil {
		t.Fatal(err)
	}
	s.openSettingsSection(settingsExport)
	if err := d.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, templateNewID)
	clickID(t, d, templateNameID)
	if err := d.Type("xxx"); err != nil {
		t.Fatal(err)
	}
	if err := d.Compose("mu'ban"); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("模板"); err != nil {
		t.Fatal(err)
	}
	// Printable keys are offered to the shortcut handler before insertion.
	if handled, err := d.ShortcutChord(0, '1'); err != nil || handled {
		t.Fatalf("template swallowed 1, handled=%v err=%v", handled, err)
	}
	if err := d.Type("1"); err != nil {
		t.Fatal(err)
	}
	const want = "xxx模板1"
	form := &s.settings.templates
	if form.fields[templateNameID].Editor.String() != want {
		t.Fatal("mixed name lost")
	}
	path := filepath.Join(root, "模板2026.docx")
	data, err := exportdocx.RenderMarkdown([]byte("# 标题\n\n测试"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.QueueOpenFiles([]string{path}, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.QueueOpenFiles(nil, app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	browse := controlTree.ID(page, "export-browse-docx")
	clickID(t, d, browse)
	for range 3 {
		s.invalidator.Invalidate()
		if err := d.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if form.fields[templateFileID].Editor.String() != path || s.settings.feedback != "" {
		t.Fatalf("unexpected picker state %s", s.settings.feedback)
	}
	if !upgradeExactLabel(d, "模板2026.docx") {
		t.Fatal("the file name should be visible even when the path is clipped")
	}
	clickID(t, d, browse)
	if form.fields[templateFileID].Editor.String() != path || s.settings.feedback != "" {
		t.Fatal("cancelling second browse changed selection")
	}
	clickID(t, d, templateSaveID)
	prefs, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if item := prefs.ExportTemplates.Set("docx").Current(); item.Name != want || item.File != path {
		t.Fatalf("saved %+v: %s", item, s.settings.feedback)
	}
	clickID(t, d, templateEdit.At(0))
	if form.fields[templateNameID].Editor.String() != want || form.fields[templateFileID].Editor.String() != path {
		t.Fatal("edit did not restore name and path")
	}
	if !upgradeExactLabel(d, "模板2026.docx") {
		t.Fatal("the saved reference name should remain visible while editing")
	}
	for _, field := range []gfx.ID{templateNameID, templateFileID, templateCSSID, templateHeaderID, templateFooterID, templateAuthorID, templateExtraID} {
		for _, digit := range "0123456789" {
			if s.onShortcut(gfx.KeyEvent{Target: field, Text: string(digit)}).Handled {
				t.Errorf("digit %c captured for template field %v", digit, field)
			}
		}
	}
}

func TestManageExportProfilesInSettings(t *testing.T) {
	s, d := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "config", "settings.json")}
	if err := s.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if err := d.Resize(1100, 830); err != nil {
		t.Fatal(err)
	}
	s.openSettingsSection(settingsGeneral)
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

// A native Windows dialog runs its own message loop. Opening one before
// the click pass ends lets a repaint deliver the browse click a second time.
func TestExportTemplatePickerRunsAfterClickPass(t *testing.T) {
	for _, format := range []string{"docx", "html", "css"} {
		t.Run(format, func(t *testing.T) {
			s := newModel()
			defer s.shutdownBackground()
			cfg := newConfig(s)
			id := controlTree.ID(page, "export-browse-"+format)
			var driver *app.Driver
			paint := cfg.Paint
			cfg.Paint = func(c *gfx.Canvas, size gfx.Size) {
				paint(c, size)
				if c.Clicked(id) {
					if _, opened := driver.LastOpenFilesRequest(); opened {
						t.Error("opened the native picker during its own click pass")
					}
				}
			}
			var canvas gfx.Canvas
			var err error
			driver, err = app.NewDriver(cfg, &canvas)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()
			if err := driver.Resize(1240, 920); err != nil {
				t.Fatal(err)
			}
			s.openSettingsSection(settingsExport)
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if format != "docx" {
				clickID(t, driver, templateFormats.At(2))
			}
			clickID(t, driver, templateNewID)
			path := filepath.Join(t.TempDir(), "模板2026."+format)
			if err := driver.QueueOpenFiles([]string{path}, nil); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, id)
			field := templateFileID
			if format == "css" {
				field = templateCSSID
			}
			if s.settings.templates.fields[field].Editor.String() != path {
				t.Fatalf("selected %s file missing", format)
			}
		})
	}
}
