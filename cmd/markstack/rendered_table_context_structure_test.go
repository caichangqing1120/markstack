package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"markstack/internal/keybindings"
	"markstack/internal/markdownedit"
)

const tableContextSource = "| A | B |\n| --- | --- |\n| beta | value |\n"

func TestRenderedTableCellRightClickOffersOneTableSubmenu(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = true
	state.session.Current().Replace(tableContextSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	cell := contextMenuHit(t, driver, tableInputID)
	if err := driver.Press(cell.X+cell.Width/2, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || driver.TextMenu() != nil {
		t.Fatalf("right click offered native text menu instead of the table context menu: open=%v native=%v", state.renderedContext.open, driver.TextMenu())
	}
	count := 0
	for _, hit := range driver.Snapshot().Hits {
		if hit.Scope != renderedContextScope {
			continue
		}
		if hit.Label == state.local("表格操作", "Table operations") {
			count++
			if hit.Disabled || !hit.Expandable {
				t.Fatalf("table submenu trigger is not available: %+v", hit)
			}
		}
	}
	if count != 1 {
		t.Fatalf("root context menu has %d table submenu triggers, want one", count)
	}
	if got := state.session.Current().Text(); got != tableContextSource || state.mode != renderedMode {
		t.Fatalf("opening table context changed source or mode: %q, %v", got, state.mode)
	}
}

func TestRenderedTableFirstRightClickTargetsThatCell(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = true
	state.session.Current().Replace(tableContextSource)
	clickID(t, driver, renderedModeID)
	cell := contextMenuHit(t, driver, renderedTableCells.At(3))
	if err := driver.Press(cell.X+cell.Width/2, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || state.renderedContext.target != tableInputID || !state.table.active ||
		state.table.row != 1 || state.table.column != 1 || state.table.input.String() != "value" || driver.TextMenu() != nil {
		t.Fatalf("first right click did not target the clicked cell: menu=%+v table=%+v native=%v", state.renderedContext, state.table, driver.TextMenu())
	}
	if state.session.Current().Text() != tableContextSource || state.mode != renderedMode {
		t.Fatalf("right click changed source or mode: %q, %v", state.session.Current().Text(), state.mode)
	}
}

func TestRenderedTableContextSubmenuGroupsActionsAndFollowsBinding(t *testing.T) {
	state, driver := tableContextFixture(t)
	custom := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt, Char: 'j'}
	bound, err := state.preferences.Shortcuts.Bind(keybindings.TableRowBelow, custom)
	if err != nil {
		t.Fatal(err)
	}
	state.preferences.Shortcuts = bound
	openTableContext(t, driver)
	trigger := tableContextItem(t, driver, state.local("表格操作", "Table operations"))
	for _, action := range []markdownedit.TableAction{markdownedit.RowAbove, markdownedit.ColumnLeft, markdownedit.AlignLeft, markdownedit.TableDelete} {
		for _, hit := range driver.Snapshot().Hits {
			if hit.Scope == renderedContextScope && hit.Label == tableActionLabel(state.effectiveLocale(), action) {
				t.Fatalf("table action %q leaked into root context menu", hit.Label)
			}
		}
	}
	if err := driver.Move(trigger.Bounds.X+trigger.Bounds.Width/2, trigger.Bounds.Y+trigger.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	assertTableContextGroups(t, state, driver)
	if label := state.preferences.Shortcuts.Label(keybindings.TableRowBelow); label == "" || !hasText(driver, label) {
		t.Fatalf("table submenu does not show rebound Row Below shortcut %q", label)
	}
	if result := state.onRenderedContextKey(gfx.KeyEvent{Target: trigger.ID, Key: gfx.KeyLeft}); !result.Handled {
		t.Fatal("Left did not close the table submenu")
	}
	if result := state.onRenderedContextKey(gfx.KeyEvent{Target: trigger.ID, Key: gfx.KeyRight}); !result.Handled {
		t.Fatal("Right did not reopen the table submenu")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertTableContextGroups(t, state, driver)
}

func TestRenderedTableContextInsertRowKeepsSourceBytesAndOneUndo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "table.md")
	original := []byte("\xef\xbb\xbf# Notes\r\n\r\n| A | B |\r\n| --- | --- |\r\n| beta | value |\r\n\r\nTail **untouched**.\r\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = true
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	openTableContext(t, driver)
	trigger := tableContextItem(t, driver, state.local("表格操作", "Table operations"))
	clickID(t, driver, trigger.ID)
	clickID(t, driver, tableContextItem(t, driver, tableActionLabel(state.effectiveLocale(), markdownedit.RowBelow)).ID)
	if got := state.session.Current().Text(); state.mode != renderedMode || !strings.Contains(got, "| beta | value |\r\n|   |   |\r\n") ||
		!strings.HasPrefix(got, "# Notes\r\n\r\n") || !strings.HasSuffix(got, "\r\nTail **untouched**.\r\n") {
		t.Fatalf("table Row Below rewrote unrelated source or changed mode: %q, %v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(data, []byte("\xef\xbb\xbf")) || !bytes.HasSuffix(data, []byte("\r\nTail **untouched**.\r\n")) ||
		bytes.Contains(bytes.ReplaceAll(data, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatalf("saved table lost BOM, CRLF, or untouched tail: %q, %v", data, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != string(original[3:]) {
		t.Fatalf("one Undo did not restore exact source: %q, %v", state.session.Current().Text(), err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("undo/save did not restore original bytes: %q, %v", data, err)
	}
}

func TestRenderedTableContextRejectsStaleCellAndComposition(t *testing.T) {
	state, driver := tableContextFixture(t)
	openTableContext(t, driver)
	trigger := tableContextItem(t, driver, state.local("表格操作", "Table operations"))
	clickID(t, driver, trigger.ID)
	context := state.renderedContext
	state.table.row = 0
	result := state.performRenderedContextTable(context, int(markdownedit.RowBelow))
	if !result.Handled || state.session.Current().Text() != tableContextSource || state.mode != renderedMode {
		t.Fatalf("stale cell context modified another row: %q, %v", state.session.Current().Text(), state.mode)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open {
		t.Fatal("stale table context remained open after repaint")
	}
	state, driver = tableContextFixture(t)
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	cell := contextMenuHit(t, driver, tableInputID)
	if err := driver.Press(cell.X+cell.Width/2, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open || state.session.Current().Text() != tableContextSource || state.mode != renderedMode || !state.table.tableComposing() {
		t.Fatalf("table preedit exposed structural menu or changed source: open=%v source=%q composing=%v", state.renderedContext.open, state.session.Current().Text(), state.table.tableComposing())
	}
}

func tableContextFixture(t *testing.T) (*model, *app.Driver) {
	t.Helper()
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = true
	state.session.Current().Replace(tableContextSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	return state, driver
}

func openTableContext(t *testing.T, driver *app.Driver) {
	t.Helper()
	cell := contextMenuHit(t, driver, tableInputID)
	if err := driver.ClickButton(cell.X+cell.Width/2, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
}

func tableContextItem(t *testing.T, driver *app.Driver, label string) gfx.Hit {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Scope == renderedContextScope && hit.Label == label && hit.Role == gfx.RoleMenuItem {
			return hit
		}
	}
	t.Fatalf("table context item %q not visible", label)
	return gfx.Hit{}
}

func assertTableContextGroups(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	actions := []markdownedit.TableAction{
		markdownedit.RowAbove, markdownedit.RowBelow, markdownedit.RowDelete,
		markdownedit.ColumnLeft, markdownedit.ColumnRight, markdownedit.ColumnDelete,
		markdownedit.AlignLeft, markdownedit.AlignCenter, markdownedit.AlignRight,
		markdownedit.TableDelete,
	}
	var previous gfx.Hit
	for index, action := range actions {
		hit := tableContextItem(t, driver, tableActionLabel(state.effectiveLocale(), action))
		if index > 0 {
			gap := hit.Bounds.Y - (previous.Bounds.Y + previous.Bounds.Height)
			if gap < 0 || (index == 3 || index == 6 || index == 9) && gap < 2 {
				t.Fatalf("table actions lack ordered row/column/alignment/delete groups at %q: gap=%v", hit.Label, gap)
			}
		}
		previous = hit
	}
}
