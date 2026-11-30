package main

import (
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownedit"
)

func TestTableMoreUsesContentHeightAndFitsNarrowViewport(t *testing.T) {
	const source = "| A | B | C |\n| --- | --- | --- |\n| one | two | three |\n"
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			state, driver := testDriver(t)
			state.dark = dark
			state.session.Current().Replace(source)
			if err := driver.Resize(740, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedTableCells.At(3))
			more := tableControlHit(t, driver.Snapshot().Hits, tableMoreID)
			clickID(t, driver, tableMoreID)
			frame := driver.Snapshot()
			count := 0
			for action := range tableActionButtons {
				count++
				hit := tableControlHit(t, frame.Hits, tableActions.At(action))
				if hit.Disabled || hit.Role != gfx.RoleMenuItem || hit.Bounds.Height != 25 {
					t.Fatalf("table action %d is not a compact reachable menu row: %+v", action, hit)
				}
			}
			wantHeight := 2*float32(components.DropdownMenuPadding) + float32(count*25) + 3*float32(components.DropdownMenuSeparatorHeight)
			bounds := state.table.moreBounds
			if bounds.Height != wantHeight || bounds.X < state.previewRect.X || bounds.X+bounds.Width > state.previewRect.X+state.previewRect.Width ||
				bounds.Y < state.previewRect.Y || bounds.Y+bounds.Height > state.previewRect.Y+state.previewRect.Height ||
				bounds.X > more.Bounds.X+more.Bounds.Width || bounds.X+bounds.Width < more.Bounds.X {
				t.Fatalf("table menu is not compact, bounded and anchored: bounds=%+v wantHeight=%v more=%+v viewport=%+v count=%d", bounds, wantHeight, more.Bounds, state.previewRect, count)
			}
			if state.session.Current().Text() != source || state.mode != renderedMode {
				t.Fatalf("opening menu changed source or mode: %q, %v", state.session.Current().Text(), state.mode)
			}
		})
	}
}

func TestTableMoreScrollsAtShortViewportAfterCompacting(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| one | two |\n")
	if err := driver.Resize(900, 360); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	clickID(t, driver, tableMoreID)
	if state.table.moreScroll.Max() <= 0 {
		t.Fatal("short viewport requires a scrollable table action menu")
	}
	if state.table.moreBounds.Y < state.previewRect.Y || state.table.moreBounds.Y+state.table.moreBounds.Height > state.previewRect.Y+state.previewRect.Height {
		t.Fatalf("short viewport menu escaped preview: menu=%+v viewport=%+v", state.table.moreBounds, state.previewRect)
	}
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != tableActions.At(int(markdownedit.TableDelete)) {
		t.Fatalf("keyboard could not reach last action: %v", driver.Snapshot().Focused)
	}
}
