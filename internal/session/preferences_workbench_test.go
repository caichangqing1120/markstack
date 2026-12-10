package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkbenchPreferenceSchemaRoundTrip(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := store.Save(DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(DefaultPreferences())
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	fields := map[string]any{
		"startupBehavior": "blank", "autoSaveOnBlur": true, "externalChangePolicy": "auto_reload",
		"singleDocumentMode": true, "sidebarWidth": float64(296), "outlineAutoOpen": true,
		"openExternalInReadMode": true, "disableQuietChrome": true, "hideNavigationExtensions": true,
	}
	for key, value := range fields {
		payload[key] = value
	}
	data, _ = json.Marshal(payload)
	if err := os.WriteFile(store.Path, data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("new workbench preferences rejected: %v", err)
	}
	if err := store.Save(loaded); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(store.Path)
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	for key, want := range fields {
		if saved[key] != want {
			t.Errorf("%s=%v, want %v", key, saved[key], want)
		}
	}
}

func TestPreferencesVersionThreeKeepsVisibleFormatBar(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	prefs := DefaultPreferences()
	prefs.Version, prefs.HideFormatBar = 3, false
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.HideFormatBar {
		t.Fatalf("version 3 migration changed the user's format bar: %+v, %v", loaded, err)
	}
}
