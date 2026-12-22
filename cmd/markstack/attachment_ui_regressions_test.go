package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
)

func TestCrossCellUnmarkWithoutCompositionKeepsDocument(t *testing.T) {
	state, driver := testDriver(t)
	const source = "| A | B |\n| --- | --- |\n| Alpha | Beta |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	block := markdownedit.Parse([]byte(source))[0]
	if !selectTableTextRange(state, 0, block, markdownedit.TablePoint{Row: 1}, markdownedit.TablePoint{Row: 1, Column: 1, Offset: 4}) {
		t.Fatal("cross-cell selection unavailable")
	}
	before := state.selection.visible
	for i := 0; i < 2; i++ {
		if _, err := state.onTableSelectionTextEvent(app.TextEvent{Kind: app.TextUnmark}); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Text() != source || !state.selection.active || state.selection.visible != before {
			t.Fatalf("unmark rewrote the selected cells: %q", state.session.Current().Text())
		}
	}
}

func TestTableSelectionReleaseAlwaysEndsDrag(t *testing.T) {
	for _, nextCell := range []bool{false, true} {
		state, driver := testDriver(t)
		const source = "| A | B |\n| --- | --- |\n| Alpha | Beta |\n"
		state.session.Current().Replace(source)
		clickID(t, driver, renderedModeID)
		block := markdownedit.Parse([]byte(source))[0]
		selectTableTextRange(state, 0, block, markdownedit.TablePoint{Row: 1}, markdownedit.TablePoint{Row: 1, Column: 1, Offset: 4})
		cell := 2
		if nextCell {
			cell = 3
		}
		point, ok := state.preview.blocks[0].table.cells[cell].view.CaretAt(0)
		if !ok {
			t.Fatal("cell geometry unavailable")
		}
		drag := &tableSelectionDrag{documentID: state.session.Current().ID, source: source, index: 0, anchor: markdownedit.TablePoint{Row: 1}, x: point.X, y: point.Y + 2}
		state.selection.tableDrag, state.table.selectionDrag = drag, drag
		state.onPointer(gfx.PointerEvent{Kind: gfx.PointerUp, Button: gfx.PointerButtonPrimary, Target: renderedSelectionID, X: point.X, Y: point.Y + 2})
		if state.selection.tableDrag != nil || state.table.selectionDrag != nil {
			t.Fatalf("release retained a drag: nextCell=%v", nextCell)
		}
	}
}

func TestTableSelectionReleaseClearsDragBehindOverlays(t *testing.T) {
	for _, palette := range []bool{false, true} {
		state, _ := testDriver(t)
		state.mode = renderedMode
		drag := &tableSelectionDrag{documentID: state.session.Current().ID}
		state.selection.tableDrag, state.table.selectionDrag = drag, drag
		if palette {
			state.palette.query = text.NewEditor("")
		} else {
			state.find.open = true
		}
		state.onPointer(gfx.PointerEvent{Kind: gfx.PointerUp, Button: gfx.PointerButtonPrimary})
		if state.selection.tableDrag != nil || state.table.selectionDrag != nil {
			t.Fatalf("overlay swallowed drag cleanup: palette=%v", palette)
		}
	}
}

func TestPaneKeyReleaseDoesNotResizeOrSave(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, _ := testDriver(t)
	state.panes.SidebarWidth, state.chrome.viewport.Width = 280, 1200
	before := state.preferences.SidebarWidth
	state.onPaneKey(gfx.KeyEvent{Target: sidebarResizeID, Key: gfx.KeyLeft, Release: true})
	if state.panes.SidebarWidth != 280 || state.preferences.SidebarWidth != before {
		t.Fatal("key release resized the pane and persisted preferences")
	}
}

func TestSlashKeyReleaseDoesNotMoveSelectionOrChangeDimensions(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, richInputID)
	state.startSlashMenu(true)
	before := state.slash
	state.onSlashKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyDown, Release: true})
	if state.slash.selected != before.selected || state.slash.rows != before.rows || state.slash.columns != before.columns {
		t.Fatal("key release changed slash menu selection or table dimensions")
	}
}

