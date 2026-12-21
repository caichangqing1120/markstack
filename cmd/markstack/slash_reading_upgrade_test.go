package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownedit"

	"markstack/internal/chromestate"
)

func TestSlashPreviewResponsiveGeometryAndTableGridSharesDimensions(t *testing.T) {
	for _, size := range []struct{ width, height int }{{740, 500}, {960, 640}, {1200, 780}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			keyboardAuditEnvironment(t)
			state, driver := testDriver(t)
			if err := driver.Resize(size.width, size.height); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, richInputID)
			state.startSlashMenu(true)
			state.slash.query = "table"
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			menu, preview := state.slash.rect, state.slash.previewRect
			clip := state.previewRect
			for _, box := range []gfx.Rect{menu, preview} {
				if box.Width <= 0 || box.X < clip.X || box.Y < clip.Y || box.Right() > clip.Right() || box.Bottom() > clip.Bottom() {
					t.Fatalf("slash popup escaped viewport: menu=%+v preview=%+v clip=%+v", menu, preview, clip)
				}
			}
			if clip.Width < 580 && preview.Y < menu.Bottom()+6 {
				t.Fatal("narrow preview did not stack below its menu")
			}
			if clip.Width >= 580 && preview.X < menu.Right()+6 {
				t.Fatal("wide preview did not sit beside its menu")
			}
			start := m12Hit(t, driver, slashSize.At(4)).Bounds
			end := m12Hit(t, driver, slashSize.At(4+2*slashGridColumns+3)).Bounds
			if err := driver.Press(start.X+start.Width/2, start.Y+start.Height/2, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := driver.Move(end.X+end.Width/2, end.Y+end.Height/2); err != nil {
				t.Fatal(err)
			}
			if state.slash.rows != 3 || state.slash.columns != 4 {
				t.Fatalf("grid ignored shared dimensions: %dx%d", state.slash.rows, state.slash.columns)
			}
			if err := driver.Release(end.X+end.Width/2, end.Y+end.Height/2, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			blocks := markdownedit.Parse([]byte(state.session.Current().Text()))
			if len(blocks) != 1 || blocks[0].Kind != markdownedit.Table || len(blocks[0].Cells) != 12 || state.slash.documentID != 0 {
				t.Fatalf("drag grid did not insert one 3x4 table: %q", state.session.Current().Text())
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			if state.session.Current().Text() != "" {
				t.Fatal("table grid insertion was not one Undo")
			}
		})
	}
}

func TestSlashPreviewFullFitChartEmptyResultsAndEscape(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	state.session.Current().Replace(strings.Repeat("长中文内容，保持长段落的插入位置。", 12) + "\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.startSlashMenu(true)
	state.slash.query = "flowchart"
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.slash.previewRect.Width <= 0 || len(state.slash.preview.blocks) != 1 || state.slash.preview.blocks[0].vector.Width <= 0 {
		t.Fatal("native chart preview was not rendered")
	}
	block := state.slash.preview.blocks[0]
	if block.technicalViewport != nil || block.height > state.slash.previewRect.Height-44 {
		t.Fatal("auxiliary chart reused the document viewport clamp instead of fitting the whole chart")
	}
	before := state.session.Current().Text()
	state.slash.query = "__no_matching_block__"
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "无匹配块类型") || state.slash.previewRect.Width != 0 {
		t.Fatal("empty slash result retained a stale preview")
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != before {
		t.Fatal("empty slash Enter changed source")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.slash.documentID != 0 || driver.Snapshot().Focused != richInputID {
		t.Fatal("Escape did not restore the native caret")
	}
}

func TestReadingBubbleOnlyCopyAndEditPreserveSourceAndSelection(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	const source = "# 中文标题\r\n\r\n正文 **加粗**\n"
	state.session.Current().Replace(source)
	clickID(t, driver, readModeID)
	state.reading.Source, state.reading.DocumentID = source, state.session.Current().ID
	state.reading.Selection.Select(chromestate.TextPoint{Surface: 1, Offset: len("正文 加粗")}, chromestate.TextPoint{Surface: 0, Offset: 0})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !upgradeHasHit(driver, readingBubbleButtons.At(0)) || !upgradeHasHit(driver, readingBubbleButtons.At(1)) || upgradeHasHit(driver, selectionFormatButtons.At(0)) || upgradeHasHit(driver, selectionColorButtons.At(0)) {
		t.Fatal("read bubble exposed editing/color controls or omitted Copy/Edit")
	}
	clickID(t, driver, readingBubbleButtons.At(0))
	if driver.Clipboard() != "中文标题\n正文 加粗" || state.session.Current().Text() != source || state.mode != readMode {
		t.Fatalf("reading copy changed source: %q", driver.Clipboard())
	}
	clickID(t, driver, readingBubbleButtons.At(1))
	if state.mode != renderedMode || state.session.Current().Text() != source || !state.selection.active || state.selection.sourceSelection.Anchor <= state.selection.sourceSelection.Head {
		t.Fatalf("enter edit lost backwards selection or source: mode=%v selection=%+v", state.mode, state.selection)
	}
}

func TestReadingBubbleRawCardEditUsesSourceInspector(t *testing.T) {
	keyboardAuditEnvironment(t)
	state, driver := testDriver(t)
	const source = "$$\nx^2\n$$\n"
	state.session.Current().Replace(source)
	clickID(t, driver, readModeID)
	state.reading.Source, state.reading.DocumentID = source, state.session.Current().ID
	state.reading.Selection.Select(chromestate.TextPoint{Surface: 0, Offset: 0}, chromestate.TextPoint{Surface: 0, Offset: len("x^2")})
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	runReadingBubbleAction(state, 1)
	if state.mode != renderedMode || state.sourceLocation == nil || state.session.Current().Text() != source {
		t.Fatal("unsupported read selection did not enter exact-source inspection safely")
	}
}
