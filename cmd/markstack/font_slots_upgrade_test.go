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

	"markstack/internal/session"
)

type slotMetricsEngine struct {
	gfx.TextEngine
	uiFactor   float32
	generation uint32
}

func (engine *slotMetricsEngine) Width(value string, size, weight float32) float32 {
	return engine.TextEngine.Width(value, size, weight) * engine.uiFactor
}

func (engine *slotMetricsEngine) faceFactor(style gfx.TextStyle) float32 {
	if style.Face == 0 {
		return engine.uiFactor
	}
	if gfx.FontFamilyName(style.Face) == "Wide Body" {
		return 2
	}
	return 1
}

func (engine *slotMetricsEngine) WidthFace(value string, style gfx.TextStyle) float32 {
	return engine.TextEngine.Width(value, style.Size, style.Weight) * engine.faceFactor(style)
}

func (engine *slotMetricsEngine) CaretFace(value string, style gfx.TextStyle, offset int) float32 {
	return engine.TextEngine.Caret(value, style.Size, style.Weight, offset) * engine.faceFactor(style)
}

func (engine *slotMetricsEngine) SelectionFace(dst []gfx.TextSpan, value string, style gfx.TextStyle, start, end int) []gfx.TextSpan {
	first := len(dst)
	dst = engine.TextEngine.Selection(dst, value, style.Size, style.Weight, start, end)
	for index := first; index < len(dst); index++ {
		dst[index].X *= engine.faceFactor(style)
		dst[index].Width *= engine.faceFactor(style)
	}
	return dst
}

func (engine *slotMetricsEngine) HitFace(value string, style gfx.TextStyle, x float32) gfx.TextHit {
	offset := engine.TextEngine.OffsetAt(value, style.Size, style.Weight, x/engine.faceFactor(style))
	return gfx.TextHit{Offset: offset, X: engine.CaretFace(value, style, offset)}
}

func (engine *slotMetricsEngine) MonoCell(size float32, face gfx.MonoFace) gfx.MonoCellMetrics {
	factor := float32(1)
	if gfx.MonoFamilyName(face) == "Wide Code" {
		factor = 1.6
	}
	return gfx.MonoCellMetrics{Advance: size * .6 * factor, Ascent: size, Descent: size * .18}
}

func (engine *slotMetricsEngine) SetFontFamily(string)   { engine.generation++ }
func (engine *slotMetricsEngine) FontGeneration() uint32 { return engine.generation }

