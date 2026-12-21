package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestRenderedMixedWrappedCompositionCommitsOneLeaf(t *testing.T) {
	state, driver := testDriver(t)
	bold := strings.Repeat("boldword", 16)
	source := "prefix **" + bold + "** [link](https://example.invalid/stays)\n\nTail\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	caret, ok := state.rich.caretBoundsAt(len("prefix bo"), false)
	if !ok {
		t.Fatal("bold caret unavailable")
	}
	if err := driver.Click(caret.X+0.2, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode {
		t.Fatalf("preedit changed source: %q mode=%v", got, state.mode)
	}
	if err := driver.Type("拼音"); err != nil {
		t.Fatal(err)
	}
	want := "prefix **bo拼音" + bold[2:] + "** [link](https://example.invalid/stays)\n\nTail\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("mixed IME commit=%q mode=%v, want=%q", got, state.mode, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("mixed IME undo=%q", got)
	}
}

func TestRenderedMixedWrappedCrossLeafReplacementUsesCommandWithoutDataLoss(t *testing.T) {
	state, driver := testDriver(t)
	source := "before " + strings.Repeat("中", 44) + " **boldword** after *italicword* [link](https://example.invalid/stays) tail\n\nTail\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	visible := state.rich.input.String()
	from := utf8.RuneCountInString(visible[:strings.Index(visible, "boldword")])
	to := utf8.RuneCountInString(visible[:strings.Index(visible, "link")+len("li")])
	state.rich.input.MoveTo(from, false)
	state.rich.input.MoveTo(to, true)
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if state.rich.input == nil {
		t.Fatalf("cross-leaf rejection lost active input: mode=%v message=%q", state.mode, state.message)
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "X[nk](https://example.invalid/stays) tail\n\nTail\n") || state.mode != renderedMode {
		t.Fatalf("cross-leaf command=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatal("cross-leaf replacement did not undo atomically")
	}

	state.rich.input.MoveTo(from+2, false)
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "**bo新ldword**") || !strings.Contains(got, "[link](https://example.invalid/stays)") || state.message != "" {
		t.Fatalf("valid edit after rejection = %q, message=%q", got, state.message)
	}
}

