package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRenderedDraggedSelectionRightClickOnLastGlyphKeepsCut(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha beta\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	start, ok := state.rich.caretBoundsAt(6, false)
	if !ok {
		t.Fatal("missing selection start caret")
	}
	end, ok := state.rich.caretBoundsAt(10, false)
	if !ok {
		t.Fatal("missing selection end caret")
	}
	y := start.Y + start.Height/2
	if err := driver.Press(start.X, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(end.X, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(end.X, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if got := state.rich.input.Selection(); got != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("mouse drag selected %+v, want beta", got)
	}
	last, ok := state.rich.caretBoundsAt(9, false)
	if !ok || end.X <= last.X {
		t.Fatalf("missing last glyph geometry: last=%+v end=%+v", last, end)
	}
	point := gfx.Point{X: last.X + (end.X-last.X)*0.75, Y: y}
	if offset, ok := state.rich.offsetAt(point); !ok || offset != len("Alpha beta") {
		t.Fatalf("fixture right click should map to selection end, got %d (ok=%v)", offset, ok)
	}
	if err := driver.Press(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if got := state.rich.input.Selection(); got != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("right click within painted last glyph collapsed selection: %+v", got)
	}
	if !state.renderedContext.open || driver.TextMenu() != nil {
		t.Fatal("selected rendered text did not open the cross-platform context menu")
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCut))
	if got := state.session.Current().Text(); got != "Alpha \n" || driver.Clipboard() != "beta" || state.mode != renderedMode {
		t.Fatalf("Cut after mouse drag = %q, clipboard=%q, mode=%v", got, driver.Clipboard(), state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("Cut undo = %q, %v", state.session.Current().Text(), err)
	}
}

func TestRenderedStyledSelectionRightClickOnLastGlyphKeepsCopy(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Alpha **beta**\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.rich.wrapCache.mixed || state.rich.input == nil || state.rich.input.String() != "Alpha beta" {
		t.Fatalf("fixture needs editable mixed text, got mixed=%v value=%q", state.rich.wrapCache.mixed, state.rich.input.String())
	}
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	last, lastOK := state.rich.caretBoundsAt(9, false)
	end, endOK := state.rich.caretBoundsAt(10, false)
	if !lastOK || !endOK || end.X <= last.X {
		t.Fatalf("missing styled last glyph geometry: last=%+v end=%+v", last, end)
	}
	point := gfx.Point{X: last.X + (end.X-last.X)*0.75, Y: last.Y + last.Height/2}
	if offset, ok := state.rich.offsetAt(point); !ok || offset != len("Alpha beta") {
		t.Fatalf("fixture right click should map to styled selection end, got %d (ok=%v)", offset, ok)
	}
	if err := driver.Press(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if got := state.rich.input.Selection(); got != (text.Range{Start: 6, End: 10}) {
		t.Fatalf("right click on painted styled glyph collapsed selection: %+v", got)
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCopy))
	if driver.Clipboard() != "beta" || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("styled Copy changed source or clipboard: source=%q clipboard=%q", state.session.Current().Text(), driver.Clipboard())
	}
}

func TestRenderedSelectionRightClickInBlankDoesNotCutOldText(t *testing.T) {
	for _, source := range []string{"Alpha beta\n", "Alpha **beta**\n", "Alpha ==beta==\n"} {
		t.Run(source, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			end, ok := state.rich.caretBoundsAt(10, false)
			if !ok {
				t.Fatal("missing last caret")
			}
			point := gfx.Point{X: end.X + 80, Y: end.Y + end.Height/2}
			if err := driver.Press(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if got := state.rich.input.Selection(); got.Start != got.End {
				t.Fatalf("right click in blank kept stale selection: %+v", got)
			}
			if err := driver.ChooseTextMenu(app.TextMenuCut); err == nil {
				t.Fatal("blank-area menu offered Cut of old selection")
			}
			if state.session.Current().Text() != source || state.mode != renderedMode {
				t.Fatalf("blank-area right click changed source or mode: %q", state.session.Current().Text())
			}
		})
	}
}

func TestRenderedWrappedLastGlyphRightClickKeepsSelection(t *testing.T) {
	state, driver := testDriver(t)
	const tail = "beta"
	const sourcePrefix = "Alpha "
	source := strings.Repeat(sourcePrefix, 40) + tail + "\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if len(state.rich.wrapCache.rows) < 2 {
		t.Fatalf("fixture needs wrapped text, got %d rows", len(state.rich.wrapCache.rows))
	}
	value := state.rich.input.String()
	start := len([]rune(value)) - len(tail)
	end := start + len(tail)
	if err := driver.SelectText(start, end); err != nil {
		t.Fatal(err)
	}
	lastCaret, lastOK := state.rich.caretBoundsAt(len(value)-1, false)
	endCaret, endOK := state.rich.caretBoundsAt(len(value), false)
	if !lastOK || !endOK || endCaret.X <= lastCaret.X || endCaret.Y != lastCaret.Y {
		t.Fatalf("last wrapped glyph geometry = %+v, %+v", lastCaret, endCaret)
	}
	point := gfx.Point{X: lastCaret.X + (endCaret.X-lastCaret.X)*0.75, Y: lastCaret.Y + lastCaret.Height/2}
	if err := driver.Press(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if got := state.rich.input.Selection(); got != (text.Range{Start: start, End: end}) {
		t.Fatalf("right click on wrapped last glyph collapsed selection: %+v", got)
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCopy))
	if driver.Clipboard() != tail || state.session.Current().Text() != source {
		t.Fatalf("wrapped Copy = clipboard %q, source %q", driver.Clipboard(), state.session.Current().Text())
	}
}

func TestRenderedExtendedStyleLastGlyphRightClickKeepsSelection(t *testing.T) {
	for _, source := range []string{"Alpha ==beta==\n", "Alpha <u>beta</u>\n", "Alpha ^beta^\n", "Alpha ~beta~\n"} {
		t.Run(source, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if !state.rich.wrapCache.mixed || !state.preview.blocks[0].technicalEditable || state.rich.input.String() != "Alpha beta" {
				t.Fatalf("fixture needs editable extended style, mixed=%v technical=%v value=%q", state.rich.wrapCache.mixed, state.preview.blocks[0].technicalEditable, state.rich.input.String())
			}
			if err := driver.SelectText(6, 10); err != nil {
				t.Fatal(err)
			}
			last, lastOK := state.rich.caretBoundsAt(9, false)
			end, endOK := state.rich.caretBoundsAt(10, false)
			if !lastOK || !endOK || end.X <= last.X {
				t.Fatalf("missing extended style last glyph geometry: %+v, %+v", last, end)
			}
			point := gfx.Point{X: last.X + (end.X-last.X)*0.75, Y: last.Y + last.Height/2}
			if err := driver.Press(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			if got := state.rich.input.Selection(); got != (text.Range{Start: 6, End: 10}) {
				t.Fatalf("right click on painted extended style collapsed selection: %+v", got)
			}
			clickID(t, driver, renderedContextItems.At(renderedContextCopy))
			if driver.Clipboard() != "beta" || state.session.Current().Text() != source {
				t.Fatalf("extended style Copy = clipboard %q, source %q", driver.Clipboard(), state.session.Current().Text())
			}
		})
	}
}
