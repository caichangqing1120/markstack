package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEditorUpgradePreferencesKeepLegacyDefaultsAndRoundTrip(t *testing.T) {
	store := PreferencesStore{Path: filepath.Join(t.TempDir(), "private", "settings.json")}
	if err := os.MkdirAll(filepath.Dir(store.Path), 0700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(DefaultPreferences())
	var old map[string]any
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"tableAutoWidth", "codeTabSize", "newFileNewline", "disableSelectionWrap", "pruneEmptyFolders", "closeBehavior"} {
		delete(old, key)
	}
	raw, _ = json.Marshal(old)
	if err := os.WriteFile(store.Path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	prefs, err := store.Load()
	if err != nil || !prefs.TableAutoWidth || prefs.CodeTabSize != 4 || prefs.NewlineForNewFiles() != "\n" || prefs.DisableSelectionWrap || prefs.PruneEmptyFolders || prefs.CloseBehavior != "" {
		t.Fatalf("legacy defaults changed: %+v, %v", prefs, err)
	}
	prefs.TableAutoWidth, prefs.CodeTabSize, prefs.DisableSelectionWrap, prefs.PruneEmptyFolders, prefs.CloseBehavior = false, 2, true, true, "minimize"
	prefs.NewFileNewline = "\r\n"
	if err := store.Save(prefs); err != nil {
		t.Fatal(err)
	}
	if restored, err := store.Load(); err != nil || restored != prefs {
		t.Fatalf("editor preferences round trip=%+v %v", restored, err)
	}
	for _, invalid := range []int{1, 3, 8} {
		broken := prefs
		broken.CodeTabSize = invalid
		if err := store.Save(broken); !errors.Is(err, ErrCorruptPreferences) {
			t.Fatalf("unsupported tab size %d accepted: %v", invalid, err)
		}
	}
	for _, invalid := range []string{"\r", "CRLF", "\n\n"} {
		broken := prefs
		broken.NewFileNewline = invalid
		if err := store.Save(broken); !errors.Is(err, ErrCorruptPreferences) {
			t.Fatalf("unsupported new-file newline %q accepted: %v", invalid, err)
		}
	}
}
