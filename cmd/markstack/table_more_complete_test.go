package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
)

func TestTableMoreListsActionsEvenWhenEdgeShortcutsAreVisible(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| one | two |\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if !state.table.rowPlusVisible || !state.table.columnPlusVisible {
		t.Fatal("fixture did not expose both edge shortcuts")
	}
	clickID(t, driver, tableMoreID)
	if !state.table.moreOpen {
		t.Fatal("table menu did not open")
	}
	for action := markdownedit.RowAbove; action <= markdownedit.TableDelete; action++ {
		count := 0
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == tableActions.At(int(action)) {
				if hit.Role != gfx.RoleMenuItem || hit.Scope != tableMenuScope {
					t.Fatalf("table action %s has a conflicting hit: %+v", tableActionLabel(state.effectiveLocale(), action), hit)
				}
				count++
			}
		}
		if count != 1 {
			t.Errorf("table menu exposes %d hits for %s while edge shortcuts are visible", count, tableActionLabel(state.effectiveLocale(), action))
		}
	}
	clickID(t, driver, tableActions.At(int(markdownedit.RowBelow)))
	if state.mode != renderedMode || !state.table.active || state.table.row != 2 || state.table.column != 0 ||
		driver.Snapshot().Focused != tableInputID || !strings.Contains(state.session.Current().Text(), "| one | two |\n|   |   |\n") {
		t.Fatalf("menu insert-row-below lost the table cell or source: row=%d column=%d source=%q focus=%v", state.table.row, state.table.column, state.session.Current().Text(), driver.Snapshot().Focused)
	}
}
