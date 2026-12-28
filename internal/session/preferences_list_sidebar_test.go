package session

import (
	"path/filepath"
	"testing"
)

func TestListAndMergedSidebarPreferencesRoundTrip(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	want := DefaultPreferences()
	want.UnorderedListStyle = "triangle"
	want.OrderedListStyle = "chinese-paren"
	want.OutlineInSidebar = true
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.UnorderedListStyle != want.UnorderedListStyle || got.OrderedListStyle != want.OrderedListStyle || !got.OutlineInSidebar {
		t.Fatalf("preferences lost new fields: got=%+v", got)
	}
}
