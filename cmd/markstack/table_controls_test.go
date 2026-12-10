package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
)

func tableControlHit(t *testing.T, frameHits []gfx.Hit, id gfx.ID) gfx.Hit {
	t.Helper()
	for _, hit := range frameHits {
		if hit.ID == id {
			return hit
		}
	}
	t.Fatalf("table control %v is not visible", id)
	return gfx.Hit{}
}

func TestTableEdgeControlsFollowActiveRowAndColumnWithoutCoveringCells(t *testing.T) {
	for _, width := range []int{740, 1200} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("| First | Second | Third |\n| --- | --- | --- |\n| one | two | three |\n| four | five | six |\n")
			if err := driver.Resize(width, 780); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedTableCells.At(7))
			frame := driver.Snapshot()
			left, tableWidth := state.markdownColumn(state.previewRect)
			layout := state.preview.blocks[state.table.renderedIndex].table
			active := tableControlHit(t, frame.Hits, tableInputID).Bounds
			tableTop := active.Y - layout.rows[0] - layout.rows[1]
			rowBottom := active.Y + active.Height
			columnRight := left + layout.columns[0] + layout.columns[1]
			row := tableControlHit(t, frame.Hits, tableActions.At(int(markdownedit.RowBelow)))
			column := tableControlHit(t, frame.Hits, tableActions.At(int(markdownedit.ColumnRight)))
			more := tableControlHit(t, frame.Hits, tableActions.At(len(tableActionButtons)))
			if row.Bounds.X+row.Bounds.Width > left || row.Bounds.Y >= rowBottom || row.Bounds.Y+row.Bounds.Height <= rowBottom || column.Bounds.Y+column.Bounds.Height > tableTop || column.Bounds.X >= columnRight || column.Bounds.X+column.Bounds.Width <= columnRight {
				t.Fatalf("controls do not touch row/column edges: row=%+v bottom=%v column=%+v right=%v table=%v", row.Bounds, rowBottom, column.Bounds, columnRight, left)
			}
			for _, hit := range []gfx.Hit{row, column, more} {
				if hit.Bounds.X < state.previewRect.X || hit.Bounds.X+hit.Bounds.Width > state.previewRect.X+state.previewRect.Width || hit.Bounds.Y < state.previewRect.Y || hit.Bounds.Y+hit.Bounds.Height > state.previewRect.Y+state.previewRect.Height || rectanglesOverlap(hit.Bounds, active) || hit.Role != gfx.RoleButton || hit.Label == "" || hit.Hint == "" {
					t.Errorf("edge control obscures input or is not accessible: %+v input=%+v", hit, active)
				}
			}
			if more.Bounds.X < left+tableWidth || more.Label != "更多表格操作" {
				t.Fatalf("more control is not in right gutter: %+v table right=%v", more, left+tableWidth)
			}
			for index := range tableActionButtons {
				if index == int(markdownedit.RowBelow) || index == int(markdownedit.ColumnRight) {
					continue
				}
				for _, hit := range frame.Hits {
					if hit.ID == tableActions.At(index) {
						t.Fatalf("collapsed table action %d is still visible", index)
					}
				}
			}
		})
	}
}

func rectanglesOverlap(first, second ui.Rect) bool {
	return first.X < second.X+second.Width && first.X+first.Width > second.X && first.Y < second.Y+second.Height && first.Y+first.Height > second.Y
}

