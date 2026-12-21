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

func TestRenderedUndoDoesNotReappearInSourceHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.md")
	if err := os.WriteFile(path, []byte("# Title\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editModeID)
	clickID(t, driver, sourceID)
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n" {
		t.Fatalf("second undo resurrected an already undone edit: %q", got)
	}
}

func TestRenderedCoalescedUndoRedoSharesSourceHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coalesced.md")
	if err := os.WriteFile(path, []byte("# Title\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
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
	if got := state.session.Current().Text(); got != "# Title\n" {
		t.Fatalf("coalesced undo = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# TitleAB\n" {
		t.Fatalf("coalesced redo = %q rich=%q applied=%d undone=%d canRedo=%v sourceCanRedo=%v message=%q", got, state.rich.input.String(), 0, 0, state.rich.input.CanRedo(), state.session.Current().Editor.CanRedo(), state.message)
	}
	clickID(t, driver, editModeID)
	clickID(t, driver, sourceID)
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n" {
		t.Fatalf("source history after rich redo = %q", got)
	}
}

func TestRenderedUndoDoesNotCrossEarlierSourceEdit(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, sourceID)
	if err := driver.Type("# Title\n"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n" {
		t.Fatalf("undo reached an earlier source edit: %q", got)
	}
}

func TestRenderedUndoCanRevertPreviousSourceEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source-first.md")
	if err := os.WriteFile(path, []byte("# Title\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, sourceID)
	if err := driver.SelectText(7, 7); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n" || state.session.Current().Dirty() {
		t.Fatalf("rendered undo missed prior source edit: %q dirty=%v", got, state.session.Current().Dirty())
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# TitleX\n" || !state.session.Current().Dirty() {
		t.Fatalf("rendered redo missed prior source edit: %q dirty=%v", got, state.session.Current().Dirty())
	}
}

func TestRenderedUndoKeepsViewWhenPriorBlockStructureChanges(t *testing.T) {
	state, driver := testDriver(t)
	clickID(t, driver, sourceID)
	if err := driver.Type("# First\n\n# Second\n"); err != nil {
		t.Fatal(err)
	}
	if err := driver.SelectText(0, 9); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type(""); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Second\n" {
		t.Fatalf("setup removed wrong block: %q", got)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# First\n\n# Second\n" || state.mode != renderedMode || driver.Snapshot().Focused == sourceID || !state.rich.active && state.sourceLocation == nil {
		t.Fatalf("structural undo mode=%v source=%q", state.mode, got)
	}
}

func TestRenderedUnsupportedBlockKeepsViewAndSource(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Heading\n\n```go\nfmt.Println(1)\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if state.mode != renderedMode || state.session.Current().Text() != source || driver.Snapshot().Focused == sourceID {
		t.Fatalf("unsupported edit mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if !strings.Contains(state.message, "源码") {
		t.Fatalf("no explicit fallback message: %q", state.message)
	}
}

func TestRenderedSyntaxInputStaysInRenderedMode(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Plain\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type(" **bold**"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || state.session.Current().Text() != "Plain **bold**\n" || !state.rich.active || state.rich.input.String() != "Plain bold" {
		t.Fatalf("bold did not render: mode=%v text=%q", state.mode, state.session.Current().Text())
	}
}

func TestRenderedInputBoundsClearOnReadMode(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Plain\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if state.rich.rect.Width == 0 {
		t.Fatal("rendered input has no bounds")
	}
	clickID(t, driver, readModeID)
	if state.rich.rect.Width != 0 {
		t.Fatalf("read mode retained invisible input bounds: %+v", state.rich.rect)
	}
}

func TestRenderedEditSavesOnlyTouchedBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.md")
	source := []byte("\xef\xbb\xbf# 标题\r\n\r\nBody\r\n\r\n<!-- raw -->\r\n")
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
	if err := driver.Type(" plus"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "\xef\xbb\xbf# 标题\r\n\r\nBody plus\r\n\r\n<!-- raw -->\r\n" {
		t.Fatalf("saved source = %q, %v", got, err)
	}
	if state.session.Current().Dirty() {
		t.Fatal("saved rendered edit remains dirty")
	}
}

func TestRenderedRealExampleCanEditFirstHeading(t *testing.T) {
	source, err := os.ReadFile("../../examples/Welcome.md")
	if err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.session.Current().Replace(string(source))
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if driver.Snapshot().Focused != richInputID {
		t.Fatalf("first heading in mixed document fell back to %v: %s", state.mode, state.message)
	}
	if err := driver.Type("笔记"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); !strings.HasPrefix(got, "# 墨栈笔记\n") || !strings.HasSuffix(got, "```\n") {
		t.Fatalf("mixed document changed outside heading: %q", got)
	}
}

