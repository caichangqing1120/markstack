package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

func TestFormattedDocumentFindKeepsRenderedNavigation(t *testing.T) {
	const source = "**Needle**\n\nNeedle\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("Needle"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || len(state.find.matches) != 2 || len(state.find.visual) != 2 || strings.Contains(state.message, "手动切换") {
		t.Fatalf("formatted find lost visible results: mode=%v matches=%v visual=%+v message=%q", state.mode, state.find.matches, state.find.visual, state.message)
	}
	state.find.index = 1
	syncDocumentFind(state)
	if state.find.index != 1 || len(state.find.matches) != 2 || state.session.Current().Text() != source {
		t.Fatalf("cached complex results reset during navigation: index=%d matches=%v", state.find.index, state.find.matches)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.active || state.rich.input.Selection() != (text.Range{Start: 0, End: 6}) || driver.Snapshot().Focused != richInputID {
		t.Fatalf("closing formatted find missed the second visible match: mode=%v focus=%v", state.mode, driver.Snapshot().Focused)
	}
}

func TestFormattedFindDoesNotMoveHiddenSourceSelection(t *testing.T) {
	const source = "# Title\n\nAlpha text\n\n**Needle** tail\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.MoveTo(5, false)
	before := state.session.Current().Editor.Selection()
	clickID(t, driver, findDocumentID)
	if err := driver.Type("Needle"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || len(state.find.matches) != 1 || len(state.find.visual) != 1 || strings.Contains(state.message, "手动切换") {
		t.Fatalf("formatted find lost visible target: mode=%v matches=%v visual=%v message=%q", state.mode, state.find.matches, state.find.visual, state.message)
	}
	if selection := state.session.Current().Editor.Selection(); selection != before {
		t.Fatalf("complex match moved hidden source selection from %+v to %+v", before, selection)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if driver.Snapshot().Focused != richInputID || !state.rich.active || state.rich.input.String() != "Needle tail" || state.rich.input.Selection() != (text.Range{Start: 0, End: 6}) || state.session.Current().Text() != source {
		t.Fatalf("closing find did not select the formatted result: focus=%v selection=%+v message=%q", driver.Snapshot().Focused, state.rich.input.Selection(), state.message)
	}
}

func TestSourceOnlySyntaxFindKeepsRenderedModeAndCounts(t *testing.T) {
	const source = "# Title\n\n**Bold** [link](https://example.invalid/a)\n"
	for _, scenario := range []struct {
		name, query string
		count       int
	}{
		{"markup", "**", 2},
		{"link-target", "https://example.invalid/a", 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(source)
			clickID(t, driver, renderedModeID)
			before := state.session.Current().Editor.Selection()
			clickID(t, driver, findDocumentID)
			if err := driver.Type(scenario.query); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode || len(state.find.matches) != scenario.count || len(state.find.visual) != scenario.count || state.sourceLocation == nil || state.message != "" {
				t.Fatalf("source-only find lost results or hint: mode=%v matches=%v visual=%v message=%q", state.mode, state.find.matches, state.find.visual, state.message)
			}
			if selection := state.session.Current().Editor.Selection(); selection != before {
				t.Fatalf("source-only find moved hidden selection from %+v to %+v", before, selection)
			}
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			if state.find.index != 1%scenario.count {
				t.Fatalf("source-only find failed to cycle results: index=%d", state.find.index)
			}
			if err := driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode || state.session.Current().Text() != source || driver.Snapshot().Focused == sourceID || state.session.Current().Editor.Selection() != before {
				t.Fatal("source-only find changed mode, source, focus, or hidden selection")
			}
		})
	}
}

func TestRenderedFindKeepsVisibleMatchesWhenSourceHasHiddenMatch(t *testing.T) {
	const source = "# Title\n\nNeedle alpha\n\n[Label](https://example.invalid/Needle)\n\nNeedle omega\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("Needle"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || len(state.find.matches) != 3 || len(state.find.visual) != 3 || state.message != "" {
		t.Fatalf("mixed find lost visible results or hidden-match hint: mode=%v matches=%v visual=%+v message=%q", state.mode, state.find.matches, state.find.visual, state.message)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if state.find.visual[state.find.index].block != -1 {
		t.Fatal("hidden URL did not join source navigation")
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.active || state.rich.input.Selection() != (text.Range{Start: 0, End: len("Needle")}) || state.rich.input.String() != "Needle omega" || driver.Snapshot().Focused != richInputID || state.session.Current().Text() != source {
		t.Fatalf("visible result did not remain navigable: mode=%v active=%v focus=%v source=%q", state.mode, state.rich.active, driver.Snapshot().Focused, state.session.Current().Text())
	}
}

func TestRenderedFindEditedParagraphBeforeHiddenLinkStaysNavigable(t *testing.T) {
	const original = "# 周记与发布清单\n\n" +
		"今天记录中文、English、数字 2026；行内代码 `go test ./...`。 追加记录：构建通过，排版继续。\n\n" +
		"## 本周任务\n\n- [x] 审阅文档\n- [x] 检查构建\n\n" +
		"| 项目 | 负责人 | 状态 |   |\n| :--- | :---: | ---: | --- |\n| 文档 A | 小林 | 进行中 |   |\n|   版本 1.0|   |   |   通过|\n\n" +
		"> 提醒：先看原文，确认安全后才修改。\n\n" +
		"**重点**、*强调*、~~划掉~~、[链接](https://example.com) 和 $E=mc^2$。\n"
	edited := strings.Replace(original, "排版继续。", "排版继续。 example", 1)
	path := filepath.Join(t.TempDir(), "draft.md")
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Type(" example"); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != edited {
		t.Fatalf("rendered edit produced %q", state.session.Current().Text())
	}
	clickID(t, driver, findDocumentID)
	if err := driver.Type("example"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || len(state.find.matches) != 2 || len(state.find.visual) != 2 || state.find.visual[0].block != 1 || state.find.visual[1].block != -1 || state.message != "" {
		t.Fatalf("edited paragraph and hidden URL were not separated: mode=%v matches=%v visual=%+v message=%q", state.mode, state.find.matches, state.find.visual, state.message)
	}
	const visiblePrefix = "今天记录中文、English、数字 2026；行内代码 go test ./...。 追加记录：构建通过，排版继续。 "
	startCaret, startOK := state.preview.blocks[1].view.CaretAt(len(visiblePrefix))
	endCaret, endOK := state.preview.blocks[1].view.CaretAt(len(visiblePrefix + "example"))
	if !startOK || !endOK || math.Abs(float64(startCaret.Y-endCaret.Y)) > 1 || endCaret.X <= startCaret.X {
		t.Fatalf("the example text has no single-line rendered geometry: start=%+v end=%+v", startCaret, endCaret)
	}
	var highlight ui.Rect
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Bounds.Y > state.previewRect.Y+40 && primitive.Bounds.Y < state.previewRect.Y+220 && primitive.Color.Alpha > 0.3 && primitive.Color.Alpha < 0.4 {
			highlight = primitive.Bounds
			break
		}
	}
	if math.Abs(float64(highlight.X-startCaret.X)) > 1 || math.Abs(float64(highlight.X+highlight.Width-endCaret.X)) > 1 || math.Abs(float64(highlight.Y-startCaret.Y)) > 1 {
		t.Fatalf("visible highlight %+v misses example rendered span %.1f..%.1f at y=%.1f", highlight, startCaret.X, endCaret.X, startCaret.Y)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	start := utf8.RuneCountInString(visiblePrefix)
	if !state.rich.active || state.rich.input.String() != visiblePrefix+"example" || state.rich.input.Selection() != (text.Range{Start: start, End: start + len("example")}) || driver.Snapshot().Focused != richInputID || state.session.Current().Text() != edited {
		t.Fatalf("visible paragraph result was not selected: active=%v selection=%+v focus=%v source=%q", state.rich.active, state.rich.input.Selection(), driver.Snapshot().Focused, state.session.Current().Text())
	}
	state.saveActive(false)
	if state.session.Current().Dirty() {
		t.Fatal("edited Markdown did not save")
	}
	clickID(t, driver, findDocumentID)
	if state.mode != renderedMode || len(state.find.visual) != 2 || state.find.visual[1].block != -1 || strings.Contains(state.message, "手动切换") {
		t.Fatalf("saved document lost source-backed matches: mode=%v visual=%+v message=%q", state.mode, state.find.visual, state.message)
	}
}

func TestRenderedFindFormattedChineseSpanHighlightsAndSelects(t *testing.T) {
	const source = "# 周记与发布清单\n\n今天记录中文、English、数字 2026；行内代码 `go test ./...`。\n\n" +
		"**重点**、*强调*、~~划掉~~、[链接](https://example.com) 和 $E=mc^2$。\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("重点"); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || len(state.find.matches) != 1 || len(state.find.visual) != 1 || state.find.visual[0] != (renderedMatch{block: 2, start: 0, end: len("重点")}) || strings.Contains(state.message, "手动切换") {
		t.Fatalf("visible bold text was treated as source-only: mode=%v matches=%v visual=%+v message=%q", state.mode, state.find.matches, state.find.visual, state.message)
	}
	startCaret, startOK := state.preview.blocks[2].view.CaretAt(0)
	endCaret, endOK := state.preview.blocks[2].view.CaretAt(len("重点"))
	if !startOK || !endOK || endCaret.X <= startCaret.X {
		t.Fatalf("bold text has no rendered geometry: start=%+v end=%+v", startCaret, endCaret)
	}
	var highlight ui.Rect
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color.Alpha > 0.3 && primitive.Color.Alpha < 0.4 && math.Abs(float64(primitive.Bounds.Y-startCaret.Y)) <= 1 {
			highlight = primitive.Bounds
			break
		}
	}
	if math.Abs(float64(highlight.X-startCaret.X)) > 1 || math.Abs(float64(highlight.X+highlight.Width-endCaret.X)) > 1 || math.Abs(float64(highlight.Y-startCaret.Y)) > 1 {
		t.Fatalf("bold-text highlight %+v misses rendered glyph span %.1f..%.1f at y=%.1f", highlight, startCaret.X, endCaret.X, startCaret.Y)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || !state.rich.active || state.rich.input.Selection() != (text.Range{Start: 0, End: 2}) || driver.Snapshot().Focused != richInputID || state.session.Current().Text() != source {
		t.Fatalf("Esc did not select visible bold text: selection=%+v mode=%v focus=%v", state.rich.input.Selection(), state.mode, driver.Snapshot().Focused)
	}
}

func TestRenderedFindLinkLabelKeepsHiddenURLSeparate(t *testing.T) {
	const source = "# 标题\n\n**重点**、[example](https://example.com) 和 example。\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("example"); err != nil {
		t.Fatal(err)
	}
	start := len("重点、")
	if state.mode != renderedMode || len(state.find.matches) != 3 || len(state.find.visual) != 3 || state.find.visual[0] != (renderedMatch{block: 1, start: start, end: start + len("example")}) || state.find.visual[1].block != -1 || state.message != "" {
		t.Fatalf("link label and URL were not separated: mode=%v matches=%v visual=%+v message=%q", state.mode, state.find.matches, state.find.visual, state.message)
	}
	startCaret, startOK := state.preview.blocks[1].view.CaretAt(start)
	endCaret, endOK := state.preview.blocks[1].view.CaretAt(start + len("example"))
	if !startOK || !endOK || endCaret.X <= startCaret.X {
		t.Fatalf("link label has no rendered geometry: start=%+v end=%+v", startCaret, endCaret)
	}
	var highlight ui.Rect
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color.Alpha > 0.3 && primitive.Color.Alpha < 0.4 && math.Abs(float64(primitive.Bounds.Y-startCaret.Y)) <= 1 {
			highlight = primitive.Bounds
			break
		}
	}
	if math.Abs(float64(highlight.X-startCaret.X)) > 1 || math.Abs(float64(highlight.X+highlight.Width-endCaret.X)) > 1 || math.Abs(float64(highlight.Y-startCaret.Y)) > 1 {
		t.Fatalf("link highlight %+v misses rendered glyph span %.1f..%.1f at y=%.1f", highlight, startCaret.X, endCaret.X, startCaret.Y)
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	labelStart := utf8.RuneCountInString("重点、")
	if state.mode != renderedMode || !state.rich.active || state.rich.input.Selection() != (text.Range{Start: labelStart, End: labelStart + len("example")}) || driver.Snapshot().Focused != richInputID || state.session.Current().Text() != source {
		t.Fatalf("Esc did not select the visible link label: selection=%+v mode=%v focus=%v", state.rich.input.Selection(), state.mode, driver.Snapshot().Focused)
	}
}

func TestSourceOnlySyntaxFindDefersDuringComposition(t *testing.T) {
	const source = "**Bold** paragraph\n\n```go\ncode\n```\n"
	state, driver := compositionDriver(t, source)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	before := state.session.Current().Editor.Selection()
	clickID(t, driver, findDocumentID)
	if err := driver.Type("**"); err != nil {
		t.Fatal(err)
	}
	if !state.find.engine.Deferred || state.mode != renderedMode || len(state.find.matches) != 0 || state.session.Current().Editor.Selection() != before {
		t.Fatalf("source-only find did not defer during composition: deferred=%v mode=%v matches=%v", state.find.engine.Deferred, state.mode, state.find.matches)
	}
	if _, composing := state.codeBlock.input.Composition(); !composing {
		t.Fatal("search discarded the composing code editor")
	}
	state.codeBlock = codeBlockEditor{}
	syncDocumentFind(state)
	if state.find.engine.Deferred || state.mode != renderedMode || len(state.find.matches) != 2 || state.sourceLocation == nil || state.message != "" || state.session.Current().Editor.Selection() != before {
		t.Fatalf("source-only result was not resumed: deferred=%v mode=%v matches=%v message=%q", state.find.engine.Deferred, state.mode, state.find.matches, state.message)
	}
}

func TestDocumentFindReprojectsSourceResultAfterSwitchingToRendered(t *testing.T) {
	const source = "# Title\n\nNeedle text\n"
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, findDocumentID)
	if err := driver.Type("Needle"); err != nil {
		t.Fatal(err)
	}
	if state.mode != editMode || state.find.mode != editMode || len(state.find.matches) != 1 {
		t.Fatalf("source find did not select result: mode=%v findMode=%v matches=%v", state.mode, state.find.mode, state.find.matches)
	}
	clickID(t, driver, renderedModeID)
	if state.mode != renderedMode || state.find.mode != renderedMode || len(state.find.visual) != 1 || state.find.visual[0].start != 0 || state.find.visual[0].end != len("Needle") {
		t.Fatalf("switching views retained a source-only result: mode=%v findMode=%v visual=%+v", state.mode, state.find.mode, state.find.visual)
	}
}

