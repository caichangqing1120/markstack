package main

import (
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func firstVisibleTableRow(state *model) (int, float32) {
	if !state.table.active || state.table.renderedIndex >= len(state.preview.blocks) {
		return -1, 0
	}
	layout := state.preview.blocks[state.table.renderedIndex]
	y := state.previewRect.Y + previewTopInset - state.previewScroll + layout.top
	for row, height := range layout.table.rows {
		if y+height > state.previewRect.Y && y < state.previewRect.Y+state.previewRect.Height {
			return row, y
		}
		y += height
	}
	return -1, 0
}

func themeTableScrollFixture(t *testing.T) (*model, *app.Driver, string, int, float32) {
	t.Helper()
	state, driver := testDriver(t)
	source := strings.Repeat("Paragraph before the table.\n\n", 12) + "| A | B |\n| --- | --- |\n" + strings.Repeat("| one | two |\n", 40)
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 480); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	index := len(state.preview.blocks) - 1
	layout := state.preview.blocks[index]
	if len(layout.table.rows) < 21 {
		t.Fatal("fixture has no long table")
	}
	state.previewScroll = previewTopInset + layout.top + sumTableRowHeights(layout.table.rows[:16]) + 8
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedTableCells.At(20*2+1))
	beforeRow, beforeY := firstVisibleTableRow(state)
	if beforeRow != 16 || state.table.row != 20 {
		t.Fatalf("fixture missed desired viewport: first=%d active=%d", beforeRow, state.table.row)
	}
	return state, driver, source, beforeRow, beforeY
}

func assertTableScrollAnchor(t *testing.T, state *model, source string, beforeRow int, beforeY float32) {
	t.Helper()
	row, y := firstVisibleTableRow(state)
	if row != beforeRow || math.Abs(float64(y-beforeY)) > 1 || state.table.row != 20 || state.mode != renderedMode || state.session.Current().Text() != source {
		t.Fatalf("table scroll anchor moved: first=%d y=%.1f, want=%d y=%.1f; scroll=%.1f active=%d", row, y, beforeRow, beforeY, state.previewScroll, state.table.row)
	}
}

func TestThemeToggleKeepsFirstVisibleTableRowAndScreenPosition(t *testing.T) {
	state, driver, source, beforeRow, beforeY := themeTableScrollFixture(t)
	beforeScroll := state.previewScroll
	toggleThemeUI(t, state, driver)
	darkRow, darkY := firstVisibleTableRow(state)
	if !state.dark || darkRow != beforeRow || math.Abs(float64(darkY-beforeY)) > 1 || state.table.row != 20 || state.mode != renderedMode || state.session.Current().Text() != source {
		t.Fatalf("dark theme lost table anchor: first=%d y=%.1f, want=%d y=%.1f; scroll=%.1f before=%.1f active=%d", darkRow, darkY, beforeRow, beforeY, state.previewScroll, beforeScroll, state.table.row)
	}
	toggleThemeUI(t, state, driver)
	lightRow, lightY := firstVisibleTableRow(state)
	if state.dark || lightRow != beforeRow || math.Abs(float64(lightY-beforeY)) > 1 || state.table.row != 20 || state.mode != renderedMode || state.session.Current().Text() != source {
		t.Fatalf("return to light theme lost table anchor: first=%d y=%.1f, want=%d y=%.1f; scroll=%.1f before=%.1f active=%d", lightRow, lightY, beforeRow, beforeY, state.previewScroll, beforeScroll, state.table.row)
	}
}

func TestThemeMenuKeepsFirstVisibleTableRowAndScreenPosition(t *testing.T) {
	state, driver, source, beforeRow, beforeY := themeTableScrollFixture(t)
	clickID(t, driver, appearancePopoverID)
	clickID(t, driver, popDarkID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.dark {
		t.Fatal("appearance popover did not choose dark appearance")
	}
	assertTableScrollAnchor(t, state, source, beforeRow, beforeY)
	clickID(t, driver, appearancePopoverID)
	clickID(t, driver, popLightID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.dark {
		t.Fatal("appearance popover did not choose light appearance")
	}
	assertTableScrollAnchor(t, state, source, beforeRow, beforeY)
}

func TestSettingsAppearanceKeepsFirstVisibleTableRowAndScreenPosition(t *testing.T) {
	state, driver, source, beforeRow, beforeY := themeTableScrollFixture(t)
	clickID(t, driver, settingsToggleID)
	clickID(t, driver, appearanceDarkID)
	if !state.dark {
		t.Fatal("settings did not choose dark appearance")
	}
	assertTableScrollAnchor(t, state, source, beforeRow, beforeY)
	clickID(t, driver, appearanceLightID)
	if state.dark {
		t.Fatal("settings did not choose light appearance")
	}
	assertTableScrollAnchor(t, state, source, beforeRow, beforeY)
}

func TestReadingSizeChangeKeepsFirstVisibleTableRowAndScreenPosition(t *testing.T) {
	state, driver, source, beforeRow, beforeY := themeTableScrollFixture(t)
	beforeSize := state.preferences.ReadingSize
	clickID(t, driver, appearancePopoverID)
	clickID(t, driver, topFontIncreaseID)
	clickID(t, driver, appearanceBackdropID)
	if state.preferences.ReadingSize <= beforeSize {
		t.Fatal("toolbar did not increase the reading size")
	}
	assertTableScrollAnchor(t, state, source, beforeRow, beforeY)
}

func sumTableRowHeights(heights []float32) float32 {
	var total float32
	for _, height := range heights {
		total += height
	}
	return total
}