func TestTableMoreMenuGroupsActionsAndRestoresCellFocus(t *testing.T) {
	state, driver := testDriver(t)
	source := "| A | B |\n| --- | --- |\n| one | two |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	clickID(t, driver, tableActions.At(len(tableActionButtons)))
	frame := driver.Snapshot()
	for _, boundary := range [][2]markdownedit.TableAction{
		{markdownedit.RowDelete, markdownedit.ColumnLeft},
		{markdownedit.ColumnDelete, markdownedit.AlignLeft},
		{markdownedit.AlignRight, markdownedit.TableDelete},
	} {
		before := tableControlHit(t, frame.Hits, tableActions.At(int(boundary[0])))
		after := tableControlHit(t, frame.Hits, tableActions.At(int(boundary[1])))
		if after.Bounds.Y < before.Bounds.Y+before.Bounds.Height+components.DropdownMenuSeparatorHeight {
			t.Errorf("table action groups have no visible separator: %v then %v", boundary[0], boundary[1])
		}
	}
	for _, sample := range []struct {
		action markdownedit.TableAction
		label  string
	}{
		{markdownedit.RowAbove, "上方插入行"}, {markdownedit.RowDelete, "删除行"},
		{markdownedit.ColumnLeft, "左侧插入列"}, {markdownedit.ColumnDelete, "删除列"},
		{markdownedit.AlignLeft, "左对齐"}, {markdownedit.AlignCenter, "居中对齐"},
		{markdownedit.AlignRight, "右对齐"}, {markdownedit.TableDelete, "删除表格"},
	} {
		hit := tableControlHit(t, frame.Hits, tableActions.At(int(sample.action)))
		if hit.Role != gfx.RoleMenuItem || hit.Label != sample.label || !strings.Contains(hit.Hint, sample.label) {
			t.Errorf("menu item %v has unclear label/role/hint: %+v", sample.action, hit)
		}
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != tableInputID || state.session.Current().Text() != source {
		t.Fatal("dismissing menu lost the cell or changed source")
	}
	clickID(t, driver, tableActions.At(len(tableActionButtons)))
	clickID(t, driver, tableActions.At(int(markdownedit.RowAbove)))
	if state.mode != renderedMode || !state.table.active || driver.Snapshot().Focused != tableInputID || !strings.Contains(state.session.Current().Text(), "|   |   |") {
		t.Fatalf("menu action failed: mode=%v focus=%v source=%q", state.mode, driver.Snapshot().Focused, state.session.Current().Text())
	}
}

func TestTableMoreMenuKeyboardAndCompositionGuard(t *testing.T) {
	state, driver := testDriver(t)
	source := "| A | B |\n| --- | --- |\n| one | two |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	if err := driver.Compose("yu"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tableActions.At(len(tableActionButtons)))
	if state.session.Current().Text() != source || !state.table.tableComposing() || driver.Snapshot().Focused != tableInputID {
		t.Fatal("more button displaced composition")
	}
	if err := driver.Key(gfx.KeyDown, gfx.ModifierAlt); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || !state.table.tableComposing() || driver.Snapshot().Focused != tableInputID {
		t.Fatal("keyboard menu displaced composition")
	}

	state, driver = testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierAlt); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != tableActions.At(int(markdownedit.RowAbove)) {
		t.Fatalf("keyboard did not enter menu: focus=%v want=%v moreOpen=%v", driver.Snapshot().Focused, tableActions.At(int(markdownedit.RowAbove)), state.table.moreOpen)
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != tableActions.At(int(markdownedit.RowBelow)) {
		t.Fatalf("keyboard skipped insert-row-below: focus=%v", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != tableActions.At(int(markdownedit.RowDelete)) {
		t.Fatalf("keyboard did not move through grouped menu: focus=%v", driver.Snapshot().Focused)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != tableInputID {
		t.Fatal("Escape did not restore cell focus")
	}
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if !state.table.active || state.table.row != 2 || state.table.column != 0 || state.mode != renderedMode {
		t.Fatalf("last-cell Tab no longer inserts a row: row=%d col=%d mode=%v", state.table.row, state.table.column, state.mode)
	}
}

func TestTableMenuRemainsReachableWhenTableTopIsClipped(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| one | two |\n\n" + strings.Repeat("Tail paragraph\n\n", 40))
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(0))
	cell := tableControlHit(t, driver.Snapshot().Hits, tableInputID).Bounds
	state.previewScroll += cell.Y - state.previewRect.Y + 12
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	frame := driver.Snapshot()
	more := tableControlHit(t, frame.Hits, tableMoreID)
	if more.Bounds.Y < state.previewRect.Y || more.Bounds.Y+more.Bounds.Height > state.previewRect.Y+state.previewRect.Height {
		t.Fatalf("menu trigger clipped away: %+v viewport=%+v", more.Bounds, state.previewRect)
	}
	for _, hit := range frame.Hits {
		if hit.ID == tableActions.At(int(markdownedit.ColumnRight)) {
			t.Fatalf("column plus overlaps the clipped header: oldCell=%+v current=%+v plus=%+v viewport=%+v scroll=%v", cell, tableControlHit(t, frame.Hits, tableInputID).Bounds, hit.Bounds, state.previewRect, state.previewScroll)
		}
	}
	clickID(t, driver, tableMoreID)
	item := tableControlHit(t, driver.Snapshot().Hits, tableActions.At(int(markdownedit.ColumnRight)))
	if item.Role != gfx.RoleMenuItem {
		t.Fatalf("clipped direct column action has no menu fallback: %+v", item)
	}
}

func TestTableMenuKeyboardReachesLastItemInShortViewport(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| one | two |\n\nTail\n")
	if err := driver.Resize(740, 390); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierAlt); err != nil {
		t.Fatal(err)
	}
	for step := 0; step < len(tableActionButtons)-1; step++ {
		if err := driver.Key(gfx.KeyDown, 0); err != nil {
			t.Fatal(err)
		}
	}
	frame := driver.Snapshot()
	item := tableControlHit(t, frame.Hits, tableActions.At(int(markdownedit.TableDelete)))
	if frame.Focused != item.ID || item.Bounds.Y < state.previewRect.Y || item.Bounds.Y+item.Bounds.Height > state.previewRect.Y+state.previewRect.Height {
		t.Fatalf("keyboard cannot reveal last menu item: item=%+v focus=%v viewport=%+v", item, frame.Focused, state.previewRect)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || state.table.active || state.session.Current().Text() != "\nTail\n" || driver.Snapshot().Focused == sourceID {
		t.Fatalf("menu Enter failed to delete table safely: source=%q mode=%v focus=%v", state.session.Current().Text(), state.mode, driver.Snapshot().Focused)
	}
}

func TestTableMoreTriggerAvoidsOverflowingColumns(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("|" + strings.Repeat(" Header |", 12) + "\n|" + strings.Repeat(" --- |", 12) + "\n|" + strings.Repeat(" cell |", 12) + "\n")
	if err := driver.Resize(740, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(12))
	left, width := state.markdownColumn(state.previewRect)
	actualWidth := state.preview.blocks[state.table.renderedIndex].table.width
	if actualWidth <= width {
		t.Fatalf("fixture did not overflow: table=%v column=%v", actualWidth, width)
	}
	more := tableControlHit(t, driver.Snapshot().Hits, tableMoreID)
	if more.Bounds.X+more.Bounds.Width > left {
		t.Fatalf("more button covers overflowing table columns: %+v table left=%v actual width=%v", more.Bounds, left, actualWidth)
	}
	clickID(t, driver, tableMoreID)
	if tableControlHit(t, driver.Snapshot().Hits, tableActions.At(int(markdownedit.ColumnLeft))).Role != gfx.RoleMenuItem {
		t.Fatal("overflowing table has no column menu")
	}
}

func TestTableColumnPlusDoesNotCoverPrecedingParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Intro paragraph ends just above the table and keeps its full line visible.\n\n| A | B |\n| --- | --- |\n| one | two |\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(0))
	index := state.table.renderedIndex
	gap := state.preview.blocks[index].top - state.preview.blocks[index-1].top - state.preview.blocks[index-1].height
	if gap >= 27 {
		t.Fatalf("fixture does not place text near table: gap=%v", gap)
	}
	frame := driver.Snapshot()
	column := tableControlHit(t, frame.Hits, tableActions.At(int(markdownedit.ColumnRight)))
	active := tableControlHit(t, frame.Hits, tableInputID).Bounds
	if column.Bounds.Y < active.Y || column.Bounds.Y+column.Bounds.Height > active.Y+active.Height || rectanglesOverlap(column.Bounds, state.table.textBounds) {
		t.Fatalf("column plus covers preceding paragraph or cell text: %+v active=%+v text=%+v", column.Bounds, active, state.table.textBounds)
	}
	clickID(t, driver, tableMoreID)
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID != tableActions.At(int(markdownedit.ColumnRight)) {
			continue
		}
		if found || hit.Role != gfx.RoleMenuItem {
			t.Fatalf("column action has an ambiguous menu hit: %+v", hit)
		}
		found = true
	}
	if !found {
		t.Fatal("column action is missing from the complete menu")
	}
}

