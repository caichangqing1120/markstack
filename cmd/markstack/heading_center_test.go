package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
)

func runParagraphMenuItemForTest(t *testing.T, state *model, driver *app.Driver, itemID gfx.ID) {
	t.Helper()
	for _, item := range state.menuCtrl().paragraphMenuItems() {
		if item.option.ID == itemID {
			if item.option.Disabled || item.action == nil {
				t.Fatalf("paragraph menu item %v disabled=%v action=%v", itemID, item.option.Disabled, item.action != nil)
			}
			item.action()
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("paragraph menu item %v not found", itemID)
}

func TestRenderedHeadingCenterPersistsWithoutChangingMarkdownStructure(test *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(test, "# 本周任务\n\n正文段落\n", false, 1200)
	clickID(test, driver, renderedRows.At(0))
	runParagraphMenuItemForTest(test, state, driver, paragraphItems.At(30))
	want := "# 本周任务" + markdownsyntax.CenterHeadingMarker + "\r\n\r\n正文段落\r\n"
	if state.mode != renderedMode || state.session.Current().Text() != want || !state.rich.active || state.rich.block.Kind != markdownedit.Heading {
		test.Fatalf("center action changed mode or heading: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if state.preview.blocks[0].centerX < 100 || state.preview.blocks[1].centerX != 0 {
		test.Fatalf("center layout moved wrong block: heading=%v body=%v", state.preview.blocks[0].centerX, state.preview.blocks[1].centerX)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		test.Fatal(err)
	}
	if state.session.Current().Text() != "# 本周任务\r\n\r\n正文段落\r\n" || state.preview.blocks[0].centerX != 0 || state.mode != renderedMode {
		test.Fatalf("undo alignment = %q center=%v", state.session.Current().Text(), state.preview.blocks[0].centerX)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		test.Fatal(err)
	}
	if state.session.Current().Text() != want || state.preview.blocks[0].centerX < 100 || !state.rich.active {
		test.Fatalf("redo alignment = %q center=%v", state.session.Current().Text(), state.preview.blocks[0].centerX)
	}
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Type("X"); err != nil {
		test.Fatal(err)
	}
	want = strings.Replace(want, "本周任务", "本周任务X", 1)
	if state.session.Current().Text() != want || state.mode != renderedMode || !state.rich.active {
		test.Fatalf("editing centered heading changed mode or source: %q, %v", state.session.Current().Text(), state.mode)
	}
	expectRenderedCollisionSave(test, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
	reopened, reopenedDriver := testDriver(test)
	if !reopened.openFile(filename) {
		test.Fatal(reopened.message)
	}
	if err := reopenedDriver.Resize(1200, 780); err != nil {
		test.Fatal(err)
	}
	clickID(test, reopenedDriver, renderedModeID)
	clickID(test, reopenedDriver, renderedRows.At(0))
	if reopened.mode != renderedMode || !reopened.rich.active || reopened.rich.block.Kind != markdownedit.Heading || reopened.rich.input.String() != "本周任务X" {
		test.Fatalf("reopen lost centered heading editability: mode=%v active=%v", reopened.mode, reopened.rich.active)
	}
	if reopened.preview.blocks[0].centerX < 100 {
		test.Fatalf("reopen lost centered layout: %v", reopened.preview.blocks[0].centerX)
	}
	runParagraphMenuItemForTest(test, reopened, reopenedDriver, paragraphItems.At(30))
	if strings.Contains(reopened.session.Current().Text(), markdownsyntax.CenterHeadingMarker) || reopened.mode != renderedMode || reopened.preview.blocks[0].centerX != 0 {
		test.Fatalf("left alignment did not remove only marker: %q", reopened.session.Current().Text())
	}
}

func TestRenderedHeadingCenterFromRightClick(test *testing.T) {
	state, driver := testDriver(test)
	state.session.Current().Replace("# 标题\n\n正文\n")
	clickID(test, driver, renderedModeID)
	clickID(test, driver, renderedRows.At(0))
	openRenderedContextForTest(test, state, driver, richInputID)
	clickID(test, driver, renderedContextItems.At(renderedContextParagraph))
	clickID(test, driver, renderedContextParagraphItems.At(11))
	if state.mode != renderedMode || state.session.Current().Text() != "# 标题"+markdownsyntax.CenterHeadingMarker+"\n\n正文\n" {
		test.Fatalf("right-click center changed mode or source: mode=%v source=%q", state.mode, state.session.Current().Text())
	}
}

func TestRenderedCenteredHeadingLeadingSpacesSurviveReopen(test *testing.T) {
	state, driver, filename, _ := renderedSourceCollisionFixture(test, "# 文件标题\n\n段落样式\n", false, 1200)
	clickID(test, driver, renderedRows.At(0))
	runParagraphMenuItemForTest(test, state, driver, paragraphItems.At(30))
	state.rich.input.MoveTo(0, false)
	for range 4 {
		if err := driver.Type(" "); err != nil {
			test.Fatal(err)
		}
	}
	want := "# \u00a0\u00a0\u00a0\u00a0文件标题" + markdownsyntax.CenterHeadingMarker + "\r\n\r\n段落样式\r\n"
	if state.session.Current().Text() != want || state.mode != renderedMode || !state.rich.active || state.preview.blocks[0].centerX < 100 || state.preview.blocks[1].centerX != 0 {
		test.Fatalf("centered spaces changed mode, style or body: %q mode=%v", state.session.Current().Text(), state.mode)
	}
	expectRenderedCollisionSave(test, state, driver, filename, append([]byte{0xef, 0xbb, 0xbf}, []byte(want)...))
	reopened, reopenedDriver := testDriver(test)
	if !reopened.openFile(filename) {
		test.Fatal(reopened.message)
	}
	if err := reopenedDriver.Resize(1200, 780); err != nil {
		test.Fatal(err)
	}
	clickID(test, reopenedDriver, renderedModeID)
	clickID(test, reopenedDriver, renderedRows.At(0))
	if reopened.mode != renderedMode || !reopened.rich.active || reopened.rich.block.Kind != markdownedit.Heading || reopened.preview.blocks[0].centerX < 100 || reopened.rich.input.String() != "\u00a0\u00a0\u00a0\u00a0文件标题" {
		test.Fatalf("reopen lost centered title and spaces: mode=%v visible=%q center=%v", reopened.mode, markdownview.Plain(&reopened.parsed, 0), reopened.preview.blocks[0].centerX)
	}
}

func TestHeadingCenterMarkerDoesNotHideCodeOrUnknownComment(test *testing.T) {
	for _, scenario := range []struct {
		name, source, visible string
	}{
		{"fenced", "```md\n# Literal" + markdownsyntax.CenterHeadingMarker + "\n```\n", "# Literal" + markdownsyntax.CenterHeadingMarker},
		{"unknown", "# Title<!-- markstack:heading-centre -->\n", "Title<!-- markstack:heading-centre -->"},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			var document markdown.Document
			markdownview.Parse(&document, scenario.source, true)
			if len(document.Blocks) != 1 {
				test.Fatalf("blocks = %+v", document.Blocks)
			}
			var visible string
			if document.Blocks[0].Kind == markdown.Code {
				visible = document.Blocks[0].Text
			} else {
				visible = markdownview.Plain(&document, 0)
			}
			if !strings.Contains(visible, scenario.visible) {
				test.Fatalf("marker was hidden in unrelated content: %q", visible)
			}
		})
	}
}
