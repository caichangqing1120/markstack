package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

func TestRenderedItalicCaretUsesStyledFontAdvance(t *testing.T) {
	engine := app.PlatformTextEngine()
	if _, ok := engine.(gfx.StyledTextEngine); !ok {
		t.Skip("styled platform text engine unavailable")
	}
	const prefix, emphasis = "before ", "Italic affine"
	var canvas gfx.Canvas
	canvas.SetTextEngine(engine)
	input := text.NewEditor(prefix + emphasis + " after")
	input.MoveTo(len([]rune(prefix+emphasis)), false)
	rich := renderedEditor{
		wrapCanvas: &canvas, wrapSize: 20,
		wrapCache: renderedWrapCache{
			mixed: true, x: 10, y: 20,
			inlineSpans: []markdown.Span{{Text: prefix}, {Text: emphasis, Style: markdown.Italic}, {Text: " after"}},
		},
		input: input,
	}
	caret, ok := rich.CaretBounds()
	want := float32(10) + canvas.TextWidthWeight(prefix, 20, gfx.WeightRegular) + canvas.TextWidthStyle(emphasis, gfx.TextStyle{Size: 20, Weight: gfx.WeightRegular, Italic: true})
	if !ok || caret.X < want-0.25 || caret.X > want+0.25 {
		t.Fatalf("italic caret x=%v, reader advance x=%v", caret.X, want)
	}
	if offset, hit := rich.OffsetAt(ui.Point{X: want, Y: 21}); !hit || offset != len(prefix+emphasis) {
		t.Fatalf("italic click offset=%d, hit=%v", offset, hit)
	}
}

func TestRenderedParagraphTypingAndSourceRoundTrip(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if driver.Snapshot().Focused != richInputID {
		t.Fatal("rendered paragraph did not focus native input")
	}
	if err := driver.Type("中文"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\nBody中文\n" {
		t.Fatalf("rendered typing changed source to %q", got)
	}
	clickID(t, driver, editModeID)
	if state.session.Current().Text() != "# Title\n\nBody中文\n" || state.mode != editMode {
		t.Fatal("switching to source lost the rendered edit")
	}
	clickID(t, driver, renderedModeID)
	if !hasText(driver, "Body中文") {
		t.Fatal("returning to rendered mode lost visible content")
	}
}

func TestSourceModeButtonFocusesEditorForImmediateUndo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mode-undo.md")
	if err := os.WriteFile(path, []byte("# Heading\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, editModeID)
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Heading\n" || state.session.Current().Dirty() {
		t.Fatalf("source undo after mode button = %q dirty=%v focused=%v", got, state.session.Current().Dirty(), driver.Snapshot().Focused)
	}
}