func TestRenderedMixedWrappedCrossLeafCompositionDefersSourceUntilCommit(t *testing.T) {
	state, driver := testDriver(t)
	source := "before **boldword** after *italicword* [link](https://example.invalid/stays)\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	visible := state.rich.input.String()
	start := utf8.RuneCountInString(visible[:strings.Index(visible, "boldword")])
	end := utf8.RuneCountInString(visible[:strings.Index(visible, "link")+len("li")])
	state.rich.input.MoveTo(start, false)
	state.rich.input.MoveTo(end, true)
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if _, composing := state.rich.input.Composition(); !composing || state.session.Current().Text() != source {
		t.Fatal("cross-style preedit changed committed source")
	}
	if err := driver.Type("拼"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.Contains(got, "拼") || !strings.Contains(got, "https://example.invalid/stays") {
		t.Fatalf("cross-style commit=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatal("cross-style composition did not undo atomically")
	}

}

func TestRenderedMixedWrappedCrossStyleEditPreservesLinkAndHistory(t *testing.T) {
	state, driver := testDriver(t)
	prefix := "before " + strings.Repeat("中", 44) + " "
	source := prefix + "**boldword** after *italicword* [link](https://example.invalid/stays) tail\n\nTail\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	visible := state.rich.input.String()
	from := utf8.RuneCountInString(visible[:strings.Index(visible, "boldword")+len("bo")])
	to := utf8.RuneCountInString(visible[:strings.Index(visible, "italicword")+len("italic")])
	state.rich.input.MoveTo(from, false)
	state.rich.input.MoveTo(to, true)
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	want := prefix + "**bo**X*word* [link](https://example.invalid/stays) tail\n\nTail\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("cross-style edit=%q mode=%v active=%v, want=%q", got, state.mode, state.rich.active, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source || state.mode != renderedMode {
		t.Fatalf("cross-style undo=%q mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("cross-style redo=%q mode=%v", got, state.mode)
	}
	state.rich.resetRenderedInputHistory()

}

func TestRenderedSuccessiveCrossStyleEditsUndoAndRedoInOrder(t *testing.T) {
	state, driver := testDriver(t)
	source := "before **bold** after *italicword* [link](https://example.invalid/stays) tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	selectVisible := func(start, end int) {
		state.rich.input.MoveTo(utf8.RuneCountInString(state.rich.input.String()[:start]), false)
		state.rich.input.MoveTo(utf8.RuneCountInString(state.rich.input.String()[:end]), true)
	}
	value := state.rich.input.String()
	selectVisible(strings.Index(value, "bold"), strings.Index(value, "italicword")+len("italic"))
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	first := "before X*word* [link](https://example.invalid/stays) tail\n"
	if got := state.session.Current().Text(); got != first {
		t.Fatalf("first cross edit=%q", got)
	}
	value = state.rich.input.String()
	selectVisible(strings.Index(value, "X"), strings.Index(value, "word")+2)
	if err := driver.Type("Y"); err != nil {
		t.Fatal(err)
	}
	second := "before Y*rd* [link](https://example.invalid/stays) tail\n"
	if got := state.session.Current().Text(); got != second {
		t.Fatalf("second cross edit=%q", got)
	}
	for _, want := range []string{first, source} {
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want {
			t.Fatalf("cross undo=%q, want=%q", got, want)
		}
	}
	for _, want := range []string{first, second} {
		if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want {
			t.Fatalf("cross redo=%q, want=%q", got, want)
		}
	}
}

func TestRenderedCrossStyleThenSingleLeafHistoryStaysOrdered(t *testing.T) {
	state, driver := testDriver(t)
	source := "before **bold** after *italicword* [link](https://example.invalid/stays) tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	value := state.rich.input.String()
	from := utf8.RuneCountInString(value[:strings.Index(value, "bold")])
	to := utf8.RuneCountInString(value[:strings.Index(value, "italicword")+len("italic")])
	state.rich.input.MoveTo(from, false)
	state.rich.input.MoveTo(to, true)
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	first := "before X*word* [link](https://example.invalid/stays) tail\n"
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	second := "before X*word* [link](https://example.invalid/stays) tail新\n"
	if got := state.session.Current().Text(); got != second {
		t.Fatalf("mixed history=%q, want=%q", got, second)
	}
	for _, want := range []string{first, source} {
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want {
			t.Fatalf("mixed undo=%q, want=%q", got, want)
		}
	}
	for _, want := range []string{first, second} {
		if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want {
			t.Fatalf("mixed redo=%q, want=%q", got, want)
		}
	}
}

func TestRenderedCrossStyleCompositionCommitsWithoutChangingLink(t *testing.T) {
	state, driver := testDriver(t)
	source := "before **bold** after *italicword* [link](https://example.invalid/stays) tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	value := state.rich.input.String()
	from := utf8.RuneCountInString(value[:strings.Index(value, "bold")+len("bo")])
	to := utf8.RuneCountInString(value[:strings.Index(value, "italicword")+len("italic")])
	state.rich.input.MoveTo(from, false)
	state.rich.input.MoveTo(to, true)
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("cross-style preedit changed source=%q", got)
	}
	if err := driver.Type("拼音"); err != nil {
		t.Fatal(err)
	}
	want := "before **bo**拼音*word* [link](https://example.invalid/stays) tail\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("cross-style IME commit=%q mode=%v, want=%q", got, state.mode, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("cross-style IME undo=%q", got)
	}
}

func TestRenderedCrossStyleSavePreservesBOMCRLFAndOtherBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cross-style.md")
	source := "# Title\r\n\r\nbefore **bold** after *italicword* [link](https://example.invalid/stays) tail\r\n\r\n## Tail\r\n"
	if err := os.WriteFile(path, append([]byte{0xef, 0xbb, 0xbf}, source...), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	value := state.rich.input.String()
	from := utf8.RuneCountInString(value[:strings.Index(value, "bold")+len("bo")])
	to := utf8.RuneCountInString(value[:strings.Index(value, "italicword")+len("italic")])
	state.rich.input.MoveTo(from, false)
	state.rich.input.MoveTo(to, true)
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	want := "# Title\r\n\r\nbefore **bo**新*word* [link](https://example.invalid/stays) tail\r\n\r\n## Tail\r\n"
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, append([]byte{0xef, 0xbb, 0xbf}, want...)) || state.session.Current().Dirty() {
		t.Fatalf("cross-style save=%q dirty=%v err=%v", data, state.session.Current().Dirty(), err)
	}
}

