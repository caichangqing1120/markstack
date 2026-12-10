package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedSelectedTextContextFormatsAndUndo(t *testing.T) {
	for _, test := range []struct {
		name, source, expected string
		action                 int
	}{
		{name: "bold", source: "Alpha beta\n", expected: "Alpha **beta**\n", action: 4},
		{name: "italic", source: "Alpha beta\n", expected: "Alpha *beta*\n", action: 5},
		{name: "inline code", source: "Alpha beta\n", expected: "Alpha `beta`\n", action: 6},
		{name: "clear formatting", source: "Alpha **beta**\n", expected: "Alpha beta\n", action: 8},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(test.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			if driver.TextMenu() != nil {
				t.Fatal("selected rendered text should use the same menu on every platform")
			}
			clickID(t, driver, renderedContextItems.At(test.action))
			if got := state.session.Current().Text(); got != test.expected || state.mode != renderedMode {
				t.Fatalf("context format = %q, mode=%v, message=%q; want %q in rendered mode", got, state.mode, state.message, test.expected)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != test.source {
				t.Fatalf("format undo = %q, %v", state.session.Current().Text(), err)
			}
		})
	}
}

func TestRenderedSelectedTextContextLinkCancelPreservesSource(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(7))
	if !state.chrome.linkOpen || state.mode != renderedMode || state.session.Current().Text() != source {
		t.Fatalf("context Link did not open safely: link=%v mode=%v source=%q", state.chrome.linkOpen, state.mode, state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.chrome.linkOpen || state.session.Current().Text() != source {
		t.Fatalf("canceling context Link changed source: link=%v source=%q", state.chrome.linkOpen, state.session.Current().Text())
	}
}

func TestRenderedSelectedTextContextRejectsStaleSelection(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	context := state.renderedContext
	state.rich.input.SetSelection(text.Range{Start: 0, End: 5})
	performRenderedContextAction(state, context, 4)
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("stale context menu formatted a different selection: %q", state.session.Current().Text())
	}
}

func TestRenderedSelectedTextContextRejectsOwnerChangeAndPreedit(t *testing.T) {
	for _, name := range []string{"owner replaced", "uncommitted composition"} {
		t.Run(name, func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "Alpha beta\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			context := state.renderedContext
			if name == "owner replaced" {
				state.rich.input = text.NewEditor("Alpha beta")
			} else {
				state.rich.input.SetMarkedText("pin", text.Range{Start: 0, End: 0})
			}
			performRenderedContextAction(state, context, renderedContextBold)
			if state.session.Current().Text() != source || state.mode != renderedMode {
				t.Fatalf("stale context menu formatted a new owner or preedit: %q", state.session.Current().Text())
			}
		})
	}
}

func TestRenderedContextShortcutDismissesBeforeOpeningLink(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	old := state.renderedContext
	if _, err := driver.ShortcutChord(primaryModifier(), 'k'); err != nil {
		t.Fatal(err)
	}
	if !state.chrome.linkOpen || state.renderedContext.open || state.mode != renderedMode || state.session.Current().Text() != source {
		t.Fatalf("Cmd+K failed to replace context menu with link editor: link=%v context=%v source=%q", state.chrome.linkOpen, state.renderedContext.open, state.session.Current().Text())
	}
	performRenderedContextAction(state, old, renderedContextBold)
	if !state.chrome.linkOpen || state.session.Current().Text() != source {
		t.Fatalf("stale context action dismissed link editor or formatted source: link=%v source=%q", state.chrome.linkOpen, state.session.Current().Text())
	}
}

func TestRenderedContextShortcutUsesOriginalSelection(t *testing.T) {
	for _, shortcut := range []struct {
		name     string
		key      rune
		expected string
		copy     string
	}{
		{name: "bold", key: 'b', expected: "Alpha **beta**\n"},
		{name: "copy", key: 'c', expected: "Alpha beta\n", copy: "beta"},
	} {
		t.Run(shortcut.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("Alpha beta\n")
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			if _, err := driver.ShortcutChord(primaryModifier(), shortcut.key); err != nil {
				t.Fatal(err)
			}
			if state.renderedContext.open || state.session.Current().Text() != shortcut.expected || driver.Clipboard() != shortcut.copy {
				t.Fatalf("Cmd+%c with menu open: context=%v source=%q clipboard=%q", shortcut.key, state.renderedContext.open, state.session.Current().Text(), driver.Clipboard())
			}
		})
	}
}

func TestRenderedContextInvalidatesForOtherOverlays(t *testing.T) {
	for _, overlay := range []string{"find", "heading", "format", "slash"} {
		t.Run(overlay, func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "Alpha beta\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			old := state.renderedContext
			switch overlay {
			case "find":
				state.find.open = true
			case "heading":
				state.chrome.headingMenuOpen = true
			case "format":
				state.chrome.formatMenu.trigger = formatMenuID
			case "slash":
				state.slash.documentID = state.session.Current().ID
			}
			if state.renderedContextMatches(old) {
				t.Fatal("context menu remained valid after another overlay opened")
			}
			performRenderedContextAction(state, old, renderedContextBold)
			if state.session.Current().Text() != source {
				t.Fatalf("stale context action formatted source under %s: %q", overlay, state.session.Current().Text())
			}
		})
	}
}

func TestRenderedCrossBlockContextDoesNotOfferInlineFormatting(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("First\n\nSecond\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, renderedSelectionID)
	for action := 4; action <= 8; action++ {
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == renderedContextItems.At(action) {
				t.Fatalf("cross-block selection offered inline-format action %d", action)
			}
		}
	}
	if driver.TextMenu() != nil {
		t.Fatal("cross-block selection opened the native field menu")
	}
}

func TestRenderedCrossBlockContextRejectsChangedSelection(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\nSecond\n\nThird\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(3, false)
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || !state.renderedSelectionEditSafe(state.selection, "") {
		t.Fatalf("fixture requires editable selection: %+v", state.selection)
	}
	openRenderedContextForTest(t, state, driver, renderedSelectionID)
	context := state.renderedContext
	state.selection.visible = "other selection"
	performRenderedContextAction(state, context, renderedContextCut)
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("stale cross-block menu cut changed source: %q", state.session.Current().Text())
	}
}

func TestRenderedLocalSelectionOutsideContextKeepsNativeSafety(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	hit := contextMenuHit(t, driver, richInputID)
	if err := driver.Press(hit.X+hit.Width-8, selectedRichTextPoint(t, state, driver).Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || state.rich.input.Selection().Start != state.rich.input.Selection().End || driver.TextMenu() != nil {
		t.Fatalf("right click outside selected text retained a dangerous old selection or native menu: open=%v selection=%+v native=%+v richIndex=%d", state.renderedContext.open, state.rich.input.Selection(), driver.TextMenu(), state.rich.index)
	}
	for _, item := range driver.Snapshot().Hits {
		if item.ID == renderedContextItems.At(renderedContextCut) || item.ID == renderedContextItems.At(renderedContextCopy) {
			t.Fatalf("outside right click offered stale action %+v", item)
		}
	}
}
