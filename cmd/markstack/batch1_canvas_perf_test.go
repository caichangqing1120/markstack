package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func pumpAndSync(t *testing.T, state *model, driver *app.Driver) {
	t.Helper()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
}

func TestH01_LocalIMECompositionGrowthShrinkAndHeadingRuleSync(t *testing.T) {
	state, driver := testDriver(t)
	state.dark = false
	source := "普通中英混排起始段落 MarkStack.\n\n# 一级标题 Heading One\n\n## 二级标题 Heading Two\n\n后续正文内容。\n"
	state.session.Current().ResetCleanContent("h01.md", source)
	state.mode = renderedMode
	if err := driver.Resize(960, 760); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	pumpAndSync(t, state, driver)

	if len(state.preview.blocks) < 4 {
		t.Fatalf("expected >=4 preview blocks, got %d", len(state.preview.blocks))
	}
	origH1Top, origH1Rule := state.preview.blocks[1].top, state.preview.blocks[1].rule
	origH2Top, origH2Rule := state.preview.blocks[2].top, state.preview.blocks[2].rule
	origTailTop := state.preview.blocks[3].top
	origViewHeight := state.preview.height
	if origH1Rule <= 0 || origH2Rule <= 0 {
		t.Fatalf("expected light-theme H1/H2 rules > 0, got h1=%v h2=%v", origH1Rule, origH2Rule)
	}
	origRanges := make([][2]int, len(state.preview.sourceBlocks))
	for i, sb := range state.preview.sourceBlocks {
		origRanges[i] = [2]int{sb.Start, sb.End}
	}

	for _, syllable := range []string{"n", "ni", "nih", "nihao"} {
		before := state.preview.perf
		if err := driver.Compose(syllable); err != nil {
			t.Fatal(err)
		}
		after := state.preview.perf
		if after.fullParseCount != before.fullParseCount {
			t.Fatalf("Compose(%q) triggered full parse (%d -> %d)", syllable, before.fullParseCount, after.fullParseCount)
		}
		if after.imageScanCount != before.imageScanCount {
			t.Fatalf("Compose(%q) triggered image scan (%d -> %d)", syllable, before.imageScanCount, after.imageScanCount)
		}
		if after.activeBlockLayoutCount-before.activeBlockLayoutCount != 1 {
			t.Fatalf("Compose(%q) activeBlockLayoutCount delta=%d, want 1", syllable, after.activeBlockLayoutCount-before.activeBlockLayoutCount)
		}
		if after.otherBlockLayoutCount != before.otherBlockLayoutCount {
			t.Fatalf("Compose(%q) otherBlockLayoutCount delta=%d, want 0", syllable, after.otherBlockLayoutCount-before.otherBlockLayoutCount)
		}
		if after.imeLocalHitCount-before.imeLocalHitCount != 1 {
			t.Fatalf("Compose(%q) did not hit local composition projection", syllable)
		}
		wantVisible := "普通中英混排起始段落 MarkStack." + syllable
		if got := markdownview.Plain(&state.parsed, 0); got != wantVisible {
			t.Fatalf("Compose(%q) renderedPlain=%q, want %q (must not accumulate prior preedit)", syllable, got, wantVisible)
		}
		for i, sb := range state.preview.sourceBlocks {
			if sb.Start != origRanges[i][0] || sb.End != origRanges[i][1] {
				t.Fatalf("Compose(%q) mutated sourceBlocks[%d]: got %d..%d want %d..%d", syllable, i, sb.Start, sb.End, origRanges[i][0], origRanges[i][1])
			}
		}
	}

	// Grow into multiple wrapped lines and verify H1/H2 top + rule + tail + view.height shift in lockstep.
	longPreedit := strings.Repeat("zhongwenpinyin", 14)
	if err := driver.Compose(longPreedit); err != nil {
		t.Fatal(err)
	}
	dh := state.preview.blocks[1].top - origH1Top
	if dh <= 10 {
		t.Fatalf("expected multi-line growth dh > 10, got %v", dh)
	}
	for _, check := range []struct {
		name string
		got  float32
		want float32
	}{
		{"H1.rule", state.preview.blocks[1].rule, origH1Rule + dh},
		{"H2.top", state.preview.blocks[2].top, origH2Top + dh},
		{"H2.rule", state.preview.blocks[2].rule, origH2Rule + dh},
		{"tail.top", state.preview.blocks[3].top, origTailTop + dh},
		{"view.height", state.preview.height, origViewHeight + dh},
	} {
		if math.Abs(float64(check.got-check.want)) > 0.01 {
			t.Fatalf("growth %s=%v, want %v", check.name, check.got, check.want)
		}
	}

	// Shrink back to short preedit and verify exact restoration.
	if err := driver.Compose("n"); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		name string
		got  float32
		want float32
	}{
		{"H1.top", state.preview.blocks[1].top, origH1Top},
		{"H1.rule", state.preview.blocks[1].rule, origH1Rule},
		{"H2.top", state.preview.blocks[2].top, origH2Top},
		{"H2.rule", state.preview.blocks[2].rule, origH2Rule},
		{"tail.top", state.preview.blocks[3].top, origTailTop},
		{"view.height", state.preview.height, origViewHeight},
	} {
		if math.Abs(float64(check.got-check.want)) > 0.01 {
			t.Fatalf("shrink %s=%v, want %v", check.name, check.got, check.want)
		}
	}

	// Explicit cancel restores source and keeps document clean.
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
		t.Fatal(err)
	}
	pumpAndSync(t, state, driver)
	if state.session.Current().Text() != source || state.session.Current().Dirty() {
		t.Fatalf("cancel dirtied or mutated source: dirty=%v text=%q", state.session.Current().Dirty(), state.session.Current().Text())
	}
	if got := markdownview.Plain(&state.parsed, 0); got != "普通中英混排起始段落 MarkStack." {
		t.Fatalf("after cancel renderedPlain=%q", got)
	}
}

