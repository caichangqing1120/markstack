package session

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestMediaAndAISendPreferencesKeepLegacyDefaultsAndRoundTrip(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "preferences.json")}
	prefs, err := store.Load()
	if err != nil || prefs.AllowRemoteImages || prefs.ExportCachedRemoteImages || prefs.AISendKey != "" {
		t.Fatalf("new network/export/send defaults=%+v err=%v", prefs, err)
	}
	for _, key := range []string{"", "enter", "primary-enter"} {
		prefs.AISendKey = key
		prefs.AllowRemoteImages, prefs.ExportCachedRemoteImages = false, true
		if err := store.Save(prefs); err != nil {
			t.Fatal(err)
		}
		if restored, err := store.Load(); err != nil || restored != prefs {
			t.Fatalf("round trip=%+v err=%v", restored, err)
		}
	}
	prefs.AISendKey = "alt-enter"
	if err := store.Save(prefs); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("unsupported send binding accepted: %v", err)
	}
}

func TestExportThemePreferencesKeepPublicationDefaultAndRoundTrip(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "preferences.json")}
	prefs := DefaultPreferences()
	if prefs.ExportTheme != "" || prefs.HTMLExportFollowFonts {
		t.Fatal("legacy output or font policy changed")
	}
	for _, theme := range []string{"", "publication", "reading"} {
		prefs.ExportTheme, prefs.HTMLExportFollowFonts = theme, true
		if err := store.Save(prefs); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Load(); err != nil || got != prefs {
			t.Fatalf("output preferences round trip=%+v err=%v", got, err)
		}
	}
	prefs.ExportTheme = "auto-dark"
	if err := store.Save(prefs); !errors.Is(err, ErrCorruptPreferences) {
		t.Fatalf("unsupported output mode accepted: %v", err)
	}
}
