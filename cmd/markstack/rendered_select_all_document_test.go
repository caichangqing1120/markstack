package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

const selectAllSource = "# Title\n\nFirst body paragraph.\n\nSecond body paragraph.\n"

func assertWholeDocumentSelected(t *testing.T, state *model, driver *app.Driver, how string) {
	t.Helper()
	if !state.selection.active || state.rich.active {
		t.Fatalf("%s: expected a rendered selection and no active block editor: %+v", how, state.selection)
	}
	for _, want := range []string{"Title", "First body paragraph.", "Second body paragraph."} {
		if !strings.Contains(state.selection.visible, want) {
			t.Fatalf("%s: selection %q is missing %q", how, state.selection.visible, want)
		}
	}
	if state.session.Current().Text() != selectAllSource {
		t.Fatalf("%s: select all must not edit the source: %q", how, state.session.Current().Text())
	}
}

func TestSelectAllFromBodyBlockSelectsTitleAndBodyByShortcut(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace(selectAllSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if !state.rich.active {
		t.Fatal("clicking the body should activate its block editor")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.selection.active || !state.rich.active {
		t.Fatalf("first Select All must stay inside the current block: %+v", state.selection)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertWholeDocumentSelected(t, state, driver, "shortcut from body")
}

func TestSelectAllFromBodyBlockSelectsTitleAndBodyByContextMenu(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace(selectAllSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextSelectAll))
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertWholeDocumentSelected(t, state, driver, "context menu from body")
}

func TestSelectAllFromTitleBlockSelectsWholeDocument(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace(selectAllSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.selection.active || !state.rich.active {
		t.Fatalf("first Select All must stay inside the current block: %+v", state.selection)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	assertWholeDocumentSelected(t, state, driver, "shortcut from title")
}

func TestSelectAllTextCommandOnFullySelectedBlockSelectsDocument(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace(selectAllSource)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.SetSelection(text.Range{End: state.rich.input.RuneCount()})
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active {
		t.Fatal("select all without composition should select the document")
	}
}