func TestOpeningFindPreservesSplitAndReadViews(t *testing.T) {
	for _, mode := range []viewMode{splitMode, readMode} {
		state := newModel()
		state.mode = mode
		openDocumentFind(state)
		if state.mode != mode || !state.find.open || state.focusRequest != findInputID {
			t.Fatalf("opening find changed view %v to %v", mode, state.mode)
		}
	}
}

func TestReadModeFindDoesNotMoveHiddenSourceSelection(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\n**Needle** tail\n")
	clickID(t, driver, readModeID)
	before := state.session.Current().Editor.Selection()
	clickID(t, driver, findDocumentID)
	if err := driver.Type("Needle"); err != nil {
		t.Fatal(err)
	}
	if state.mode != readMode || len(state.find.matches) != 1 || state.sourceLocation != nil || state.message != "" {
		t.Fatalf("read find lost view, result, or hint: mode=%v matches=%v message=%q", state.mode, state.find.matches, state.message)
	}
	if selection := state.session.Current().Editor.Selection(); selection != before {
		t.Fatalf("read find moved hidden source selection from %+v to %+v", before, selection)
	}
}

func TestWorkspaceResultPreservesRenderedModeForSafeAndComplexMatches(t *testing.T) {
	for _, scenario := range []struct {
		name, body string
		safe       bool
	}{
		{"plain", "# Title\n\n目标 内容\n", true},
		{"bom-crlf", "\xef\xbb\xbf# Title\r\n\r\n目标 内容\r\n", true},
		{"formatted", "# Title\n\n**目标** 内容\n", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "note.md")
			if err := os.WriteFile(path, []byte(scenario.body), 0644); err != nil {
				t.Fatal(err)
			}
			var hits []workspace.SearchHit
			if _, err := workspace.Search(context.Background(), root, workspace.SearchOptions{Query: "目标"}, func(hit workspace.SearchHit) bool {
				hits = append(hits, hit)
				return true
			}); err != nil || len(hits) != 1 {
				t.Fatalf("search hits=%+v err=%v", hits, err)
			}
			state, driver := testDriver(t)
			state.session.Root = root
			state.mode = renderedMode
			state.workspaceSearch.open = true
			state.workspaceSearch.results = hits
			state.openWorkspaceResult(hits[0])
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.mode != renderedMode || state.session.Current().Text() != strings.TrimPrefix(scenario.body, "\xef\xbb\xbf") || state.session.Current().Dirty() || len(state.workspaceSearch.results) != 1 {
				t.Fatalf("result changed view, file, or result list: mode=%v text=%q results=%d", state.mode, state.session.Current().Text(), len(state.workspaceSearch.results))
			}
			if scenario.safe {
				if !state.rich.active || state.rich.input.Selection() != (text.Range{Start: 0, End: 2}) || driver.Snapshot().Focused != richInputID {
					t.Fatalf("safe result not selected in rendered text: active=%v focus=%v", state.rich.active, driver.Snapshot().Focused)
				}
			} else if state.sourceLocation == nil || driver.Snapshot().Focused == sourceID {
				t.Fatalf("complex result lacked explicit-source guidance: message=%q focus=%v", state.message, driver.Snapshot().Focused)
			}
		})
	}
}