func TestH02_MixedCJKLatEmojiForwardReverseSelectionAndCancel(t *testing.T) {
	initial := "前言Hello🌍世界Alpha🎉尾文\n"
	visible := strings.TrimSuffix(initial, "\n")

	for _, reverse := range []bool{false, true} {
		name := "forward"
		if reverse {
			name = "reverse"
		}
		t.Run(name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().ResetCleanContent("h02.md", initial)
			state.mode = renderedMode
			if err := driver.Resize(960, 720); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedRows.At(0))
			pumpAndSync(t, state, driver)

			// Select "Hello🌍世界" (runes [2, 10)).
			lo, hi := 2, 10
			if reverse {
				state.rich.input.MoveTo(hi, false)
				state.rich.input.MoveTo(lo, true)
			} else {
				state.rich.input.MoveTo(lo, false)
				state.rich.input.MoveTo(hi, true)
			}
			wantSel := state.rich.input.Selection()
			wantCaret := state.rich.input.Caret()
			pumpAndSync(t, state, driver)

			beforeHits := state.preview.perf.imeLocalHitCount
			if err := driver.Compose("nihao"); err != nil {
				t.Fatal(err)
			}
			if state.preview.perf.imeLocalHitCount <= beforeHits {
				t.Fatalf("%s: expected local composition hit on CJK+Latin+emoji selection replacement", name)
			}
			if got := markdownview.Plain(&state.parsed, 0); got != "前言nihaoAlpha🎉尾文" {
				t.Fatalf("%s: projected text=%q, want %q", name, got, "前言nihaoAlpha🎉尾文")
			}

			// Explicit TextCancelComposition must restore text, selection, and direction.
			if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
				t.Fatal(err)
			}
			pumpAndSync(t, state, driver)
			if state.rich.input.String() != visible {
				t.Fatalf("%s: input after cancel=%q, want %q", name, state.rich.input.String(), visible)
			}
			if state.rich.input.Selection() != wantSel || state.rich.input.Caret() != wantCaret {
				t.Fatalf("%s: selection/caret after cancel=(%+v, %d), want (%+v, %d)",
					name, state.rich.input.Selection(), state.rich.input.Caret(), wantSel, wantCaret)
			}
			if state.session.Current().Text() != initial || state.session.Current().Dirty() {
				t.Fatalf("%s: cancel mutated committed document", name)
			}
		})
	}
}

func TestH03_EmptyMarkedUnmarkExplicitCancelAndCommitSemantics(t *testing.T) {
	initial := "中文测试段落 Hello World\n"
	visible := strings.TrimSuffix(initial, "\n")

	t.Run("empty_marked_and_explicit_cancel", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().ResetCleanContent("h03a.md", initial)
		state.mode = renderedMode
		if err := driver.Resize(960, 720); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, renderedRows.At(0))
		state.rich.input.SetSelection(text.Range{Start: 2, End: 4}) // "测试"
		pumpAndSync(t, state, driver)

		// Empty marked text over selection: still composing, not committed.
		if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: ""}); err != nil {
			t.Fatal(err)
		}
		pumpAndSync(t, state, driver)
		if !state.rich.richComposing() {
			t.Fatal("empty TextSetMarked should remain in composition state")
		}
		if state.session.Current().Text() != initial {
			t.Fatal("empty TextSetMarked must not commit source")
		}

		// Driver.Cancel() is pointer cancel, NOT TextCancelComposition.
		if err := driver.Cancel(); err != nil {
			t.Fatal(err)
		}
		if !state.rich.richComposing() {
			t.Fatal("Driver.Cancel() must not be confused with TextCancelComposition")
		}

		// Explicit TextCancelComposition restores original text and selection.
		if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
			t.Fatal(err)
		}
		pumpAndSync(t, state, driver)
		if state.rich.richComposing() || state.rich.input.String() != visible || state.rich.input.Selection() != (text.Range{Start: 2, End: 4}) {
			t.Fatalf("explicit TextCancelComposition did not restore state: composing=%v value=%q sel=%+v",
				state.rich.richComposing(), state.rich.input.String(), state.rich.input.Selection())
		}
		if state.session.Current().Dirty() {
			t.Fatal("explicit TextCancelComposition dirtied document")
		}
	})

	t.Run("unmark_and_driver_compose_empty", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().ResetCleanContent("h03b.md", initial)
		state.mode = renderedMode
		if err := driver.Resize(960, 720); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, renderedRows.At(0))
		if err := driver.Key(gfx.KeyEnd, 0); err != nil {
			t.Fatal(err)
		}
		pumpAndSync(t, state, driver)

		if err := driver.Compose("ni"); err != nil {
			t.Fatal(err)
		}
		// Driver.Compose("") sends TextUnmark (distinct from TextCancelComposition).
		if err := driver.Compose(""); err != nil {
			t.Fatal(err)
		}
		pumpAndSync(t, state, driver)
		if state.rich.richComposing() {
			t.Fatal("Driver.Compose(\"\") / TextUnmark left composition active")
		}
		if state.preview.compBaseline.active {
			t.Fatal("unmark left stale compBaseline active")
		}
	})

	t.Run("commit_single_transaction_and_undo", func(t *testing.T) {
		state, driver := testDriver(t)
		state.session.Current().ResetCleanContent("h03c.md", initial)
		state.mode = renderedMode
		if err := driver.Resize(960, 720); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, renderedRows.At(0))
		if err := driver.Key(gfx.KeyEnd, 0); err != nil {
			t.Fatal(err)
		}
		pumpAndSync(t, state, driver)

		for _, s := range []string{"n", "ni", "nihao"} {
			if err := driver.Compose(s); err != nil {
				t.Fatal(err)
			}
		}
		if err := driver.Type("你好"); err != nil {
			t.Fatal(err)
		}
		pumpAndSync(t, state, driver)
		want := visible + "你好\n"
		if state.session.Current().Text() != want {
			t.Fatalf("after commit got %q, want %q", state.session.Current().Text(), want)
		}
		if state.rich.richComposing() || state.preview.compBaseline.active {
			t.Fatalf("after commit stale composition state remained: composing=%v baseline=%v", state.rich.richComposing(), state.preview.compBaseline.active)
		}
		// Single Undo restores original document cleanly.
		if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextUndo}); err != nil {
			t.Fatal(err)
		}
		if state.session.Current().Text() != initial {
			t.Fatalf("single Undo after commit got %q, want %q", state.session.Current().Text(), initial)
		}
	})
}

