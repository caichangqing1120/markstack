package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestTableColumnWidthPreference(t *testing.T) {
	for _, mode := range []viewMode{readMode, renderedMode} {
		state, driver := testDriver(t)
		const source = "| Short | A much longer heading |\n| --- | --- |\n| x | Long Chinese 中文内容 |\n"
		state.session.Current().Replace(source)
		state.cmdReg().setViewMode(mode)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if cols := state.preview.blocks[0].table.columns; cols[0] == cols[1] {
			t.Fatalf("mode=%v automatic columns have no content sizing: %v", mode, cols)
		}
		if mode == renderedMode {
			clickID(t, driver, renderedTableCells.At(3))
		}
		next := state.preferences
		next.TableAutoWidth = false
		if err := state.applyPreferences(next); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		cols := append([]float32(nil), state.preview.blocks[0].table.columns...)
		if len(cols) != 2 || cols[0] != cols[1] || state.session.Current().Text() != source {
			t.Fatalf("mode=%v equal preference not consumed: %v source=%q", mode, cols, state.session.Current().Text())
		}
		if mode == renderedMode {
			if err := driver.Type("新增内容"); err != nil {
				t.Fatal(err)
			}
			after := state.preview.blocks[0].table.columns
			if after[0] != cols[0] || after[1] != cols[1] || !state.table.active {
				t.Fatalf("typing moved equal columns: before=%v after=%v", cols, after)
			}
			state.stepSourceHistory(app.TextUndo, false)
			if state.session.Current().Text() != source {
				t.Fatal("typing after preference was not one Undo")
			}
		}
	}
}

func TestCodeTabSizePreference(t *testing.T) {
	for _, size := range []int{0, 2, 4} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			width := size
			if width == 0 {
				width = 4
			}
			state, driver := testDriver(t)
			state.preferences.CodeTabSize = size
			const source = "```go\n    first\n    second\n```\n\nTail\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.codeBlock.input.SetSelection(text.Range{Start: 1, End: len("    first\n    second")})
			if err := driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			want := "```go\n" + strings.Repeat(" ", 4-width) + "first\n" + strings.Repeat(" ", 4-width) + "second\n```\n\nTail\n"
			if state.session.Current().Text() != want {
				t.Fatalf("size=%d outdent=%q want=%q", size, state.session.Current().Text(), want)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != source {
				t.Fatal("outdent was not one Undo")
			}
			state.codeBlock.input.SetSelection(text.Range{Start: 0, End: 0})
			if err := driver.Key(gfx.KeyTab, 0); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(state.session.Current().Text(), "```go\n\t    first") {
				t.Fatal("Tab rewrote the existing source style")
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"})
			state.indentFencedCode(false)
			if state.session.Current().Text() != source {
				t.Fatal("Tab committed IME preedit")
			}
			state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
		})
	}
}

func TestCodeTabSizePreferenceNewlinePreservesSpacesAndTabs(t *testing.T) {
	for _, indent := range []string{"  ", "\t"} {
		for _, width := range []int{2, 4} {
			state, driver := testDriver(t)
			state.preferences.CodeTabSize = width
			source := "```go\n" + indent + "if {\n```\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			state.codeBlock.input.MoveTo(state.codeBlock.input.RuneCount(), false)
			state.insertCodeNewline()
			unit := "\t"
			if indent == "  " {
				unit = strings.Repeat(" ", width)
			}
			want := "```go\n" + indent + "if {\n" + indent + unit + "\n```\n"
			if state.session.Current().Text() != want {
				t.Fatalf("width=%d indent=%q newline=%q want=%q", width, indent, state.session.Current().Text(), want)
			}
		}
	}
}

