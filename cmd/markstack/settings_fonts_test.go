package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
)

func openBodyPickerFromSettings(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	state.openSettingsSection(settingsWriting)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	found := false
	for attempt := 0; attempt < 20 && !found; attempt++ {
		for _, hit := range driver.Snapshot().Hits {
			found = found || hit.ID == fontSlotButtons.At(int(session.FontBody))
		}
		if !found {
			scrollSettings(t, driver, 120)
		}
	}
	if !found {
		t.Fatal("body font picker is unreachable at the minimum window size")
	}
	clickID(t, driver, fontSlotButtons.At(int(session.FontBody)))
}

func TestFontPickerSearchKeyboardPreviewAndMissingFamily(t *testing.T) {
	choices := session.InstalledFontChoices([]string{"思源宋体", " Inter ", "inter", "Georgia", ""}, "")
	if len(choices) != 3 || choices[0].Family != "Georgia" || choices[1].Family != "Inter" {
		t.Fatalf("font enumeration is not trimmed, unique and sorted: %+v", choices)
	}
	if found := session.InstalledFontChoices([]string{"思源宋体", "Inter"}, "宋"); len(found) != 1 || found[0].Family != "思源宋体" {
		t.Fatalf("Chinese family search=%+v", found)
	}
	if found := session.InstalledFontChoices([]string{"Inter", "Georgia"}, "iNT"); len(found) != 1 || found[0].Family != "Inter" {
		t.Fatalf("case-insensitive family search=%+v", found)
	}
	previous := enumerateFontFamilies
	enumerateFontFamilies = func() []string { return []string{"Inter", "Georgia", "思源宋体"} }
	t.Cleanup(func() { enumerateFontFamilies = previous })
	state, driver := testDriver(t)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := store.Save(session.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	openBodyPickerFromSettings(t, state, driver)
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if !state.settings.fontPicker.preview || state.fontFamily(session.FontBody) == "" || state.preferences.BodyFontFamily != "" {
		t.Fatalf("arrow selection did not preview independently: picker=%+v effective=%q saved=%q", state.settings.fontPicker, state.fontFamily(session.FontBody), state.preferences.BodyFontFamily)
	}
	after, err := os.ReadFile(store.Path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("font preview wrote preferences")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.settings.fontPicker.open || !state.settingsOpen || state.fontFamily(session.FontBody) != "" {
		t.Fatal("Escape did not revert only the font preview")
	}
	state.openFontPicker(session.FontBody)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("宋"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.BodyFontFamily != "思源宋体" || loaded.UIFontFamily != "" || loaded.CodeFontFamily != "" {
		t.Fatalf("font selection did not persist only its slot: %+v %v", loaded, err)
	}
	loaded.BodyFontFamily = "Removed Serif"
	if err := state.applyPreferences(loaded); err != nil {
		t.Fatal(err)
	}
	state.openFontPicker(session.FontBody)
	missing := false
	for _, choice := range state.settings.fontPicker.choices {
		missing = missing || choice.Family == "Removed Serif" && !choice.Available
	}
	if !missing {
		t.Fatal("missing saved family was silently removed")
	}
	if gfx.FontFamilyName(state.bodyFace()) == "Removed Serif" {
		t.Fatal("a missing family did not use the visible fallback")
	}
	state.closeFontPicker()
	if state.preferences.BodyFontFamily != "Removed Serif" {
		t.Fatal("fallback overwrote the user's saved family")
	}
	enumerateFontFamilies = func() []string { return []string{"Removed Serif", "Inter"} }
	state.openFontPicker(session.FontBody)
	for _, choice := range state.settings.fontPicker.choices {
		if choice.Family == "Removed Serif" && choice.Available {
			return
		}
	}
	t.Fatal("reinstalled family did not become available")
}

func TestFontPickerKeepsCaseVariantAndRestoresPointerFocus(t *testing.T) {
	previous := enumerateFontFamilies
	enumerateFontFamilies = func() []string { return []string{"Inter", "Georgia"} }
	t.Cleanup(func() { enumerateFontFamilies = previous })
	t.Run("case-variant", func(t *testing.T) {
		state, driver := testDriver(t)
		state.preferences.BodyFontFamily = "inter"
		openBodyPickerFromSettings(t, state, driver)
		picker := &state.settings.fontPicker
		if !strings.EqualFold(picker.choices[picker.selected].Family, "inter") {
			t.Fatal("a case variant selected the default instead of the stored family")
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if state.preferences.BodyFontFamily != "inter" {
			t.Fatalf("applying the current family rewrote it: %q", state.preferences.BodyFontFamily)
		}
	})
	for _, close := range []struct {
		name string
		id   gfx.ID
	}{{"close-button", fontPickerCloseID}, {"backdrop", fontPickerBackdropID}} {
		t.Run(close.name, func(t *testing.T) {
			state, driver := testDriver(t)
			openBodyPickerFromSettings(t, state, driver)
			if close.id == fontPickerBackdropID {
				if err := driver.Click(4, 4); err != nil {
					t.Fatal(err)
				}
			} else {
				clickID(t, driver, close.id)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.settings.fontPicker.open || driver.Snapshot().Focused != fontSlotButtons.At(int(session.FontBody)) {
				t.Fatalf("pointer dismissal lost its trigger focus: %v", driver.Snapshot().Focused)
			}
		})
	}
}

func TestRecommendedFontsRespectSlotsAndInstalledFamilies(t *testing.T) {
	previous := enumerateFontFamilies
	t.Cleanup(func() { enumerateFontFamilies = previous })
	installed := []string{"Arial", "Georgia", "Consolas", "Open Sans", "JetBrains Mono", "SF Mono"}
	enumerateFontFamilies = func() []string { return installed }
	state := newModel()
	state.settingsOpen = true
	state.preferences.BodyFontFamily = "Georgia"
	state.preferences.CodeFontFamily = "Consolas"
	for _, tc := range []struct {
		slot  session.FontSlot
		first string
	}{{session.FontBody, "Open Sans"}, {session.FontUI, "Open Sans"}, {session.FontCode, "JetBrains Mono"}} {
		state.openFontPicker(tc.slot)
		choices := state.settings.fontPicker.choices
		if len(choices) != len(installed)+1 || choices[0].Family != "" || choices[1].Family != tc.first || !session.RecommendedFont(tc.slot, tc.first) {
			t.Errorf("slot %d recommendations = %+v", tc.slot, choices)
		}
		state.closeFontPicker()
	}
	if gfx.FontFamilyName(state.bodyFace()) != "Georgia" || gfx.MonoFamilyName(state.codeFace()) != "Consolas" {
		t.Fatal("recommendations overrode the user's font choices")
	}
	installed = append(installed, "Sarasa Mono SC")
	state.openFontPicker(session.FontCode)
	if !session.RecommendedFont(session.FontCode, "Sarasa Mono SC") || session.RecommendedFont(session.FontCode, "Open Sans") {
		t.Fatal("expected installed Sarasa Mono SC among the recommended code fonts")
	}
}
