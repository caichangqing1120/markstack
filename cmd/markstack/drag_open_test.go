package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/imagehost"
	"markstack/internal/workspace"
)

func dropAt(driver interface {
	Drop(gfx.FileDropEvent) (bool, error)
}, x, y float32, paths ...string) (bool, error) {
	return driver.Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: paths})
}

func TestDropOpensMarkdownBatchWithoutPartialTabs(t *testing.T) {
	root := t.TempDir()
	first, second, invalid := filepath.Join(root, "a.md"), filepath.Join(root, "b.md"), filepath.Join(root, "bad.md")
	for path, value := range map[string][]byte{first: []byte("# A"), second: []byte("# B"), invalid: {0, 1, 2}} {
		if err := os.WriteFile(path, value, 0644); err != nil {
			t.Fatal(err)
		}
	}
	state, driver := testDriver(t)
	draft := state.session.Current()
	draft.Replace("local draft")
	if accepted, err := driver.Drop(gfx.FileDropEvent{Phase: gfx.FileDropOver, X: 500, Y: 200}); err != nil || !accepted {
		t.Fatalf("hover = %v, %v", accepted, err)
	}
	if accepted, err := dropAt(driver, 500, 200, first, second); err != nil || !accepted {
		t.Fatalf("drop = %v, %v", accepted, err)
	}
	if len(state.session.Tabs) != 3 || state.session.Current().Path != second || draft.Text() != "local draft" || !draft.Dirty() {
		t.Fatalf("tabs=%d active=%q draft=%q", len(state.session.Tabs), state.session.Current().Path, draft.Text())
	}
	if accepted, err := dropAt(driver, 500, 200, first, invalid); err != nil || accepted {
		t.Fatalf("invalid drop = %v, %v", accepted, err)
	}
	if len(state.session.Tabs) != 3 || state.session.Current().Path != second || draft.Text() != "local draft" {
		t.Fatal("failed drop changed the active document or dirty draft")
	}
}

func TestDropWorkspaceHonorsUnsavedCancellation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "inside.md"), []byte("# Inside"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	draft := state.session.Current()
	draft.Replace("not saved")
	state.message = "previous drop failed"
	if accepted, err := dropAt(driver, 500, 200, root); err != nil || !accepted || state.session.Pending() == nil {
		t.Fatalf("folder drop = %v, %v, pending=%v", accepted, err, state.session.Pending())
	}
	if state.message != "" {
		t.Fatalf("accepted folder drop retained stale error: %q", state.message)
	}
	clickID(t, driver, cancelConfirmID)
	if state.session.Root != "" || state.session.Current() != draft || !draft.Dirty() || draft.Text() != "not saved" {
		t.Fatal("canceling folder drop lost the draft")
	}
	if accepted, err := dropAt(driver, 500, 200, root); err != nil || !accepted {
		t.Fatalf("second folder drop = %v, %v", accepted, err)
	}
	clickID(t, driver, discardConfirmID)
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if state.session.Root != canonical || len(state.session.Nodes) != 1 || state.session.Nodes[0].Name != "inside.md" {
		t.Fatalf("confirmed workspace = %q, nodes=%+v", state.session.Root, state.session.Nodes)
	}
}

func TestDropRejectsSymlinksMixedPathsAndModal(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "note.md")
	link := filepath.Join(root, "alias.md")
	linkDir := filepath.Join(root, "alias-dir")
	if err := os.WriteFile(file, []byte("# Note"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, linkDir); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	for _, paths := range [][]string{{link}, {linkDir}, {file, root}, {file, link}, nil} {
		if accepted, err := dropAt(driver, 500, 200, paths...); err != nil || accepted {
			t.Fatalf("unsafe drop %q = %v, %v", paths, accepted, err)
		}
	}
	if accepted, err := dropAt(driver, 500, 15, file); err != nil || accepted {
		t.Fatalf("titlebar drop = %v, %v", accepted, err)
	}
	state.session.Current().Replace("dirty")
	clickID(t, driver, tabClose.At(0))
	if accepted, err := dropAt(driver, 500, 200, file); err != nil || accepted {
		t.Fatalf("modal drop = %v, %v", accepted, err)
	}
	if len(state.session.Tabs) != 1 || state.session.Current().Text() != "dirty" {
		t.Fatal("refused drop changed the draft")
	}
}