func TestH04_LocalCompositionMatchesFullRebuildDifferential(t *testing.T) {
	source := "差分验证普通段落 MarkStack.\n\n# 标题一 H1\n\n## 标题二 H2\n\n尾随段落内容。\n"

	runPath := func(disableLocal bool) (*model, *app.Driver) {
		state, driver := testDriver(t)
		state.dark = false
		state.preview.disableLocalComposition = disableLocal
		state.session.Current().ResetCleanContent("h04.md", source)
		state.mode = renderedMode
		if err := driver.Resize(900, 720); err != nil {
			t.Fatal(err)
		}
		clickID(t, driver, renderedRows.At(0))
		if err := driver.Key(gfx.KeyEnd, 0); err != nil {
			t.Fatal(err)
		}
		pumpAndSync(t, state, driver)
		return state, driver
	}

	localState, localDriver := runPath(false)
	fullState, fullDriver := runPath(true)

	assertEqual := func(step string) {
		t.Helper()
		if markdownview.Plain(&localState.parsed, 0) != markdownview.Plain(&fullState.parsed, 0) {
			t.Fatalf("%s: text mismatch local=%q full=%q", step, markdownview.Plain(&localState.parsed, 0), markdownview.Plain(&fullState.parsed, 0))
		}
		if len(localState.preview.blocks) != len(fullState.preview.blocks) {
			t.Fatalf("%s: block count mismatch %d != %d", step, len(localState.preview.blocks), len(fullState.preview.blocks))
		}
		for i := range localState.preview.blocks {
			lb, fb := localState.preview.blocks[i], fullState.preview.blocks[i]
			if math.Abs(float64(lb.top-fb.top)) > 0.01 ||
				math.Abs(float64(lb.height-fb.height)) > 0.01 ||
				math.Abs(float64(lb.rule-fb.rule)) > 0.01 {
				t.Fatalf("%s: block[%d] mismatch local=(top=%.2f h=%.2f rule=%.2f) full=(top=%.2f h=%.2f rule=%.2f)",
					step, i, lb.top, lb.height, lb.rule, fb.top, fb.height, fb.rule)
			}
		}
		if math.Abs(float64(localState.preview.height-fullState.preview.height)) > 0.01 {
			t.Fatalf("%s: view height mismatch local=%.2f full=%.2f", step, localState.preview.height, fullState.preview.height)
		}
		lc, lok := localState.rich.CaretBounds()
		fc, fok := fullState.rich.CaretBounds()
		if lok != fok || (lok && (math.Abs(float64(lc.X-fc.X)) > 0.01 || math.Abs(float64(lc.Y-fc.Y)) > 0.01)) {
			t.Fatalf("%s: CaretBounds mismatch local=(%+v,%v) full=(%+v,%v)", step, lc, lok, fc, fok)
		}
		// Hit-test parity at caret point and midpoint of block 0.
		if lok {
			probe := ui.Point{X: lc.X, Y: lc.Y + lc.Height/2}
			lo, lok2 := localState.rich.OffsetAt(probe)
			fo, fok2 := fullState.rich.OffsetAt(probe)
			if lok2 != fok2 || lo != fo {
				t.Fatalf("%s: OffsetAt mismatch local=(%d,%v) full=(%d,%v)", step, lo, lok2, fo, fok2)
			}
		}
	}

	steps := []string{"n", "ni", strings.Repeat("zhongwenpinyin", 14), "ni"}
	for _, s := range steps {
		if err := localDriver.Compose(s); err != nil {
			t.Fatal(err)
		}
		if err := fullDriver.Compose(s); err != nil {
			t.Fatal(err)
		}
		assertEqual("compose:" + s[:min(len(s), 8)])
	}
	if localState.preview.perf.imeLocalHitCount < uint64(len(steps)) {
		t.Fatalf("expected local path hits >= %d, got %d", len(steps), localState.preview.perf.imeLocalHitCount)
	}
	if fullState.preview.perf.imeLocalHitCount != 0 {
		t.Fatalf("expected full rebuild path hits == 0, got %d", fullState.preview.perf.imeLocalHitCount)
	}

	_, _ = localState.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
	_, _ = fullState.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
	pumpAndSync(t, localState, localDriver)
	pumpAndSync(t, fullState, fullDriver)
	assertEqual("after-cancel")
}

