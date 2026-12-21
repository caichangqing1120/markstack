package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedEnterInsidePlainParagraphStaysRendered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "split.md")
	if err := os.WriteFile(path, []byte("\xef\xbb\xbf# Title\r\n\r\nBodyText\r\n\r\nTail\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.MoveTo(4, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Text" || state.rich.input.Caret() != 0 {
		t.Fatalf("split paragraph mode=%v active=%v source=%q", state.mode, state.rich.active, state.session.Current().Text())
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	want := []byte("\xef\xbb\xbf# Title\r\n\r\nBody\r\n\r\n新Text\r\n\r\nTail\r\n")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("split save = %q, want %q, err=%v", got, want, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\r\n\r\nBody\r\n\r\nText\r\n\r\nTail\r\n" {
		t.Fatalf("undo right paragraph = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\r\n\r\nBodyText\r\n\r\nTail\r\n" {
		t.Fatalf("undo split = %q", got)
	}
}

func TestRenderedEnterInsideParagraphAllowsHeadingOnRight(t *testing.T) {
	state, driver := testDriver(t)
	const source = "Body# Heading\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(4, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.active || state.session.Current().Text() != "Body\n\n# Heading\n" {
		t.Fatalf("syntax split mode=%v source=%q", state.mode, state.session.Current().Text())
	}
}

func TestRenderedEnterInsideParagraphWithArrowKeys(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBodyText\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	for range 4 {
		if err := driver.Key(gfx.KeyLeft, 0); err != nil {
			t.Fatal(err)
		}
	}
	if caret := state.rich.input.Caret(); caret != 4 {
		t.Fatalf("arrow keys left caret at %d", caret)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); state.mode != renderedMode || got != "# Title\n\nBody\n\nText\n" {
		t.Fatalf("keyboard split mode=%v source=%q", state.mode, got)
	}
}

func TestRenderedEnterAfterHeadingCreatesPlainParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.virtual || state.session.Current().Text() != "# Title\n\n\n\nBody\n" {
		t.Fatalf("heading Enter mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if err := driver.Type("Intro"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nIntro\n\nBody\n" {
		t.Fatalf("heading to paragraph source=%q", got)
	}
}

func TestRenderedEnterInsideHeadingCreatesPlainRightParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# TitleText\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(5, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Text" {
		t.Fatalf("heading split mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if err := driver.Type("New"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nNewText\n" {
		t.Fatalf("heading split source=%q", got)
	}
}

func TestRenderedBackspaceAtParagraphStartMergesPlainBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "merge.md")
	if err := os.WriteFile(path, []byte("\xef\xbb\xbf# Title\r\n\r\nBody\r\n\r\nTail\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(2))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "BodyTail" || state.rich.input.Caret() != 4 {
		t.Fatalf("merge mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	want := []byte("\xef\xbb\xbf# Title\r\n\r\nBodyTail\r\n")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("merged save = %q, want %q, err=%v", got, want, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\r\n\r\nBody\r\n\r\nTail\r\n" {
		t.Fatalf("undo merge source=%q", got)
	}
}

func TestRenderedBackspaceInEmptyParagraphReturnsToPreviousBlock(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.virtual {
		t.Fatal("Enter did not create an empty editable paragraph")
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\nTail\n" || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Body" || state.rich.input.Caret() != 4 {
		t.Fatalf("backspace empty paragraph mode=%v source=%q", state.mode, got)
	}
}

func TestRenderedBackspaceAtParagraphStartCanJoinHeading(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "TitleBody" || state.session.Current().Text() != "# TitleBody\n" {
		t.Fatalf("heading merge mode=%v source=%q", state.mode, state.session.Current().Text())
	}
}

func TestRenderedBackspacePreservesFormattedPreviousBlock(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("**bold**\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "**bold**Tail\n" || state.mode != renderedMode {
		t.Fatalf("formatted predecessor mutated: mode=%v source=%q", state.mode, got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != "**bold**\n\nTail\n" {
		t.Fatal("merge Undo lost original source")
	}
}
func TestRenderedUnorderedListEnterCreatesEditableNextItem(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- one\n- two\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.virtual || state.session.Current().Text() != "- one\n- two\n- \n" {
		t.Fatalf("list Enter mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if err := driver.Type("three"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- one\n- two\n- three\n" || state.mode != renderedMode {
		t.Fatalf("new list item mode=%v source=%q", state.mode, got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- one\n- two\n- \n" {
		t.Fatalf("undo list input = %q", got)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- one\n- two\n" || state.mode != renderedMode {
		t.Fatalf("delete empty list item mode=%v source=%q", state.mode, got)
	}
}

func TestRenderedListEnterBetweenItemsPreservesCRLFAndFollowingItem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.md")
	if err := os.WriteFile(path, []byte("\xef\xbb\xbf* one\r\n* two\r\n* three\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.virtual || state.rich.rect.Width == 0 || state.session.Current().Text() != "* one\r\n* two\r\n* \r\n* three\r\n" {
		t.Fatalf("middle list Enter mode=%v rect=%+v source=%q", state.mode, state.rich.rect, state.session.Current().Text())
	}
	if err := driver.Type("new"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	want := []byte("\xef\xbb\xbf* one\r\n* two\r\n* new\r\n* three\r\n")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("middle list save = %q, want %q, err=%v", got, want, err)
	}
}

func TestRenderedEnterInEmptyParagraphDoesNotInsertAtDocumentStart(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	for range 2 {
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\n\n\n" || state.mode != renderedMode || !state.rich.virtual {
		t.Fatalf("empty paragraph Enter mode=%v source=%q", state.mode, got)
	}
	if err := driver.Type("Next"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\n\nNext\n" {
		t.Fatalf("after empty paragraph Enter = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\n\n" || !state.rich.virtual {
		t.Fatalf("backspace second empty paragraph = %q", got)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n" || state.mode != renderedMode || state.rich.virtual {
		t.Fatalf("backspace first empty paragraph mode=%v source=%q", state.mode, got)
	}
}

func TestRenderedEnterInEmptyListItemExitsList(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- one\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- one\n\n\n" || state.mode != renderedMode || !state.rich.virtual {
		t.Fatalf("exit list mode=%v source=%q", state.mode, got)
	}
	if err := driver.Type("Body"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- one\n\nBody\n" || state.mode != renderedMode {
		t.Fatalf("paragraph after list = %q mode=%v", got, state.mode)
	}
}

func TestRenderedEmptyListExitAndBackspaceInMiddlePreserveLaterItem(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- one\n- two\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	for range 2 {
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
	}
	if got := state.session.Current().Text(); got != "- one\n\n\n- two\n" || state.mode != renderedMode {
		t.Fatalf("middle list exit mode=%v source=%q", state.mode, got)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- one\n- \n- two\n" || !state.rich.virtual {
		t.Fatalf("restore empty list item source=%q", got)
	}
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- one\n- two\n" || state.mode != renderedMode {
		t.Fatalf("restore original list source=%q mode=%v", got, state.mode)
	}
}

func TestRenderedEmptyListExitInMiddleAcceptsParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- one\n- two\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	for range 2 {
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Type("Body"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- one\n\nBody\n- two\n" || state.mode != renderedMode {
		t.Fatalf("paragraph amid list mode=%v source=%q", state.mode, got)
	}
}

func TestRenderedOrderedListEnterIncrementsNumberAndDrawsMarker(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("8. one\n9. two\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "8. one\n9. two\n10. \n" || state.mode != renderedMode || !state.rich.virtual {
		t.Fatalf("ordered Enter mode=%v source=%q", state.mode, got)
	}
	if !hasText(driver, "10.") {
		t.Fatal("empty ordered item did not show number 10")
	}
	if err := driver.Type("three"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "8. one\n9. two\n10. three\n" || !hasText(driver, "10.") {
		t.Fatalf("ordered item input = %q", got)
	}
}

func TestRenderedTaskCheckboxAndLabelStayNativeAndUndoable(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\n- [ ] Task\n- [x] Done\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, taskChecks.At(1))
	if got := state.session.Current().Text(); got != "# Title\n\n- [x] Task\n- [x] Done\n" || state.mode != renderedMode {
		t.Fatalf("task toggle mode=%v source=%q", state.mode, got)
	}
	clickID(t, driver, renderedRows.At(1))
	if !state.rich.active || state.mode != renderedMode {
		t.Fatal("task label did not activate native rendered input")
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\n- [x] TaskX\n- [x] Done\n" {
		t.Fatalf("task label edit = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\n- [x] Task\n- [x] Done\n" {
		t.Fatalf("task label undo = %q", got)
	}
}

func TestRenderedTaskToggleKeepsActiveLabelFocus(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("- [ ] Task\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	clickID(t, driver, taskChecks.At(0))
	if driver.Snapshot().Focused != richInputID {
		t.Fatalf("checkbox stole active label focus: %v", driver.Snapshot().Focused)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "- [x] TaskX\n" {
		t.Fatalf("task input after checkbox = %q", got)
	}
}

func TestRenderedCompositionCannotStartCrossBlockSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Compose("pinyin"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if state.selection.active || state.session.Current().Text() != "# Title\n\nBody\n" {
		t.Fatal("cross-block selection committed unfinished IME input")
	}
}

func TestRenderedShiftUpCopiesVisibleText(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyUp, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "Title\nBody" {
		t.Fatalf("reverse selection copied %q", got)
	}
}

func TestRenderedCrossBlockCutUndoRestoresBOMCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preserve.md")
	source := []byte("\xef\xbb\xbf# 标题\r\n\r\n正文\r\n")
	if err := os.WriteFile(path, source, 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, source) || state.session.Current().Dirty() {
		t.Fatalf("cut/undo/save changed source: %q dirty=%v err=%v", got, state.session.Current().Dirty(), err)
	}
}

func TestRenderedEscapeClearsSelectionWithoutChangingSource(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\nBody\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.selection.active || state.mode != renderedMode || state.session.Current().Text() != source {
		t.Fatalf("Escape kept a selection or modified source: %+v", state.selection)
	}
}

func TestRenderedShiftClickUsesVisibleTargetOffset(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	x, _ := state.markdownColumn(state.previewRect)
	y := state.previewRect.Y + 46 + state.preview.blocks[1].top + 12
	if err := driver.KeyDown(gfx.KeyShiftLeft, ""); err != nil {
		t.Fatal(err)
	}
	if err := driver.Click(x+2, y); err != nil {
		t.Fatal(err)
	}
	if err := driver.KeyUp(gfx.KeyShiftLeft, ""); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active {
		t.Fatal("Shift-click did not create a rendered selection")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "\n" {
		t.Fatalf("Shift-click copied %q, want only the paragraph boundary", got)
	}
}
