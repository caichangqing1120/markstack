package main

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"

	"markstack/internal/diagramrender"
	mdcommand "markstack/internal/markdownedit/command"
	"markstack/internal/mathrender"
	"markstack/internal/vectorrender"
)

func technicalTextX(t *testing.T, driver *app.Driver, value string) float32 {
	t.Helper()
	for _, label := range driver.Snapshot().Texts {
		if label.Value == value {
			return label.Bounds.X
		}
	}
	t.Fatalf("technical label %q is not visible", value)
	return 0
}

func TestTechnicalWideViewportScrollPreservesReadableTextAndVerticalWheel(t *testing.T) {
	left := strings.Repeat("中文长标签", 8)
	source := "```mermaid\nflowchart LR\nA[" + left + "] --> B[" + strings.Repeat("Middle label ", 7) + "] --> C[" + strings.Repeat("尾部标签", 8) + "]\n```\n\n" + strings.Repeat("paragraph\n\n", 60)
	state, driver := testDriver(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	state.session.Current().ResetCleanContent("wide.md", source)
	clickID(t, driver, readModeID)
	block := &state.preview.blocks[0]
	if block.vector.Width == 0 || block.vectorScale < .85 {
		t.Fatalf("wide diagram became unreadable: width=%v scale=%v", block.vector.Width, block.vectorScale)
	}
	label := ""
	for _, op := range block.vector.Ops {
		if op.Kind == vectorrender.Text && strings.Contains(op.Text, "中文") {
			label = op.Text
			break
		}
	}
	if label == "" {
		t.Fatal("native diagram has no Chinese label")
	}
	x := technicalTextX(t, driver, label)
	pointX := state.previewRect.X + state.previewRect.Width/2
	pointY := state.previewRect.Y + previewTopInset + block.top + 30
	key, scene := state.preview.layoutKey, &block.vector.Ops[0]
	if err := driver.Scroll(gfx.ScrollEvent{X: pointX, Y: pointY, DeltaX: 80, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if got := technicalTextX(t, driver, label); got >= x-40 || state.previewScroll != 0 {
		t.Fatalf("horizontal wheel moved the document or not the scene: x=%v -> %v scroll=%v", x, got, state.previewScroll)
	}
	if state.preview.layoutKey != key || &state.preview.blocks[0].vector.Ops[0] != scene {
		t.Fatal("horizontal wheel remeasured the scene")
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: pointX, Y: pointY, DeltaY: 64, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if state.previewScroll <= 0 {
		t.Fatal("plain vertical wheel was captured by diagram")
	}
	if state.session.Current().Text() != source || state.session.Current().Dirty() {
		t.Fatal("technical viewport persisted presentation state")
	}
}

func TestTechnicalVectorSelectionPaintsLabelsInsteadOfCoveringConnectors(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("```mermaid\nflowchart LR\nA[Start] --> B[Finish]\n```\n")
	clickID(t, driver, readModeID)
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	_, palette := state.look()
	selection := palette.accent
	selection.Alpha = .25
	count := 0
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color != selection {
			continue
		}
		count++
		if primitive.Bounds.Height > 28 {
			t.Fatalf("selection covers diagram lines instead of text: %+v", primitive.Bounds)
		}
	}
	if count < 2 {
		t.Fatalf("expected separate label highlights, got %d", count)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "flowchart LR\nA[Start] --> B[Finish]" {
		t.Fatalf("diagram copy lost full source contract: %q", got)
	}
}

func TestTechnicalViewportScrollbarDragShiftWheelAndDocumentIdentity(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	source := "```mermaid\nflowchart LR\nA[" + strings.Repeat("起点", 20) + "] --> B[" + strings.Repeat("终点", 20) + "] --> C[审阅]\n```\n\nTail"
	current := state.session.Current()
	current.ResetCleanContent("wide.md", source)
	clickID(t, driver, readModeID)
	viewport := state.preview.blocks[0].technicalViewport
	bar := m12Hit(t, driver, technicalScrollbars.At(0)).Bounds
	thumb := viewport.geometry.HorizontalThumb
	if err := driver.Press(thumb.X+thumb.Width/2, bar.Y+bar.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(bar.Right()-2, bar.Y+bar.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(bar.Right()-2, bar.Y+bar.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if viewport.offsetX <= 0 || viewport.dragging {
		t.Fatalf("native horizontal bar did not drag/release: %+v", viewport)
	}
	viewport.offsetX = 0
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: bar.X + 20, Y: bar.Y - 20, DeltaY: 42, Modifiers: gfx.ModifierShift, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if viewport.offsetX <= 0 || state.previewScroll != 0 {
		t.Fatal("Shift+wheel did not stay within the technical viewport")
	}
	oldID := current.ID
	state.newDocument()
	state.session.Current().ResetCleanContent("other.md", source)
	clickID(t, driver, readModeID)
	if state.session.Current().ID == oldID || state.preview.blocks[0].technicalViewport.offsetX != 0 {
		t.Fatal("horizontal position leaked into another document")
	}
	if current.Text() != source || current.Dirty() || current.Editor.CanUndo() {
		t.Fatal("view controls changed source or native Undo")
	}
}

func TestTechnicalViewportResizeDuringScrollbarDragCancelsOldGeometry(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	source := "```mermaid\nflowchart LR\nA[" + strings.Repeat("开始", 20) + "] --> B[" + strings.Repeat("结束", 20) + "] --> C[审阅]\n```"
	state.session.Current().ResetCleanContent("wide.md", source)
	clickID(t, driver, readModeID)
	viewport := state.preview.blocks[0].technicalViewport
	bar := m12Hit(t, driver, technicalScrollbars.At(0)).Bounds
	thumb := viewport.geometry.HorizontalThumb
	if err := driver.Press(thumb.X+4, bar.Y+bar.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(1600, 900); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(bar.Right()-2, bar.Y+bar.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(bar.Right()-2, bar.Y+bar.Height/2, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if state.preview.blocks[0].technicalMaxOffset() != 0 || viewport.offsetX != 0 || viewport.dragging {
		t.Fatalf("old scrollbar moved a now-fitting scene: %+v", viewport)
	}
}

func TestTechnicalDiagonalWheelKeepsDocumentVerticalComponent(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	source := "```mermaid\nflowchart LR\nA[" + strings.Repeat("开始", 20) + "] --> B[" + strings.Repeat("结束", 20) + "] --> C[审阅]\n```\n\n" + strings.Repeat("Tail\n\n", 60)
	state.session.Current().ResetCleanContent("wide.md", source)
	clickID(t, driver, readModeID)
	viewport := state.preview.blocks[0].technicalViewport
	if err := driver.Scroll(gfx.ScrollEvent{X: viewport.geometry.Bounds.X + 30, Y: viewport.geometry.Bounds.Y + 30, DeltaX: 50, DeltaY: 40, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if viewport.offsetX <= 0 || state.previewScroll <= 0 {
		t.Fatalf("diagonal event lost one axis: x=%v y=%v", viewport.offsetX, state.previewScroll)
	}
}

func TestTechnicalLazyViewportBecomesInteractiveAfterScroll(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	if err := d.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	body := "flowchart LR\nA[" + strings.Repeat("开始", 20) + "] --> B[" + strings.Repeat("结束", 20) + "]"
	src := strings.Repeat("paragraph\n\n", lazyPreviewThreshold+1) + "~~~mermaid\n" + body + "\n~~~\n"
	s.session.Current().ResetCleanContent("lazy.md", src)
	clickID(t, d, readModeID)
	last := len(s.preview.blocks) - 1
	if !s.preview.blocks[last].lazyPending || len(s.preview.viewportBlocks) != 1 || s.preview.viewportBlocks[0] != last {
		t.Fatal("the offscreen diagram should have an index before materialization")
	}
	if err := d.Scroll(gfx.ScrollEvent{X: s.previewRect.X + 30, Y: s.previewRect.Y + 50, DeltaY: 100000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	bar := m12Hit(t, d, technicalScrollbars.At(0)).Bounds
	if err := d.Scroll(gfx.ScrollEvent{X: bar.X + 15, Y: bar.Y - 12, DeltaX: 60, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if v := s.preview.blocks[last].technicalViewport; v == nil || v.offsetX <= 0 {
		t.Fatal("materialized diagram cannot scroll horizontally")
	}
}

func TestTechnicalNestedCalloutUsesTheSameWideViewport(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	body := "flowchart LR\nA[" + strings.Repeat("开始", 20) + "] --> B[" + strings.Repeat("结束", 20) + "] --> C[审阅]"
	source := "> [!NOTE]\n> ```mermaid\n> " + strings.ReplaceAll(body, "\n", "\n> ") + "\n> ```\n\nTail"
	state.session.Current().ResetCleanContent("nested.md", source)
	clickID(t, driver, readModeID)
	if len(state.preview.blocks) != 2 || state.preview.blocks[0].card.content == nil {
		t.Fatal("nested fixture is not a native callout")
	}
	inner := &state.preview.blocks[0].card.content.blocks[0]
	if inner.vector.Width == 0 || inner.vectorScale < .85 {
		t.Fatal("nested diagram is not a readable native scene")
	}
	bar := m12Hit(t, driver, technicalScrollbars.At(0)).Bounds
	if err := driver.Scroll(gfx.ScrollEvent{X: bar.X + 25, Y: bar.Y - 20, DeltaX: 60, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if inner.technicalViewport.offsetX <= 0 {
		t.Fatal("nested diagram was clipped without an accessible horizontal viewport")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if driver.Clipboard() != body+"\nTail" || state.session.Current().Text() != source {
		t.Fatalf("nested view leaked offsets or lost source copy: %q", driver.Clipboard())
	}
}

func TestTechnicalAuxiliaryPreviewKeepsFitWithoutInteractiveController(t *testing.T) {
	// Hover cards, reference panes and presentation slides reuse previewView but
	// have no document viewport input routing. Keep their existing full-scene fit.
	var canvas gfx.Canvas
	var document markdown.Document
	document.Parse("```mermaid\nflowchart LR\nA[First stage] --> B[Second stage] --> C[Final stage]\n```")
	var view previewView
	view.Layout(&canvas, components.MarkdownStyle{Size: 16, LineHeight: 26}, &document, 160, nil, nil, nil)
	block := view.blocks[0]
	if block.vector.Width == 0 || float32(block.vector.Width)*block.vectorScale > 140.01 {
		t.Fatalf("noninteractive preview silently clips its diagram: width=%v scale=%v", block.vector.Width, block.vectorScale)
	}
}

func TestTechnicalSlashPresetsReachAllThirteenNativeCharts(t *testing.T) {
	for _, id := range []string{"flowchart", "sequence", "state", "class", "er", "pie", "mindmap", "gantt", "gitgraph", "timeline", "journey", "xychart", "quadrant"} {
		t.Run(id, func(t *testing.T) {
			state, driver, _, _ := renderedSourceCollisionFixture(t, "", false, 740)
			if err := driver.Type("/"); err != nil {
				t.Fatal(err)
			}
			selected := -1
			for i, command := range state.slashMatches() {
				if command >= 0 && mdcommand.SlashAt(command).ID == "mermaid-"+id {
					selected = i
					break
				}
			}
			if selected < 0 {
				t.Fatalf("native %s chart has no reachable slash preset", id)
			}
			state.slash.selected = selected
			if err := driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			source := state.session.Current().Text()
			body := strings.TrimSuffix(strings.TrimPrefix(source, "```mermaid\n"), "\n```")
			if source == body {
				t.Fatalf("slash did not insert Mermaid fence: %q", source)
			}
			if _, err := diagramrender.Layout(body, nil); err != nil {
				t.Fatalf("preset is not supported by native renderer: %s: %v", body, err)
			}
			if len(state.preview.blocks) != 1 || state.preview.blocks[0].vector.Width == 0 {
				t.Fatalf("preset did not become a native vector: %s", source)
			}
		})
	}
}

func TestMathLiveUpgradeRendersNewSyntaxAndCancelsIMEWithoutSourceHistory(t *testing.T) {
	for _, formula := range []string{`\cfrac{a}{b}`, `\begin{Bmatrix}a&b\\c&d\end{Bmatrix}`, `\begin{array}{c|r}a&b\\c&d\end{array}`, `\mathscr{L} + \coprod_{i=1}^{n}x_i`} {
		t.Run(fmt.Sprintf("%x", formula[:min(len(formula), 18)]), func(t *testing.T) {
			state, driver, _, _ := renderedSourceCollisionFixture(t, "$$\n"+formula+"\n$$\n\nTail", false, 740)
			clickID(t, driver, renderedRows.At(0))
			if !state.codeBlock.active || state.preview.blocks[0].vector.Width == 0 {
				t.Fatal("new syntax has no source-plus-preview path")
			}
			current := state.session.Current()
			before, canUndo := current.Text(), current.Editor.CanUndo()
			state.codeBlock.input.SetSelection(text.Range{})
			if err := driver.Compose("pinyin"); err != nil {
				t.Fatal(err)
			}
			if current.Text() != before {
				t.Fatal("IME preedit persisted into math source")
			}
			if _, err := state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
				t.Fatal(err)
			}
			state.invalidator.Invalidate()
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if current.Text() != before || current.Editor.CanUndo() != canUndo || state.preview.blocks[0].vector.Width == 0 {
				t.Fatal("IME cancellation changed math source/history or removed preview")
			}
		})
	}
}

func TestTechnicalMathOutlinesRetainCountersInNativePathMesh(t *testing.T) {
	for _, source := range []string{`\mathscr{B}`, `\bigoplus`, `\bigotimes`} {
		scene, err := mathrender.Layout(source, 64, nil)
		if err != nil {
			t.Fatal(err)
		}
		var canvas gfx.Canvas
		paintVector(&canvas, scene, 0, 0, 1, gfx.Rect{Width: 300, Height: 300}, markdownAppearance{}, gfx.Color{Alpha: 1})
		var contourArea, meshArea float64
		points := scene.Ops[0].Points
		for i, point := range points {
			next := points[(i+1)%len(points)]
			contourArea += point.X*next.Y - next.X*point.Y
		}
		contourArea = math.Abs(contourArea) / 2
		for _, triangle := range canvas.Triangles() {
			a, b, c := triangle.Points[0], triangle.Points[1], triangle.Points[2]
			meshArea += math.Abs(float64(a.X)*(float64(b.Y)-float64(c.Y))+float64(b.X)*(float64(c.Y)-float64(a.Y))+float64(c.X)*(float64(a.Y)-float64(b.Y))) / 2
		}
		if contourArea < 1 || math.Abs(meshArea-contourArea) > contourArea*.001 {
			t.Fatalf("%s filled its holes, lost ink or overlapped native triangles: contour=%v mesh=%v", source, contourArea, meshArea)
		}
	}
}