func TestRenderedRealExampleEditsMultiwordPlainBlocks(t *testing.T) {
	source, err := os.ReadFile("../../examples/Welcome.md")
	if err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.session.Current().Replace(string(source))
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(3))
	if state.mode != renderedMode || driver.Snapshot().Focused != richInputID {
		t.Fatal("long ordinary paragraph fell back to source")
	}
	if err := driver.SelectText(state.rich.input.RuneCount(), state.rich.input.RuneCount()); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type(" 新"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(10))
	if state.mode != renderedMode || driver.Snapshot().Focused != richInputID {
		t.Fatal("multiword heading fell back to source")
	}
	if err := driver.Type("2026"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(string(source), "分栏模式可以同时阅读排版结果。", "分栏模式可以同时阅读排版结果。 新", 1)
	want = strings.Replace(want, "## Markdown 示例", "## Markdown 示例2026", 1)
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("ordinary blocks changed unrelated Markdown: %q", got)
	}
}

func TestRenderedActiveHeadingHasNoInputBorder(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Heading\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	primary := ui.LightTheme().Primary
	for _, rectangle := range driver.Snapshot().Primitives {
		if rectangle.Color == primary && rectangle.Bounds.Y >= state.rich.rect.Y-2 && rectangle.Bounds.Y <= state.rich.rect.Y+state.rich.rect.Height+2 {
			t.Fatalf("active text drew a prominent form field: %+v", rectangle)
		}
	}
}

func TestRenderedMixedATXHeadingKeepsStyleAndSourceHistory(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title续**粗** tail\n\nAfter\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "Title续粗 tail" || driver.Snapshot().Focused != richInputID {
		t.Fatalf("mixed heading mode=%v active=%v focus=%v", state.mode, state.rich.active, driver.Snapshot().Focused)
	}
	state.rich.input.MoveTo(utf8.RuneCountInString("Title续"), false)
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	want := "# Title续新**粗** tail\n\nAfter\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("mixed heading edit=%q mode=%v", got, state.mode)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("mixed heading Undo=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("mixed heading Redo=%q", got)
	}
}

func TestRenderedHeadingFocusKeepsTextBoxAndRule(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	for level := 1; level <= 6; level++ {
		t.Run(strings.Repeat("#", level), func(t *testing.T) {
			state := newModel()
			state.session.Current().Replace(strings.Repeat("#", level) + " HeadingValue\n\nTail\n")
			var canvas gfx.Canvas
			canvas.SetTextEngine(engine)
			driver, err := app.NewDriver(newConfig(state), &canvas)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()
			if err := driver.Resize(740, 520); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			before := driver.Snapshot()
			var reading ui.Rect
			for _, label := range before.Texts {
				if label.Value == "HeadingValue" {
					reading = label.Bounds
				}
			}
			if reading.Height == 0 {
				t.Fatal("reader heading not painted")
			}
			var rules []ui.Rect
			for _, primitive := range before.Primitives {
				if primitive.Bounds.Height == 1 && primitive.Bounds.Width > 400 && primitive.Bounds.Y > reading.Y && primitive.Bounds.Y < reading.Y+reading.Height+10 {
					rules = append(rules, primitive.Bounds)
				}
			}
			if level <= 2 && len(rules) != 1 {
				t.Fatalf("reader heading rules = %d", len(rules))
			}
			clickID(t, driver, renderedRows.At(0))
			after := driver.Snapshot()
			var input ui.Rect
			for _, label := range after.Texts {
				if label.Value == "HeadingValue" && label.Style.Color.Alpha > 0 {
					input = label.Bounds
				}
			}
			if input.X <= reading.X || input.Y != reading.Y || input.Height != reading.Height {
				t.Errorf("focus moved heading text box: read=%+v input=%+v", reading, input)
			}
			for _, rule := range rules {
				found := false
				for _, primitive := range after.Primitives {
					if primitive.Bounds == rule {
						found = true
					}
				}
				if !found {
					t.Errorf("focus removed heading rule at %+v", rule)
				}
			}
		})
	}
}

