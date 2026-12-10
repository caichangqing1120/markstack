package session

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPreferencesIndependentFontSlotsRoundTripAndValidation(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	prefs := DefaultPreferences()
	if prefs.UIFontFamily != "" || prefs.BodyFontFamily != "" || prefs.CodeFontFamily != "" || prefs.CodeSize != 0 {
		t.Fatal("new font slots must preserve the existing defaults")
	}
	prefs.UIFontFamily, prefs.BodyFontFamily, prefs.CodeFontFamily = "Inter", "思源宋体", "JetBrains Mono"
	prefs.CodeSize = 18
	prefs.BodyFont = "serif"
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded != prefs {
		t.Fatalf("font slots did not round-trip: %+v %v", loaded, err)
	}
	for _, family := range []string{" padded", "line\nbreak", "null\x00byte", strings.Repeat("a", 97), "\xff"} {
		for slot := range 3 {
			invalid := prefs
			switch slot {
			case 0:
				invalid.UIFontFamily = family
			case 1:
				invalid.BodyFontFamily = family
			case 2:
				invalid.CodeFontFamily = family
			}
			if invalid.Valid() {
				t.Fatalf("slot %d accepted invalid font family %q", slot, family)
			}
		}
	}
	for _, size := range []int{-1, MinFontSize - 1, MaxFontSize + 1} {
		invalid := prefs
		invalid.CodeSize = size
		if invalid.Valid() {
			t.Fatalf("accepted invalid code size %d", size)
		}
	}
}