func TestComplexWorkspaceResultDoesNotMoveHiddenSourceSelection(t *testing.T) {
	const source = "# Title\n\nAlpha text\n\n**Needle** tail\n"
	root := t.TempDir()
	path := filepath.Join(root, "note.md")
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []workspace.SearchHit
	if _, err := workspace.Search(context.Background(), root, workspace.SearchOptions{Query: "Needle"}, func(hit workspace.SearchHit) bool {
		hits = append(hits, hit)
		return true
	}); err != nil || len(hits) != 1 {
		t.Fatalf("search hits=%v err=%v", hits, err)
	}
	state, driver := testDriver(t)
	state.session.Root = root
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	state.session.Current().Editor.SetSelection(text.Range{Start: 2, End: 2})
	before := state.session.Current().Editor.Selection()
	state.workspaceSearch.results = hits
	state.openWorkspaceResult(hits[0])
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.mode != renderedMode || len(state.workspaceSearch.results) != 1 || state.session.Current().Text() != source || !state.rich.active || state.message != "" {
		t.Fatalf("complex result lost view, results, or hint: mode=%v results=%d message=%q", state.mode, len(state.workspaceSearch.results), state.message)
	}
	if selection := state.session.Current().Editor.Selection(); selection != before {
		t.Fatalf("complex result moved hidden source selection from %+v to %+v", before, selection)
	}
	if driver.Snapshot().Focused != richInputID || state.rich.input.Selection() != (text.Range{Start: 0, End: 6}) {
		t.Fatal("formatted workspace result did not focus rendered text")
	}
}

