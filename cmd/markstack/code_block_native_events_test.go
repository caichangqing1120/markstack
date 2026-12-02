package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestCodeNativeFullTextSelectionAndCutRemainLocal(t *testing.T) {
	const source = "# Heading\n\n```go\nbody\n```\n\nTail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(0, state.codeBlock.input.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if !state.codeBlock.active || state.selection.active || driver.Snapshot().Focused != codeInputID {
		t.Fatal("native TextSetSelection was mistaken for the second select-all shortcut")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		t.Fatal(err)
	}
	if driver.Clipboard() != "body" || state.mode != renderedMode || !strings.Contains(state.session.Current().Text(), "```go") ||
		strings.Contains(state.session.Current().Text(), "body") || !strings.Contains(state.session.Current().Text(), "Tail") {
		t.Fatalf("native local cut = %q, clipboard=%q", state.session.Current().Text(), driver.Clipboard())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("native local cut undo = %q, %v", state.session.Current().Text(), err)
	}
}

func TestCodeTextSelectAllCommandAfterNativeSelectionExpandsVisibleDocument(t *testing.T) {
	const source = "# Heading\n\n```go\nbody\n```\n\nTail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(0, state.codeBlock.input.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if _, err := state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || state.codeBlock.active || !state.selection.active || state.selection.editable ||
		state.selection.visible != "Heading\nbody\nTail" || driver.Snapshot().Focused != renderedSelectionID {
		t.Fatalf("text command did not expand the visible selection: %+v, focus=%v", state.selection, driver.Snapshot().Focused)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil || strings.Contains(state.session.Current().Text(), "Heading") || strings.Contains(state.session.Current().Text(), "```") {
		t.Fatalf("rendered full selection did not cut card source: %q, %v", state.session.Current().Text(), err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source || !state.selection.active {
		t.Fatalf("full card Undo: %q %v", state.session.Current().Text(), err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || !state.codeBlock.active || state.selection.active || state.mode != renderedMode {
		t.Fatalf("Escape did not restore code input: %v", err)
	}
}
