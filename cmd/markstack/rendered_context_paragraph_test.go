package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedParagraphContextOpensAtUnselectedText(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	caret, ok := state.rich.caretBoundsAt(7, false)
	if !ok {
		t.Fatal("fixture needs a visible caret")
	}
	if err := driver.ClickButton(caret.X, caret.Y+caret.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || driver.TextMenu() != nil || !hasText(driver, state.local("段落格式", "Paragraph format")) {
		t.Fatalf("plain right click did not offer paragraph format: open=%v, native=%v", state.renderedContext.open, driver.TextMenu())
	}
	if state.rich.input.Caret() != 7 || state.mode != renderedMode {
		t.Fatalf("right click used an old caret or changed mode: caret=%d mode=%v", state.rich.input.Caret(), state.mode)
	}
}

func TestRenderedParagraphContextRightClicksDifferentBlock(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\n# Second\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if state.rich.index != 0 {
		t.Fatal("fixture needs first paragraph active")
	}
	point, ok := state.preview.blocks[1].view.CaretAt(3)
	if !ok {
		t.Fatal("fixture needs a visible caret in the second block")
	}
	if err := driver.ClickButton(point.X, point.Y+point.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || state.rich.index != 1 || state.rich.block.Kind != "heading" || driver.TextMenu() != nil {
		t.Fatalf("right click did not target heading: menu=%v index=%d block=%v", state.renderedContext.open, state.rich.index, state.rich.block.Kind)
	}
	clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
	clickID(t, driver, renderedContextParagraphItems.At(0))
	if got := state.session.Current().Text(); got != "First\n\nSecond\n" || state.mode != renderedMode {
		t.Fatalf("paragraph command changed old block or mode: %q, mode=%v", got, state.mode)
	}
}

func TestRenderedParagraphContextRightClicksUnsafeDifferentBlock(t *testing.T) {
	for _, source := range []string{
		"First\n\nAlpha\ncontinued\n",
		"First\n\n- Parent\n  - Child\n",
	} {
		t.Run(strings.ReplaceAll(source, "\n", "/"), func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			row := contextMenuHit(t, driver, renderedRows.At(1))
			if err := driver.ClickButton(row.X+min(row.Width/4, 100), row.Y+min(row.Height/2, 12), gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(source, "continued") {
				if !state.renderedContext.open || !strings.Contains(state.message, state.local("源码模式", "source mode")) || state.rich.index != 0 {
					t.Fatalf("uneditable block should offer safe actions, preserve old focus, and explain source-mode fallback: menu=%v index=%d message=%q", state.renderedContext.open, state.rich.index, state.message)
				}
			} else {
				if !state.renderedContext.open || state.rich.index != 1 {
					t.Fatalf("right click gave no unsafe-list context: menu=%v index=%d message=%q", state.renderedContext.open, state.rich.index, state.message)
				}
				foundHint := false
				for _, hit := range driver.Snapshot().Hits {
					if hit.ID == renderedContextItems.At(renderedContextParagraph) && hit.Disabled &&
						hit.Label == state.local("段落格式（需源码模式）", "Paragraph format (source mode)") &&
						hit.Hint == state.local("请在源码模式修改", "Edit in source mode") {
						foundHint = true
					}
				}
				if !foundHint {
					t.Fatal("unsafe-list paragraph option lacks source-mode guidance")
				}
			}
			if state.session.Current().Text() != source || state.mode != renderedMode {
				t.Fatalf("right click changed source or mode: %q", state.session.Current().Text())
			}
		})
	}
}

func TestRenderedParagraphContextConvertsAndUndoesWithoutChangingMode(t *testing.T) {
	for _, test := range []struct {
		name, source, want string
		item               int
	}{
		{"paragraph to heading", "Alpha beta\n", "## Alpha beta\n", 2},
		{"heading to paragraph", "# Alpha beta\n", "Alpha beta\n", 0},
		{"paragraph to quote", "Alpha beta\n", "> Alpha beta\n", 7},
		{"quote to paragraph", "> Alpha beta\n", "Alpha beta\n", 0},
		{"paragraph to bullet", "Alpha beta\n", "- Alpha beta\n", 8},
		{"bullet to ordered", "- Alpha beta\n", "1. Alpha beta\n", 9},
		{"paragraph to task", "Alpha beta\n", "- [ ] Alpha beta\n", 10},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(test.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
			clickID(t, driver, renderedContextParagraphItems.At(test.item))
			if got := state.session.Current().Text(); got != test.want || state.mode != renderedMode {
				t.Fatalf("paragraph format = %q, mode=%v, message=%q; want %q", got, state.mode, state.message, test.want)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != test.source || state.mode != renderedMode {
				t.Fatalf("undo = %q, mode=%v, error=%v", state.session.Current().Text(), state.mode, err)
			}
		})
	}
}

func TestRenderedParagraphContextSelectionAndCRLFBOMRoundTrip(t *testing.T) {
	state, driver := testDriver(t)
	const source = "\xef\xbb\xbfBefore\r\n\r\nAlpha beta\r\n\r\nAfter\r\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
	clickID(t, driver, renderedContextParagraphItems.At(1))
	if got, want := state.session.Current().Text(), "\xef\xbb\xbfBefore\r\n\r\n# Alpha beta\r\n\r\nAfter\r\n"; got != want || state.mode != renderedMode {
		t.Fatalf("CRLF/BOM paragraph conversion = %q, want %q, mode=%v", got, want, state.mode)
	}
}

func TestRenderedParagraphContextExplicitQuoteIsIdempotent(t *testing.T) {
	state, driver := testDriver(t)
	const source = "> Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
	clickID(t, driver, renderedContextParagraphItems.At(7))
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("explicit Quote toggled to another format: %q", state.session.Current().Text())
	}
}

