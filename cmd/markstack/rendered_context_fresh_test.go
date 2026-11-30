package main

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestFreshRenderedParagraphRightClickOffersFormatCommands(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, richInputID)
	const source = "Context menu visual QA: Alpha beta gamma."
	if err := driver.Type(source); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("typing changed source or mode: %q, %v", state.session.Current().Text(), state.mode)
	}
	if err := driver.SelectText(24, 34); err != nil {
		t.Fatal(err)
	}
	point := selectedRichTextPoint(t, state, driver)
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open {
		t.Fatalf("selection context menu did not open: virtual=%v owner=%p input=%p selection=%+v message=%q focus=%v", state.rich.virtual, state.renderedContext.owner, state.rich.input, state.rich.input.Selection(), state.message, driver.Snapshot().Focused)
	}
	for _, id := range []gfx.ID{renderedContextItems.At(renderedContextParagraph), renderedContextItems.At(renderedContextBold)} {
		found := false
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID != id {
				continue
			}
			found = true
			if hit.Disabled {
				t.Fatalf("fresh plain paragraph format %v disabled: virtual=%v block=%v editable=%v", id, state.rich.virtual, state.rich.block.Kind, state.rich.block.Editable)
			}
		}
		if !found {
			t.Fatalf("fresh plain paragraph format %v missing: virtual=%v block=%v editable=%v", id, state.rich.virtual, state.rich.block.Kind, state.rich.block.Editable)
		}
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("opening context menu changed source or mode: %q, %v", state.session.Current().Text(), state.mode)
	}
	clickID(t, driver, renderedContextItems.At(renderedContextBold))
	if got := state.session.Current().Text(); got != "Context menu visual QA: **Alpha beta** gamma." || state.mode != renderedMode {
		t.Fatalf("right-click Bold changed source or mode: %q, %v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("undo did not restore typed source: %q, %v", state.session.Current().Text(), err)
	}
}

func TestFreshRenderedParagraphCaretContextConvertsAndUndoes(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, richInputID)
	const source = "Fresh paragraph without trailing newline"
	if err := driver.Type(source); err != nil {
		t.Fatal(err)
	}
	state.rich.input.MoveTo(6, false)
	caret, ok := state.rich.caretBoundsAt(6, false)
	if !ok {
		t.Fatal("fixture needs a visible caret")
	}
	if err := driver.ClickButton(caret.X, caret.Y+caret.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedContextItems.At(renderedContextParagraph) && hit.Disabled {
			t.Fatalf("fresh paragraph caret disabled paragraph format: virtual=%v block=%+v", state.rich.virtual, state.rich.block)
		}
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("opening caret menu changed source or mode: %q, %v", state.session.Current().Text(), state.mode)
	}
	if !state.renderedContext.open {
		t.Fatalf("caret context menu disappeared: virtual=%v owner=%p input=%p selection=%+v message=%q focus=%v", state.rich.virtual, state.renderedContext.owner, state.rich.input, state.rich.input.Selection(), state.message, driver.Snapshot().Focused)
	}
	clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
	clickID(t, driver, renderedContextParagraphItems.At(1))
	if got := state.session.Current().Text(); got != "# "+source || state.mode != renderedMode {
		t.Fatalf("right-click Heading changed source or mode: %q, %v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("undo did not restore typed paragraph: %q, %v", state.session.Current().Text(), err)
	}
}

func TestFreshRenderedParagraphContextDoesNotCommitComposition(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, richInputID)
	const source = "Fresh paragraph"
	if err := driver.Type(source); err != nil {
		t.Fatal(err)
	}
	if !state.rich.virtual {
		t.Fatal("fixture requires a newly typed virtual paragraph")
	}
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	hit := contextMenuHit(t, driver, richInputID)
	if err := driver.Press(hit.X+hit.Width/2, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	for _, item := range driver.TextMenu() {
		if item.Command != app.TextMenuNone && !item.Disabled {
			t.Fatalf("unfinished composition exposed menu edit action: %+v", item)
		}
	}
	if state.session.Current().Text() != source || state.mode != renderedMode || !state.rich.virtual || state.renderedContext.open {
		t.Fatalf("right click committed preedit or changed virtual state: source=%q mode=%v virtual=%v menu=%v", state.session.Current().Text(), state.mode, state.rich.virtual, state.renderedContext.open)
	}
}
