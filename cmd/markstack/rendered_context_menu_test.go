package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedLocalSelectionRightClickOpensContextMenu(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	point := selectedRichTextPoint(t, state, driver)
	if err := driver.Press(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if got := state.rich.input.Selection(); got != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("right click collapsed selection: %+v", got)
	}
	if driver.TextMenu() != nil || !state.renderedContext.open {
		t.Fatal("right click on selected text did not open rendered context menu")
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCut))
	if got := state.session.Current().Text(); got != "Alpha \n" || driver.Clipboard() != "beta" || state.mode != renderedMode {
		t.Fatalf("menu Cut changed selection incorrectly: %q clipboard=%q mode=%v", got, driver.Clipboard(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("menu Cut undo = %q, %v", state.session.Current().Text(), err)
	}
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("gamma")
	point = selectedRichTextPoint(t, state, driver)
	if err := driver.Press(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedContextItems.At(renderedContextPaste))
	if state.session.Current().Text() != "Alpha gamma\n" {
		t.Fatalf("menu Paste = %q", state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("menu Paste undo = %q, %v", state.session.Current().Text(), err)
	}
}

func TestRenderedContextCopyMarkdownConsumesMenuPress(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- [ ] Task\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(0, 4); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	hit := contextMenuHit(t, driver, renderedContextItems.At(renderedContextCopyMarkdown))
	x, y := hit.X+hit.Width/2, hit.Y+hit.Height/2
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open || state.rich.input.Selection() != (text.Range{Start: 0, End: 4}) || state.rich.index != 0 {
		t.Fatalf("menu press reached underlying document: menu=%v, selection=%+v, index=%d", state.renderedContext.open, state.rich.input.Selection(), state.rich.index)
	}
	if err := driver.Release(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open || driver.Clipboard() != "- [ ] Task" || state.session.Current().Text() != "- [ ] Task\n\nTail\n" || state.mode != renderedMode {
		t.Fatalf("copy Markdown menu action: open=%v, clipboard=%q, source=%q, mode=%v", state.renderedContext.open, driver.Clipboard(), state.session.Current().Text(), state.mode)
	}
}

func TestRenderedNativeContextMenuDisablesUncommittedComposition(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	hit := contextMenuHit(t, driver, richInputID)
	if err := driver.Press(hit.X+hit.Width/2, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	for _, item := range driver.TextMenu() {
		if item.Command != app.TextMenuNone && !item.Disabled {
			t.Fatalf("IME composition offered menu action %+v", item)
		}
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("right click during preedit changed source or mode: %q", state.session.Current().Text())
	}
}

func TestRenderedCrossBlockSelectionRightClickShowsActions(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Alpha\n\nBeta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || state.selection.visible == "" {
		t.Fatalf("fixture did not select rendered document: %+v", state.selection)
	}
	point := selectedContextPoint(t, state, driver)
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, state.local("复制", "Copy")) || !state.selection.active || state.mode != renderedMode {
		t.Fatalf("right click on cross-block selection did not keep selection and show actions: point=%+v hits=%+v selection=%+v menu=%+v", point, state.renderedContext.selectionHits, state.selection, state.renderedContext)
	}
}

func TestRenderedCrossBlockContextMenuRequiresSelectedPoint(t *testing.T) {
	for _, name := range []string{"blank beside selected text", "unselected paragraph"} {
		t.Run(name, func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "First\n\nSecond\n\nThird\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(3, false)
			if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			if !state.selection.active || !state.selection.editable || state.selection.last != 1 {
				t.Fatalf("fixture needs partial cross-block selection: %+v", state.selection)
			}
			hit := contextMenuHit(t, driver, renderedSelectionID)
			x, y := hit.X+hit.Width-15, hit.Y+12
			if name == "unselected paragraph" {
				x = hit.X + 40
				y = state.previewRect.Y + previewTopInset - state.previewScroll + state.preview.blocks[2].top + 12
			} else {
				y = state.previewRect.Y + previewTopInset - state.previewScroll + state.preview.blocks[1].top + 12
			}
			if !contains(hit, gfx.Point{X: x, Y: y}) {
				t.Fatalf("fixture click (%v, %v) missed broad selection hit %+v", x, y, hit)
			}
			if err := driver.ClickButton(x, y, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if state.renderedContext.open {
				clickID(t, driver, renderedContextItems.At(renderedContextCut))
				t.Fatal("right click outside selected text opened stale Cut action")
			}
			if state.session.Current().Text() != source || state.mode != renderedMode {
				t.Fatalf("right click outside selection changed source or mode: %q", state.session.Current().Text())
			}
		})
	}
}

func TestRenderedCrossBlockContextMenuCopyAndSelectAll(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\nSecond\n\nThird\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || !state.selection.editable || state.selection.last >= len(state.parsed.Blocks)-1 {
		t.Fatalf("fixture needs a partial editable selection: %+v", state.selection)
	}
	selected := state.selection.visible
	openRenderedContextForTest(t, state, driver, renderedSelectionID)
	clickID(t, driver, renderedContextItems.At(renderedContextCopy))
	if driver.Clipboard() != selected || state.session.Current().Text() != source || !state.selection.active || state.mode != renderedMode {
		t.Fatalf("menu Copy = %q, source=%q, selection=%+v", driver.Clipboard(), state.session.Current().Text(), state.selection)
	}
	openRenderedContextForTest(t, state, driver, renderedSelectionID)
	clickID(t, driver, renderedContextItems.At(renderedContextSelectAll))
	if !state.selection.active || state.selection.first != 0 || state.selection.last != len(state.parsed.Blocks)-1 || !strings.Contains(state.selection.visible, "Third") {
		t.Fatalf("menu Select All did not expand partial selection: %+v", state.selection)
	}
}

func TestRenderedCrossBlockContextMenuUsesSafeEditAndUndo(t *testing.T) {
	for _, action := range []int{renderedContextCut, renderedContextPaste} {
		t.Run(map[int]string{renderedContextCut: "cut", renderedContextPaste: "paste"}[action], func(t *testing.T) {
			state, driver := testDriver(t)
			const source = "First\n\nSecond\n\nThird\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(3, false)
			if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			if !state.selection.active || !state.selection.editable || !state.renderedSelectionEditSafe(state.selection, "") {
				t.Fatalf("fixture needs a safely editable cross-block selection: %+v", state.selection)
			}
			selected := state.selection.visible
			if action == renderedContextPaste {
				driver.SetClipboard("X")
			}
			openRenderedContextForTest(t, state, driver, renderedSelectionID)
			clickID(t, driver, renderedContextItems.At(action))
			if state.mode != renderedMode || state.session.Current().Text() == source {
				t.Fatalf("menu action %d did not edit safely: %q, message=%q", action, state.session.Current().Text(), state.message)
			}
			if action == renderedContextCut && driver.Clipboard() != selected {
				t.Fatalf("menu Cut copied %q, want %q", driver.Clipboard(), selected)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
				t.Fatalf("menu action %d undo = %q, %v", action, state.session.Current().Text(), err)
			}
		})
	}
}

func TestRenderedContextMenuAllowsWholeCardCutAndProtectsReplacement(t *testing.T) {
	state, driver := testDriver(t)
	const source = "# Heading\n\n```go\nbody\n```\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	for range 2 {
		if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
			t.Fatal(err)
		}
	}
	if !state.selection.active || state.selection.editable {
		t.Fatalf("fixture needs a read-only cross-block selection: %+v", state.selection)
	}
	openRenderedContextForTest(t, state, driver, renderedSelectionID)
	for _, action := range []int{renderedContextCut, renderedContextPaste} {
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == renderedContextItems.At(action) && hit.Disabled != (action == renderedContextPaste) {
				t.Fatalf("whole-card action %d disabled=%v", action, hit.Disabled)
			}
		}
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCopy))
	if driver.Clipboard() != state.selection.visible || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("read-only Copy changed source or selection: %q", state.session.Current().Text())
	}
}

