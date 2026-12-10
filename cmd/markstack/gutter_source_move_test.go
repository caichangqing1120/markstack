package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

func commandListSpan(source string) markdownedit.Span {
	for _, node := range markdownedit.ParseSnapshot([]byte(source)).Skeleton {
		if node.Kind == "List" {
			return node.Span
		}
	}
	return markdownedit.Span{}
}

func TestGutterSourceMoveCommandCommitsMixedEOLSubtreeOnce(t *testing.T) {
	state, driver := testDriver(t)
	source := "- parent\n  - child\r\n    - grand\n- sibling\n\nTail"
	current := state.session.Current()
	current.Replace(source)
	current.Editor.ClearHistory()
	clickID(t, driver, renderedModeID)
	span := commandListSpan(source)
	move := command.MoveBlockUnit([]byte(source), 2, command.BlockDropTarget{BeforeByte: span.End, ListSpan: span}, "\n")
	applyMarkdownCommandWithSelection(state, editing.TextSelection(2, 2), move, false)
	want := "- sibling\n- parent\n  - child\r\n    - grand\n\nTail"
	if current.Text() != want {
		t.Fatalf("UI source transaction ignored or altered bytes: %q, %s", current.Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if current.Text() != source || current.Editor.CanUndo() {
		t.Fatalf("UI move split Undo: %q", current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if current.Text() != want {
		t.Fatalf("UI Redo lost subtree: %q", current.Text())
	}
}

func TestGutterSourceMoveRejectsStaleMixedAndMalformedTransactions(t *testing.T) {
	for _, kind := range []string{"stale", "both channels", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			state, driver := testDriver(t)
			source := "- first\n- last"
			current := state.session.Current()
			current.Replace(source)
			current.Editor.ClearHistory()
			clickID(t, driver, renderedModeID)
			span := commandListSpan(source)
			move := command.MoveBlockUnit([]byte(source), 2, command.BlockDropTarget{BeforeByte: span.End, ListSpan: span}, "\n")
			switch kind {
			case "stale":
				current.Editor.Insert("changed")
			case "both channels":
				move.Patches = []command.Patch{{Start: 0, End: 0, Text: "bad"}}
			case "malformed":
				move.SourceEdits[0].Fragments = []editing.SourceFragment{{Start: 0, End: 999}}
			}
			previous, selection := current.Text(), current.Editor.Selection()
			canUndo := current.Editor.CanUndo()
			applyMarkdownCommandWithSelection(state, editing.TextSelection(0, 0), move, false)
			if current.Text() != previous || current.Editor.Selection() != selection || current.Editor.CanUndo() != canUndo {
				t.Fatalf("invalid UI transaction changed source/selection/history: %q", current.Text())
			}
		})
	}
}

func TestGutterSourceMoveDownSkipsDescendantRows(t *testing.T) {
	state, driver := testDriver(t)
	source := "+ parent\n  - child\r\n    * grand\n+ sibling\n\nTail"
	current := state.session.Current()
	current.Replace(source)
	current.Editor.ClearHistory()
	clickID(t, driver, renderedModeID)
	if !moveRenderedBlockBy(state, 0, 1) {
		t.Fatalf("parent down tried to drop into a child: %s", state.message)
	}
	want := "+ sibling\n+ parent\n  - child\r\n    * grand\n\nTail"
	if current.Text() != want {
		t.Fatalf("gutter moved incomplete subtree: %q", current.Text())
	}
	current.Editor.Undo()
	if current.Text() != source || current.Editor.CanUndo() {
		t.Fatal("menu move was not one Undo")
	}
}

func TestGutterSourceMoveUpSkipsPreviousSiblingDescendantRows(t *testing.T) {
	state, driver := testDriver(t)
	source := "+ first\n  - child\r\n    * grand\n+ second\n\nTail"
	current := state.session.Current()
	current.Replace(source)
	current.Editor.ClearHistory()
	clickID(t, driver, renderedModeID)
	row := -1
	for index, block := range state.parsed.Blocks {
		if strings.Contains(source[block.Start:block.End], "second") {
			row = index
			break
		}
	}
	if row < 0 || !moveRenderedBlockBy(state, row, -1) {
		t.Fatalf("parent up did not find the complete previous sibling: %s", state.message)
	}
	want := "+ second\n+ first\n  - child\r\n    * grand\n\nTail"
	if current.Text() != want {
		t.Fatalf("Move Up inserted the item into a preceding descendant: %q", current.Text())
	}
	current.Editor.Undo()
	if current.Text() != source || current.Editor.CanUndo() {
		t.Fatal("upward menu move was not one Undo")
	}
}

func TestGutterSourceDragEscapeCancelsWithoutMenuClickOrSourceChange(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	source := "- parent\n  - child\n- sibling\n\nTail"
	state.session.Current().ResetCleanContent("drag.md", source)
	clickID(t, driver, renderedModeID)
	state.gutter.hoverBlock = 0
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	grip := m12Hit(t, driver, gutterHandleIDs.At(0)).Bounds
	x, y := grip.X+grip.Width/2, grip.Y+grip.Height/2
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(x+90, y+100); err != nil {
		t.Fatal(err)
	}
	if !state.gutter.dragging || !state.gutter.dragMoved {
		t.Fatal("gutter did not enter active drag")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.gutter.dragging {
		t.Fatal("Escape did not cancel gutter drag")
	}
	if err := driver.Release(x+90, y+100, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.session.Current().Dirty() || state.session.Current().Editor.CanUndo() || state.gutter.menuOpen {
		t.Fatalf("cancelled drag changed content/history or opened menu: %q", state.session.Current().Text())
	}
	if strings.Contains(state.message, "source") {
		t.Fatalf("cancelling drag surfaced a source error: %s", state.message)
	}
}

func beginGutterDragForTest(t *testing.T, state *model, driver *app.Driver, row int) (float32, float32) {
	t.Helper()
	state.gutter.hoverBlock = row
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	grip := m12Hit(t, driver, gutterHandleIDs.At(row)).Bounds
	x, y := grip.X+grip.Width/2, grip.Y+grip.Height/2
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	return x, y
}

func TestGutterSourceDragCommitsToExplicitTaskListTail(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	source := "- ordinary\n\n# Gap\n\n+ [x] task"
	state.session.Current().ResetCleanContent("drag.md", source)
	clickID(t, driver, renderedModeID)
	x, _ := beginGutterDragForTest(t, state, driver, 0)
	target := m12Hit(t, driver, renderedRows.At(2)).Bounds
	y := target.Y + target.Height - 2
	if err := driver.Move(x+90, y); err != nil {
		t.Fatal(err)
	}
	if !state.gutter.dragAfter || state.gutter.dragTarget != 2 {
		t.Fatalf("wrong tail slot: %+v", state.gutter)
	}
	if err := driver.Release(x+90, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	want := "# Gap\n\n+ [x] task\n+ [ ] ordinary"
	if state.session.Current().Text() != want {
		t.Fatalf("drag missed task tail: %q, %s", state.session.Current().Text(), state.message)
	}
	state.session.Current().Editor.Undo()
	if state.session.Current().Text() != source || state.session.Current().Editor.CanUndo() {
		t.Fatal("pointer drag was not atomic")
	}
}

func TestGutterSourceDragDoesNotDiscardDraftTypedAfterPointerDown(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	source := "```go\nold\n```\n\nTail"
	state.session.Current().ResetCleanContent("drag.md", source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.codeBlock.active {
		t.Fatal("code input not active")
	}
	x, _ := beginGutterDragForTest(t, state, driver, 0)
	target := m12Hit(t, driver, renderedRows.At(1)).Bounds
	y := target.Y + target.Height - 2
	if err := driver.Move(x+90, y); err != nil {
		t.Fatal(err)
	}
	state.codeBlock.input.MoveTo(0, false)
	state.codeBlock.input.MoveTo(state.codeBlock.input.RuneCount(), true)
	state.codeBlock.input.Insert("new draft")
	if err := driver.Release(x+90, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	want := "```go\nnew draft\n```\n\nTail"
	if state.session.Current().Text() != want {
		t.Fatalf("drag discarded draft or reordered a stale baseline: %q", state.session.Current().Text())
	}
}

func TestGutterSourceDragCancelsIfDocumentChangesBeforeRelease(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	source := "- first\n- last"
	current := state.session.Current()
	current.ResetCleanContent("drag.md", source)
	clickID(t, driver, renderedModeID)
	x, y := beginGutterDragForTest(t, state, driver, 0)
	if err := driver.Move(x+90, y+80); err != nil {
		t.Fatal(err)
	}
	current.Editor.Insert("changed")
	changed := current.Text()
	if err := driver.Release(x+90, y+80, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if current.Text() != changed || state.gutter.dragging || state.gutter.menuOpen {
		t.Fatalf("stale drag changed source: %q", current.Text())
	}
}
