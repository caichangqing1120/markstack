package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownmedia"
)

func TestImageToolbarEditsOneReferenceAndKeepsDiskAsset(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "image.md")
	source := "\ufeff![Photo](photo.png \"keep\")\r\n\r\nTail\n"
	asset := filepath.Join(root, "photo.png")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(asset, imagePNG(t, 320, 180), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	initial := state.session.Current().Text()
	hoverImage := func() {
		t.Helper()
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == previewImages.At(0) {
				if err := driver.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatal("image is not visible")
	}
	hoverImage()
	clickID(t, driver, imageToolbarButtons.At(3))
	current := state.session.Current()
	if !strings.Contains(current.Text(), `width="280"`) || !current.HasBOM() || !strings.HasSuffix(current.Text(), "\r\n\r\nTail\n") {
		t.Fatalf("width edit changed source outside image: %q", current.Text())
	}
	state.runFormat(cmdUndo)
	encoded, err := current.EncodeCurrent()
	if current.Text() != initial || err != nil || string(encoded) != source {
		t.Fatal("one Undo did not restore the exact Markdown image, BOM and EOL")
	}
	state.runFormat(cmdRedo)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	refs := markdownmedia.ImageReferences([]byte(current.Text()))
	if len(refs) != 1 || refs[0].Title != "keep" {
		t.Fatal("image title was lost")
	}
	hoverImage()
	clickID(t, driver, imageToolbarButtons.At(2))
	if !strings.Contains(current.Text(), `align="right"`) {
		t.Fatal("image alignment was not saved")
	}
	beforeDelete := current.Text()
	clickID(t, driver, imageToolbarButtons.At(8))
	if strings.Contains(current.Text(), "<img") {
		t.Fatal("delete did not remove the image reference")
	}
	if _, err := os.Stat(asset); err != nil {
		t.Fatal("deleting an image reference deleted its shared file")
	}
	state.runFormat(cmdUndo)
	if current.Text() != beforeDelete {
		t.Fatal("image deletion was not one undoable transaction")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	hoverImage()
	clickID(t, driver, imageToolbarButtons.At(7))
	if driver.Clipboard() != "photo.png" {
		t.Fatal("copy image address did not use the original destination")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.media.toolbar.document != nil || driver.Snapshot().Focused != previewImages.At(0) {
		t.Fatal("Escape did not close the toolbar and return focus to its image")
	}
	clickID(t, driver, readModeID)
	hoverImage()
	for _, hit := range driver.Snapshot().Hits {
		if index, ok := hit.ID.In(imageToolbarButtons); ok && (index < 6 || index == 8) {
			t.Fatal("reading mode exposed an image mutation control")
		}
	}
}