func TestRenderedMixedInlineKeepsStyledSpansWhileFocused(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("before **bold** after\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	boldVisible := false
	for _, label := range driver.Snapshot().Texts {
		if label.Value == "bold" && label.Style.Weight >= gfx.WeightSemibold {
			boldVisible = true
		}
	}
	if !boldVisible {
		t.Fatal("active mixed paragraph lost its bold rendered span")
	}
	if state.rich.rect.Width == 0 || driver.Snapshot().Focused != richInputID {
		t.Fatal("styled text kept but native input lost focus")
	}
}

func TestRenderedMixedInlineClickPatchesOnlyBoldLeaf(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("before **bold** after\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	canvas := state.rich.wrapCanvas
	x := state.rich.wrapCache.x + canvas.TextWidthWeight("before ", 16, gfx.WeightRegular) + canvas.TextWidthWeight("bo", 16, gfx.WeightSemibold)
	if err := driver.Click(x, state.rich.wrapCache.y+8); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "before **bo新ld** after\n" || state.mode != renderedMode {
		t.Fatalf("mixed bold click mode=%v source=%q", state.mode, got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "before **bold** after\n" {
		t.Fatalf("mixed bold undo = %q", got)
	}
}

func TestRenderedMixedWholeSelectionCanReplaceStylesAndUndo(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("before **bold** after\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(7, false)
	state.rich.input.MoveTo(state.rich.input.RuneCount(), true)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "before X\n\nTail\n" || state.mode != renderedMode {
		t.Fatalf("cross-style replacement mode=%v source=%q", state.mode, got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "before **bold** after\n\nTail\n" {
		t.Fatalf("cross-style undo=%q", got)
	}
}

func TestRenderedInvalidLinkLabelRefusesWithoutSwitching(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("[label](https://example.com)\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	driver.SetClipboard("](/other)")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "[label](https://example.com)\n" || state.mode != renderedMode || state.message == "" {
		t.Fatalf("invalid link label mode=%v source=%q", state.mode, got)
	}
}

func TestRenderedStyledUndoRedoSharesSourceHistory(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("**bold**\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	for _, value := range []string{"A", "B"} {
		if err := driver.Type(value); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "**bold**\n" {
		t.Fatalf("styled coalesced undo = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "**boldAB**\n" {
		t.Fatalf("styled coalesced redo = %q", got)
	}
	clickID(t, driver, editModeID)
	clickID(t, driver, sourceID)
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "**bold**\n" {
		t.Fatalf("styled source undo = %q", got)
	}
}

func TestRenderedBoldCompositionKeepsMarkupUntilCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bold-ime.md")
	if err := os.WriteFile(path, []byte("\xef\xbb\xbf**文字**\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Dirty() || state.session.Current().Text() != "**文字**\r\n" {
		t.Fatalf("bold preedit changed document: %q", state.session.Current().Text())
	}
	if err := driver.Type("拼音"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "**文字拼音**\r\n" {
		t.Fatalf("bold commit = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "**文字**\r\n" || state.session.Current().Dirty() {
		t.Fatalf("bold undo = %q dirty=%v", got, state.session.Current().Dirty())
	}
}

func TestRenderedSingleBoldKeepsActiveWeight(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("**bold**\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	snapshot := driver.Snapshot()
	for i, hit := range snapshot.Hits {
		if hit.ID == richInputID {
			text, _ := snapshot.HitTextAt(i)
			if text.Weight != gfx.WeightBold {
				t.Fatalf("active bold weight=%v", text.Weight)
			}
			return
		}
	}
	t.Fatal("active bold input is missing")
}

func TestRenderedBlockAccessibilityActivationFocusesInput(t *testing.T) {
	state := newModel()
	state.session.Current().Replace("# Title\n\nBody\n")
	state.mode = renderedMode
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	canvas.BeginEventPass(renderedRows.At(1), gfx.ClickInfo{})
	state.paint(&canvas, ui.Size{Width: 1200, Height: 780})
	canvas.EndEventPass()
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if !state.rich.active || state.rich.block.Visible != "Body" || driver.Snapshot().Focused != richInputID {
		t.Fatalf("accessibility activation: active=%v focused=%v", state.rich.active, driver.Snapshot().Focused)
	}
}

func TestRenderedHeadingListAndUndo(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		row  int
		want string
	}{
		{"heading", "# 标题\n\n段落\n", 0, "# 标题续\n\n段落\n"},
		{"list", "- first\n- second\n", 1, "- first\n- second续\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(test.body)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(test.row))
			if err := driver.Type("续"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != test.want {
				t.Fatalf("source = %q, want %q", got, test.want)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != test.body {
				t.Fatalf("rendered undo = %q", got)
			}
		})
	}
}