func TestTableControlsUseEnglishLabelsAndHints(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.Language = "en"
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| one | two |\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	frame := driver.Snapshot()
	for _, sample := range []struct {
		id    gfx.ID
		label string
	}{{tableActions.At(int(markdownedit.RowBelow)), "Insert Row Below"}, {tableActions.At(int(markdownedit.ColumnRight)), "Insert Column Right"}, {tableMoreID, "More table actions"}} {
		hit := tableControlHit(t, frame.Hits, sample.id)
		if hit.Role != gfx.RoleButton || hit.Label != sample.label || !strings.HasPrefix(hit.Hint, sample.label) {
			t.Errorf("direct control has untranslated AX text: %+v want=%q", hit, sample.label)
		}
	}
	if hasText(driver, "More") {
		t.Error("icon More trigger still renders a text label")
	}
	clickID(t, driver, tableMoreID)
	frame = driver.Snapshot()
	for _, sample := range []struct {
		action markdownedit.TableAction
		label  string
	}{
		{markdownedit.RowAbove, "Insert Row Above"}, {markdownedit.RowDelete, "Delete Row"},
		{markdownedit.ColumnLeft, "Insert Column Left"}, {markdownedit.ColumnDelete, "Delete Column"},
		{markdownedit.AlignLeft, "Align Left"}, {markdownedit.AlignCenter, "Align Center"},
		{markdownedit.AlignRight, "Align Right"}, {markdownedit.TableDelete, "Delete Table"},
	} {
		hit := tableControlHit(t, frame.Hits, tableActions.At(int(sample.action)))
		if hit.Role != gfx.RoleMenuItem || hit.Label != sample.label || !strings.HasPrefix(hit.Hint, sample.label) {
			t.Errorf("menu action has untranslated AX text: %+v want=%q", hit, sample.label)
		}
	}
}

