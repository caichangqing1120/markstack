package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedTableTrailingSpaceStaysRenderedWithoutChangingSource(t *testing.T) {
	original := []byte("\xef\xbb\xbf| 项目 | 负责人 | 状态 |\r\n| :--- | :---: | ---: |\r\n| 文档 | 小林 | 进行中 |\r\n\r\nTail.\r\n")
	path := filepath.Join(t.TempDir(), "table.md")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(4))
	current := state.session.Current()
	if err := driver.Type(" "); err != nil {
		t.Fatal(err)
	}
	inputValue := ""
	if state.table.input != nil {
		inputValue = state.table.input.String()
	}
	if state.mode != renderedMode || !state.table.active || driver.Snapshot().Focused != tableInputID || inputValue != "小林" || current.Text() != string(original[3:]) || current.Dirty() || !strings.Contains(state.message, "源码") {
		t.Fatalf("unsafe cell edit changed view or source: mode=%v active=%v focus=%v input=%q source=%q dirty=%v message=%q", state.mode, state.table.active, driver.Snapshot().Focused, inputValue, current.Text(), current.Dirty(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, original) {
		t.Fatalf("rejected cell edit changed saved bytes: %q, %v", saved, err)
	}
	if err := driver.Type("A"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.table.active || current.Text() != strings.Replace(string(original[3:]), "小林", "小林A", 1) {
		t.Fatalf("valid edit did not resume in the same cell: mode=%v source=%q", state.mode, current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if current.Text() != string(original[3:]) || current.Dirty() {
		t.Fatalf("rejected edit added a history transaction: source=%q dirty=%v", current.Text(), current.Dirty())
	}
}

func TestRenderedTableEnterRequestsSourceWithoutSwitching(t *testing.T) {
	original := []byte("| A | B |\n| --- | --- |\n| old | value |\n")
	path := filepath.Join(t.TempDir(), "table.md")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	current := state.session.Current()
	if state.mode != renderedMode || !state.table.active || driver.Snapshot().Focused != tableInputID || current.Text() != string(original) || current.Dirty() || !strings.Contains(state.message, "源码") {
		t.Fatalf("table Enter switched modes or changed source: mode=%v active=%v focus=%v source=%q dirty=%v message=%q", state.mode, state.table.active, driver.Snapshot().Focused, current.Text(), current.Dirty(), state.message)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || current.Text() != "| A | B |\n| --- | --- |\n| oldX | value |\n" {
		t.Fatalf("table Enter blocked later safe typing: mode=%v source=%q", state.mode, current.Text())
	}
}

func TestRenderedTablePipeRejectsWithoutSwitching(t *testing.T) {
	state, driver := testDriver(t)
	source := "| A | B |\n| --- | --- |\n| old | value |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedTableCells.At(2))
	if err := driver.Type("|"); err != nil {
		t.Fatal(err)
	}
	inputValue := ""
	if state.table.input != nil {
		inputValue = state.table.input.String()
	}
	if state.mode != renderedMode || !state.table.active || driver.Snapshot().Focused != tableInputID || inputValue != "old" || state.session.Current().Text() != source || !strings.Contains(state.message, "源码") {
		t.Fatalf("unsafe pipe changed table or mode: mode=%v active=%v focus=%v input=%q source=%q message=%q", state.mode, state.table.active, driver.Snapshot().Focused, inputValue, state.session.Current().Text(), state.message)
	}
}

func TestTableUnmappedGapRequestsManualSourceWithoutSwitching(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Head\n\n| A |\n| --- |\n| old |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	result := state.focusMarkdownGap(state.session.Current(), len("# He"))
	if state.mode != renderedMode || result.Focus == sourceID || state.session.Current().Text() != source || !strings.Contains(state.message, "源码") {
		t.Fatalf("unmapped table gap switched modes or changed source: mode=%v focus=%v source=%q message=%q", state.mode, result.Focus, state.session.Current().Text(), state.message)
	}
}

func TestUneditableTableCellDoesNotMoveHiddenSourceCaret(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Head\n\n| A |\n| --- |\n| old |\n")
	clickID(t, driver, renderedModeID)
	current := state.session.Current()
	current.Editor.MoveTo(2, false)
	before := current.Editor.Selection()
	result := state.tableCellEditUnavailable()
	if state.mode != renderedMode || result.Focus == sourceID || current.Editor.Selection() != before {
		t.Fatalf("uneditable cell moved hidden source caret: mode=%v before=%+v after=%+v", state.mode, before, current.Editor.Selection())
	}
}

func TestUneditableTableCellDoesNotLeavePriorParagraphActive(t *testing.T) {
	const source = "Lead.\n\n| A | B |\n| --- | --- |\n| old | value |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.rich.active {
		t.Fatal("prior paragraph was not active")
	}
	before := state.session.Current().Editor.Selection()
	state.tableCellEditUnavailable()
	if state.mode != renderedMode || state.rich.active || state.table.active || state.session.Current().Editor.Selection() != before || !strings.Contains(state.message, "源码") {
		t.Fatalf("uneditable cell retained a hidden editor: mode=%v rich=%v table=%v message=%q", state.mode, state.rich.active, state.table.active, state.message)
	}
}
