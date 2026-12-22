package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/publication"
)

func TestExportReadingThemeCapturesValuesAndExcludesUIFont(t *testing.T) {
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if exportThemeSnapshot(state) != nil {
		t.Fatal("legacy output unexpectedly follows the reading theme")
	}
	state.preferences.ExportTheme = "reading"
	state.preferences.ReadingTheme = "amber"
	state.preferences.ReadingSize = 20
	state.preferences.LineSpacing = "relaxed"
	state.preferences.UIFontFamily = "Interface Only Family"
	state.preferences.BodyFontFamily = "Body Family"
	state.preferences.CodeFontFamily = "Code Family"
	state.preferences.HTMLExportFollowFonts = true
	state.previewRect = ui.Rect{Width: 800}
	snapshot := exportThemeSnapshot(state)
	if snapshot == nil || snapshot.BodySize != 20 || snapshot.LineHeight != 1.85 || snapshot.ColumnWidth <= 0 {
		t.Fatalf("incomplete export snapshot=%+v", snapshot)
	}
	state.preferences.ReadingSize = 14
	if snapshot.BodySize != 20 {
		t.Fatal("later UI changes mutated an in-flight export snapshot")
	}
	opts := publication.HTMLOptions(&state.preferences, exportThemeSnapshot(state))
	if opts.BodyFontFamily != "Body Family" || opts.CodeFontFamily != "Code Family" {
		t.Fatal("explicit HTML font choice was not captured")
	}
	state.preferences.HTMLExportFollowFonts = false
	if options := publication.HTMLOptions(&state.preferences, exportThemeSnapshot(state)); options.BodyFontFamily != "" || options.CodeFontFamily != "" {
		t.Fatal("default output disclosed or forced selected interface fonts")
	}
}

func TestPrintPreviewCreatesPrivateWhitePDFAndCleansFailedOpen(t *testing.T) {
	state, _ := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	current := state.session.Current()
	current.Replace("# Print preview\n\nHello 中文 `code`.\n")
	state.preferences.ExportTheme = "reading"
	state.preferences.Dark, state.dark = true, true
	before := current.Text()
	var opened string
	printPreviewWithOpener(state, func(path string) error {
		opened = path
		data, err := os.ReadFile(path)
		if err != nil || !strings.HasPrefix(string(data), "%PDF-") {
			t.Fatal("print viewer did not receive a completed PDF")
		}
		info, err := os.Stat(path)
		// Windows reports read-only flags here, not the inherited user ACL.
		if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal("temporary print file is not private")
		}
		return nil
	})
	if opened == "" || current.Text() != before || !current.Dirty() {
		t.Fatal("print preview modified the document or did not open")
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(opened)) })
	var failed string
	printPreviewWithOpener(state, func(path string) error { failed = path; return errors.New("viewer unavailable") })
	if failed == "" || !strings.Contains(state.message, "viewer unavailable") {
		t.Fatal("print opener failure was hidden")
	}
	if _, err := os.Stat(failed); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed print preview left document contents in a temporary file")
	}
}

func TestHTMLExportConsumesReadingThemeAndOriginalMetadata(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.session.Current().Replace("# Reading theme\n\nBody\n")
	state.preferences.ExportTheme = "reading"
	state.preferences.ReadingTheme = "amber"
	state.preferences.HTMLExportFollowFonts = true
	state.preferences.BodyFontFamily = "Body Family"
	state.preferences.UIFontFamily = "Interface Only Family"
	target := filepath.Join(t.TempDir(), "result.html")
	state.exportHTMLWithPicker(func(app.SaveFileOptions) (string, error) { return target, nil })
	waitForDirectExport(t, state, driver)
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	if !strings.Contains(output, "Body Family") || strings.Contains(output, "Interface Only Family") || strings.Contains(output, "prefers-color-scheme:dark") || !strings.Contains(output, "background:#fff!important") {
		t.Fatal("HTML export did not use the frozen theme/font/print policy")
	}
}

func TestExportAppearanceControlsReachableAtMinimumWindow(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsWriting)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []gfx.ID{exportThemeReadingID, htmlExportFollowFontsID} {
		found := false
		for range 12 {
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == id && !hit.Backdrop && !hit.IsLabel && !hit.Presentational && !hit.Block {
					found = true
				}
			}
			if found {
				break
			}
			if err := driver.Key(gfx.KeyPageDown, 0); err != nil {
				t.Fatal(err)
			}
		}
		if !found {
			t.Fatalf("output control %v is unreachable at the minimum window size", id)
		}
		clickID(t, driver, id)
	}
	if state.preferences.ExportTheme != "reading" || !state.preferences.HTMLExportFollowFonts {
		t.Fatal("output controls did not update the actual export preferences")
	}
}