func TestRenderedHeadingPreeditReservesRowsWithoutTouchingSource(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	path := filepath.Join(t.TempDir(), "Heading.md")
	original := []byte("\xef\xbb\xbf# Title\r\n\r\nTail\r\n")
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	state.openFile(path)
	var canvas gfx.Canvas
	canvas.SetTextEngine(engine)
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	before := state.session.Current().Text()
	if err := driver.Compose(strings.Repeat("nihaoshijie", 16)); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != before || state.session.Current().Dirty() {
		t.Fatal("heading preedit changed committed source")
	}
	if len(state.rich.wrapCache.rows) < 3 {
		t.Fatal("heading preedit did not wrap")
	}
	wantHeight := float32(len(state.rich.wrapCache.rows)) * 43
	if state.rich.rect.Height != wantHeight {
		t.Errorf("heading preedit input height=%v, want %v", state.rich.rect.Height, wantHeight)
	}
	tailTop := state.previewRect.Y + 46 - state.previewScroll + state.preview.blocks[1].top
	if tailTop < state.rich.rect.Y+wantHeight+16 {
		t.Errorf("heading preedit overlaps Tail: input=%+v rows=%d tail=%v", state.rich.rect, len(state.rich.wrapCache.rows), tailTop)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, original) {
		t.Fatalf("heading preedit reached disk: %q, %v", saved, err)
	}
	if err := driver.Type("你"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || !bytes.Equal(saved, original) || state.session.Current().Dirty() {
		t.Fatalf("heading commit/Undo/Save changed original bytes: %q, %v", saved, err)
	}
}

func TestRenderedPlainBlocksReservePreeditRows(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	for _, prefix := range []string{"", "- ", "> "} {
		t.Run(prefix, func(t *testing.T) {
			state := newModel()
			source := prefix + "甲乙\n\nTail\n"
			state.session.Current().Replace(source)
			var canvas gfx.Canvas
			canvas.SetTextEngine(engine)
			driver, err := app.NewDriver(newConfig(state), &canvas)
			if err != nil {
				t.Fatal(err)
			}
			defer driver.Close()
			if err := driver.Resize(740, 520); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			var readingColor ui.Color
			var readingMarker gfx.Text
			for _, label := range driver.Snapshot().Texts {
				if label.Value == "甲乙" {
					readingColor = label.Style.Color
				}
				if label.Value == "•" {
					readingMarker = label
				}
			}
			if readingColor.Alpha == 0 {
				t.Fatal("reader text color missing")
			}
			clickID(t, driver, renderedRows.At(0))
			if !state.rich.active {
				t.Fatal("plain block did not activate")
			}
			if err := driver.Compose(strings.Repeat("文", 80)); err != nil {
				t.Fatal(err)
			}
			if len(state.rich.wrapCache.rows) < 3 || state.session.Current().Text() != source {
				t.Fatalf("plain preedit rows=%d source=%q", len(state.rich.wrapCache.rows), state.session.Current().Text())
			}
			wantHeight := float32(len(state.rich.wrapCache.rows)) * 26
			if state.rich.rect.Height != wantHeight {
				t.Errorf("plain preedit input height=%v, want %v", state.rich.rect.Height, wantHeight)
			}
			tailTop := state.previewRect.Y + 46 - state.previewScroll + state.preview.blocks[1].top
			if tailTop < state.rich.rect.Y+wantHeight+16 {
				t.Errorf("plain preedit overlaps Tail: input=%+v tail=%v", state.rich.rect, tailTop)
			}
			for _, label := range driver.Snapshot().Texts {
				if strings.HasPrefix(label.Value, "甲乙") && label.Style.Color.Alpha > 0 && label.Style.Color != readingColor {
					t.Errorf("preedit changed reader text color: read=%+v edit=%+v", readingColor, label.Style.Color)
				}
				if label.Value == "•" && (label.Bounds.Y != readingMarker.Bounds.Y || label.Bounds.Height != readingMarker.Bounds.Height || label.Style.Color != readingMarker.Style.Color) {
					t.Errorf("preedit moved or recolored its list marker: read=%+v edit=%+v", readingMarker, label)
				}
			}
		})
	}
}