func TestH05_UnsafeCompositionFallbackWithoutPrematureCommit(t *testing.T) {
	cases := []struct {
		name   string
		source string
		row    int
	}{
		{"styled_span", "前文**加粗**后文\n", 0},
		{"link_span", "点击[官网](https://example.com)查看\n", 0},
		{"inline_html", "重点<mark>高亮</mark>文本\n", 0},
		{"inline_math", "公式 $a^2 + b^2 = c^2$ 示例\n", 0},
		{"quote_block", "> 引用段落文字\n", 0},
		{"heading_block", "## 二级标题文字\n", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().ResetCleanContent(tc.name+".md", tc.source)
			state.mode = renderedMode
			if err := driver.Resize(960, 720); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedRows.At(tc.row))
			pumpAndSync(t, state, driver)

			hitsBefore := state.preview.perf.imeLocalHitCount
			fallbacksBefore := state.preview.perf.imeLocalFallbackCount
			if err := driver.Compose("nihao"); err != nil {
				t.Fatal(err)
			}
			if state.preview.perf.imeLocalHitCount != hitsBefore {
				t.Fatalf("%s: unsafe block erroneously used local composition fast path", tc.name)
			}
			if state.preview.perf.imeLocalFallbackCount <= fallbacksBefore {
				t.Fatalf("%s: expected fallback counter to increment", tc.name)
			}
			if state.session.Current().Text() != tc.source || state.session.Current().Dirty() {
				t.Fatalf("%s: unsafe fallback prematurely committed preedit", tc.name)
			}
		})
	}

	t.Run("table_code_and_virtual", func(t *testing.T) {
		state, driver := testDriver(t)
		doc := "| A | B |\n| --- | --- |\n| 1 | 2 |\n\n```go\nfmt.Println(1)\n```\n"
		state.session.Current().ResetCleanContent("special.md", doc)
		state.mode = renderedMode
		if err := driver.Resize(960, 720); err != nil {
			t.Fatal(err)
		}
		// Table cell uses table editor, not rich local projection.
		clickID(t, driver, renderedTableCells.At(2))
		hitsBefore := state.preview.perf.imeLocalHitCount
		if err := driver.Compose("ni"); err != nil {
			t.Fatal(err)
		}
		if state.preview.perf.imeLocalHitCount != hitsBefore || state.session.Current().Text() != doc || state.session.Current().Dirty() {
			t.Fatal("table composition triggered rich local fast path or committed prematurely")
		}
		_, _ = state.onTableCellTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
		pumpAndSync(t, state, driver)

		// Code block uses code editor.
		clickID(t, driver, renderedRows.At(1))
		hitsBefore = state.preview.perf.imeLocalHitCount
		if err := driver.Compose("ni"); err != nil {
			t.Fatal(err)
		}
		if state.preview.perf.imeLocalHitCount != hitsBefore || state.session.Current().Text() != doc || state.session.Current().Dirty() {
			t.Fatal("code block composition triggered rich local fast path or committed prematurely")
		}
		_, _ = state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
		pumpAndSync(t, state, driver)

		// Virtual empty paragraph must not use non-virtual local fast path.
		state2, driver2 := testDriver(t)
		state2.session.Current().ResetCleanContent("empty.md", "")
		state2.mode = renderedMode
		if err := driver2.Resize(960, 720); err != nil {
			t.Fatal(err)
		}
		state2.focusRequest = richInputID
		pumpAndSync(t, state2, driver2)
		hitsBefore = state2.preview.perf.imeLocalHitCount
		if err := driver2.Compose("ni"); err != nil {
			t.Fatal(err)
		}
		if state2.preview.perf.imeLocalHitCount != hitsBefore || state2.session.Current().Text() != "" || state2.session.Current().Dirty() {
			t.Fatal("virtual paragraph composition erroneously hit non-virtual local path or committed")
		}
	})
}

func TestH06_CompositionOwnerProtectionAcrossSwitchesAndSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "h06.md")
	initial := "第一段内容\n\n第二段内容\n"
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	state.mode = renderedMode
	if err := driver.Resize(1080, 760); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	pumpAndSync(t, state, driver)

	if err := driver.Compose("nihao"); err != nil {
		t.Fatal(err)
	}
	// Click another block -> refused, keeps composition & focus.
	clickID(t, driver, renderedRows.At(1))
	if !state.rich.richComposing() || driver.Snapshot().Focused != richInputID {
		t.Fatalf("clicking another block lost composition owner: composing=%v focus=%v", state.rich.richComposing(), driver.Snapshot().Focused)
	}
	// Switch mode button -> refused.
	clickID(t, driver, editModeID)
	if state.mode != renderedMode || !state.rich.richComposing() {
		t.Fatalf("mode switch bypassed composition owner: mode=%v composing=%v", state.mode, state.rich.richComposing())
	}
	// Save while composing must not write uncommitted preedit to disk.
	state.saveActive(false)
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(disk) != initial {
		t.Fatalf("disk contains uncommitted preedit: %q", string(disk))
	}
	if strings.Contains(state.session.Current().Editor.CommittedString(), "nihao") {
		t.Fatal("CommittedString leaked uncommitted preedit")
	}
}

