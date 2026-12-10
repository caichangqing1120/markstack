package main

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/session"
)

func TestEditorBehaviorControlsPersistWithoutChangingTheDraft(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	store := session.PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := state.enablePreferences(store); err != nil {
		t.Fatal(err)
	}
	doc := state.session.Current()
	doc.Replace("# Current draft\r\n")
	before := doc.Text()
	state.openSettingsSection(settingsGeneral)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"prune-empty-folders", "table-auto-width", "code-tab-2", "selection-wrap", "new-file-crlf"} {
		id := controlTree.ID(page, name)
		found := false
		for range 24 {
			if _, ok := findHitBounds(driver, id); ok {
				found = true
				break
			}
			scrollSettings(t, driver, 90)
		}
		if !found {
			t.Fatalf("setting %s is unreachable in the minimum window", name)
		}
		clickID(t, driver, id)
	}
	saved, err := store.Load()
	if err != nil || !saved.PruneEmptyFolders || saved.TableAutoWidth || saved.CodeTabSize != 2 || !saved.DisableSelectionWrap || saved.NewFileNewline != "\r\n" {
		t.Fatalf("settings did not persist: prune=%v auto=%v tab=%d wrap=%v err=%v", saved.PruneEmptyFolders, saved.TableAutoWidth, saved.CodeTabSize, saved.DisableSelectionWrap, err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || doc.Text() != before || !doc.Dirty() || !doc.Editor.CanUndo() {
		t.Fatal("editor behavior settings changed the source or its history")
	}
}
