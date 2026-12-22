package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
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
	if len(state.rich.wrapCache.rows) < 2 || len(state.rich.wrapCache.offsets) != len(state.rich.wrapCache.rows) || state.preview.blocks[0].centerX != 0 {
		t.Fatalf("wrapped heading has no per-line center: rows=%d shifts=%v center=%v", len(state.rich.wrapCache.rows), state.rich.wrapCache.offsets, state.preview.blocks[0].centerX)
	}
	last := state.rich.wrapCache.rows[len(state.rich.wrapCache.rows)-1]
	lastWidth := state.rich.wrapCanvas.TextWidthWeight(value[last.Start:last.End], state.rich.wrapSize, state.rich.wrapCache.weight)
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

func TestCenteredHeadingEnterInsideKeepsMarkerOnLeft(t *testing.T) {
	for _, closing := range []string{"", " #"} {
		t.Run("closing="+closing, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("# TitleText" + markdownsyntax.CenterHeadingMarker + closing + "\n\nTail\n")
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.rich.input.MoveTo(5, false)
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type("New"); err != nil {
				t.Fatal(err)
			}
			want := "# Title" + markdownsyntax.CenterHeadingMarker + closing + "\n\nNewText\n\nTail\n"
			if state.mode != renderedMode || state.session.Current().Text() != want || !state.rich.active || state.rich.input.String() != "NewText" {
				t.Fatalf("split centered heading: %q message=%q", state.session.Current().Text(), state.message)
			}
		})
	}
}

func TestCenteredHeadingBackspaceJoinsFollowingParagraph(t *testing.T) {
	for _, closing := range []string{"", " #"} {
		t.Run("closing="+closing, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace("# Title" + markdownsyntax.CenterHeadingMarker + closing + "\n\nBody\n")
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(1))
			state.rich.input.MoveTo(0, false)
			if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
				t.Fatal(err)
			}
			want := "# TitleBody" + markdownsyntax.CenterHeadingMarker + closing + "\n"
			if state.mode != renderedMode || state.session.Current().Text() != want || !state.rich.active || state.rich.input.String() != "TitleBody" {
				t.Fatalf("merge centered heading: %q message=%q", state.session.Current().Text(), state.message)
			}
		})
	}
}

func TestCenteredHeadingSplitAndMergeSaveReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "center.md")
	source := "\xef\xbb\xbf# TitleText" + markdownsyntax.CenterHeadingMarker + " #\r\n\r\nTail\r\n"
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(5, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("New"); err != nil {
		t.Fatal(err)
	}
	want := "\xef\xbb\xbf# Title" + markdownsyntax.CenterHeadingMarker + " #\r\n\r\nNewText\r\n\r\nTail\r\n"
	if got := state.session.Current().Text(); got != want[3:] {
		t.Fatalf("split source = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, []byte(want)) {
		t.Fatalf("saved split = %q, err=%v", saved, err)
	}
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	want = "\xef\xbb\xbf# TitleNewText" + markdownsyntax.CenterHeadingMarker + " #\r\n\r\nTail\r\n"
	if got := state.session.Current().Text(); got != want[3:] {
		t.Fatalf("merged source = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, []byte(want)) {
		t.Fatalf("saved merge = %q, err=%v", saved, err)
	}
	state.openFile(path)
	if state.session.Current().Text() != want[3:] || state.mode != renderedMode {
		t.Fatal("reopen lost heading style or left rendered mode")
	}
}

func TestCenteredStyledHeadingSplitKeepsInlineFormatting(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# **TitleText**" + markdownsyntax.CenterHeadingMarker + "\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(5, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	want := "# **Title**" + markdownsyntax.CenterHeadingMarker + "\n\n**Text**\n\nTail\n"
	if state.mode != renderedMode || state.session.Current().Text() != want || !state.rich.active || state.rich.input.String() != "Text" {
		t.Fatalf("split styled heading = %q message=%q", state.session.Current().Text(), state.message)
	}
}

func TestCenteredHeadingSplitBeforeDuplicateParagraph(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# TitleText" + markdownsyntax.CenterHeadingMarker + "\n\nText\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(5, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	want := "# Title" + markdownsyntax.CenterHeadingMarker + "\n\nText\n\nText\n"
	if state.mode != renderedMode || state.session.Current().Text() != want || !state.rich.active || state.rich.input.String() != "Text" {
		t.Fatalf("duplicate paragraph split = %q message=%q", state.session.Current().Text(), state.message)
	}
}

func TestCenteredHeadingKeepsRelativeLinkClickable(t *testing.T) {
	root := t.TempDir()
	mainPath := filepath.Join(root, "main.md")
	otherPath := filepath.Join(root, "other.md")
	if err := os.WriteFile(otherPath, []byte("# Destination\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, leading := range []string{"", "\u00a0\u00a0"} {
		if err := os.WriteFile(mainPath, []byte("# "+leading+"[Other](other.md)"+markdownsyntax.CenterHeadingMarker+"\n\nBody\n"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []gfx.ID{readModeID, renderedModeID} {
			state, driver := testDriver(t)
			state.session.Root = root
			if !state.openFile(mainPath) {
				t.Fatal(state.message)
			}
			clickID(t, driver, mode)
			linkFound := false
			for _, hit := range driver.Snapshot().Hits {
				if hit.Role == gfx.RoleLink && strings.TrimSpace(hit.Label) == "Other" {
					linkFound = true
					if mode == renderedModeID {
						m3PrimaryClick(t, driver, hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2)
					} else {
						clickID(t, driver, hit.ID)
					}
					break
				}
			}
			if !linkFound || state.session.Current().Path != otherPath {
				t.Fatalf("mode %v leading %q relative heading link: found=%v path=%q message=%q", mode, leading, linkFound, state.session.Current().Path, state.message)
			}
		}
	}
}

func TestCenterHeadingAfterLeadingSpacesKeepsActiveCaret(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# 标题\n\n正文\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	for range 2 {
		if err := driver.Type(" "); err != nil {
			t.Fatal(err)
		}
	}
	beforeCaret := state.rich.input.Caret()
	runParagraphMenuItemForTest(t, state, driver, paragraphItems.At(30))
	want := "# \u00a0\u00a0标题" + markdownsyntax.CenterHeadingMarker + "\n\n正文\n"
	if state.mode != renderedMode || state.session.Current().Text() != want || !state.rich.active || state.rich.input == nil ||
		state.rich.input.Caret() != beforeCaret || state.rich.input.String() != "\u00a0\u00a0标题" {
		t.Fatalf("centering spaced heading lost editor: source=%q caret=%d message=%q", state.session.Current().Text(), beforeCaret, state.message)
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
	if got := state.session.Current().Text(); !strings.Contains(got, markdownsyntax.CenterHeadingMarker+" #\n") || state.mode != renderedMode || markdownview.Plain(&state.parsed, 0) != "标题" || !state.rich.active {
		t.Fatalf("closing hashes changed heading: %q visible=%q", state.session.Current().Text(), markdownview.Plain(&state.parsed, 0))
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
