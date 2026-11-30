package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestTableMoreIsIconControlWithAccessibleName(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| one | two |\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	frame := driver.Snapshot()
	more := tableControlHit(t, frame.Hits, tableMoreID)
	if more.Bounds.Width != 26 || more.Bounds.Height != 24 || more.Role != gfx.RoleButton ||
		more.Label != "更多表格操作" || more.Hint == "" {
		t.Fatalf("more control geometry or accessibility changed: %+v", more)
	}
	for _, label := range frame.Labels {
		if label.Value == "更多" {
			t.Fatal("table More still renders a tiny text label instead of an icon")
		}
	}
	clickID(t, driver, tableMoreID)
	if !state.table.moreOpen || state.mode != renderedMode {
		t.Fatalf("icon More did not open menu in rendered mode: open=%v mode=%v", state.table.moreOpen, state.mode)
	}
}
