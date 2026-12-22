package main

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
)

func TestMCInlineFormatCrossBoundaryUndo(t *testing.T) {
	state, driver := testDriver(t)
	const src = "ab **cd** ef\n\nTail\n"
	state.session.Current().Replace(src)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.SetSelection(text.Range{Start: 1, End: 4})
	state.runFormat(cmdBold)
	if got := state.session.Current().Text(); got != "a**b cd** ef\n\nTail\n" {
		t.Fatalf("%q message=%s", got, state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != src {
		t.Fatal("format was not atomic")
	}
}
func TestMCLinkAcrossExistingBoundary(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("ab **cd** ef\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.SetSelection(text.Range{Start: 1, End: 4})
	state.openLinkEditor()
	state.chrome.linkInput.Editor = text.NewEditor("https://new.test")
	state.applyLinkBlock()
	if got := state.session.Current().Text(); got != "a[b **c**](https://new.test)**d** ef\n" {
		t.Fatalf("%q message=%s", got, state.message)
	}
}
func TestMCInlineComposingFormatLeavesSource(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("ab **cd** ef\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	before := state.session.Current().Text()
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "pin"})
	state.runFormat(cmdBold)
	if state.session.Current().Text() != before || !strings.Contains(state.rich.input.String(), "pin") {
		t.Fatal("format touched preedit")
	}
}

func TestMCRevealKeepsSourceOffsetsAndFreezesIME(t *testing.T) {
	state, driver := testDriver(t)
	const src = "###### title\n\nTail\n"
	state.session.Current().Replace(src)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	state.refreshInlineReveal()
	if state.rich.revealState.active == nil || state.rich.input.String() != "###### title" {
		t.Fatalf("prefix not expanded %q", state.rich.input.String())
	}
	before, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok || before.Head != 7 {
		t.Fatalf("caret moved %+v", before)
	}
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "pin"})
	old := state.rich.revealState.active
	state.refreshInlineReveal()
	if state.rich.revealState.active != old || state.session.Current().Text() != src {
		t.Fatal("composition changed reveal/source")
	}
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
	state.refreshInlineReveal()
	after, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok || after != before {
		t.Fatalf("cancel moved source selection %+v", after)
	}
}
func TestMCHeadingTaskLeadingSpacesAndAtomicUndo(t *testing.T) {
	for _, src := range []string{"###### title\r\n\r\nTail\r\n", "- [ ] title\r\n\r\nTail\r\n"} {
		t.Run(src, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(src)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(0, false)
			state.refreshInlineReveal()
			if state.rich.revealState.active == nil {
				t.Fatal("prefix not expanded")
			}
			at := strings.Index(state.rich.input.String(), "title")
			state.rich.input.MoveTo(at, false)
			state.onRenderedTextEvent(app.TextEvent{Kind: app.TextInsert, Text: " "})
			want := strings.Replace(src, "title", " title", 1)
			if state.session.Current().Text() != want {
				t.Fatalf("%q message=%s", state.session.Current().Text(), state.message)
			}
			state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
			if state.session.Current().Text() != src {
				t.Fatalf("undo %q", state.session.Current().Text())
			}
		})
	}
}

func TestMCRevealNativeTypingAtHeadingEnd(t *testing.T) {
	state, driver := testDriver(t)
	const src = "# Title\r\n\r\nTail\r\n"
	state.session.Current().Replace(src)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# TitleX\r\n\r\nTail\r\n" {
		t.Fatalf("got=%q input=%q source=%q message=%s active=%v", got, state.rich.input.String(), state.rich.source, state.message, state.rich.active)
	}
}

