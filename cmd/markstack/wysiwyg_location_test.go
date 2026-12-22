package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestRenderedMappingUsesIntervalsBeforeText(t *testing.T) {
	source := "# **same**\n\nplain\n\n- [ ] task\n"
	var d markdown.Document
	d.Parse(source)
	blocks := markdownedit.Parse([]byte(source))
	for i := range blocks {
		blocks[i].Visible = "different projection"
	}
	got := markdownview.Mapping(&d, blocks)
	for i, v := range got {
		if v != i {
			t.Fatalf("mapping=%v", got)
		}
	}
}

func TestSourceLocationRevealsHiddenContent(t *testing.T) {
	for _, source := range []string{"<!-- hidden needle -->\n\nbody\n", "---\ntitle: needle\n---\n\nbody\n", "[ref]: https://needle.invalid\n\nbody\n", "a &amp; needle\n"} {
		t.Run(source, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			start := strings.Index(source, "needle")
			if !state.focusMarkdownSource(start, start+6, true) {
				t.Fatal("source location rejected")
			}
			if state.mode != renderedMode || state.session.Current().Text() != source || state.message != "" {
				t.Fatalf("navigation changed source or mode: %q", state.message)
			}
			if !state.rich.active && state.sourceLocation == nil {
				t.Fatal("no visible location")
			}
			if state.sourceLocation != nil {
				if state.sourceLocation.selection.Anchor != start || state.sourceLocation.selection.Head != start+6 {
					t.Fatalf("selection=%+v", state.sourceLocation.selection)
				}
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				clickID(t, driver, sourceLocationOpenID)
				if state.mode != editMode || state.session.Current().Editor.Selection().Start != start {
					t.Fatalf("source action did not open exact offset: mode=%v selection=%+v want=%d location=%+v", state.mode, state.session.Current().Editor.Selection(), start, state.sourceLocation)
				}
			}
		})
	}
}

func TestSourceSelectionSpansCards(t *testing.T) {
	const source = "before\n\n```go\nbody\n```\n\nafter\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(2, false)
	state.selectRendered(2)
	a, b := state.selection.sourceSelection.Range()
	if a != 2 || b != len(source)-1 || state.selection.editable {
		t.Fatalf("selection=%+v range=%d,%d", state.selection, a, b)
	}
	state.extendRenderedSelection(1)
	if state.selection.sourceSelection.Head <= strings.Index(source, "body") {
		t.Fatal("card endpoint has no source position")
	}
}

func TestHiddenFindSelectsSourceLocation(t *testing.T) {
	const source = "<!-- needle -->\n\nneedle\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("needle"); err != nil {
		t.Fatal(err)
	}
	if len(state.find.matches) != 2 || len(state.find.visual) != 2 || state.find.matches[0] != 5 {
		t.Fatalf("matches=%v visual=%+v", state.find.matches, state.find.visual)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.sourceLocation == nil || state.sourceLocation.selection.Anchor != 5 {
		t.Fatalf("hidden result did not reveal exact source: location=%+v rich=%+v focus=%v", state.sourceLocation, state.rich.active, driver.Snapshot().Focused)
	}
}

func TestSourceLocationFormattedMathParagraph(t *testing.T) {
	const source = "**重点**、*强调*、~~划掉~~、[链接](https://example.com) 和 $E=mc^2$。\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	start := strings.Index(source, "重点")
	if !state.focusMarkdownSource(start, start+len("重点"), true) || !state.rich.active {
		l := markdownedit.NewLocator([]byte(source))
		t.Fatalf("formatted target not activated: location=%+v blocks=%+v rendered=%q", state.sourceLocation, l.Blocks, markdownview.Plain(&state.parsed, 0))
	}
}

func TestFindRepeatedTableCellSourcePositions(t *testing.T) {
	const source = "| value |\n| --- |\n| x x x |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("x"); err != nil {
		t.Fatal(err)
	}
	first := strings.Index(source, "x x x")
	if len(state.find.visual) != 3 {
		t.Fatalf("matches=%v", state.find.matches)
	}
	for i, m := range state.find.visual {
		if m.block != 0 || m.cellStart != i*2 || state.find.matches[i] != first+i*2 {
			t.Fatalf("match %d=%+v source=%d", i, m, state.find.matches[i])
		}
	}
}

func TestSourceLocationLongLineShowsMatch(t *testing.T) {
	const query = "hidden"
	source := "<!-- " + strings.Repeat("中文", 200) + query + " -->\r\n\r\nbody\r\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	start := strings.Index(source, query)
	state.focusMarkdownSource(start, start+len(query), true)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	painted := false
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color.Alpha == 0.25 && primitive.Bounds.X >= state.previewRect.X && primitive.Bounds.X+primitive.Bounds.Width <= state.previewRect.X+state.previewRect.Width && primitive.Bounds.Width > 2 {
			painted = true
		}
	}
	if !painted {
		t.Fatal("long hidden match has no on-screen highlight")
	}
	clickID(t, driver, sourceLocationOpenID)
	if got := state.session.Current().Editor.Selection(); got.Start != utf8.RuneCountInString(source[:start]) || got.End-got.Start != len(query) {
		t.Fatalf("source selection=%+v", got)
	}
}

func TestSourceHistoryFallbackFocusesMappedTarget(t *testing.T) {
	const source = "# Heading\n\nbody\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	state.session.Current().Editor.SetSelection(text.Range{Start: 11, End: 15})
	state.restoreNativeViewSelection(state.session.Current())
	if state.focusRequest != richInputID || !state.rich.active {
		t.Fatalf("history target focus=%v active=%v", state.focusRequest, state.rich.active)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Heading\n\nX\n" {
		t.Fatalf("history typing changed wrong position: %q", got)
	}
}

func TestReadOnlyRuleOffersSourceLocationAction(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("Above\n\n---\n\nBelow\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if state.sourceLocation == nil || state.sourceLocation.selection.Anchor != 7 {
		t.Fatal("read-only rule has no source action")
	}
	clickID(t, driver, sourceLocationOpenID)
	if state.mode != editMode || state.session.Current().Editor.Selection().Start != 7 {
		t.Fatal("rule source action missed its offset")
	}
}
