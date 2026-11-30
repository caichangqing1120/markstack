package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedStandaloneLinkOutsideClickTypesAfterLink(t *testing.T) {
	const source = "[beta](https://example.com)\n\nTail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)

	end, ok := state.preview.blocks[0].view.CaretAt(len("beta"))
	if !ok {
		t.Fatal("link end has no painted caret geometry")
	}
	x, y := end.X+12, end.Y+end.Height/2
	var row gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedRows.At(0) {
			row = hit.Bounds
			break
		}
	}
	if row.Width == 0 || x >= row.X+row.Width-2 || x <= end.X || y < row.Y || y >= row.Y+row.Height {
		t.Fatalf("link outside click (%v,%v) does not fit row %+v or link end %+v", x, y, row, end)
	}
	if err := driver.Click(x, y); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || state.rich.index != 0 || driver.Snapshot().Focused != richInputID {
		t.Fatalf("outside click did not activate link paragraph: active=%v index=%d focus=%v", state.rich.active, state.rich.index, driver.Snapshot().Focused)
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if want, got := "[beta](https://example.com)!\n\nTail\n", state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("click at x=%v, 12 px beyond link end x=%v; source=%q mode=%v, want %q in rendered mode", x, end.X, got, state.mode, want)
	}
}

func TestRenderedStandaloneLinkKeyboardEndStillEditsLabel(t *testing.T) {
	const source = "[beta](https://example.com)\n\nTail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || state.rich.input.String() != "beta" || state.rich.input.Caret() != len("beta") {
		t.Fatalf("keyboard End did not reach link label end: active=%v input=%q caret=%d", state.rich.active, state.rich.input.String(), state.rich.input.Caret())
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if want, got := "[beta!](https://example.com)\n\nTail\n", state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("keyboard End source=%q mode=%v, want %q in rendered mode", got, state.mode, want)
	}
}

func TestRenderedStandaloneLinkOutsideClickRetargetsActiveEditor(t *testing.T) {
	const source = "[beta](https://example.com)\n\nTail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyHome, 0); err != nil {
		t.Fatal(err)
	}
	end, ok := state.rich.caretBoundsAt(len("beta"), false)
	if !ok {
		t.Fatal("active link end has no caret geometry")
	}
	if err := driver.Click(end.X+12, end.Y+end.Height/2); err != nil {
		t.Fatal(err)
	}
	if state.rich.input.Caret() != len("beta") {
		t.Fatalf("active editor click placed caret at %d, want label end", state.rich.input.Caret())
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if want, got := "[beta](https://example.com)!\n\nTail\n", state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("active editor outside click source=%q mode=%v, want %q", got, state.mode, want)
	}
}

func TestRenderedStandaloneLinkInsideLastGlyphStillEditsLabel(t *testing.T) {
	const source = "[beta](https://example.com)\n\nTail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	end, ok := state.rich.caretBoundsAt(len("beta"), false)
	if !ok {
		t.Fatal("active link end has no caret geometry")
	}
	x, y := end.X-0.5, end.Y+end.Height/2
	if offset, hit := state.rich.offsetAt(gfx.Point{X: x, Y: y}); !hit || offset != len("beta") {
		t.Fatalf("last glyph inside click at x=%v mapped to byte %d, hit=%v", x, offset, hit)
	}
	if err := driver.Click(x, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if want, got := "[beta!](https://example.com)\n\nTail\n", state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("inside last glyph source=%q mode=%v, want %q", got, state.mode, want)
	}
}

func TestRenderedStandaloneLinkOutsideCompositionSavesAndUndoes(t *testing.T) {
	const source = "[beta](https://example.com)\r\n\r\nTail **keep**\r\n"
	original := []byte("\xef\xbb\xbf" + source)
	path := filepath.Join(t.TempDir(), "link.md")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	end, ok := state.preview.blocks[0].view.CaretAt(len("beta"))
	if !ok {
		t.Fatal("link end has no painted caret geometry")
	}
	if err := driver.Click(end.X+12, end.Y+end.Height/2); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || state.rich.input.Caret() != len("beta") {
		t.Fatalf("outside click lost caret: active=%v caret=%d", state.rich.active, state.rich.input.Caret())
	}
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("uncommitted composition changed source: %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, original) {
		t.Fatalf("uncommitted composition reached disk: %q, %v", saved, err)
	}
	if err := driver.Type("\u65b0"); err != nil {
		t.Fatal(err)
	}
	want := "[beta](https://example.com)\u65b0\r\n\r\nTail **keep**\r\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("committed text source=%q mode=%v, want %q", got, state.mode, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, append([]byte("\xef\xbb\xbf"), []byte(want)...)) {
		t.Fatalf("committed Save lost BOM or CRLF: %q, %v", saved, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode {
		t.Fatalf("Undo source=%q mode=%v, want %q", got, state.mode, source)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, original) {
		t.Fatalf("Undo/Save did not restore original bytes: %q, %v", saved, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("Redo source=%q mode=%v, want %q", got, state.mode, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, append([]byte("\xef\xbb\xbf"), []byte(want)...)) {
		t.Fatalf("Redo/Save lost BOM or CRLF: %q, %v", saved, err)
	}
	reopened := newModel()
	reopened.openFile(path)
	if got := reopened.session.Current().Text(); got != want {
		t.Fatalf("reopened source=%q, want %q", got, want)
	}
}