func TestH07_CompositionPreservesBOMCRLFLFDirtyAndEncoding(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bom-crlf.md")
	raw := append([]byte{0xEF, 0xBB, 0xBF}, []byte("第一段测试\r\n\r\n## 二级标题\r\n\r\n末尾保留内容\r\n")...)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	state.mode = renderedMode
	if err := driver.Resize(960, 720); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	pumpAndSync(t, state, driver)

	// Compose & Cancel: BOM, CRLF, dirty flag, and Undo history remain untouched.
	if err := driver.Compose("ceshi"); err != nil {
		t.Fatal(err)
	}
	if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
		t.Fatal(err)
	}
	pumpAndSync(t, state, driver)
	if state.session.Current().Dirty() || state.session.Current().Editor.CanUndo() {
		t.Fatalf("cancel altered dirty/history: dirty=%v canUndo=%v", state.session.Current().Dirty(), state.session.Current().Editor.CanUndo())
	}

	// Compose & Commit, then save: verify UTF-8 BOM and CRLF are preserved verbatim.
	if err := driver.Compose("hao"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("好"); err != nil {
		t.Fatal(err)
	}
	pumpAndSync(t, state, driver)
	if err := state.session.Save(state.session.Active, path); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte{0xEF, 0xBB, 0xBF}, []byte("第一段测试好\r\n\r\n## 二级标题\r\n\r\n末尾保留内容\r\n")...)
	if !bytes.Equal(saved, want) {
		t.Fatalf("saved bytes corrupted BOM/CRLF:\ngot:  %q\nwant: %q", saved, want)
	}
}

func TestH08_CJKLatinCriticalWidthNoLineJumpAndMetricAlignment(t *testing.T) {
	for _, cjkSpacing := range []bool{true, false} {
		label := fmt.Sprintf("cjkSpacing=%v", cjkSpacing)
		t.Run(label, func(t *testing.T) {
			state, driver := testDriver(t)
			state.preferences.CJKVisualSpacing = cjkSpacing
			para := "中文Alpha中文Beta中文Gamma中文Delta中文Epsilon中文Zeta中文Eta中文Target测试换行临界宽度End"
			doc := para + "\n\n下一段参考位置。\n"
			state.session.Current().ResetCleanContent("h08.md", doc)
			state.mode = renderedMode
			// Test several viewport widths including critical wrapping boundaries.
			for _, winW := range []int{740, 790, 820, 860, 920} {
				if err := driver.Resize(winW, 720); err != nil {
					t.Fatal(err)
				}
				state.deactivateRenderedView(state.session.Current())
				pumpAndSync(t, state, driver)

				nonEditHeight := state.preview.blocks[0].height
				nonEditNextTop := state.preview.blocks[1].top

				// Enter editing on block 0.
				clickID(t, driver, renderedRows.At(0))
				pumpAndSync(t, state, driver)
				if !state.rich.active || state.rich.index != 0 {
					t.Fatalf("winW=%d: failed to activate paragraph 0", winW)
				}
				if state.rich.activeMixedSpan(&state.parsed, &state.preview) {
					t.Fatalf("winW=%d: plain CJK+Latin paragraph must stay on plain editing path", winW)
				}
				editHeight := state.preview.blocks[0].height
				editNextTop := state.preview.blocks[1].top
				if math.Abs(float64(editHeight-nonEditHeight)) > 0.5 {
					t.Fatalf("winW=%d: line jump on entering edit! nonEditHeight=%.2f editHeight=%.2f", winW, nonEditHeight, editHeight)
				}
				if math.Abs(float64(editNextTop-nonEditNextTop)) > 0.5 {
					t.Fatalf("winW=%d: following block jumped on entering edit! before=%.2f after=%.2f", winW, nonEditNextTop, editNextTop)
				}

				// Verify CaretBounds <-> OffsetAt round-trip and SelectionContains consistency in active edit.
				targetIdx := strings.Index(para, "Target")
				targetEnd := targetIdx + len("Target")
				caretStart, ok1 := state.rich.caretBoundsAt(targetIdx, false)
				caretEnd, ok2 := state.rich.caretBoundsAt(targetEnd, false)
				if !ok1 || !ok2 || caretEnd.X <= caretStart.X {
					t.Fatalf("winW=%d: invalid caret bounds for Target: start=(%+v,%v) end=(%+v,%v)", winW, caretStart, ok1, caretEnd, ok2)
				}
				midPt := ui.Point{X: (caretStart.X + caretEnd.X) / 2, Y: caretStart.Y + caretStart.Height/2}
				hitOffset, hitOK := state.rich.OffsetAt(midPt)
				if !hitOK || hitOffset < targetIdx || hitOffset > targetEnd {
					t.Fatalf("winW=%d: OffsetAt midpoint=%d (%v), want in [%d, %d]", winW, hitOffset, hitOK, targetIdx, targetEnd)
				}
				if !state.rich.SelectionContains(midPt, targetIdx, targetEnd) {
					t.Fatalf("winW=%d: SelectionContains missed midpoint of Target", winW)
				}

				// Verify active-block PaintFindMatch aligns with active edit caret bounds!
				if state.rich.wrapCanvas != nil {
					var probe gfx.Canvas
					probe.SetTextEngine(&previewMeasurements{canvas: state.rich.wrapCanvas})
					hlColor := ui.RGB(20, 100, 180)
					hlColor.Alpha = 0.36
					x, _ := state.markdownColumn(state.previewRect)
					y := state.previewRect.Y + previewTopInset - state.previewScroll
					state.preview.PaintFindMatch(&probe, renderedMatch{block: 0, start: targetIdx, end: targetEnd}, x, y, hlColor)
					found := false
					for _, rect := range probe.Rectangles() {
						if rect.Color == hlColor {
							found = true
							if math.Abs(float64(rect.Bounds.X-caretStart.X)) > 0.5 || math.Abs(float64(rect.Bounds.Y-caretStart.Y)) > 0.5 {
								t.Fatalf("winW=%d: active PaintFindMatch (%+v) misaligned with caret (%+v)", winW, rect.Bounds, caretStart)
							}
						}
					}
					if !found {
						t.Fatalf("winW=%d: active PaintFindMatch painted no rectangles", winW)
					}
				}

				// Leave editing and confirm height stays identical.
				state.deactivateRenderedView(state.session.Current())
				pumpAndSync(t, state, driver)
				afterLeaveHeight := state.preview.blocks[0].height
				if math.Abs(float64(afterLeaveHeight-nonEditHeight)) > 0.5 {
					t.Fatalf("winW=%d: height shifted after leaving edit: %.2f -> %.2f", winW, nonEditHeight, afterLeaveHeight)
				}
			}
		})
	}
}

