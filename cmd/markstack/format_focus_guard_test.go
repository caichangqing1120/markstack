package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestFormatShortcutFromNonEditorFocusDoesNotChangeDocument(t *testing.T) {
	const original = "Body\n"
	for _, mode := range []struct {
		name string
		id   gfx.ID
	}{
		{"source", editModeID},
		{"rendered", renderedModeID},
	} {
		t.Run(mode.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "note.md")
			if err := os.WriteFile(path, []byte(original), 0644); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			if err := driver.QueueOpenDirectory(root, nil); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, openFolderID)
			clickID(t, driver, fileRows.At(0))
			if state.session.Current().Text() != original {
				t.Fatalf("opened %q", state.session.Current().Text())
			}
			clickID(t, driver, mode.id)
			for _, target := range []gfx.ID{fileRows.At(0), tabRows.At(state.session.Active)} {
				clickID(t, driver, target)
				if driver.Snapshot().Focused != target {
					t.Fatalf("target %v did not receive focus: %v", target, driver.Snapshot().Focused)
				}
				if _, err := driver.ShortcutChord(primaryModifier(), 'b'); err != nil {
					t.Fatal(err)
				}
				if got := state.session.Current().Text(); got != original {
					t.Fatalf("format shortcut from target %v changed source to %q", target, got)
				}
			}
		})
	}
}