func TestDropOpensRichHTMLWithoutChangingOriginalBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rich.mh")
	original := []byte(`<p>富文本</p>`)
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if accepted, err := dropAt(driver, 500, 200, path); err != nil || !accepted {
		t.Fatalf("rich drop=%v, %v", accepted, err)
	}
	if state.session.Current().Kind != workspace.RichHTMLKind || state.mode != renderedMode || state.session.Current().Text() != string(original) || state.session.Current().Dirty() {
		t.Fatalf("rich drop did not open native document: mode=%v current=%+v", state.mode, state.session.Current())
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(original) {
		t.Fatalf("rich drop changed disk: %q, %v", data, err)
	}
}

func makeTestDropImageFile(t *testing.T, dir, name string, useJPEG bool, fill color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	path := filepath.Join(dir, name)
	var buf bytes.Buffer
	if useJPEG {
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDropImagesIntoSavedMarkdownWritesAssetsAndPreservesEncoding(t *testing.T) {
	dir := t.TempDir()
	docDir := filepath.Join(dir, "doc")
	imgDir := filepath.Join(dir, "srcimg")
	if err := os.MkdirAll(docDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(imgDir, 0755); err != nil {
		t.Fatal(err)
	}
	mdPath := filepath.Join(docDir, "note.md")
	originalBody := "# Title\r\n\r\nBody line\r\n"
	originalBytes := append([]byte{0xef, 0xbb, 0xbf}, []byte(originalBody)...)
	if err := os.WriteFile(mdPath, originalBytes, 0640); err != nil {
		t.Fatal(err)
	}
	pngFile := makeTestDropImageFile(t, imgDir, "diagram-one.png", false, color.RGBA{R: 20, G: 120, B: 220, A: 255})
	jpgFile := makeTestDropImageFile(t, imgDir, "photo[two].jpg", true, color.RGBA{R: 210, G: 80, B: 40, A: 255})

	// 1. Rendered mode multi-image drop (PNG + JPEG -> normalized PNGs in assets/)
	state, driver := testDriver(t)
	if !state.openFile(mdPath) {
		t.Fatal(state.message)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	if accepted, err := dropAt(driver, 500, 300, pngFile, jpgFile); err != nil || !accepted {
		t.Fatalf("multi-image drop in renderedMode failed: accepted=%v err=%v msg=%q", accepted, err, state.message)
	}
	textAfter := state.session.Current().Text()
	if !strings.Contains(textAfter, "![diagram-one](assets/") || !strings.Contains(textAfter, "![phototwo](assets/") || !strings.Contains(textAfter, "\r\n") {
		t.Fatalf("dropped image markdown missing expected syntax/CRLF: %q", textAfter)
	}
	assets, err := os.ReadDir(filepath.Join(docDir, "assets"))
	if err != nil || len(assets) != 2 {
		t.Fatalf("assets dir = %v, err=%v", assets, err)
	}
	// Single-step Undo reverts both dropped images cleanly.
	if !state.session.Current().Editor.Undo() || state.session.Current().Text() != originalBody {
		t.Fatalf("undo after multi-image drop = %q, want %q", state.session.Current().Text(), originalBody)
	}
	if !state.session.Current().Editor.Redo() || state.session.Current().Text() != textAfter {
		t.Fatalf("redo after multi-image drop = %q", state.session.Current().Text())
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(mdPath); err != nil || !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, []byte(textAfter)...)) {
		t.Fatalf("saved dropped image markdown altered BOM/CRLF: %q, err=%v", saved, err)
	}

	// 2. Source mode drop at selection.
	clickID(t, driver, editModeID)
	state.session.Current().Editor.Undo()
	beforeEdit := state.session.Current().Text()
	if accepted, err := dropAt(driver, 500, 300, pngFile); err != nil || !accepted {
		t.Fatalf("source mode image drop failed: accepted=%v err=%v msg=%q", accepted, err, state.message)
	}
	if state.session.Current().Text() == beforeEdit || !strings.Contains(state.session.Current().Text(), "![diagram-one](assets/") {
		t.Fatalf("source mode drop did not insert image: %q", state.session.Current().Text())
	}
}

func TestDropImageUploadToImageHostAndRejections(t *testing.T) {
	dir := t.TempDir()
	imgFile := makeTestDropImageFile(t, dir, "shot.png", false, color.RGBA{R: 10, G: 200, B: 90, A: 255})
	mdPath := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(mdPath, []byte("# Hello\n\nBody\n"), 0644); err != nil {
		t.Fatal(err)
	}
	corruptImg := filepath.Join(dir, "corrupt.png")
	if err := os.WriteFile(corruptImg, []byte("not a png"), 0644); err != nil {
		t.Fatal(err)
	}
	symlinkImg := filepath.Join(dir, "sym.png")
	if err := os.Symlink(imgFile, symlinkImg); err != nil {
		t.Fatal(err)
	}

	// Unsaved draft rejects image drop without mutating document.
	state, driver := testDriver(t)
	if accepted, err := dropAt(driver, 500, 200, imgFile); err != nil || accepted || !strings.Contains(state.message, "保存") {
		t.Fatalf("unsaved draft accepted image drop or wrong message: accepted=%v err=%v msg=%q", accepted, err, state.message)
	}

	// Open saved md + test readMode / mixed / symlink / corrupt rejections.
	if !state.openFile(mdPath) {
		t.Fatal(state.message)
	}
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, readModeID)
	if accepted, err := dropAt(driver, 500, 200, imgFile); err != nil || accepted {
		t.Fatalf("readMode accepted image drop: accepted=%v", accepted)
	}
	clickID(t, driver, renderedModeID)
	for _, bad := range [][]string{{mdPath, imgFile}, {symlinkImg}, {corruptImg}} {
		if accepted, err := dropAt(driver, 500, 200, bad...); err != nil || accepted {
			t.Fatalf("unsafe image drop %v accepted=%v err=%v", bad, accepted, err)
		}
	}

	// HTTP ImageHost mode uploads dropped image and inserts remote URL.
	state.imageHost.cfg = imagehost.Config{Mode: imagehost.ModeHTTP}
	state.imageHost.upload = func(ctx context.Context, cfg imagehost.Config, filename string, data []byte, contentType string) (string, error) {
		if filename != "shot.png" || contentType != "image/png" || len(data) == 0 {
			t.Fatalf("unexpected upload params: %q %q len=%d", filename, contentType, len(data))
		}
		return "https://cdn.example/shot.png", nil
	}
	// Multiple images now upload as one captured, atomic batch.
	before := state.session.Current().Text()
	if accepted, err := dropAt(driver, 500, 200, imgFile, imgFile); err != nil || !accepted {
		t.Fatalf("multi-image drop in ImageHost mode failed: accepted=%v", accepted)
	}
	waitImageHost(t, driver, func() bool { return state.imageHost.batch == nil })
	if strings.Count(state.session.Current().Text(), "https://cdn.example/shot.png") != 2 {
		t.Fatalf("batch lost images: %q", state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != before {
		t.Fatalf("drop batch not one Undo: %v", err)
	}
	if accepted, err := dropAt(driver, 500, 200, imgFile); err != nil || !accepted {
		t.Fatalf("single image drop in ImageHost mode failed: accepted=%v err=%v msg=%q", accepted, err, state.message)
	}
	deadline := time.Now().Add(2 * time.Second)
	for state.imageHost.batch != nil && time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if state.imageHost.batch != nil || !strings.Contains(state.session.Current().Text(), "![shot](https://cdn.example/shot.png)") {
		t.Fatalf("dropped imagehost URL missing: %q", state.session.Current().Text())
	}
}
