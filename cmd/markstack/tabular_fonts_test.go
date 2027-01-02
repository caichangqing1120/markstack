package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/session"
)

func TestExplicitBodyUsesFallbackWithoutChangingOtherFonts(t *testing.T) {
	state := newModel()
	state.preferences.BodyFontFamily = "Inter"
	state.aux.fontFamilies = []string{"Inter"}
	before := state.codeFace()
	if got := state.bodyFace(); gfx.FontFamilyName(got) != "Inter" || !slices.Equal(gfx.FontFallbacks(got), cjkFallbacks) {
		t.Errorf("body %q fallbacks=%v", gfx.FontFamilyName(got), gfx.FontFallbacks(got))
	}
	if state.codeFace() != before || state.fontFamily(session.FontUI) != "" {
		t.Fatal("body affected other slots")
	}
}

func TestTabularNumbersInGridAndStatus(t *testing.T) {
	state, driver := testDriver(t)
	const source = "| Label | Amount | Rate |\n| --- | ---: | ---: |\n| Item | 123.45 | 10% |\n| More | **888** | 2026-01-01 |\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	expected := map[string]bool{"Item": false, "123.45": true, "10%": true, "888": false, "2026-01-01": true}
	caret := false
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, ":C") && label.TabularNums {
			caret = true
		}
		if want, ok := expected[label.Value]; ok {
			if label.TabularNums != want {
				t.Errorf("label %q tabular=%v want %v", label.Value, label.TabularNums, want)
			}
			delete(expected, label.Value)
		}
	}
	if len(expected) > 0 || !caret {
		t.Fatalf("missing labels: %v, caret=%v", expected, caret)
	}
	clickID(t, driver, renderedTableCells.At(4))
	if !state.table.active || !state.table.textStyle.TabularNums || state.table.textAlignment != gfx.AlignRight {
		t.Fatalf("edit alignment %v style %+v", state.table.textAlignment, state.table.textStyle)
	}
	if state.session.Current().Text() != source {
		t.Fatal("changed markdown")
	}
}

func TestCustomFontFollowsCommittedLanguage(t *testing.T) {
	state := newModel()
	state.preferences.BodyFontFamily = "Inter"
	state.aux.fontFamilies = []string{"Inter"}
	state.preferences.Language = "system"
	state.chrome.locale.SetSystem("zh-TW")
	for _, language := range []string{"system", "zh-TW", "ja", "ko", "en"} {
		state.preferences.Language = language
		face := state.bodyFace()
		if gfx.FontFamilyName(face) != "Inter" || len(gfx.FontFallbacks(face)) != 0 {
			t.Fatalf("unexpected forced simplified Chinese stack for %s: %v", language, gfx.FontFallbacks(face))
		}
	}
	state.preferences.Language = "zh-CN"
	state.settingsOpen, state.settings.section = true, settingsGeneral
	state.settings.localePreview.value = "ja"
	if !slices.Equal(gfx.FontFallbacks(state.bodyFace()), cjkFallbacks) {
		t.Fatal("language hover changed body font")
	}
	state.preferences.BodyFontFamily = "Missing"
	if state.bodyFace() != gfx.FontFamily(defaultBodyFontFamily()) {
		t.Fatal("unavailable saved family changed the default body font")
	}
}

func TestTabularCellHitTestReadingAndEditing(t *testing.T) {
	state, driver := testDriver(t)
	const source = "| A | B |\n| --- | ---: |\n| a | 111.99 |\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	table := &state.preview.blocks[0].table
	if got := table.readingText(); got != "A\tB\na\t111.99" {
		t.Fatalf("read selection = %q", got)
	}
	style := table.cellStyle(3)
	canvas := state.preview.reuse.readingCanvas
	if canvas == nil || !style.TabularNums {
		t.Fatal("missing tabular metrics")
	}
	const value = "111.99"
	const wantOffset = 3
	left := table.columns[0] + 13
	top := table.rows[0] + 7
	x := canvas.LabelOrigin(value, gfx.Rect{X: left, Width: table.columns[1] - 26}, style, gfx.AlignRight) + canvas.TextCaretStyle(value, style, wantOffset)
	if got := table.readingOffsetAt(canvas, gfx.Point{X: x, Y: top}, 0, 0); got != len("A\tB\na\t")+wantOffset {
		t.Fatalf("read offset %d", got)
	}
	clickID(t, driver, renderedTableCells.At(3))
	if err := driver.SelectText(wantOffset, wantOffset); err != nil {
		t.Fatal(err)
	}
	rect, ok := state.table.CaretBounds()
	if !ok {
		t.Fatal("no active caret")
	}
	if got, ok := state.table.OffsetAt(gfx.Point{X: rect.X, Y: rect.Y + 1}); !ok || got != wantOffset {
		t.Fatalf("editing hit %d, %v", got, ok)
	}
	if err := driver.Type("0"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != strings.Replace(source, value, "1110.99", 1) {
		t.Fatalf("insert %q", got)
	}
}

func TestCSVTabularLiteralReading(t *testing.T) {
	state, driver := testDriver(t)
	const src = "name,value\r\nA,111.00\r\n"
	doc := csvFixture(t, state, "numeric.csv", src)
	state.resetDocumentView()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, csvOpenTableViewBtnID)
	table := &state.preview.blocks[0].table
	if got := table.readingText(); got != "name\tvalue\nA\t111.00" || !table.cellStyle(3).TabularNums || table.cellStyle(2).TabularNums {
		t.Fatalf("CSV displayed text %q, style %+v", got, table.cellStyle(3))
	}
	clickID(t, driver, renderedTableCells.At(3))
	if !state.table.textStyle.TabularNums || state.table.textStyle.Face != state.bodyFace() || doc.Dirty() || doc.Text() != src {
		t.Fatalf("CSV activation style %+v, source %q", state.table.textStyle, doc.Text())
	}
}
