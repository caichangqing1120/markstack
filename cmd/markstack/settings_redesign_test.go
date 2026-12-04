package main

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"markstack/internal/session"
)

func TestSettingsRedesignSearchBodyFontAndFullCanvasLayout(t *testing.T) {
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(1200, 800); err != nil {
		t.Fatal(err)
	}
	state.openSettings()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// 1. Live search filters and navigates directly to Writing & Export.
	clickID(t, driver, settingsSearchID)
	if err := driver.Type("pdf"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "PDF") {
		t.Fatal("settings search results did not match PDF")
	}
	clickID(t, driver, settingsSearchHits.At(0))
	if state.settings.section != settingsWriting {
		t.Fatalf("search result navigated to %v, want settingsWriting", state.settings.section)
	}

	// 2. BodyFont toggle persists & clears cleanly.
	clickID(t, driver, bodyFontMonoID)
	loaded, err := store.Load()
	if err != nil || loaded.BodyFont != "mono" {
		t.Fatalf("saved BodyFont = %q, err=%v", loaded.BodyFont, err)
	}
	clickID(t, driver, bodyFontSystemID)
	loaded, err = store.Load()
	if err != nil || loaded.BodyFont != "" {
		t.Fatalf("restored BodyFont = %q, err=%v", loaded.BodyFont, err)
	}

	// 3. Verify zero overlap or spill across all sections at 740x500, 740x520, and 1200x800 in light & dark mode.
	sections := []gfx.ID{
		settingsGeneralID, settingsWritingID, settingsShortcutsID,
		settingsImageHostID, settingsSyncID, settingsAIID, settingsMCPID, settingsAboutID,
	}
	for _, size := range []struct{ w, h int }{{740, 500}, {740, 520}, {1200, 800}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/dark=%t", size.w, size.h, dark), func(t *testing.T) {
				state.dark, state.preferences.Dark = dark, dark
				if err := driver.Resize(size.w, size.h); err != nil {
					t.Fatal(err)
				}
				for _, secID := range sections {
					clickID(t, driver, secID)
					for _, problem := range headless.CheckLayout(driver.Snapshot()) {
						if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill {
							t.Fatalf("section %v dark=%t layout issue: %+v", secID, dark, problem)
						}
					}
				}
			})
		}
	}
}