func TestH09_CJKLatinEdgeCasesAndConditionalNativeLayout(t *testing.T) {
	state, driver := testDriver(t)
	state.preferences.CJKVisualSpacing = true
	doc := "# 居中中文English标题很长用于验证多行居中标题布局 <!-- markstack:heading-center -->\n\n" +
		"带链接 [中文Link](https://example.com/docs) 测试。\n\n" +
		"普通中英混排段落Test。\n"
	state.session.Current().ResetCleanContent("h09.md", doc)

	// 1. splitMode conditionalizes native layout for technical blocks without losing links or height.
	state.mode = splitMode
	if err := driver.Resize(960, 720); err != nil {
		t.Fatal(err)
	}
	pumpAndSync(t, state, driver)
	if state.preview.LinkCount() < 1 {
		t.Fatalf("splitMode lost link registration: count=%d", state.preview.LinkCount())
	}
	for i := range state.preview.LinkCount() {
		if got := state.preview.Link(i); got != "https://example.com/docs" {
			t.Fatalf("splitMode link[%d]=%q, want https://example.com/docs", i, got)
		}
	}
	if len(state.preview.blocks[2].technical) == 0 {
		t.Fatal("expected splitMode CJK+Latin paragraph to use technical runs")
	}
	if state.preview.blocks[2].view.TextLen() != 0 {
		t.Fatal("expected splitMode technical block to skip redundant native layout.view.Layout")
	}

	// 2. renderedMode preserves centered heading and links, and PunctCompression no longer invalidates preview layoutKey.
	state.mode = renderedMode
	if err := driver.Resize(620, 720); err != nil {
		t.Fatal(err)
	}
	pumpAndSync(t, state, driver)
	if state.preview.LinkCount() < 1 {
		t.Fatalf("renderedMode lost link: count=%d", state.preview.LinkCount())
	}
	if len(state.preview.centeredHeadings) == 0 || !state.preview.centeredHeadings[0] {
		t.Fatal("expected heading 0 to be centered")
	}
	parsesBefore := state.preview.perf.fullParseCount
	state.preferences.PunctCompression = "edges"
	pumpAndSync(t, state, driver)
	if state.preview.perf.fullParseCount != parsesBefore {
		t.Fatalf("changing export-only PunctCompression triggered redundant preview reparse (%d -> %d)", parsesBefore, state.preview.perf.fullParseCount)
	}
	if state.preferences.EffectivePunctCompression() != "edges" {
		t.Fatal("PunctCompression preference must remain preserved for export/settings")
	}
}