func TestPlainSourcePasteKeepsFindAndEnforcesTotalSize(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Before\n")
	clickID(t, driver, editModeID)
	state.find.open = true
	state.find.input.Editor = text.NewEditor("Before")
	state.session.Current().Editor.MoveTo(0, false)
	pastePlainText(state, "x")
	if !state.find.open || state.find.input.Editor.String() != "Before" || state.session.Current().Text() != "xBefore\n" {
		t.Fatal("source paste closed find or lost its query")
	}
	before := state.session.Current().Text()
	pastePlainText(state, strings.Repeat("x", workspace.MaxDocumentSize-1))
	if state.session.Current().Text() != before {
		t.Fatal("plain paste exceeded the total document size limit")
	}
}

func TestColorPopupKeyboardActivatesFocusedResetAndClear(t *testing.T) {
	for _, key := range []gfx.Key{gfx.KeyEnter, gfx.KeySpace} {
		keyboardAuditEnvironment(t)
		state, driver := testDriver(t)
		state.session.Current().Replace("Alpha beta\n")
		clickID(t, driver, editModeID)
		state.session.Current().Editor.SetSelection(text.Range{End: 5})
		openForegroundColor(state)
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		target := selectionColorResetID
		if key == gfx.KeySpace {
			target = selectionColorClearID
		}
		for i := 0; i < 10 && driver.Snapshot().Focused != target; i++ {
			if err := driver.Key(gfx.KeyTab, 0); err != nil {
				t.Fatal(err)
			}
		}
		if driver.Snapshot().Focused != target {
			t.Fatal("color action cannot receive keyboard focus")
		}
		if err := driver.Key(key, 0); err != nil {
			t.Fatal(err)
		}
		if state.chrome.selectionColor.open || state.session.Current().Text() != "Alpha beta\n" {
			t.Fatal("keyboard applied the hex field instead of the focused color action")
		}
	}
}

func TestColorCommandErrorUsesInterfaceLanguage(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.Language = "en"
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, editModeID)
	state.session.Current().Editor.SetSelection(text.Range{End: 5})
	openForegroundColor(state)
	applySelectionColor(state, "invalid", false)
	if state.message != "Invalid color value; source unchanged" || state.session.Current().Text() != "Alpha beta\n" {
		t.Fatalf("command error was not localized: %q", state.message)
	}
}

func TestColorPopupYieldsToConfirmationAndClosesWhenItCannotFit(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, editModeID)
	state.session.Current().Editor.SetSelection(text.Range{End: 5})
	openForegroundColor(state)
	state.session.RequestQuit()
	result, stop := (overlayDispatcher{state}).dispatchKey(gfx.KeyEvent{Key: gfx.KeyEscape, Target: cancelConfirmID})
	if !stop || result.Handled || !state.chrome.selectionColor.open {
		t.Fatal("color popup intercepted the confirmation's Escape")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Pending() != nil {
		t.Fatal("confirmation did not receive Escape")
	}
	openForegroundColor(state)
	if !state.chrome.selectionColor.open {
		t.Fatal("popup could not reopen")
	}
	state.sourceRect.Width = 100
	var canvas gfx.Canvas
	_, palette := state.look()
	paintSelectionColor(state, &canvas, palette)
	if state.chrome.selectionColor.open {
		t.Fatal("undrawable popup retained keyboard interception")
	}
}

func TestFontPickerCloseEnterCancelsPreview(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	previous := enumerateFontFamilies
	enumerateFontFamilies = func() []string { return []string{"Inter", "Georgia"} }
	t.Cleanup(func() { enumerateFontFamilies = previous })
	openBodyPickerFromSettings(t, state, driver)
	state.previewFontChoice(1)
	before := state.preferences.BodyFontFamily
	for i := 0; i < 15 && driver.Snapshot().Focused != fontPickerCloseID; i++ {
		if err := driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
	}
	if driver.Snapshot().Focused != fontPickerCloseID {
		t.Fatal("font picker close button cannot receive keyboard focus")
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.settings.fontPicker.open || state.preferences.BodyFontFamily != before {
		t.Fatal("Enter on close saved the preview font")
	}
}