func TestTableControlsDoNotOperateOnAnOffscreenActiveRow(t *testing.T) {
	state, driver := testDriver(t)
	source := "| A | B |\n| --- | --- |\n" + strings.Repeat("| one | two |\n", 30)
	current := state.session.Current()
	current.Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	state.previewScroll = 250
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.previewScroll != 250 {
		t.Fatalf("fixture could not scroll the active row away: scroll=%v", state.previewScroll)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == tableMoreID || hit.ID == tableActions.At(int(markdownedit.RowBelow)) || hit.ID == tableActions.At(int(markdownedit.ColumnRight)) {
			t.Fatalf("offscreen row still exposes table controls: %+v", hit)
		}
	}
	dirty := current.Dirty()
	result := applyTableAction(state, markdownedit.RowDelete, false)
	if !result.Handled || current.Text() != source || current.Dirty() != dirty || !strings.Contains(state.message, "滚") {
		t.Fatalf("offscreen row operation changed source or gave no guidance: result=%+v dirty=%v message=%q", result, current.Dirty(), state.message)
	}
}

func TestTableMoreMenuWheelAndScrollbarReachBottomInShortViewport(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("| A | B |\n| --- | --- |\n| one | two |\n\n" + strings.Repeat("Tail paragraph\n\n", 30))
	if err := driver.Resize(740, 300); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	clickID(t, driver, tableMoreID)
	first := tableControlHit(t, driver.Snapshot().Hits, tableActions.At(int(markdownedit.RowAbove)))
	if state.table.moreScroll.Max() <= 0 {
		t.Fatal("fixture menu does not need to scroll")
	}
	beforeDocument := state.previewScroll
	if err := driver.Scroll(gfx.ScrollEvent{X: first.Bounds.X + 20, Y: first.Bounds.Y + 10, DeltaY: 45}); err != nil {
		t.Fatal(err)
	}
	if state.table.moreScroll.Offset <= 0 || state.previewScroll != beforeDocument {
		t.Fatalf("wheel scrolled document instead of menu: menu=%v document=%v before=%v", state.table.moreScroll.Offset, state.previewScroll, beforeDocument)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, tableMoreID)
	var bar gfx.Hit
	for _, hit := range driver.Snapshot().Hits {
		if hit.Role == gfx.RoleSlider && hit.Scope == tableMenuScope {
			bar = hit
			break
		}
	}
	if bar.ID.IsZero() {
		t.Fatal("scrolling table menu has no draggable scrollbar")
	}
	barX := bar.Bounds.X + bar.Bounds.Width/2
	if err := driver.Press(barX, bar.Bounds.Y+2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.table.moreOpen || !state.table.moreScroll.Dragging() {
		t.Fatalf("bar press did not start dragging: open=%v held=%v", state.table.moreOpen, state.table.moreScroll.Dragging())
	}
	if err := driver.Move(barX, bar.Bounds.Y+bar.Bounds.Height-2); err != nil {
		t.Fatal(err)
	}
	if !state.table.moreOpen || !state.table.moreScroll.Dragging() {
		t.Fatalf("bar move closed dragging: open=%v held=%v", state.table.moreOpen, state.table.moreScroll.Dragging())
	}
	if err := driver.Release(barX, bar.Bounds.Y+bar.Bounds.Height-2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.table.moreScroll.Offset != state.table.moreScroll.Max() || state.previewScroll != beforeDocument {
		t.Fatalf("drag did not reach bottom without moving document: menu=%v max=%v document=%v", state.table.moreScroll.Offset, state.table.moreScroll.Max(), state.previewScroll)
	}
	found := false
	for _, hit := range driver.Snapshot().Hits {
		found = found || hit.ID == tableActions.At(int(markdownedit.TableDelete)) && hit.Role == gfx.RoleMenuItem
	}
	if !found {
		t.Fatalf("bottom menu action is not pointer-accessible: open=%v focus=%v offset=%v max=%v", state.table.moreOpen, driver.Snapshot().Focused, state.table.moreScroll.Offset, state.table.moreScroll.Max())
	}
}

func TestTableColumnPlusUsesTextFreeDividerAfterTaskList(t *testing.T) {
	state, driver := testDriver(t)
	source := "- [ ] Weekly task\n\n| A | B |\n| --- | --- |\n| one | two |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(3))
	frame := driver.Snapshot()
	column := tableControlHit(t, frame.Hits, tableActions.At(int(markdownedit.ColumnRight)))
	more := tableControlHit(t, frame.Hits, tableMoreID)
	active := tableControlHit(t, frame.Hits, tableInputID).Bounds
	if column.Bounds.Y < active.Y || column.Bounds.Y+column.Bounds.Height > active.Y+active.Height || column.Bounds.X < active.X+active.Width-13 || rectanglesOverlap(column.Bounds, state.table.textBounds) || rectanglesOverlap(column.Bounds, more.Bounds) {
		t.Fatalf("alternate column action covers text or more: column=%+v text=%+v more=%+v active=%+v", column.Bounds, state.table.textBounds, more.Bounds, active)
	}
	clickID(t, driver, tableActions.At(int(markdownedit.ColumnRight)))
	if state.session.Current().Text() == source || state.mode != renderedMode || !state.table.active {
		t.Fatalf("alternate column action did not work: source=%q mode=%v", state.session.Current().Text(), state.mode)
	}
}