func TestH11_BoundedIncrementalCacheEvictionAndIsolation(t *testing.T) {
	// 1. Decoded image cache: bounded at 64 entries AND pixel byte budget, hot entry survives.
	decoded := make(map[[32]byte]cachedDecodedImage)
	hot := sha256.Sum256([]byte("hot-bitmap"))
	storeDecodedImage(&decoded, hot, gfx.Bitmap{Width: 32, Height: 32}, 100)
	for i := range maxCachedDecodedImages + 30 {
		if entry, ok := decoded[hot]; ok {
			entry.lastUsed = decodedImageUseSeq.Add(1)
			decoded[hot] = entry
		}
		key := sha256.Sum256([]byte(fmt.Sprintf("cold-%d", i)))
		storeDecodedImage(&decoded, key, gfx.Bitmap{Width: 32, Height: 32}, 100)
	}
	if len(decoded) != maxCachedDecodedImages {
		t.Fatalf("decodedImages len=%d, want %d (must evict incrementally)", len(decoded), maxCachedDecodedImages)
	}
	if _, ok := decoded[hot]; !ok {
		t.Fatal("hot decoded image evicted")
	}
	// Pixel byte budget caps giant bitmaps without clearing the whole map.
	bigCache := make(map[[32]byte]cachedDecodedImage)
	for i := range 8 {
		key := sha256.Sum256([]byte(fmt.Sprintf("giant-%d", i)))
		// Each 2048x2048 RGBA = 16 MiB; budget 64 MiB holds at most 4.
		storeDecodedImage(&bigCache, key, gfx.Bitmap{Width: 2048, Height: 2048}, 1024)
	}
	if len(bigCache) != 4 {
		t.Fatalf("giant bitmap cache len=%d, want 4 under 64MiB budget", len(bigCache))
	}

	// 2. Path target cache: bounded at 256 entries, hot survives, isolated by owner.
	ownerA := &mediaCacheState{}
	ownerB := &mediaCacheState{}
	t.Cleanup(func() {
		clearPreviewImageTargetCache(ownerA)
		clearPreviewImageTargetCache(ownerB)
	})
	hotTarget := previewImageTargetKey{owner: ownerA, root: "/r", docPath: "/r/a.md", dest: "hot.png"}
	storePreviewImageTarget(hotTarget, previewImageTargetEntry{ok: true, checkedAt: time.Now()})
	storePreviewImageTarget(previewImageTargetKey{owner: ownerB, root: "/r", docPath: "/r/a.md", dest: "hot.png"}, previewImageTargetEntry{ok: false, checkedAt: time.Now()})
	for i := range maxCachedImageTargets + 40 {
		previewImageTargetCache.mu.Lock()
		_, _ = previewImageTargetCache.entries.Get(hotTarget)
		previewImageTargetCache.mu.Unlock()
		k := previewImageTargetKey{owner: ownerA, root: "/r", docPath: "/r/a.md", dest: fmt.Sprintf("img-%d.png", i)}
		storePreviewImageTarget(k, previewImageTargetEntry{ok: true, checkedAt: time.Now()})
	}
	previewImageTargetCache.mu.Lock()
	targetLen := previewImageTargetCache.entries.Len()
	_, hotHit := previewImageTargetCache.entries.Get(hotTarget)
	previewImageTargetCache.mu.Unlock()
	if targetLen != maxCachedImageTargets {
		t.Fatalf("target cache len=%d, want %d", targetLen, maxCachedImageTargets)
	}
	if !hotHit {
		t.Fatal("hot target entry evicted")
	}
	clearPreviewImageTargetCache(ownerA)
	previewImageTargetCache.mu.Lock()
	_, stillHotA := previewImageTargetCache.entries.Get(hotTarget)
	previewImageTargetCache.mu.Unlock()
	if stillHotA {
		t.Fatal("clearPreviewImageTargetCache did not remove ownerA entries")
	}

	// 3. Vector scene cache: bounded at 128, hot survives, isolated by face & fontGeneration.
	var pv previewView
	pv.fontFace = gfx.FontFamily("Sans")
	var canvas gfx.Canvas
	if engine := app.PlatformTextEngine(); engine != nil {
		canvas.SetTextEngine(engine)
	}
	_, _ = pv.cachedTechnicalScene(&canvas, "x + 0", true, 16)
	for i := 1; i <= maxCachedVectors+25; i++ {
		_, _ = pv.cachedTechnicalScene(&canvas, "x + 0", true, 16) // refresh hot key
		_, _ = pv.cachedTechnicalScene(&canvas, fmt.Sprintf("x + %d", i), true, 16)
	}
	if pv.reuse.vectorCache.Len() != maxCachedVectors {
		t.Fatalf("vectorCache len=%d, want %d", pv.reuse.vectorCache.Len(), maxCachedVectors)
	}
	hotKey := vectorCacheKey{math: true, size: 16, value: "x + 0", face: pv.fontFace, fontGeneration: canvas.FontGeneration()}
	if _, ok := pv.reuse.vectorCache.Get(hotKey); !ok {
		t.Fatal("hot vector cache entry was evicted")
	}
	otherFaceKey := vectorCacheKey{math: true, size: 16, value: "x + 0", face: gfx.FontFamily("Serif"), fontGeneration: canvas.FontGeneration()}
	if _, ok := pv.reuse.vectorCache.Get(otherFaceKey); ok {
		t.Fatal("vector cache collided across different font faces")
	}
}