func TestRenderedContextMenuCutAndPasteBothSupportWholeParagraphs(t *testing.T) {
	state, driver := testDriver(t)
	const source = "First\n\nSecond\n\nThird\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	selection := state.selection
	if !selection.active || !selection.editable || !state.renderedSelectionEditSafe(selection, "") || !state.renderedSelectionEditSafe(selection, "X") {
		t.Fatalf("fixture needs a paste-only safe selection: %+v", selection)
	}
	driver.SetClipboard("X")
	openRenderedContextForTest(t, state, driver, renderedSelectionID)
	for _, hit := range driver.Snapshot().Hits {
		switch hit.ID {
		case renderedContextItems.At(renderedContextCut):
			if hit.Disabled {
				t.Fatal("whole-paragraph Cut should be enabled")
			}
		case renderedContextItems.At(renderedContextPaste):
			if hit.Disabled {
				t.Fatal("safe replacement Paste should be enabled")
			}
		}
	}
	clickID(t, driver, renderedContextItems.At(renderedContextPaste))
	if state.mode != renderedMode || state.session.Current().Text() == source || !strings.Contains(state.session.Current().Text(), "X") {
		t.Fatalf("paste-only context action failed: %q, message=%q", state.session.Current().Text(), state.message)
	}
}

func TestRenderedLinuxContextFallbackKeepsLocalSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	if driver.TextMenu() != nil || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) {
		t.Fatal("canvas fallback opened native menu or lost local selection")
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCopy))
	if driver.Clipboard() != "beta" || state.session.Current().Text() != source {
		t.Fatalf("fallback Copy = %q, source=%q", driver.Clipboard(), state.session.Current().Text())
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextCut))
	if driver.Clipboard() != "beta" || state.session.Current().Text() != "Alpha \n" || state.mode != renderedMode {
		t.Fatalf("fallback Cut = %q, source=%q", driver.Clipboard(), state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("fallback Cut undo = %q, %v", state.session.Current().Text(), err)
	}
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("gamma")
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextPaste))
	if state.session.Current().Text() != "Alpha gamma\n" || state.mode != renderedMode {
		t.Fatalf("fallback Paste = %q", state.session.Current().Text())
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextSelectAll))
	// Select All is document-wide: the block editor closes and the whole
	// rendered document becomes the selection.
	if state.rich.active || !state.selection.active || state.selection.visible != "Alpha gamma" {
		t.Fatalf("fallback Select All = active:%v selection:%+v", state.rich.active, state.selection)
	}
}

func TestRenderedContextEscapeKeepsSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) {
		t.Fatal("Escape dismissed context menu but lost selection")
	}
}

func TestRenderedContextOutsideClickKeepsSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	state.session.Current().Replace("Alpha beta\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	openRenderedContextForTest(t, state, driver, richInputID)
	if err := driver.Click(2, 2); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open || state.rich.input.Selection() != (text.Range{Start: 6, End: 10}) {
		t.Fatal("outside press dismissed context menu but lost selection")
	}
}

func TestRenderedCrossBlockContextMenuRejectsEmptyPreedit(t *testing.T) {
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
		t.Fatalf("fixture needs safe cross-block selection: %+v", state.selection)
	}
	openRenderedContextForTest(t, state, driver, renderedSelectionID)
	current := state.session.Current()
	current.Editor.SetMarkedText("", text.Range{})
	if !current.Composing() || current.Text() != source {
		t.Fatal("fixture needs unchanged source with active empty preedit")
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCut))
	if current.Text() != source || state.mode != renderedMode || !state.selection.active {
		t.Fatalf("context Cut during empty preedit changed source or selection: %q", current.Text())
	}
}

func TestRenderedContextMenuCannotEditUncommittedComposition(t *testing.T) {
	state, driver := testDriver(t)
	state.renderedContext.nativeTextMenu = false
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	hit := contextMenuHit(t, driver, richInputID)
	if err := driver.ClickButton(hit.X+hit.Width/2, hit.Y+hit.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.renderedContext.open || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("context menu edited uncommitted composition: open=%v source=%q", state.renderedContext.open, state.session.Current().Text())
	}
}

func selectedRichTextPoint(t *testing.T, state *model, driver *app.Driver) gfx.Point {
	t.Helper()
	selection := state.rich.input.Selection()
	if selection.Start >= selection.End {
		t.Fatalf("expected local text selection: %+v", selection)
	}
	value := state.rich.input.String()
	start, startOK := state.rich.caretBoundsAt(byteOffsetOfRune(value, selection.Start), false)
	end, endOK := state.rich.caretBoundsAt(byteOffsetOfRune(value, selection.End), false)
	if !startOK || !endOK || start.Y != end.Y || start.X >= end.X {
		t.Fatalf("selected text has no single-line hit area: start=%+v end=%+v", start, end)
	}
	point := gfx.Point{X: (start.X + end.X) / 2, Y: start.Y + start.Height/2}
	if !contains(contextMenuHit(t, driver, richInputID), point) {
		t.Fatalf("selected text point %+v is outside rich input", point)
	}
	return point
}

func selectedContextPoint(t *testing.T, state *model, driver *app.Driver) gfx.Point {
	t.Helper()
	hit := contextMenuHit(t, driver, renderedSelectionID)
	for _, selected := range state.renderedContext.selectionHits {
		point := gfx.Point{X: selected.X + selected.Width/2, Y: selected.Y + selected.Height/2}
		if contains(hit, point) && state.renderedContext.containsSelection(state.previewRect, point) {
			return point
		}
	}
	t.Fatalf("no visible selection rectangle inside selection hit: %+v", state.renderedContext.selectionHits)
	return gfx.Point{}
}

func openRenderedContextForTest(t *testing.T, state *model, driver *app.Driver, id gfx.ID) {
	t.Helper()
	hit := contextMenuHit(t, driver, id)
	point := gfx.Point{X: hit.X + hit.Width/2, Y: hit.Y + min(hit.Height/2, 24)}
	if id == renderedSelectionID {
		point = selectedContextPoint(t, state, driver)
	} else if id == richInputID && state.rich.input != nil && state.rich.input.Selection().Start != state.rich.input.Selection().End {
		point = selectedRichTextPoint(t, state, driver)
	}
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if contextMenuHit(t, driver, renderedContextItems.At(renderedContextSelectAll)).Width == 0 {
		t.Fatal("rendered context menu did not open")
	}
}

func contextMenuHit(t *testing.T, driver *app.Driver, id gfx.ID) gfx.Rect {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == id {
			return hit.Bounds
		}
	}
	t.Fatalf("missing hit %v", id)
	return gfx.Rect{}
}
