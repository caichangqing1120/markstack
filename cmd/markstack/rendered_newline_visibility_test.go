package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedEnterRevealsNewParagraphAtViewportBottom(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	source := strings.Repeat("A paragraph for scrolling.\n\n", 35) + "Final paragraph.\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	state.previewScroll = 100000
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(35))
	if !state.rich.active || driver.Snapshot().Focused != richInputID {
		t.Fatalf("document end did not focus the last paragraph: mode=%v active=%v index=%d scroll=%v focused=%v", state.mode, state.rich.active, state.rich.index, state.previewScroll, driver.Snapshot().Focused)
	}
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || !state.rich.virtual || driver.Snapshot().Focused != richInputID {
		t.Fatalf("Return made an offscreen paragraph with no input focus: active=%v virtual=%v focus=%v", state.rich.active, state.rich.virtual, driver.Snapshot().Focused)
	}
	if err := driver.Type("AfterReturn"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !strings.Contains(state.session.Current().Text(), "AfterReturn") {
		t.Fatalf("typing after Return did not reach the new paragraph: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
}

func TestRenderedEnterRevealsNewListItemAtViewportBottom(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	source := strings.Repeat("A paragraph for scrolling.\n\n", 35) + "- Final item\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	state.previewScroll = 100000
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(35))
	if !state.rich.active || driver.Snapshot().Focused != richInputID {
		t.Fatal("last list item was not focused")
	}
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || !state.rich.virtual || driver.Snapshot().Focused != richInputID {
		t.Fatalf("Return created an offscreen list item: active=%v virtual=%v focus=%v", state.rich.active, state.rich.virtual, driver.Snapshot().Focused)
	}
	if err := driver.Type("NextItem"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !strings.Contains(state.session.Current().Text(), "- NextItem") {
		t.Fatalf("typing after Return did not reach the next item: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
}