func fontSlotDriver(t *testing.T, source string) (*model, *app.Driver, *gfx.Canvas, *slotMetricsEngine) {
	t.Helper()
	state := newModel()
	state.session.Current().Replace(source)
	state.mode = readMode
	state.aux.fontFamilies = []string{"Wide Body", "Wide Code", "Wide UI"}
	engine := &slotMetricsEngine{TextEngine: gfx.ReferenceTextEngine(), uiFactor: 1}
	canvas := &gfx.Canvas{}
	canvas.SetTextEngine(engine)
	driver, err := app.NewDriver(newConfig(state), canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(1000, 800); err != nil {
		t.Fatal(err)
	}
	return state, driver, canvas, engine
}

func TestIndependentFontSlotsKeepOtherMetricsStable(t *testing.T) {
	const code = "codeprobe"
	source := strings.Repeat("Alpha 中文 English paragraph. ", 12) + "\n\n```go\n" + code + "\n```\n"
	state, driver, canvas, engine := fontSlotDriver(t, source)
	beforeUI := canvas.TextWidth("Interface", 14)
	beforeHeight := state.preview.blocks[0].height
	if err := state.setFontFamily(session.FontBody, "Wide Body"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if height := state.preview.blocks[0].height; height <= beforeHeight || canvas.TextWidth("Interface", 14) != beforeUI {
		t.Fatalf("body font did not reflow independently: before=%v after=%v", beforeHeight, height)
	}
	bodyHeight := state.preview.blocks[0].height
	if err := state.setFontFamily(session.FontUI, "Wide UI"); err != nil {
		t.Fatal(err)
	}
	// Model the platform's interface family change. Explicit body faces must
	// keep their own advances while the default interface advances change.
	engine.uiFactor, engine.generation = 1.7, engine.generation+1
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if canvas.TextWidth("Interface", 14) == beforeUI || state.preview.blocks[0].height != bodyHeight {
		t.Fatal("interface family leaked into the body's line wrapping")
	}
	if err := state.setFontFamily(session.FontCode, "Wide Code"); err != nil {
		t.Fatal(err)
	}
	next := state.preferences
	next.CodeSize = 18
	if err := state.applyPreferences(next); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.preview.blocks[0].height != bodyHeight {
		t.Fatal("code family or size changed paragraph geometry")
	}
	findCode := func() gfx.Text {
		t.Helper()
		for _, label := range driver.Snapshot().Texts {
			if label.Value == code {
				return label
			}
		}
		t.Fatal("code line was not painted")
		return gfx.Text{}
	}
	reading := findCode()
	if !reading.Style.Mono || reading.Style.MonoFace != state.codeFace() || reading.Style.Size != 18 {
		t.Fatalf("reading code did not consume its slot: %+v", reading.Style)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	editing := findCode()
	if reading.CellWidth != editing.CellWidth || reading.Style.Size != editing.Style.Size || reading.Style.MonoFace != editing.Style.MonoFace {
		t.Fatal("code focus changed its family, size or cell geometry")
	}
	if state.session.Current().Text() != source {
		t.Fatal("font changes edited the document")
	}
}

func TestTypographySettingsKeepSourceAndCaretAcrossRelayout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.md")
	original := []byte("\xef\xbb\xbf# Title\r\n\r\n正文 Alpha beta gamma.\r\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	doc := state.session.Current()
	doc.Editor.SetSelection(text.Range{Start: 3, End: 1})
	state.rich.input.SetSelection(text.Range{Start: 3, End: 1})
	beforeText, beforeDirty := doc.Text(), doc.Dirty()
	beforeSelection, undo, redo := doc.Editor.Selection(), doc.Editor.CanUndo(), doc.Editor.CanRedo()
	beforeRichSelection := state.rich.input.Selection()
	next := state.preferences
	next.ReadingSize, next.CodeSize, next.LineSpacing, next.EditorWidth = 20, 18, "relaxed", "wide"
	next.BodyFontFamily = "Wide Body"
	state.aux.fontFamilies = []string{"Wide Body"}
	if err := state.applyPreferences(next); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if doc.Text() != beforeText || doc.Dirty() != beforeDirty || doc.Editor.Selection() != beforeSelection || state.rich.input.Selection() != beforeRichSelection || doc.Editor.CanUndo() != undo || doc.Editor.CanRedo() != redo {
		t.Fatal("relayout changed source, selection, dirty state or history")
	}
	if err := driver.Compose("候选"); err != nil {
		t.Fatal(err)
	}
	marked, composing := state.rich.input.Composition()
	preedit := state.rich.input.String()
	if !composing {
		t.Fatal("IME test did not start composition")
	}
	next.ReadingSize, next.CodeSize = 22, 20
	if err := state.applyPreferences(next); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	afterMarked, stillComposing := state.rich.input.Composition()
	if !stillComposing || marked != afterMarked || state.rich.input.String() != preedit || doc.Text() != beforeText || doc.Dirty() != beforeDirty {
		t.Fatal("font relayout committed or discarded an IME candidate")
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, original) {
		t.Fatal("relayout changed the original BOM/CRLF bytes")
	}
}

func TestAIChatFontGenerationInvalidatesWrapAndCodeFaceIsMeasured(t *testing.T) {
	engine := &slotMetricsEngine{TextEngine: gfx.ReferenceTextEngine(), uiFactor: 1}
	canvas := &gfx.Canvas{}
	canvas.SetTextEngine(engine)
	message := aiChatMessage{text: strings.Repeat("word ", 20)}
	measureAIChatBodyHeight(canvas, &message, 150, 14, 20)
	before := len(message.wrapped)
	engine.uiFactor, engine.generation = 2, 1
	measureAIChatBodyHeight(canvas, &message, 150, 14, 20)
	if len(message.wrapped) <= before {
		t.Fatal("interface font generation kept stale chat rows")
	}
	code := [][]aiCodeSpan{{{text: "one two three four five six"}}}
	ordinary := wrapAICodeLines(canvas, code, 150, 14)
	wide := wrapAICodeLines(canvas, code, 150, 14, gfx.MonoFamily("Wide Code"))
	if len(wide) <= len(ordinary) {
		t.Fatal("code wrapping ignored its chosen monospace face")
	}
}