func TestCodeTabSizePreferenceVisualTabWidth(t *testing.T) {
	state, driver := testDriver(t)
	const source = "```go\n\talpha\n```\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	var widths []float32
	for _, size := range []int{2, 4} {
		state.preferences.CodeTabSize = size
		state.codeBlock.input.MoveTo(0, false)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		a, okA := state.codeBlock.view.CaretBounds()
		state.codeBlock.input.MoveTo(1, false)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		b, okB := state.codeBlock.view.CaretBounds()
		if !okA || !okB {
			t.Fatal("code has no measured caret")
		}
		widths = append(widths, b.X-a.X)
	}
	if widths[0] <= 0 || math.Abs(float64(widths[1]-2*widths[0])) > .01 || state.session.Current().Text() != source {
		t.Fatalf("tab widths=%v source=%q", widths, state.session.Current().Text())
	}
}

func TestCodeTabSizePreferenceReadingKeepsSourceTabsAndMatchesNativeWidth(t *testing.T) {
	state, driver := testDriver(t)
	const source = "```go\n\talpha\n```\n"
	state.session.Current().Replace(source)
	var widths []float32
	for _, size := range []int{2, 4} {
		state.preferences.CodeTabSize = size
		state.cmdReg().setViewMode(readMode)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		a, okA := state.preview.blocks[0].view.CaretAt(0)
		b, okB := state.preview.blocks[0].view.CaretAt(1)
		if !okA || !okB {
			t.Fatal("reading code has no source-aware caret")
		}
		width := b.X - a.X
		widths = append(widths, width)
		state.cmdReg().setViewMode(renderedMode)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, renderedRows.At(0))
		state.codeBlock.input.MoveTo(0, false)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		x, _ := state.codeBlock.view.CaretBounds()
		state.codeBlock.input.MoveTo(1, false)
		state.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		y, _ := state.codeBlock.view.CaretBounds()
		if math.Abs(float64(y.X-x.X-width)) > .01 {
			t.Fatalf("size=%d reading/native tab differ: %v/%v", size, width, y.X-x.X)
		}
	}
	if widths[0] <= 0 || math.Abs(float64(widths[1]-2*widths[0])) > .01 || state.session.Current().Text() != source {
		t.Fatalf("reading tab widths=%v source=%q", widths, state.session.Current().Text())
	}
}

func TestCodeTabSizePreferenceRawSourceOutdentUsesSameWidth(t *testing.T) {
	state, driver := testDriver(t)
	const source = "    first\r\n    second\r\n"
	filename := filepath.Join(t.TempDir(), "source.go")
	if err := os.WriteFile(filename, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(filename) {
		t.Fatal(state.message)
	}
	state.preferences.CodeTabSize = 2
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, sourceID)
	if err := driver.SelectText(1, len(source)-2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "  first\r\n  second\r\n" {
		t.Fatalf("raw source width ignored: %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source {
		t.Fatal("source outdent was not one Undo")
	}
}

func TestSelectionWrapPreference(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		state, driver := testDriver(t)
		state.preferences.DisableSelectionWrap = disabled
		const source = "Alpha pick tail\n"
		state.session.Current().Replace(source)
		clickID(t, driver, renderedModeID)
		clickID(t, driver, renderedRows.At(0))
		if err := driver.SelectText(6, 10); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type("*"); err != nil {
			t.Fatal(err)
		}
		if disabled {
			if !state.rich.active || state.rich.input.String() != "Alpha * tail" || strings.Contains(state.session.Current().Text(), "pick") {
				t.Fatalf("disabled wrapper still wrapped: %q", state.session.Current().Text())
			}
		} else if state.session.Current().Text() != "Alpha *pick* tail\n" {
			t.Fatalf("enabled wrapper=%q", state.session.Current().Text())
		}
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Text() != source {
			t.Fatal("preference changed existing Undo")
		}
	}
}

func TestSelectionWrapPreferenceDoesNotDisableSelectedURLPaste(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.DisableSelectionWrap = true
	state.session.Current().Replace("Alpha pick tail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.SelectText(6, 10); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("https://example.com")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "Alpha [pick](https://example.com) tail\n" {
		t.Fatalf("unrelated smart URL paste changed: %q", got)
	}
}