func TestH12_ImageNegativeCacheRecoveryReplacementDocSwitchAndFontChange(t *testing.T) {
	dir := t.TempDir()
	docA := filepath.Join(dir, "a.md")
	docB := filepath.Join(dir, "b.md")
	imgPath := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(docA, []byte("![pic](pic.png)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docB, []byte("![pic](pic.png)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	state, _ := testDriver(t)
	if !state.openFile(docA) {
		t.Fatalf("openFile docA: %s", state.message)
	}
	curA := state.session.Current()
	t.Cleanup(func() { clearPreviewImageTargetCache(&state.media) })

	// Missing image populates 3-second negative cache.
	if _, ok := previewImageBitmap(state, curA, "pic.png"); ok {
		t.Fatal("expected missing pic.png to fail")
	}
	// Create image on disk immediately -> still blocked while negative TTL is active.
	png1 := makeTestPNGBytes(t, 12, 10, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	if err := os.WriteFile(imgPath, png1, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := previewImageBitmap(state, curA, "pic.png"); ok {
		t.Fatal("expected active 3s negative cache to suppress immediate re-stat")
	}

	// Simulate TTL expiry on the negative cache entry -> recovers newly appeared image.
	negKey := previewImageTargetKey{owner: &state.media, root: state.session.Root, docPath: curA.Path, dest: "pic.png"}
	previewImageTargetCache.mu.Lock()
	if entry, ok := previewImageTargetCache.entries.Get(negKey); ok {
		entry.checkedAt = time.Now().Add(-imageNegativeCacheTTL - time.Second)
		previewImageTargetCache.entries.Put(negKey, entry)
	}
	previewImageTargetCache.mu.Unlock()
	bmp1, ok := previewImageBitmap(state, curA, "pic.png")
	if !ok || bmp1.Width != 12 || bmp1.Height != 10 {
		t.Fatalf("expected recovered 12x10 bitmap after negative TTL expiry, got (%+v, %v)", bmp1, ok)
	}

	// Replace image file with different size & mtime -> cache invalidates and reloads new dimensions.
	png2 := makeTestPNGBytes(t, 28, 18, color.RGBA{R: 200, G: 50, B: 40, A: 255})
	if err := os.WriteFile(imgPath, png2, 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(imgPath, future, future)
	bmp2, ok := previewImageBitmap(state, curA, "pic.png")
	if !ok || bmp2.Width != 28 || bmp2.Height != 18 {
		t.Fatalf("expected replaced 28x18 bitmap, got (%+v, %v)", bmp2, ok)
	}

	// Evicting decodedImages forces clean reload (path cache holds no orphaned bitmap reference).
	clear(state.media.decodedImages)
	bmpReload, ok := previewImageBitmap(state, curA, "pic.png")
	if !ok || bmpReload.Width != 28 || bmpReload.Height != 18 {
		t.Fatalf("expected reload after decodedImages eviction, got (%+v, %v)", bmpReload, ok)
	}

	// Switching document path uses a distinct target key.
	if !state.openFile(docB) {
		t.Fatalf("openFile docB: %s", state.message)
	}
	bmpB, ok := previewImageBitmap(state, state.session.Current(), "pic.png")
	if !ok || bmpB.Width != 28 {
		t.Fatalf("expected docB image load to succeed, got (%+v, %v)", bmpB, ok)
	}
}

func TestItem8_RenderedEditorReadOnlyLocatorCache(t *testing.T) {
	state, driver := testDriver(t)
	source := "第一段含**粗体**与`代码`。\n\n第二段含[链接](https://example.com)测试。\n"
	state.session.Current().ResetCleanContent("item8.md", source)
	state.mode = renderedMode
	if err := driver.Resize(960, 720); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	pumpAndSync(t, state, driver)

	docID := state.session.Current().ID
	loc1 := state.rich.readOnlyLocator(docID, source)
	buildsAfterFirst := state.rich.locatorCache.builds
	loc2 := state.rich.readOnlyLocator(docID, source)
	if loc1 != loc2 || state.rich.locatorCache.builds != buildsAfterFirst {
		t.Fatalf("expected readOnlyLocator reuse for identical (docID, source): ptrSame=%v builds=%d->%d",
			loc1 == loc2, buildsAfterFirst, state.rich.locatorCache.builds)
	}

	// Repeated markdownCommandSelection queries reuse cached locator without rebuilding.
	for range 5 {
		if _, ok := state.markdownCommandSelection(app.TextEvent{}); !ok {
			t.Fatal("markdownCommandSelection returned false")
		}
	}
	if state.rich.locatorCache.builds != buildsAfterFirst {
		t.Fatalf("repeated markdownCommandSelection rebuilt locator: %d -> %d", buildsAfterFirst, state.rich.locatorCache.builds)
	}

	// Switching to another block in the same unchanged document preserves the cached read-only locator.
	clickID(t, driver, renderedRows.At(1))
	pumpAndSync(t, state, driver)
	locAfterSwitch := state.rich.readOnlyLocator(docID, source)
	if locAfterSwitch != loc1 {
		t.Fatal("activating another block in unchanged document lost cached read-only locator")
	}

	// Changing documentID or source invalidates and rebuilds.
	locDiffDoc := state.rich.readOnlyLocator(docID+1, source)
	if locDiffDoc == loc1 {
		t.Fatal("locator cache did not invalidate on documentID change")
	}
	locDiffSrc := state.rich.readOnlyLocator(docID, source+"\n新段落\n")
	if locDiffSrc == loc1 || locDiffSrc == locDiffDoc {
		t.Fatal("locator cache did not invalidate on source change")
	}

	// Sanity check exact equivalence with fresh NewLocator.
	fresh := markdownedit.NewLocator([]byte(source))
	if len(loc1.Blocks) != len(fresh.Blocks) {
		t.Fatalf("cached locator block count %d != fresh %d", len(loc1.Blocks), len(fresh.Blocks))
	}
}