func TestSourceModeShortcutFocusesEditorForImmediateUndo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shortcut-undo.md")
	if err := os.WriteFile(path, []byte("# Heading\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier()|gfx.ModifierAlt, '1'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Heading\n" || state.session.Current().Dirty() {
		t.Fatalf("source undo after mode shortcut = %q dirty=%v focused=%v", got, state.session.Current().Dirty(), driver.Snapshot().Focused)
	}
}

func TestRenderedWrappedParagraphUsesAllVisualRows(t *testing.T) {
	state, driver := testDriver(t)
	paragraph := strings.Repeat("长段落包含多个汉字和自然换行位置，用于验证活动输入仍在排版画布内。", 5)
	state.session.Current().Replace("# Title\n\n" + paragraph + "\n\n## Tail\n")
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	if height := state.preview.blocks[1].height; height < 60 {
		t.Fatalf("fixture did not wrap: height=%v", height)
	}
	clickID(t, driver, renderedRows.At(1))
	if state.rich.rect.Height < state.preview.blocks[1].height-1 {
		t.Fatalf("active paragraph cropped to %v of %v pixels", state.rich.rect.Height, state.preview.blocks[1].height)
	}
	for _, line := range state.rich.wrapCache.rows {
		width := state.rich.wrapCanvas.TextWidthWeight(state.rich.input.String()[line.Start:line.End], state.rich.wrapSize, state.rich.wrapCache.weight)
		if width > state.rich.rect.Width+0.5 {
			t.Fatalf("wrapped row width=%v exceeds input=%v: %q", width, state.rich.rect.Width, state.rich.input.String()[line.Start:line.End])
		}
	}
	textRows := map[float32]bool{}
	for _, label := range driver.Snapshot().Texts {
		if strings.Contains(paragraph, label.Value) && len(label.Value) > 3 {
			textRows[label.Bounds.Y] = true
		}
	}
	if len(textRows) < 2 {
		t.Fatalf("active paragraph paints %d visual rows", len(textRows))
	}
}

func TestRenderedWrappedParagraphClickPlacesCaretOnSecondRow(t *testing.T) {
	state, driver := testDriver(t)
	paragraph := strings.Repeat("这段正文需要通过原生换行定位光标。", 8)
	state.session.Current().Replace(paragraph + "\n")
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if len(state.rich.wrapCache.rows) < 2 {
		t.Fatal("fixture did not wrap")
	}
	second := state.rich.wrapCache.rows[1]
	if err := driver.Click(state.rich.wrapCache.x+5, state.rich.wrapCache.y+32); err != nil {
		t.Fatal(err)
	}
	caret := byteOffsetOfRune(state.rich.input.String(), state.rich.input.Caret())
	if caret < second.Start || caret > second.End {
		t.Fatalf("second row click caret=%d row=%+v", caret, second)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != paragraph[:caret]+"新"+paragraph[caret:]+"\n" {
		t.Fatalf("wrapped click edit changed wrong source range: %q", got)
	}
}

func TestRenderedWrappedParagraphArrowMovesWithinVisualRows(t *testing.T) {
	state, driver := testDriver(t)
	paragraph := strings.Repeat("一个很长的段落需要按视觉行移动光标。", 8)
	state.session.Current().Replace(paragraph + "\n\nTail\n")
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if len(state.rich.wrapCache.rows) < 2 {
		t.Fatal("fixture did not wrap")
	}
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || state.rich.index != 0 || byteOffsetOfRune(state.rich.input.String(), state.rich.input.Caret()) < state.rich.wrapCache.rows[1].Start {
		t.Fatalf("Down left wrapped paragraph: active=%v index=%d caret=%d", state.rich.active, state.rich.index, state.rich.input.Caret())
	}
	if err := driver.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	if state.rich.index != 0 || state.rich.input.Caret() != 0 {
		t.Fatalf("Up did not return to first row: index=%d caret=%d", state.rich.index, state.rich.input.Caret())
	}
}

func TestRenderedLongFixtureRowsStayWithinInputBounds(t *testing.T) {
	source, err := os.ReadFile("../../examples/Rendered-Long.md")
	if err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.session.Current().Replace(string(source))
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.Click(270, 218); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	for _, line := range state.rich.wrapCache.rows {
		width := state.rich.wrapCanvas.TextWidthWeight(state.rich.input.String()[line.Start:line.End], state.rich.wrapSize, state.rich.wrapCache.weight)
		if width > state.rich.rect.Width+0.5 {
			t.Fatalf("long fixture row width=%v exceeds input=%v: %q", width, state.rich.rect.Width, state.rich.input.String()[line.Start:line.End])
		}
	}
}

func TestNativeWrappedLongFixtureRowsFitTheirInput(t *testing.T) {
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	source, err := os.ReadFile("../../examples/Rendered-Long.md")
	if err != nil {
		t.Fatal(err)
	}
	state := newModel()
	state.session.Current().Replace(string(source))
	var canvas gfx.Canvas
	canvas.SetTextEngine(engine)
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	if err := driver.Click(330, 190); err != nil {
		t.Fatal(err)
	}
	if err := driver.Click(270, 218); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if !state.rich.wrapped {
		t.Fatal("native fixture did not wrap")
	}
	for _, line := range state.rich.wrapCache.rows {
		width := canvas.TextWidthWeight(state.rich.input.String()[line.Start:line.End], state.rich.wrapSize, state.rich.wrapCache.weight)
		if width > state.rich.rect.Width+0.5 {
			t.Fatalf("native row width=%v exceeds input=%v: %q", width, state.rich.rect.Width, state.rich.input.String()[line.Start:line.End])
		}
	}
}

func TestRenderedLongParagraphScrollsToFocusedCaret(t *testing.T) {
	state, driver := testDriver(t)
	paragraph := strings.Repeat("一段连续输入会产生很多行，光标必须仍然可见。", 35)
	state.session.Current().Replace(paragraph + "\n")
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	if err := driver.Resize(741, 520); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	caret, ok := state.rich.CaretBounds()
	if !ok || state.previewScroll <= 0 || caret.Y < state.previewRect.Y || caret.Y+caret.Height > state.previewRect.Y+state.previewRect.Height {
		t.Fatalf("long caret not visible: scroll=%v caret=%+v viewport=%+v", state.previewScroll, caret, state.previewRect)
	}
}

func TestRenderedWrappedSelectionReplacesVisibleRangeAndUndoes(t *testing.T) {
	state, driver := testDriver(t)
	paragraph := strings.Repeat("多行选区需要维持源区间准确。", 9)
	source := paragraph + "\n\nTail\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	selection := state.rich.input.Selection()
	if state.mode != renderedMode || state.selection.active || selection.Start != 0 || selection.End <= 0 {
		t.Fatalf("wrapped selection mode=%v range=%+v", state.mode, selection)
	}
	selectedBytes := byteOffsetOfRune(paragraph, selection.End)
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "新"+paragraph[selectedBytes:]+"\n\nTail\n" {
		t.Fatalf("wrapped replacement = %q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("wrapped undo = %q", got)
	}
}

func TestRenderedSingleBoldAndLinkLabelsRemainEditable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inline.md")
	if err := os.WriteFile(path, []byte("# Title\n\n**bold**\n\n[label](https://example.com)\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(1201, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if state.mode != renderedMode || !state.rich.active {
		t.Fatalf("single bold block fell back to source: %q", state.session.Current().Text())
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# Title\n\n**bold**\n\n[label](https://example.com)\n" {
		t.Fatalf("styled undo source=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(2))
	if state.mode != renderedMode || !state.rich.active {
		t.Fatalf("single link block fell back to source: %q", state.session.Current().Text())
	}
	if err := driver.Type("Y"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	want := []byte("# Title\n\n**boldX**\n\n[labelY](https://example.com)\n")
	if err != nil || !bytes.Equal(got, want) || state.mode != renderedMode {
		t.Fatalf("rendered inline edit = %q, mode=%v, err=%v", got, state.mode, err)
	}
}

func TestRenderedMixedInlinePlainTailEditsWithoutRemovingBold(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("before **bold** after\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if state.mode != renderedMode || !state.rich.active || state.rich.input.String() != "before bold after" {
		t.Fatalf("mixed block mode=%v source=%q", state.mode, state.session.Current().Text())
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "before **bold** afterX\n" || state.mode != renderedMode {
		t.Fatalf("mixed tail edit mode=%v source=%q", state.mode, got)
	}
}

func TestRenderedMixedWrappedParagraphStaysEditable(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("before " + strings.Repeat("中", 44) + " **boldword** after *italicword* [link](https://example.invalid/stays) tail\n\nTail\n")
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	if state.preview.blocks[0].height <= 30 {
		t.Fatalf("fixture did not wrap: height=%v", state.preview.blocks[0].height)
	}
	clickID(t, driver, renderedRows.At(0))
	if state.mode != renderedMode || !state.rich.active {
		t.Fatalf("wrapped mixed paragraph fell back to Source: mode=%v message=%q", state.mode, state.message)
	}
}

func TestRenderedMixedWrappedSecondRowPatchesOnlyBoldLeaf(t *testing.T) {
	state, driver := testDriver(t)
	source := "before " + strings.Repeat("中", 44) + " **boldword** after *italicword* [link](https://example.invalid/stays) tail\n\nTail\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if state.mode != renderedMode || !state.rich.active {
		t.Fatalf("mixed wrapped editor unavailable: mode=%v message=%q", state.mode, state.message)
	}
	offset := strings.Index(state.rich.input.String(), "boldword") + len("bo")
	caret, ok := state.rich.caretBoundsAt(offset, false)
	if !ok || caret.Y < state.previewRect.Y+46+state.preview.blocks[0].top+26 {
		t.Fatalf("bold caret is not on a wrapped row: %+v ok=%v", caret, ok)
	}
	// A repaint between press and release must not move the text under a
	// stationary pointer when the bold markers appear.
	x, y := caret.X+0.2, caret.Y+caret.Height/2
	if err := driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if sel := state.rich.input.Selection(); sel.Start != sel.End || state.rich.input.ByteOffset(sel.Start) != offset {
		t.Fatalf("stationary click changed the intended caret: %v", sel)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(source, "**boldword**", "**bo新ldword**", 1)
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("mixed wrapped patch=%q, mode=%v, want=%q", got, state.mode, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("mixed wrapped undo=%q", got)
	}
}

func TestRenderedMixedWrappedShiftDownSelectsVisualRow(t *testing.T) {
	state, driver := testDriver(t)
	bold := strings.Repeat("boldword", 16)
	state.session.Current().Replace("prefix **" + bold + "** tail\n\nTail\n")
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	start := len("prefix ") + len("boldword")
	caret, ok := state.rich.caretBoundsAt(start, false)
	if !ok {
		t.Fatal("bold caret unavailable")
	}
	if err := driver.Click(caret.X+0.2, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.rich.active || state.rich.input == nil {
		t.Fatalf("Shift+Down left mixed block: mode=%v cross=%v", state.mode, state.selection.active)
	}
	selection := state.rich.input.Selection()
	if state.mode != renderedMode || !state.rich.active || state.selection.active || selection.End <= selection.Start {
		t.Fatalf("mixed visual selection mode=%v active=%v cross=%v range=%+v", state.mode, state.rich.active, state.selection.active, selection)
	}
}

func TestRenderedMixedWrappedSelectionKeepsBoldWrapperAndUndo(t *testing.T) {
	state, driver := testDriver(t)
	bold := strings.Repeat("boldword", 16)
	source := "prefix **" + bold + "** tail\n\nTail\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	visible := state.rich.input.String()
	start := len("prefix ") + len("boldword")
	caret, ok := state.rich.caretBoundsAt(start, false)
	if !ok {
		t.Fatal("bold caret unavailable")
	}
	if err := driver.Click(caret.X+0.2, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	selection := state.rich.input.Selection()
	from, to := byteOffsetOfRune(visible, selection.Start), byteOffsetOfRune(visible, selection.End)
	if from < len("prefix ") || to <= from || to > len("prefix ")+len(bold) {
		t.Fatalf("selection crossed the bold leaf: [%d,%d) in %q", from, to, visible)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	wantBold := bold[:from-len("prefix ")] + "新" + bold[to-len("prefix "):]
	want := "prefix **" + wantBold + "** tail\n\nTail\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("wrapped bold selection = %q mode=%v, want=%q", got, state.mode, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("wrapped selection undo=%q", got)
	}
}

func TestRenderedMixedWrappedSavePreservesBOMCRLFAndNeighbors(t *testing.T) {
	bold := strings.Repeat("boldword", 16)
	source := "# Header\r\n\r\nprefix **" + bold + "** tail\r\n\r\n## Tail\r\n"
	path := filepath.Join(t.TempDir(), "wrapped-mixed.md")
	if err := os.WriteFile(path, append([]byte{0xef, 0xbb, 0xbf}, source...), 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	caret, ok := state.rich.caretBoundsAt(len("prefix bo"), false)
	if !ok {
		t.Fatal("bold caret unavailable")
	}
	if err := driver.Click(caret.X+0.2, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("新"); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	want := append([]byte{0xef, 0xbb, 0xbf}, strings.Replace(source, "**"+bold+"**", "**bo新"+bold[2:]+"**", 1)...)
	if err != nil || !bytes.Equal(data, want) {
		t.Fatalf("wrapped mixed save = %q, want %q, err=%v", data, want, err)
	}
}
