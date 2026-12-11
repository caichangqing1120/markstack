package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestLockModeCanReturnToCanvasAndSource(t *testing.T) {
	for _, target := range []viewMode{renderedMode, editMode} {
		t.Run(map[viewMode]string{renderedMode: "canvas", editMode: "source"}[target], func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "# Title\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\nBody\n"
			state.session.Current().Replace(source)
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, readModeID)
			if state.mode != readMode {
				t.Fatal("lock did not activate")
			}
			id := renderedModeID
			if target == editMode {
				id = editModeID
			}
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == id {
					x, y := hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2
					if press := driver.PressAt(x, y); press != app.PressControl {
						t.Fatalf("mode button is classified as a window drag: %v", press)
					}
				}
			}
			clickID(t, driver, id)
			if state.mode != target || state.session.Current().Text() != source {
				t.Fatalf("lock exit mode=%v want=%v source=%q", state.mode, target, state.session.Current().Text())
			}
		})
	}
}

func TestExternalReadOnlyUnlockReturnsToCanvas(t *testing.T) {
	for _, extension := range []string{".md", ".mh"} {
		t.Run(extension, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "external"+extension)
			if err := os.WriteFile(path, []byte("body\n"), 0600); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			state.preferences.OpenExternalInReadMode = true
			if ok, err := state.openDocumentsFrom([]string{path}, openFromExternal); err != nil || !ok || state.mode != readMode {
				t.Fatalf("external open mode=%v err=%v", state.mode, err)
			}
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, readModeID)
			if state.mode != renderedMode {
				t.Fatalf("external read-only unlock exposed source instead of canvas: %v", state.mode)
			}
		})
	}
}

func TestReadModeShortcutUnlocks(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Body\n")
	clickID(t, driver, renderedModeID)
	for _, want := range []viewMode{readMode, renderedMode} {
		if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierAlt, '3'); err != nil {
			t.Fatal(err)
		}
		if state.mode != want {
			t.Fatalf("read shortcut mode=%v want=%v", state.mode, want)
		}
	}
}

func TestLockButtonUnlocksToPreviousEditingMode(t *testing.T) {
	for _, previous := range []viewMode{renderedMode, editMode, splitMode} {
		t.Run(map[viewMode]string{renderedMode: "canvas", editMode: "source", splitMode: "split"}[previous], func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("# Title\n\nUnchanged body\n")
			state.cmdReg().setViewMode(previous)
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			current := state.session.Current()
			before, dirty, selection := current.Text(), current.Dirty(), current.Editor.Selection()
			clickID(t, driver, readModeID)
			if state.mode != readMode {
				t.Fatal("lock did not activate")
			}
			clickID(t, driver, readModeID)
			if state.mode != previous {
				t.Fatalf("clicking Lock again stayed in mode %v, want %v", state.mode, previous)
			}
			if current.Text() != before || current.Dirty() != dirty || current.Editor.Selection() != selection {
				t.Fatal("locking/unlocking changed the document or its selection")
			}
		})
	}
}
