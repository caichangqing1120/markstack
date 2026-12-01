package main

import (
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/markdownsyntax"
)

func TestCenteredHeadingCanBecomeOtherParagraphKinds(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		command formatCommand
		want    string
	}{
		{"paragraph", cmdParagraph, "标题\n\n正文\n"},
		{"quote", cmdQuote, "> 标题\n\n正文\n"},
		{"bullet", cmdBullet, "- 标题\n\n正文\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("# 标题" + markdownsyntax.CenterHeadingMarker + "\n\n正文\n")
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.runFormat(scenario.command)
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode || state.session.Current().Text() != scenario.want || !state.rich.active || strings.Contains(state.rich.input.String(), markdownsyntax.CenterHeadingMarker) {
				t.Fatalf("converted heading: %q active=%v message=%q", state.session.Current().Text(), state.rich.active, state.message)
			}
		})
	}
}

func TestWrappedCenteredHeadingKeepsLastLineAndCaretCentered(t *testing.T) {
	state, driver := testDriver(t)
	value := strings.Repeat("测试标题 ", 19) + "末尾"
	state.session.Current().Replace("# " + value + markdownsyntax.CenterHeadingMarker + "\n\n正文\n")
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(state.rich.wrapRows) < 2 || len(state.rich.wrapOffsets) != len(state.rich.wrapRows) || state.preview.blocks[0].centerX != 0 {
		t.Fatalf("wrapped heading has no per-line center: rows=%d shifts=%v center=%v", len(state.rich.wrapRows), state.rich.wrapOffsets, state.preview.blocks[0].centerX)
	}
	last := state.rich.wrapRows[len(state.rich.wrapRows)-1]
	lastWidth := state.rich.wrapCanvas.TextWidthWeight(value[last.Start:last.End], state.rich.wrapSize, state.rich.wrapWeight)
	want := state.rich.rect.X + (state.rich.rect.Width+lastWidth)/2
	caret, ok := state.rich.CaretBounds()
	if !ok || math.Abs(float64(caret.X-want)) > 2 {
		t.Fatalf("last line caret X=%v want %v, row=%+v", caret.X, want, last)
	}
	if offset, ok := state.rich.OffsetAt(ui.Point{X: caret.X, Y: caret.Y + 3}); !ok || offset != len(value) {
		t.Fatalf("centered caret hit offset=%d, ok=%v", offset, ok)
	}
	clickID(t, driver, readModeID)
	if state.mode != readMode || state.session.Current().Text() != "# "+value+markdownsyntax.CenterHeadingMarker+"\n\n正文\n" {
		t.Fatal("reader changed source while centering wrapped heading")
	}
	column, width := state.markdownColumn(state.previewRect)
	readingCaret, ok := state.preview.blocks[0].view.CaretAt(len(value))
	if !ok || readingCaret.X < column+width/2 {
		t.Fatalf("wrapped reader line ends left of center: caret=%+v column=%v width=%v", readingCaret, column, width)
	}
}

func TestCenteredStyledHeadingKeepsCompositionUnderlineUnderText(t *testing.T) {
	state, driver := testDriver(t)
	state.dark = true
	source := "# before *word* after" + markdownsyntax.CenterHeadingMarker + "\n\nTail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(8, 10); err != nil {
		t.Fatal(err)
	}
	if err := driver.Compose("pin"); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.preview.blocks[0].centerX < 50 {
		t.Fatal("centered composition changed source or lost alignment")
	}
	var marked ui.Rect
	for _, label := range driver.Snapshot().Texts {
		if label.Value == "wpind" {
			marked = label.Bounds
		}
	}
	if marked.Width == 0 {
		t.Fatal("composing text was not painted")
	}
	color := ui.RGB(222, 222, 222)
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Bounds.Height == 1 && primitive.Color == color && primitive.Bounds.Y >= marked.Y && primitive.Bounds.Y <= marked.Y+marked.Height && primitive.Bounds.Width > 0 {
			if primitive.Bounds.X < marked.X-1 {
				t.Fatalf("composition underline starts before centered text: underline=%+v text=%+v", primitive.Bounds, marked)
			}
			return
		}
	}
	t.Fatal("centered heading composition underline missing")
}

func TestCenteredHeadingEnterCreatesFollowingParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# 标题" + markdownsyntax.CenterHeadingMarker + "\n\n正文\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("新段"); err != nil {
		t.Fatal(err)
	}
	want := "# 标题" + markdownsyntax.CenterHeadingMarker + "\n\n新段\n\n正文\n"
	if state.session.Current().Text() != want || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("Enter after centered heading: %q message=%q", state.session.Current().Text(), state.message)
	}
}

func TestCenteringHeadingWithClosingHashesPreservesVisibleTitle(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# 标题 #\n\n正文\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.runFormat(cmdHeadingCenter)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.Contains(got, markdownsyntax.CenterHeadingMarker+" #\n") || state.mode != renderedMode || renderedPlain(&state.parsed, 0) != "标题" || !state.rich.active {
		t.Fatalf("closing hashes changed heading: %q visible=%q", state.session.Current().Text(), renderedPlain(&state.parsed, 0))
	}
}

func TestCenteredHeadingWithClosingHashesCanBecomeParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# 标题 #\n\n正文\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.runFormat(cmdHeadingCenter)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "标题\n\n正文\n" || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("heading conversion leaked closing marker: %q", got)
	}
}