func TestWorkspaceResultPreservesOtherMarkdownViews(t *testing.T) {
	const source = "# Title\n\n目标 内容\n"
	for _, scenario := range []struct {
		name string
		mode viewMode
	}{{"split", splitMode}, {"read", readMode}} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "note.md")
			if err := os.WriteFile(path, []byte(source), 0644); err != nil {
				t.Fatal(err)
			}
			var hits []workspace.SearchHit
			if _, err := workspace.Search(context.Background(), root, workspace.SearchOptions{Query: "目标"}, func(hit workspace.SearchHit) bool {
				hits = append(hits, hit)
				return true
			}); err != nil || len(hits) != 1 {
				t.Fatalf("search hits=%+v err=%v", hits, err)
			}
			state, driver := testDriver(t)
			state.session.Root = root
			state.mode = scenario.mode
			state.workspaceSearch.results = hits
			state.openWorkspaceResult(hits[0])
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if state.mode != scenario.mode || state.session.Current().Text() != source || len(state.workspaceSearch.results) != 1 {
				t.Fatalf("result switched view or lost data: mode=%v source=%q", state.mode, state.session.Current().Text())
			}
			if scenario.mode == readMode && (state.message != "" || driver.Snapshot().Focused == sourceID || len(state.parsed.Blocks) == 0) {
				t.Fatalf("read result lacked source guidance: message=%q focus=%v", state.message, driver.Snapshot().Focused)
			}
		})
	}
}
