package main

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"

	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
)

func TestRenderedTableContextKeyboardTabStaysInMenu(t *testing.T) {
	state, driver := keyboardAuditFixture(t)
	openTableContext(t, driver)
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	trigger := renderedContextItems.At(renderedContextTable)
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	focused := driver.Snapshot().Focused
	if _, root := focused.In(renderedContextItems); !state.renderedContext.open || !root || focused == trigger || state.table.column != 0 || state.session.Current().Text() != tableContextSource {
		t.Fatalf("Tab left menu or edited table: open=%v focus=%v column=%d source=%q", state.renderedContext.open, focused, state.table.column, state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != trigger {
		t.Fatalf("Shift+Tab did not return to table trigger: focus=%v", got)
	}
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != renderedContextTableItems.At(int(markdownedit.RowBelow)) {
		t.Fatalf("Tab in submenu focused %v, want Row Below", got)
	}
	if err := driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != renderedContextTableItems.At(int(markdownedit.RowAbove)) || !state.renderedContext.open || state.table.column != 0 {
		t.Fatalf("Shift+Tab in submenu lost focus or cell: focus=%v open=%v column=%d", got, state.renderedContext.open, state.table.column)
	}
}

func TestRenderedTableContextKeyboardRunsModifiedArrowShortcut(t *testing.T) {
	state, driver := keyboardAuditFixture(t)
	chord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Key: gfx.KeyDown}
	bindings, err := state.preferences.Shortcuts.Bind(keybindings.TableRowBelow, chord)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bindings
	openTableContext(t, driver)
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if label := tableActionShortcut(&state.preferences.Shortcuts, markdownedit.RowBelow); label == "" {
		t.Fatal("table submenu did not advertise the modified Down shortcut")
	}
	if err := driver.Key(gfx.KeyDown, chord.Modifiers); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "| A | B |\n| --- | --- |\n| beta | value |\n|   |   |\n" || state.mode != renderedMode {
		t.Fatalf("displayed modified Down shortcut navigated menu instead of inserting a row: source=%q mode=%v focus=%v", got, state.mode, driver.Snapshot().Focused)
	}
}

func TestRenderedTableContextDeactivationClosesTransientMenu(t *testing.T) {
	state, driver := keyboardAuditFixture(t)
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	openSpecialEditorContext(t, state, driver, specialEditorSelectedPoint(t, state, driver))
	if err := driver.DeactivateWindow(); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open || state.table.input.Selection() != (text.Range{Start: 0, End: 4}) || state.session.Current().Text() != tableContextSource {
		t.Fatalf("deactivation left menu or lost selection: open=%v selection=%+v source=%q", state.renderedContext.open, state.table.input.Selection(), state.session.Current().Text())
	}
	if err := driver.ActivateWindow(); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != tableInputID || state.table.input.Selection() != (text.Range{Start: 0, End: 4}) || state.mode != renderedMode {
		t.Fatalf("returning to the window lost table focus, selection or rendered mode: focus=%v selection=%+v mode=%v", got, state.table.input.Selection(), state.mode)
	}
}

func TestRenderedContextMenuCapturesPrintableKeyBeforeEditor(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	if err := driver.KeyDown(gfx.KeyUnknown, "x"); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyUnknown, "x"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("menu key leaked to selected document text: source=%q mode=%v selection=%+v", got, state.mode, state.rich.input.Selection())
	}
}

func TestRenderedContextMenuCaptureFollowsOpenState(t *testing.T) {
	state, driver := keyboardAuditFixture(t)
	capture := newConfig(state).CaptureMenuKeys
	if capture == nil || capture() {
		t.Fatalf("menu keyboard capture must start disabled: callback=%v", capture != nil)
	}
	openTableContext(t, driver)
	if !capture() {
		t.Fatal("rendered table context did not capture its keyboard")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if capture() {
		t.Fatal("keyboard capture remained enabled after closing context menu")
	}
}

func keyboardAuditFixture(t *testing.T) (*model, *app.Driver) {
	t.Helper()
	keyboardAuditEnvironment(t)
	return tableContextFixture(t)
}

func keyboardAuditEnvironment(t *testing.T) {
	t.Helper()
	directory := t.TempDir()
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(directory, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(directory, "session.json"))
}
