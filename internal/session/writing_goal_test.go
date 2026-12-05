package session

import (
	"path/filepath"
	"testing"
)

func TestPreferencesWritingGoalRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	store := PreferencesStore{Path: filepath.Join(dir, "settings.json")}
	prefs := DefaultPreferences()
	prefs.WritingGoalWords = 2000
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.WritingGoalWords != 2000 {
		t.Fatalf("loaded WritingGoalWords = %d, want 2000", loaded.WritingGoalWords)
	}
	prefs.WritingGoalWords = -10
	if prefs.Valid() {
		t.Fatal("negative WritingGoalWords must be rejected")
	}
}
