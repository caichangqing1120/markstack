package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/vectorrender"
)

func TestTechnicalVectorClipKeepsScaledEdgeStroke(t *testing.T) {
	scene := vectorrender.Scene{Width: 200, Height: 220, Ops: []vectorrender.Op{
		{Kind: vectorrender.Line, Size: 2, Points: []vectorrender.Point{{X: 10, Y: 106}, {X: 55, Y: 106}}},
		{Kind: vectorrender.Line, Size: 2, Points: []vectorrender.Point{{X: 10, Y: 180}, {X: 55, Y: 180}}},
	}}
	appearance := markdownAppearance{palette: colors{muted: ui.RGB(70, 70, 70)}}
	var canvas gfx.Canvas
	paintVector(&canvas, scene, 10, 10, .1, ui.Rect{Width: 30, Height: 20}, appearance, ui.Color{})
	visible := len(canvas.Rectangles()) + len(canvas.Triangles())
	canvas.Reset()
	paintVector(&canvas, scene, 10, 10, .1, ui.Rect{}, appearance, ui.Color{})
	if total := len(canvas.Rectangles()) + len(canvas.Triangles()); visible == 0 || visible*2 != total {
		t.Fatalf("clip should keep the edge stroke and skip the distant one: visible=%d, all=%d", visible, total)
	}
}

func TestTechnicalVectorClampsTallDashedLifelineToClip(t *testing.T) {
	scene := vectorrender.Scene{Width: 120, Height: 2400, Ops: []vectorrender.Op{
		{Kind: vectorrender.Line, Size: 1.2, Dashed: true, Points: []vectorrender.Point{{X: 60, Y: 40}, {X: 60, Y: 2360}}},
	}}
	appearance := markdownAppearance{palette: colors{muted: ui.RGB(70, 70, 70)}}
	var canvas gfx.Canvas
	paintVector(&canvas, scene, 0, 0, 1, ui.Rect{X: 0, Y: 400, Width: 200, Height: 180}, appearance, ui.Color{})
	clippedRects, clippedTris := len(canvas.Rectangles()), len(canvas.Triangles())
	canvas.Reset()
	paintVector(&canvas, scene, 0, 0, 1, ui.Rect{}, appearance, ui.Color{})
	fullRects := len(canvas.Rectangles())
	if clippedTris != 0 || clippedRects == 0 || clippedRects >= fullRects/4 {
		t.Fatalf("tall dashed lifeline was not clamped efficiently: clippedRects=%d clippedTris=%d fullRects=%d", clippedRects, clippedTris, fullRects)
	}
}

func TestTechnicalCoffeeSequenceScrollKeepsLayout(t *testing.T) {
	diagram := `sequenceDiagram
autonumber
actor 顾客 as 顾客 🚀
participant 门店 as ☕ 咖啡小程序
participant 订单
participant 支付
participant 库存
participant 通知
` + strings.Repeat(`alt 支付成功
顾客->>+门店: 下单<br/>拿铁
门店->>订单: 创建订单
订单->>支付: 确认支付
else 支付失败
Note over 订单,支付: 请重试<br/>核对订单
门店-->>-顾客: 返回结果
end
`, 6) + `opt 确认订单
订单->>库存: 预扣库存
end
门店->>通知: 通知制作完成
`
	if lines := strings.Count(diagram, "\n"); lines != 60 {
		t.Fatalf("fixture has %d Mermaid lines", lines)
	}
	source := "# 咖啡下单\n\n```mermaid\n" + diagram + "```\n\n## 取餐\n"
	state, driver, _, _ := renderedSourceCollisionFixture(t, source, false, 1200)
	if len(state.preview.blocks) != 3 || len(state.preview.blocks[1].vector.Ops) == 0 || !hasText(driver, "☕ 咖啡小程序") || hasText(driver, "通知制作完成") {
		t.Fatal("expected a native diagram with only the first part visible")
	}
	viewport := state.previewRect
	wheel := func(delta float32) {
		t.Helper()
		if err := driver.Scroll(gfx.ScrollEvent{X: viewport.X + 12, Y: viewport.Y + 100, DeltaY: delta, Precise: true}); err != nil {
			t.Fatal(err)
		}
	}
	assertScrollUsesLayout := func() {
		t.Helper()
		key := state.preview.layoutKey
		firstOp := &state.preview.blocks[1].vector.Ops[0]
		height, tailTop := state.preview.Height(), state.preview.blocks[2].top
		if key == (previewLayoutKey{}) {
			t.Fatal("preview layout key was cleared")
		}
		for range 4 {
			previousScroll := state.previewScroll
			wheel(44)
			if state.previewScroll <= previousScroll || state.preview.layoutKey != key || &state.preview.blocks[1].vector.Ops[0] != firstOp {
				t.Fatal("wheel did not advance using the same vector layout")
			}
			if state.preview.Height() != height || state.preview.blocks[2].top != tailTop {
				t.Fatal("cached frames moved the following block or changed document height")
			}
		}
	}
	idleHeight, idleTail := state.preview.Height(), state.preview.blocks[2].top
	assertScrollUsesLayout()
	wheel(-10000)
	clickID(t, driver, renderedRows.At(1))
	if !state.codeBlock.active || state.codeBlock.input.String() != strings.TrimSuffix(diagram, "\n") {
		t.Fatal("could not activate the Mermaid source editor")
	}
	if state.preview.Height() <= idleHeight || state.preview.blocks[2].top <= idleTail {
		t.Fatal("source editor did not reserve height before the following block")
	}
	assertScrollUsesLayout()
	block := &state.preview.blocks[1]
	wheel(previewTopInset + block.top + block.editorHeight - state.previewScroll)
	if !state.codeBlock.active || !hasText(driver, "☕ 咖啡小程序") || hasText(driver, "通知制作完成") {
		t.Fatal("active source editor did not keep the visible portion of the diagram")
	}
	wheel(-10000)
	clickID(t, driver, renderedRows.At(0))
	if state.codeBlock.active || state.preview.Height() != idleHeight || state.preview.blocks[2].top != idleTail {
		t.Fatal("leaving the source editor did not restore the original geometry")
	}
}

