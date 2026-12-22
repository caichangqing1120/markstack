package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
)

func TestCenterMergeRevealNeverExpandsAlignment(t *testing.T) {
	source := "\ufeff# **TitleText**" + markdownsyntax.CenterHeadingMarker + " #\r\n\r\nTail\r\n"
	block := markdownedit.Parse([]byte(source))[0]
	inlines := markdownedit.ParseInlines([]byte(source))
	for at := block.Start; at <= block.End; at++ {
		if !utf8.ValidString(source[:at]) {
			continue
		}
		p := markdownedit.BuildInlineReveal(source, block, inlines, at, true)
		if p == nil || strings.Contains(p.Value, "markstack:") || strings.Contains(p.Value, "<!--") {
			t.Fatalf("revealed hidden alignment at %d: %+v", at, p)
		}
		for _, piece := range p.Pieces {
			if piece.Source.End > block.End {
				t.Fatalf("alignment included in editable piece: %+v", piece)
			}
		}
	}
}

func TestCenterMergeCrossBlockSelectionUndoRedo(t *testing.T) {
	state, driver := testDriver(t)
	source := "# ab" + markdownsyntax.CenterHeadingMarker + " #\r\n\r\ncd\r\n\r\nTail\r\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(1, false)
	state.selectRendered(1)
	state.selection.lastOffset = 1
	blocks := markdownedit.Parse([]byte(source))
	state.selection.refresh(&state.parsed, blocks, markdownview.Mapping(&state.parsed, blocks))
	state.applyRenderedSelectionCommand("", false)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	want := "# ad" + markdownsyntax.CenterHeadingMarker + " #\r\n\r\nTail\r\n"
	if state.session.Current().Text() != want || !state.rich.active || strings.Contains(state.rich.input.String(), "markstack:") {
		t.Fatalf("cross-block delete = %q, %s", state.session.Current().Text(), state.message)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source {
		t.Fatalf("undo = %q", state.session.Current().Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != want {
		t.Fatalf("redo = %q", state.session.Current().Text())
	}
}

func TestCenterMergeContextKindUsesCommands(t *testing.T) {
	for _, index := range []int{0, 3, 7, 8} {
		t.Run(string(rune('0'+index)), func(t *testing.T) {
			state, driver := testDriver(t)
			source := "# Title" + markdownsyntax.CenterHeadingMarker + " #\n\nTail\n"
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			openRenderedContextForTest(t, state, driver, richInputID)
			clickID(t, driver, renderedContextItems.At(renderedContextParagraph))
			clickID(t, driver, renderedContextParagraphItems.At(index))
			if !state.rich.active || strings.Contains(state.rich.input.String(), "markstack:") {
				t.Fatalf("context conversion = %q, %s", state.session.Current().Text(), state.message)
			}
			if centered := strings.Contains(state.session.Current().Text(), markdownsyntax.CenterHeadingMarker); centered != (index == 3) {
				t.Fatalf("wrong alignment after conversion: %q", state.session.Current().Text())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != source {
				t.Fatalf("context command not atomic: %q", state.session.Current().Text())
			}
		})
	}
}

func TestCenterMergeStyledMarkerRowsUseFullColumn(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# before *word* after" + markdownsyntax.CenterHeadingMarker + "\n\nTail\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.rich.markers == nil {
		t.Fatal("styled marker projection missing")
	}
	runs := state.rich.markers.layout.technical
	if len(runs) == 0 {
		t.Fatal("marker row missing")
	}
	first, last := runs[0], runs[len(runs)-1]
	origin := state.rich.markers.layout.technicalOrigin.X
	middle := (2*origin + first.bounds.X + last.bounds.X + last.bounds.Width) / 2
	column, width := state.markdownColumn(state.previewRect)
	delta := middle - (column + width/2)
	if delta < -1 || delta > 1 {
		t.Fatalf("marker row center %v, column center %v", middle, column+width/2)
	}
}
