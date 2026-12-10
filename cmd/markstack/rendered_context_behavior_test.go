package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedContextSecondRightClickRetargetsInOnePress(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\nSecond\n\nThird\n\nFourth\n\nFifth\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	openRenderedContextForTest(t, state, driver, richInputID)
	oldContext := state.renderedContext
	point, ok := state.preview.blocks[4].view.CaretAt(2)
	if !ok {
		t.Fatal("fixture needs a visible fifth block")
	}
	if err := driver.ClickButton(point.X, point.Y+point.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || state.rich.index != 4 || state.renderedContext.generation == oldContext.generation {
		t.Fatalf("second right click did not retarget: menu=%+v index=%d", state.renderedContext, state.rich.index)
	}
	if context := state.renderedContext; context.owner != state.rich.input || context.source != source ||
		context.value != "Fifth" || context.blockStart != state.rich.block.Start || context.selection != state.rich.input.Selection() {
		t.Fatalf("second menu kept stale first-block context: %+v", context)
	}
	state.performRenderedContextParagraph(oldContext, 1)
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode {
		t.Fatalf("stale first menu modified source or mode: %q", got)
	}
}

func TestRenderedContextUneditableRowKeepsCopyAndSelectAll(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\nAlpha  \ncontinued\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	row := contextMenuHit(t, driver, renderedRows.At(1))
	point := gfx.Point{X: row.X + min(row.Width/4, 100), Y: row.Y + min(row.Height/2, 12)}
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || state.rich.index != 0 || !state.renderedContextCanParagraph(state.renderedContext) {
		t.Fatalf("uneditable right click lost copy menu or safe focus: menu=%v index=%d message=%q", state.renderedContext.open, state.rich.index, state.message)
	}
	for _, hit := range driver.Snapshot().Hits {
		switch hit.ID {
		case renderedContextItems.At(renderedContextCopy), renderedContextItems.At(renderedContextSelectAll), renderedContextItems.At(renderedContextCut):
			if hit.Disabled {
				t.Fatalf("non-destructive action %v disabled", hit.ID)
			}
		case renderedContextItems.At(renderedContextPaste):
			if !hit.Disabled {
				t.Fatalf("destructive action %v enabled", hit.ID)
			}
		}
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCopy))
	if got := driver.Clipboard(); got != "Alpha\ncontinued" || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("copy of uneditable block = %q, source=%q, mode=%v", got, state.session.Current().Text(), state.mode)
	}
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedContextItems.At(renderedContextSelectAll))
	if !state.selection.active || state.rich.active || !strings.Contains(state.selection.visible, "First") || !strings.Contains(state.selection.visible, "continued") || state.mode != renderedMode {
		t.Fatalf("Select All from uneditable block = %+v", state.selection)
	}
}

func TestRenderedContextUneditableRowClearsOldRichSelection(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\nAlpha  \ncontinued\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(0, 5); err != nil {
		t.Fatal(err)
	}
	row := contextMenuHit(t, driver, renderedRows.At(1))
	if err := driver.ClickButton(row.X+min(row.Width/4, 100), row.Y+min(row.Height/2, 12), gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || state.rich.input.Selection() != (text.Range{Start: 5, End: 5}) {
		t.Fatalf("right click on other block kept stale rich selection: menu=%v selection=%+v", state.renderedContext.open, state.rich.input.Selection())
	}
	if result := performRenderedContextAction(state, state.renderedContext, renderedContextCut); result.ClipboardText != "Alpha  \ncontinued" || state.session.Current().Text() != "First\n\n" {
		t.Fatalf("whole-block Cut modified wrong selection: result=%+v source=%q", result, state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatal("whole-block cut Undo")
	}
}

func TestRenderedContextUneditableCopyUsesVisibleTextAndRejectsStaleSource(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\nAlpha **bold**  \ncontinued &amp;\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	row := contextMenuHit(t, driver, renderedRows.At(1))
	point := gfx.Point{X: row.X + min(row.Width/4, 100), Y: row.Y + min(row.Height/2, 12)}
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	context := state.renderedContext
	if !context.open {
		t.Fatal("read-only block did not open context menu")
	}
	result := performRenderedContextAction(state, context, renderedContextCopy)
	if result.ClipboardText != "Alpha bold\ncontinued &" || state.session.Current().Text() != source {
		t.Fatalf("visible Copy = %q, source=%q", result.ClipboardText, state.session.Current().Text())
	}
	state.session.Current().Replace("First\n\nChanged\n")
	if stale := performRenderedContextAction(state, context, renderedContextCopy); stale.ClipboardText != "" {
		t.Fatalf("stale block menu copied old text: %q", stale.ClipboardText)
	}
}