func TestCodeHighlightFencedLinesReuseAndReset(t *testing.T) {
	const line = "package main"
	var cache codeBlockLineHighlights
	cache.prepare(1, "go", line, false)
	first := cache.runs(line)
	cache.prepare(1, "go", line, false)
	if reused := cache.runs(line); len(first) == 0 || len(reused) == 0 || &first[0] != &reused[0] {
		t.Fatal("unchanged fenced line was highlighted again or has no highlighting")
	}
	for _, next := range []struct {
		index           int
		language, value string
		dark            bool
	}{
		{2, "go", line, false},
		{2, "python", line, false},
		{2, "python", line, true},
		{2, "python", line + "\nprint(1)", true},
	} {
		cache.prepare(next.index, next.language, next.value, next.dark)
		if len(cache.lines) != 0 {
			t.Fatalf("fenced highlight cache retained stale lines after %+v", next)
		}
		cache.runs(line)
	}
}

func TestTechnicalDriverEditAndSingleUndo(t *testing.T) {
	for _, fixture := range []struct {
		name, source, body, before, after string
		reading                           bool
	}{
		{"math", "$$\n\\frac{x}{b}\n$$\n", `\frac{x}{b}`, "x", "n", true},
		{"single-line", "$$x^2$$\n", "x^2", "x", "n", false},
		{"mermaid", "```mermaid\ngraph LR\nA[before] --> B{Done}\n```\n", "graph LR\nA[before] --> B{Done}", "before", "after", false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			source := "Price \\$100 and $$200.\n\n" + fixture.source + "\nTail `unchanged`.\n"
			state, driver, path, original := renderedSourceCollisionFixture(t, source, fixture.reading, 1200)
			if len(state.preview.blocks) != 3 || state.preview.blocks[1].vector.Width == 0 || !hasText(driver, fixture.before) {
				t.Fatalf("native vector missing: %+v", state.preview.displayMath)
			}
			if fixture.reading {
				clickID(t, driver, readModeID)
				clickID(t, driver, technicalPreviewRows.At(1))
			} else {
				clickID(t, driver, renderedRows.At(1))
			}
			if !state.codeBlock.active || state.codeBlock.input.String() != fixture.body {
				t.Fatal("click did not activate the exact source body")
			}
			at := strings.Index(fixture.body, fixture.before)
			state.codeBlock.input.SetSelection(text.Range{Start: at, End: at + len(fixture.before)})
			if err := driver.Type(fixture.after); err != nil {
				t.Fatal(err)
			}
			if !hasText(driver, fixture.after) || !state.codeBlock.active || state.preview.blocks[1].vector.Width == 0 {
				t.Fatal("editing did not update the live vector")
			}
			want := []byte(strings.Replace(string(original), fixture.before, fixture.after, 1))
			checkTechnicalSaved(t, state, driver, path, want)
			if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
				t.Fatal(err)
			}
			checkTechnicalSaved(t, state, driver, path, original)
			if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
				t.Fatal(err)
			}
			checkTechnicalSaved(t, state, driver, path, want)
		})
	}
}

