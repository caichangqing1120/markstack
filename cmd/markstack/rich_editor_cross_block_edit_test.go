package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedShiftDownCopiesAndCutsAcrossEditableBlocks(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.selection.active {
		t.Fatalf("shift-down did not create a rendered selection: mode=%v", state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "\nBody" {
		t.Fatalf("copied visible text = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n" || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("cross-block cut = %q mode=%v active=%v", got, state.mode, state.rich.active)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n" || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("cross-block undo = %q mode=%v active=%v", got, state.mode, state.rich.active)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n" || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("cross-block redo = %q mode=%v active=%v", got, state.mode, state.rich.active)
	}
}

func TestRenderedShiftSelectionCopiesAndCutsWholeReadOnlyBlock(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\n```go\ncode\n```\n\nBody\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active {
		t.Fatal("read-only code block cannot be selected for copying")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "\ncode" {
		t.Fatalf("read-only visible copy = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(state.session.Current().Text(), "```") || state.mode != renderedMode {
		t.Fatal("whole readonly block was not cut")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source || !state.selection.active {
		t.Fatal("whole card cut Undo")
	}
}

func TestRenderedCopyAcrossFormattedParagraphAndTable(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\n**bold** text\n\n| A | B |\n|---|---|\n| 1 | 2 |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	for range 2 {
		if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "\nbold text\nA\tB\n1\t2" {
		t.Fatalf("formatted/table copy = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		t.Fatal(err)
	}
	after := state.session.Current().Text()
	if strings.TrimRight(after, "\r\n") != "# Title" || state.mode != renderedMode {
		t.Fatalf("whole table cut: %q", after)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatal("cross-table cut Undo lost source bytes")
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil || state.session.Current().Text() != after {
		t.Fatal("cross-table cut Redo lost source bytes")
	}
}

func TestRenderedPasteReplacesEditableSelectionAndCanUndo(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\nBody\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard(" plus")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title plus\n" || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("cross-block paste = %q mode=%v active=%v", got, state.mode, state.rich.active)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("paste undo = %q", got)
	}
}

func TestRenderedCrossBlockPlainMergeKeepsEditingAndHistory(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\nBody\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard(" plus")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title plus\n" || state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Title plus" || driver.Snapshot().Focused != richInputID {
		t.Fatalf("plain merge did not keep rendered focus: %q mode=%v active=%v focus=%v", got, state.mode, state.rich.active, driver.Snapshot().Focused)
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title plus!\n" {
		t.Fatalf("typing after plain merge=%q", got)
	}
	for _, want := range []string{"# Title plus\n", source} {
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || driver.Snapshot().Focused != richInputID {
			t.Fatalf("rendered Undo=%q mode=%v active=%v focus=%v, want %q", got, state.mode, state.rich.active, driver.Snapshot().Focused, want)
		}
	}
	for _, want := range []string{"# Title plus\n", "# Title plus!\n"} {
		if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active || driver.Snapshot().Focused != richInputID {
			t.Fatalf("rendered Redo=%q mode=%v active=%v focus=%v, want %q", got, state.mode, state.rich.active, driver.Snapshot().Focused, want)
		}
	}
	if err := driver.Type("?"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title plus!?\n" {
		t.Fatalf("typing after structural Redo used stale caret: %q", got)
	}
}

func TestRenderedCrossBlockUndoThenNewTypingDiscardsStructuralRedo(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\nBody\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard(" plus")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode {
		t.Fatalf("structural Undo=%q mode=%v", got, state.mode)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	want := "# TitleX\n\nBody\n"
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("new branch=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("new branch Undo=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("new branch Redo=%q mode=%v active=%v", got, state.mode, state.rich.active)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("obsolete structural Redo reappeared: %q", got)
	}
}

func TestRenderedCrossBlockPlainMergeKeepsBOMCRLFThroughHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain-merge.md")
	source := []byte("\xef\xbb\xbf# 标题\r\n\r\n正文\r\n")
	if err := os.WriteFile(path, source, 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("续")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	want := []byte("\xef\xbb\xbf# 标题续\r\n")
	for _, step := range []struct {
		shortcut rune
		bytes    []byte
	}{
		{0, want},
		{'z', source},
		{'y', want},
	} {
		if step.shortcut != 0 {
			if _, err := driver.ShortcutChord(primaryModifier(), step.shortcut); err != nil {
				t.Fatal(err)
			}
		}
		if state.mode != renderedMode || !state.rich.active || driver.Snapshot().Focused != richInputID {
			t.Fatalf("history step %q left rendered editor: mode=%v active=%v focus=%v", step.shortcut, state.mode, state.rich.active, driver.Snapshot().Focused)
		}
		if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, step.bytes) {
			t.Fatalf("history step %q saved %q, want %q, err=%v", step.shortcut, data, step.bytes, err)
		}
	}
}

func TestRenderedStructuralAndLocalRedoKeepCaretBeforeLongSuffix(t *testing.T) {
	state, driver := testDriver(t)
	paragraph := strings.Repeat("长段落保留的尾文。", 8)
	source := "# Title\n\n" + paragraph + "\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	caret, ok := state.preview.blocks[1].view.CaretAt(len("长"))
	if !ok {
		t.Fatal("no caret inside long paragraph")
	}
	startX, startY := state.rich.rect.X+300, state.rich.rect.Y+15
	targetY := caret.Y + caret.Height/2
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(caret.X, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(caret.X, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.selection.editable || state.selection.lastOffset != len("长") {
		t.Fatalf("partial plain selection=%+v", state.selection)
	}
	driver.SetClipboard("续")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("structural and local Undo=%q", got)
	}
	for range 2 {
		if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Type("?"); err != nil {
		t.Fatal(err)
	}
	if got, want := state.session.Current().Text(), "# Title续!?"+paragraph[len("长"):]+"\n"; got != want || state.mode != renderedMode {
		t.Fatalf("typing after nested Redo=%q mode=%v, want %q", got, state.mode, want)
	}
}

func TestRenderedPasteRefusesReadOnlySelection(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\n```go\ncode\n```\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("unsafe")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode || !state.selection.active {
		t.Fatal("paste rewrote a read-only code block")
	}
}

func TestRenderedCrossBlockMultilinePasteSavesBOMCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crlf.md")
	source := []byte("\xef\xbb\xbf# 标题\r\n\r\n正文\r\n\r\n尾段\r\n")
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
	driver.SetClipboard("新\n行")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	current := state.session.Current()
	want := []byte("\xef\xbb\xbf# 标题\r\n\r\n新\r\n行\r\n\r\n尾段\r\n")
	if state.mode != renderedMode || !current.Dirty() || !current.Editor.CanUndo() {
		t.Fatalf("paste did not create one edit: %q", current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("CRLF paste %q want %q %v", got, want, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if current.Text() != string(source[3:]) {
		t.Fatal("paste Undo lost original bytes")
	}

}

func TestRenderedNewlineKeepsCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "enter.md")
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
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.virtual {
		t.Fatalf("Enter left rendered mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if got := state.session.Current().Text(); got != "# 标题\r\n\r\n正文\r\n\r\n\r\n" {
		t.Fatalf("rendered Enter mixed line endings: %q", got)
	}
	if err := driver.Type("新段"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	want := []byte("\xef\xbb\xbf# 标题\r\n\r\n正文\r\n\r\n新段\r\n")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("rendered Enter save = %q, want %q, err=%v", got, want, err)
	}
}

func TestRenderedEnterAtBlockEndCreatesEditableParagraph(t *testing.T) {
	path := filepath.Join(t.TempDir(), "enter-rendered.md")
	source := []byte("# Title\n\nBody\n")
	if err := os.WriteFile(path, source, 0644); err != nil {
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
	if state.mode != renderedMode || !state.rich.active || !state.rich.virtual || state.session.Current().Text() != "# Title\n\nBody\n\n\n" {
		t.Fatalf("rendered Enter mode=%v virtual=%v source=%q", state.mode, state.rich.virtual, state.session.Current().Text())
	}
	if err := driver.Type("Next"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\nNext\n" || state.mode != renderedMode {
		t.Fatalf("typing new paragraph mode=%v source=%q", state.mode, got)
	}
	if err := driver.Resize(1202, 780); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\nNext!\n" {
		t.Fatalf("continued input duplicated paragraph: %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\n\n" || state.mode != renderedMode {
		t.Fatalf("undo new paragraph mode=%v source=%q", state.mode, got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\nNext!\n" {
		t.Fatalf("redo paragraph source=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n" {
		t.Fatalf("undo Enter source=%q", got)
	}
}

func TestRenderedEnterWithoutFinalNewlineStaysRendered(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Body")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.virtual || state.session.Current().Text() != "Body\n\n" {
		t.Fatalf("new paragraph without final newline: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if err := driver.Type("Next"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "Body\n\nNext" {
		t.Fatalf("new paragraph rewrote final newline policy: %q", got)
	}
}

func TestRenderedEnterBetweenParagraphsKeepsFollowingBlock(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.virtual || state.session.Current().Text() != "# Title\n\nBody\n\n\n\nTail\n" {
		t.Fatalf("inserting between paragraphs: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if err := driver.Type("Next"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody\n\nNext\n\nTail\n" || state.mode != renderedMode {
		t.Fatalf("inserted paragraph affected next block: mode=%v source=%q", state.mode, got)
	}
	if err := driver.Resize(1202, 780); err != nil {
		t.Fatal(err)
	}
	tailY := state.previewRect.Y + 46 - state.previewScroll + state.preview.blocks[3].top
	if state.rich.rect.Width <= 0 || state.rich.rect.Y+state.rich.rect.Height > tailY {
		t.Fatalf("new paragraph is not laid out ahead of Tail: editor=%+v tail=%+v", state.rich.rect, state.preview.blocks[3])
	}
}

func TestRenderedEnterAgainAfterTypingParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Body\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("Next"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.virtual || state.session.Current().Text() != "Body\n\nNext\n\n\n" {
		t.Fatalf("second Enter left rendered mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if err := driver.Type("Third"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "Body\n\nNext\n\nThird\n" {
		t.Fatalf("second new paragraph source=%q", got)
	}
	for _, want := range []string{"Body\n\nNext\n\n\n", "Body\n\nNext\n", "Body\n\n\n", "Body\n"} {
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want {
			t.Fatalf("undo across paragraphs = %q, want %q", got, want)
		}
	}
}
