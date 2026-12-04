package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedContextKeyboardReachesSupportedLinkCut(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	const source = "Alpha [beta](https://example.com) tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	if err := driver.Key(gfx.KeyHome, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != renderedContextItems.At(renderedContextCopy) {
		t.Fatal("Home did not focus enabled Copy")
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != renderedContextItems.At(renderedContextCopyMarkdown) || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) || state.session.Current().Text() != source {
		t.Fatalf("Down missed enabled Copy Markdown or changed selection: focus=%v selection=%+v source=%q", got, state.rich.input.Selection(), state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != renderedContextItems.At(renderedContextCopyRichHTML) || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) || state.session.Current().Text() != source {
		t.Fatalf("Down missed enabled Copy Rich HTML or changed selection: focus=%v selection=%+v source=%q", got, state.rich.input.Selection(), state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != renderedContextItems.At(renderedContextCut) || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) || state.session.Current().Text() != source {
		t.Fatalf("Down skipped supported Cut or changed selection: focus=%v selection=%+v source=%q", got, state.rich.input.Selection(), state.session.Current().Text())
	}
}

func TestRenderedContextSaveShortcutWhileSelectedMenuOpen(t *testing.T) {
	keyboardAuditEnvironment(t)
	path := filepath.Join(t.TempDir(), "notes.md")
	const source = "Alpha beta\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != source || state.renderedContext.open || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) || state.mode != renderedMode {
		t.Fatalf("menu-open Save lost document or selection: data=%q err=%v menu=%v selection=%+v mode=%v", data, err, state.renderedContext.open, state.rich.input.Selection(), state.mode)
	}
}

func TestRenderedTableSubmenuDeactivationKeepsSelectionAndCaptureOff(t *testing.T) {
	state, driver := keyboardAuditFixture(t)
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	openSpecialEditorContext(t, state, driver, specialEditorSelectedPoint(t, state, driver))
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.submenu.IsAnyOpen() {
		t.Fatal("fixture needs open submenu")
	}
	if err := driver.DeactivateWindow(); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open || newConfig(state).CaptureMenuKeys() || state.table.input.Selection() != (text.Range{Start: 0, End: 4}) || state.session.Current().Text() != tableContextSource || state.mode != renderedMode {
		t.Fatalf("deactivation kept submenu or lost selection: menu=%v selection=%+v source=%q", state.renderedContext.open, state.table.input.Selection(), state.session.Current().Text())
	}
}