func TestTechnicalDriverInlineSourceAndFallback(t *testing.T) {
	const source = "Alpha $\\frac{x}{b}$ omega.\n\n$$\n\\unknown{x}\n$$\n\n```mermaid\npie\nA: 4\n```\n"
	state, driver, path, original := renderedSourceCollisionFixture(t, source, false, 1200)
	if len(state.preview.blocks) != 3 || len(state.preview.blocks[0].technical) == 0 || !state.preview.blocks[1].mathFallback || state.preview.blocks[2].vector.Width != 0 || !hasText(driver, "不支持的公式") || !hasText(driver, "pie") {
		t.Fatal("expected inline vector, LaTeX diagnostic and source-only Mermaid")
	}
	clickID(t, driver, renderedRows.At(0))
	if !state.rich.active || state.rich.input.String() != `Alpha $\frac{x}{b}$ omega.` || len(state.preview.blocks[0].technical) != 0 {
		t.Fatal("active paragraph did not reveal original formula source")
	}
	start := strings.Index(state.rich.input.String(), "x")
	state.rich.input.SetSelection(text.Range{Start: start, End: start + 1})
	if err := driver.Type("n"); err != nil {
		t.Fatal(err)
	}
	want := []byte(strings.Replace(string(original), "{x}", "{n}", 1))
	checkTechnicalSaved(t, state, driver, path, want)
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	checkTechnicalSaved(t, state, driver, path, original)
	clickID(t, driver, readModeID)
	if len(state.preview.blocks[0].technical) == 0 {
		t.Fatal("leaving the editor did not restore the inline vector")
	}
}

func TestTechnicalCodeBlockActiveWrappedShowsFirstLine(t *testing.T) {
	diagram := `flowchart TD
    A["一个模糊的想法"] --> B

    subgraph S1["第一步：把问题问清楚"]
        B["为谁解决什么问题"] --> C["定义可衡量的成功标准"]
        C --> D["明确时间、资源与边界"]
    end

    D --> E

    subgraph S2["第二步：用最小成本验证"]
        E["找出最关键的假设"] --> F["制作最小可用原型"]
        F --> G["收集真实用户反馈"]
        G --> H{"关键假设成立？"}
        H -->|否| I["根据证据调整方案"]
        I --> E
    end

    H -->|是| J

    subgraph S3["第三步：把成果交付出去"]
        J["完善核心功能与异常处理"] --> K["检查质量与验收标准"]
        K --> L{"达到交付要求？"}
        L -->|否| J
        L -->|是| M["发布并观察实际效果"]
    end`
	source := "```mermaid\n" + diagram + "\n```\n"
	state, driver, _, _ := renderedSourceCollisionFixture(t, source, false, 720)
	if len(state.preview.blocks) != 1 || state.preview.blocks[0].vector.Width == 0 {
		t.Fatalf("expected rendered subgraph diagram: %+v", state.preview.blocks)
	}
	clickID(t, driver, renderedRows.At(0))
	if !state.codeBlock.active || !hasText(driver, "flowchart TD") {
		t.Fatalf("line 1 clipped when activating wrapped code block: active=%v editorHeight=%.1f", state.codeBlock.active, state.preview.blocks[0].editorHeight)
	}
	if state.codeBlock.view.MaxScrollY() > 0 {
		t.Fatalf("active wrapped code block still scrolls internally: maxScrollY=%.1f", state.codeBlock.view.MaxScrollY())
	}
}

func checkTechnicalSaved(t *testing.T, state *model, driver *app.Driver, path string, want []byte) {
	t.Helper()
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, want) || state.session.Current().Dirty() {
		t.Fatalf("saved %q, want %q, error=%v, message=%s", actual, want, err, state.message)
	}
}

func TestTechnicalClickOutsideActiveFlowchartExitsToEditableParagraph(t *testing.T) {
	source := "```mermaid\nflowchart TD\n    A[\"开始\"] --> B[\"结束\"]\n```\n"
	state, driver, _, _ := renderedSourceCollisionFixture(t, source, false, 720)
	clickID(t, driver, renderedRows.At(0))
	if !state.codeBlock.active || driver.Snapshot().Focused != codeInputID {
		t.Fatalf("flowchart did not activate: active=%v focus=%v", state.codeBlock.active, driver.Snapshot().Focused)
	}
	card := state.codeBlock.cardRect
	clickX := card.X + card.Width/2
	clickY := card.Y + card.Height + 28
	if clickY >= state.previewRect.Y+state.previewRect.Height {
		clickX = state.previewRect.X + 4
		clickY = card.Y + 12
	}
	if err := driver.Click(clickX, clickY); err != nil {
		t.Fatal(err)
	}
	if state.codeBlock.active || !state.rich.active || driver.Snapshot().Focused != richInputID {
		t.Fatalf("clicking outside active flowchart did not exit to paragraph: codeActive=%v richActive=%v focus=%v card=%+v preview=%+v",
			state.codeBlock.active, state.rich.active, driver.Snapshot().Focused, card, state.previewRect)
	}
	if err := driver.Type("后续说明"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("第二行"); err != nil {
		t.Fatal(err)
	}
	want := "```mermaid\r\nflowchart TD\r\n    A[\"开始\"] --> B[\"结束\"]\r\n```\r\n\r\n后续说明\r\n\r\n第二行"
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("typing after exiting flowchart = %q, want %q", got, want)
	}
}
