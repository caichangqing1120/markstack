package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

func TestRenderedFindLocatesVisibleTableCell(t *testing.T) {
	source := "| Name | Status |\r\n| :--- | ---: |\r\n| Alpha | x |\r\n"
	original := append([]byte{0xef, 0xbb, 0xbf}, source...)
	path := filepath.Join(t.TempDir(), "table.md")
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("x"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || state.find.mode != renderedMode || len(state.find.visual) != 1 || strings.Contains(state.message, "源码模式") {
		t.Fatalf("visible table match fell back to source: mode=%v findMode=%v visual=%+v message=%q", state.mode, state.find.mode, state.find.visual, state.message)
	}
	matchRow := state.preview.blocks[state.find.visual[0].block]
	matchY := state.previewRect.Y + previewTopInset - state.previewScroll + matchRow.top + matchRow.table.rows[0]
	painted := false
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color.Alpha == 0.36 && primitive.Bounds.Y < matchY+matchRow.table.rows[1] && primitive.Bounds.Y+primitive.Bounds.Height > matchY {
			painted = true
		}
	}
	if !painted {
		t.Fatal("visible table match has no on-screen find highlight")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.table.active || state.table.row != 1 || state.table.column != 1 || state.table.input.Selection() != (text.Range{Start: 0, End: 1}) || driver.Snapshot().Focused != tableInputID {
		t.Fatalf("find did not focus the matched cell: table=%+v focus=%v", state.table, driver.Snapshot().Focused)
	}
	if state.session.Current().Text() != source || state.session.Current().Dirty() {
		t.Fatal("find changed the original table")
	}
	if err := driver.Type("y"); err != nil {
		t.Fatal(err)
	}
	wanted := strings.Replace(source, "| x |", "| y |", 1)
	if state.mode != renderedMode || state.session.Current().Text() != wanted {
		t.Fatalf("typing after find missed the table cell: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, wanted...)) {
		t.Fatalf("table find edit changed unrelated bytes: %q", saved)
	}
}

func TestRenderedFindCyclesBetweenTables(t *testing.T) {
	source := "| A | B |\n| --- | --- |\n| hit one | c |\n\nBetween\n\n| C | D |\n| --- | --- |\n| c | hit two |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("hit"); err != nil {
		t.Fatal(err)
	}
	if state.find.mode != renderedMode || len(state.find.visual) != 2 || state.find.visual[0].block != 0 || state.find.visual[1].block != 2 {
		t.Fatalf("table matches lost rendered order: mode=%v visual=%+v", state.find.mode, state.find.visual)
	}
	for _, match := range state.find.visual {
		if match.start < 0 || match.end > state.preview.blocks[match.block].table.visibleLength() {
			t.Fatalf("table highlight outside rendered text: %+v", match)
		}
		if engine := app.PlatformTextEngine(); engine != nil {
			var canvas gfx.Canvas
			canvas.SetTextEngine(engine)
			color := ui.RGB(20, 100, 180)
			color.Alpha = 0.36
			state.preview.PaintFindMatch(&canvas, match, 0, 0, color)
			painted := false
			for _, rectangle := range canvas.Rectangles() {
				if rectangle.Color == color && rectangle.Bounds.Width > 0 && rectangle.Bounds.Height > 0 {
					painted = true
				}
			}
			if !painted {
				t.Fatalf("table match has no visible highlight: %+v", match)
			}
		}
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.table.active || state.table.renderedIndex != 2 || state.table.row != 1 || state.table.column != 1 || state.table.input.Selection() != (text.Range{Start: 0, End: 3}) || driver.Snapshot().Focused != tableInputID {
		t.Fatalf("second table match did not receive focus: mode=%v table=%+v focus=%v", state.mode, state.table, driver.Snapshot().Focused)
	}
	if state.session.Current().Text() != source {
		t.Fatal("cycling table matches changed the source")
	}
}

func TestRenderedFindSeparatesTableLinkLabelFromHiddenURL(t *testing.T) {
	source := "| Name |\n| --- |\n| [label](https://hidden.example) |\n"
	for _, scenario := range []struct {
		query   string
		visible bool
	}{
		{"label", true},
		{"hidden.example", false},
	} {
		t.Run(scenario.query, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, findDocumentID)
			if err := driver.Type(scenario.query); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode || len(state.find.matches) != 1 || len(state.find.visual) != 1 || (state.find.visual[0].block >= 0) != scenario.visible || state.message != "" {
				t.Fatalf("table link find confused label and URL: visual=%+v matches=%v message=%q", state.find.visual, state.find.matches, state.message)
			}
			if state.session.Current().Text() != source {
				t.Fatal("table link search changed the source")
			}
		})
	}
}

func TestRenderedFindCapsLargeTableAndHiddenSourceQueries(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		source string
	}{
		{"table", "| Name |\n| --- |\n" + strings.Repeat("| x |\n", maxDocumentMatches+1)},
		{"hidden fence", "```\n" + strings.Repeat("x", maxDocumentMatches+1) + "\n```\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state := newModel()
			state.session.Current().Replace(scenario.source)
			state.mode, state.find.open = renderedMode, true
			state.find.input.Editor.Insert("x")
			syncDocumentFind(state)
			if state.find.err != "匹配过多，请缩小搜索范围" || len(state.find.matches) != 0 || len(state.find.visual) != 0 || state.mode != renderedMode {
				t.Fatalf("unbounded rendered find: error=%q matches=%d visual=%d mode=%v", state.find.err, len(state.find.matches), len(state.find.visual), state.mode)
			}
			if state.session.Current().Text() != scenario.source {
				t.Fatal("large search changed the source")
			}
		})
	}
}

func TestRenderedFindScrollsToMatchedTableRow(t *testing.T) {
	source := "| Name |\n| --- |\n" + strings.Repeat("| filler |\n", 80) + "| Needle |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("Needle"); err != nil {
		t.Fatal(err)
	}
	if len(state.find.visual) != 1 || state.find.visual[0].cell != 81 {
		t.Fatalf("large table match lost its row: %+v", state.find.visual)
	}
	block := &state.preview.blocks[state.find.visual[0].block]
	targetTop := block.top + 46
	for _, height := range block.table.rows[:81] {
		targetTop += height
	}
	if targetTop-state.previewScroll < 0 || targetTop+block.table.rows[81]-state.previewScroll > state.previewRect.Height {
		t.Fatalf("matching table row is not fully visible: row=%v height=%v scroll=%v viewport=%v", targetTop, block.table.rows[81], state.previewScroll, state.previewRect.Height)
	}
	if state.mode != renderedMode || state.session.Current().Text() != source {
		t.Fatal("scrolling to a table match changed mode or source")
	}
}

func TestRenderedFindHighlightsOnlyMatchedTableCell(t *testing.T) {
	source := "| Name |\n| --- |\n" + strings.Repeat("| filler |\n", 100) + "| Needle |\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("Needle"); err != nil {
		t.Fatal(err)
	}
	if len(state.find.visual) != 1 || len(state.preview.reuse.markedCanvas.Rectangles()) > 20 {
		t.Fatalf("table find repainted unrelated cells: matches=%+v rectangles=%d", state.find.visual, len(state.preview.reuse.markedCanvas.Rectangles()))
	}
}