func TestMCSourceMarkerLocationRevealsInnermostAndFreezesIME(t *testing.T) {
	state, driver := testDriver(t)
	const src = "one **two *three* four** end\n"
	state.session.Current().Replace(src)
	clickID(t, driver, renderedModeID)
	at := strings.Index(src, "*three")
	if !state.focusMarkdownInlineSource(at, at) || state.rich.revealState.active == nil {
		t.Fatalf("marker did not open in text flow active=%v location=%+v block=%+v projection=%+v", state.rich.active, state.sourceLocation, markdownedit.Parse([]byte(src))[0], markdownedit.BuildInlineReveal(src, markdownedit.Parse([]byte(src))[0], markdownedit.ParseInlines([]byte(src)), at))
	}
	if got := state.rich.input.String(); got != "one two *three* four end" {
		t.Fatalf("revealed %q", got)
	}
	before, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok || before.Head != at {
		t.Fatalf("source offset moved %+v", before)
	}
	old := state.rich.revealState.active
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "pin"})
	state.refreshInlineReveal()
	if state.rich.revealState.active != old || state.session.Current().Text() != src {
		t.Fatal("preedit changed source/reveal")
	}
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	state.refreshInlineReveal()
	if state.rich.revealState.active != nil || strings.Contains(state.rich.input.String(), "*") {
		t.Fatalf("collapse %q", state.rich.input.String())
	}
}

func TestMCRevealIMEPaintKeepsUTF8Labels(t *testing.T) {
	state, driver := testDriver(t)
	const src = "**ab**\n"
	state.session.Current().Replace(src)
	clickID(t, driver, renderedModeID)
	if !state.focusMarkdownInlineSource(0, 0) || state.rich.revealState.active == nil {
		t.Fatal("reveal")
	}
	state.rich.input.MoveTo(4, false)
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "中"})
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, label := range driver.Snapshot().Texts {
		if !utf8.ValidString(label.Value) {
			t.Fatalf("invalid preedit label %q", label.Value)
		}
	}
	if state.session.Current().Text() != src {
		t.Fatal("preedit persisted")
	}
}

func TestMCRevealUndoRestoresExactMarkerCaret(t *testing.T) {
	state, driver := testDriver(t)
	const src = "**ab**\n"
	state.session.Current().Replace(src)
	clickID(t, driver, renderedModeID)
	if !state.focusMarkdownInlineSource(0, 0) || state.rich.revealState.active == nil {
		t.Fatal("reveal")
	}
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextInsert, Text: "X"})
	if got := state.session.Current().Text(); got != "X**ab**\n" {
		t.Fatalf("insert %q", got)
	}
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo})
	sel, ok := state.markdownCommandSelection(app.TextEvent{})
	if !ok || sel.Anchor != 0 || sel.Head != 0 || state.session.Current().Text() != src {
		t.Fatalf("undo source caret %+v source=%q", sel, state.session.Current().Text())
	}
}

func TestMCRevealCollapseAnchorsCaretVisualLine(t *testing.T) {
	state, driver := testDriver(t)
	src := strings.Repeat("word ", 40) + "**target** " + strings.TrimSuffix(strings.Repeat("tail ", 80), " ") + "\n"
	state.session.Current().Replace(src)
	clickID(t, driver, renderedModeID)
	at := strings.Index(src, "**target")
	if !state.focusMarkdownInlineSource(at, at) || state.rich.revealState.active == nil {
		t.Fatal("reveal")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.previewScroll = 80
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	target := at + len("**target** ") + 4
	p := state.rich.revealState.active
	v := p.ViewAt(target)
	state.rich.input.MoveTo(utf8.RuneCountInString(p.Value[:v]), false)
	before, ok := state.rich.CaretBounds()
	if !ok {
		t.Fatal("no caret")
	}
	state.refreshInlineReveal()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	after, ok := state.rich.CaretBounds()
	sel, valid := state.markdownCommandSelection(app.TextEvent{})
	if !ok || !valid || sel.Head != target || math.Abs(float64(before.Y-after.Y)) > 1 {
		t.Fatalf("anchor before=%+v after=%+v sourceSel=%+v target=%d scroll=%v", before, after, sel, target, state.previewScroll)
	}
}