func TestRenderedParagraphContextKeyboardNavigationAndEscape(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	openRenderedContextForTest(t, state, driver, richInputID)
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if got := driver.Snapshot().Focused; got != renderedContextItems.At(renderedContextParagraph) {
		t.Fatalf("End did not focus paragraph trigger: %v", got)
	}
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.submenu.IsAnyOpen() || driver.Snapshot().Focused != renderedContextParagraphItems.At(0) {
		t.Fatal("Right did not expand and focus paragraph submenu")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || state.renderedContext.submenu.IsAnyOpen() || driver.Snapshot().Focused != renderedContextItems.At(renderedContextParagraph) {
		t.Fatal("first Escape did not return to paragraph trigger")
	}
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != renderedContextParagraphItems.At(1) {
		t.Fatal("Down did not navigate submenu rows")
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Alpha beta\n" || state.mode != renderedMode || state.renderedContext.open {
		t.Fatalf("keyboard paragraph format = %q, mode=%v, menu=%v", got, state.mode, state.renderedContext.open)
	}
}

func TestRenderedParagraphContextHoverThenRootNavigationClosesSubmenu(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	openRenderedContextForTest(t, state, driver, richInputID)
	trigger := contextMenuHit(t, driver, renderedContextItems.At(renderedContextParagraph))
	if err := driver.Move(trigger.X+trigger.Width/2, trigger.Y+trigger.Height/2); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.submenu.IsAnyOpen() {
		t.Fatal("hover did not expand paragraph submenu")
	}
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.submenu.IsAnyOpen() || driver.Snapshot().Focused == renderedContextParagraphItems.At(0) {
		t.Fatal("root keyboard navigation left an unrelated submenu open")
	}
}

func TestRenderedParagraphContextRootWheelClosesSubmenu(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
	if err := driver.Resize(900, 260); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.rootScroll.Max() <= 0 {
		t.Fatalf("fixture needs a scrolling root menu, max=%v", state.renderedContext.rootScroll.Max())
	}
	root := state.renderedContext.rootRect
	if err := driver.Scroll(gfx.ScrollEvent{X: root.X + 10, Y: root.Y + 10, DeltaY: 120}); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.submenu.IsAnyOpen() || state.renderedContext.rootScroll.Offset <= 0 {
		t.Fatalf("root wheel did not dismiss child: submenu=%v offset=%v", state.renderedContext.submenu.IsAnyOpen(), state.renderedContext.rootScroll.Offset)
	}
}

func TestRenderedParagraphContextSubmenuWheelOnShortViewport(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
	if err := driver.Resize(900, 300); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.paragraphScroll.Max() <= 0 {
		t.Fatalf("fixture needs a scrolling submenu, max=%v", state.renderedContext.paragraphScroll.Max())
	}
	panel := state.renderedContext.paragraphRect
	if err := driver.Scroll(gfx.ScrollEvent{X: panel.X + 12, Y: panel.Y + 12, DeltaY: 120}); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.paragraphScroll.Offset <= 0 || state.mode != renderedMode {
		t.Fatalf("wheel did not scroll paragraph submenu: offset=%v mode=%v", state.renderedContext.paragraphScroll.Offset, state.mode)
	}
}

func TestRenderedParagraphContextRejectsDismissedOrComposingAction(t *testing.T) {
	for _, test := range []struct {
		name  string
		stale func(*model)
	}{
		{"dismissed", func(state *model) { state.closeRenderedContextMenu() }},
		{"IME preedit", func(state *model) { state.rich.input.SetMarkedText("pin", text.Range{}) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "Alpha beta\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
			context := state.renderedContext
			test.stale(state)
			state.performRenderedContextParagraph(context, 1)
			if state.session.Current().Text() != source || state.mode != renderedMode {
				t.Fatalf("stale paragraph action changed source or mode: %q", state.session.Current().Text())
			}
		})
	}
}

func TestRenderedParagraphContextExplainsUnsafeNestedList(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- Parent\n  - Child\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	hit := contextMenuHit(t, driver, richInputID)
	if err := driver.ClickButton(hit.X+hit.Width/2, hit.Y+min(hit.Height/2, 24), gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open {
		t.Fatal("unsafe paragraph right click did not open the context menu")
	}
	for _, row := range driver.Snapshot().Hits {
		if row.ID == renderedContextItems.At(renderedContextParagraph) {
			if !row.Disabled || row.Bounds.Height != 26 ||
				row.Label != state.local("段落格式（需源码模式）", "Paragraph format (source mode)") ||
				row.Hint != state.local("请在源码模式修改", "Edit in source mode") {
				t.Fatalf("unsafe paragraph option did not keep a compact row and source-mode hint: %+v", row)
			}
			return
		}
	}
	t.Fatal("unsafe paragraph option is missing")
}

func TestRenderedParagraphContextRejectsUnsafeStructureAndStaleSelection(t *testing.T) {
	for _, test := range []struct {
		name, source string
		row          int
		selected     bool
	}{
		{"multiline paragraph", "Alpha\ncontinued\n", 0, false},
		{"nested list", "- Parent\n  - Child\n", 1, false},
		{"list parent with children", "- Parent\n  - Child\n", 0, false},
		{"list first sibling", "- First\n- Second\n", 0, false},
		{"list second sibling", "- First\n- Second\n", 1, false},
		{"cross-block selection", "First\n\nSecond\n", 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(test.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(test.row))
			if test.selected {
				if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
					t.Fatal(err)
				}
			}
			if state.rich.active && state.rich.input != nil {
				context := renderedContextMenu{target: richInputID, owner: state.rich.input}
				if state.renderedContextCanParagraph(context) {
					t.Fatal("unsafe structure passed paragraph safety check")
				}
			}
			id := richInputID
			if state.selection.active {
				id = renderedSelectionID
			}
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == id && hit.Bounds.Width > 0 && hit.Bounds.Height > 0 {
					if id == renderedSelectionID {
						openRenderedContextForTest(t, state, driver, id)
					} else if err := driver.ClickButton(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+min(hit.Bounds.Height/2, 24), gfx.PointerButtonSecondary); err != nil {
						t.Fatal(err)
					}
					break
				}
			}
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID == renderedContextItems.At(renderedContextParagraph) && !hit.Disabled {
					t.Fatal("unsafe structure offered enabled paragraph conversion")
				}
			}
			if state.session.Current().Text() != test.source || state.mode != renderedMode {
				t.Fatalf("right click changed source or mode: %q", state.session.Current().Text())
			}
		})
	}
	for _, target := range []gfx.ID{codeInputID, tableInputID} {
		state, driver := testDriver(t)
		state.session.Current().Replace("Alpha\n")
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		result := state.onRenderedContextPointer(gfx.PointerEvent{Target: target, Kind: gfx.PointerDown, Button: gfx.PointerButtonSecondary})
		if result.Handled || state.renderedContext.open {
			t.Fatalf("special block input %v opened paragraph context", target)
		}
	}

	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	openRenderedContextForTest(t, state, driver, richInputID)
	context := state.renderedContext
	state.rich.input.SetSelection(text.Range{Start: 0, End: 5})
	state.performRenderedContextAction(context, renderedContextParagraph)
	if got := state.session.Current().Text(); got != source || strings.Contains(got, "# ") {
		t.Fatalf("stale context formatted source: %q", got)
	}
}
