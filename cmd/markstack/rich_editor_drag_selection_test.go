package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestRenderedShiftDownExtendsSelectionAcrossThreeBlocks(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n\nMore\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	for range 2 {
		if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "\nBody\nMore" {
		t.Fatalf("extended selection copied %q", got)
	}
	if err := driver.Key(gfx.KeyUp, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "\nBody" {
		t.Fatalf("shrunk selection copied %q", got)
	}
}

func TestRenderedPointerDragSelectsAcrossBlocks(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	startX, startY := state.rich.rect.X+120, state.rich.rect.Y+15
	targetX := state.rich.rect.X + 80
	targetY := state.previewRect.Y + 46 + state.preview.blocks[1].top + 12
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(targetX, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(targetX, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active {
		t.Fatal("drag did not make a cross-block selection")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "\nBody" {
		t.Fatalf("drag copied %q", got)
	}
}

func TestRenderedPointerDragIntoWrappedParagraphUsesVisualRow(t *testing.T) {
	state, driver := testDriver(t)
	paragraph := strings.Repeat("多行段落需要按视觉位置选择文字。", 8)
	state.session.Current().Replace("# Title\n\n" + paragraph + "\n")
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	startX, startY := state.rich.rect.X+300, state.rich.rect.Y+15
	targetX := state.rich.rect.X + 80
	targetY := state.previewRect.Y + 46 + state.preview.blocks[1].top + 38
	expected, ok := state.preview.blocks[1].view.OffsetAt(ui.Point{X: targetX, Y: targetY})
	if !ok || expected <= 10 || expected >= len(paragraph) {
		t.Fatalf("fixture did not hit a later visual row: offset=%d ok=%v", expected, ok)
	}
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(targetX, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(targetX, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active {
		t.Fatal("drag to wrapped paragraph did not create a selection")
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got, want := driver.Clipboard(), "\n"+paragraph[:expected]; got != want {
		t.Fatalf("wrapped cross-block copy=%q, want %q", got, want)
	}
	secondY := state.previewRect.Y + 46 + state.preview.blocks[1].top + 26
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color.Alpha == 0.25 && primitive.Bounds.Y >= secondY-1 && primitive.Bounds.Y <= secondY+1 && primitive.Bounds.Width > 0 {
			return
		}
	}
	t.Fatal("wrapped cross-block selection has no highlight on its second visual row")
}

func TestRenderedPointerDragIntoWrappedFormattedParagraphReplacesSafeRange(t *testing.T) {
	state, driver := testDriver(t)
	plain := strings.Repeat("多行段落需要按视觉位置选择文字。", 8)
	visible := "加粗 " + plain
	source := "# Title\n\n**加粗** " + plain + "\n"
	state.session.Current().Replace(source)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	startX, startY := state.rich.rect.X+300, state.rich.rect.Y+15
	targetX := state.rich.rect.X + 80
	targetY := state.previewRect.Y + 46 + state.preview.blocks[1].top + 38
	view := &state.preview.blocks[1].view
	expected, ok := view.OffsetAt(ui.Point{X: targetX, Y: targetY})
	if !ok || view.TextLen() != len(visible) || expected <= len("加粗 ")+10 || expected >= len(visible) {
		t.Fatalf("fixture did not hit a later formatted row: offset=%d len=%d ok=%v", expected, view.TextLen(), ok)
	}
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(targetX, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(targetX, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || !state.selection.editable {
		t.Fatalf("formatted cross-block selection state=%+v", state.selection)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got, want := driver.Clipboard(), "\n"+visible[:expected]; got != want {
		t.Fatalf("formatted wrapped copy=%q, want %q", got, want)
	}
	secondY := state.previewRect.Y + 46 + state.preview.blocks[1].top + 26
	highlight := false
	for _, primitive := range driver.Snapshot().Primitives {
		if primitive.Color.Alpha == 0.25 && primitive.Bounds.Y >= secondY-1 && primitive.Bounds.Y <= secondY+1 && primitive.Bounds.Width > 0 {
			highlight = true
			break
		}
	}
	if !highlight {
		t.Fatal("formatted wrapped selection has no second-row highlight")
	}
	for _, problem := range headless.CheckLayout(driver.Snapshot()) {
		if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill || problem.Kind == headless.LayoutCollide {
			t.Fatalf("formatted wrapped selection layout=%+v", problem)
		}
	}
	driver.SetClipboard("续")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	want := "# Title续" + plain[expected-len("加粗 "):] + "\n"
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("formatted cross-block paste=%q mode=%v active=%v, want %q", got, state.mode, state.rich.active, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("formatted cross-block undo=%q", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != want || state.mode != renderedMode {
		t.Fatalf("formatted cross-block redo=%q mode=%v", got, state.mode)
	}
	if err := driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	if got, expectedSource := state.session.Current().Text(), "# Title续!"+plain[expected-len("加粗 "):]+"\n"; got != expectedSource {
		t.Fatalf("typing after formatted Redo=%q, want %q", got, expectedSource)
	}
}

func TestRenderedCrossBlockSelectionRefusesPartialLinkLeaf(t *testing.T) {
	for _, testcase := range []struct {
		name, body, visible, selected string
	}{
		{"link", "[链接](https://example.invalid/keep) 尾段", "链接 尾段", "链"},
	} {
		t.Run(testcase.name, func(t *testing.T) {
			state, driver := testDriver(t)
			source := "# Title\n\n" + testcase.body + "\n"
			state.session.Current().Replace(source)
			if err := driver.Resize(740, 520); err != nil {
				t.Fatal(err)
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			view := &state.preview.blocks[1].view
			if view.TextLen() != len(testcase.visible) {
				t.Fatalf("rendered leaf length=%d, want %d", view.TextLen(), len(testcase.visible))
			}
			caret, ok := view.CaretAt(len(testcase.selected))
			if !ok {
				t.Fatal("no caret inside formatted leaf")
			}
			startX, startY := state.rich.rect.X+300, state.rich.rect.Y+15
			targetY := caret.Y + caret.Height/2
			if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := driver.Move(caret.X, targetY); err != nil {
				t.Fatal(err)
			}
			if err := driver.Release(caret.X, targetY, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if !state.selection.active || state.selection.editable {
				t.Fatalf("partial formatted selection=%+v", state.selection)
			}
			if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
				t.Fatal(err)
			}
			driver.SetClipboard("替换")
			if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != source || state.mode != renderedMode {
				t.Fatalf("unsafe cross-block edit=%q mode=%v", got, state.mode)
			}
		})
	}
}

func TestRenderedCrossBlockPasteKeepsPartialBoldSuffixAndBOMCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partial-bold.md")
	source := []byte("\xef\xbb\xbf# Title\r\n\r\n**加粗** 尾段\r\n\r\nTail\r\n")
	if err := os.WriteFile(path, source, 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	caret, ok := state.preview.blocks[1].view.CaretAt(len("加"))
	if !ok {
		t.Fatal("no caret inside bold suffix")
	}
	startX, startY := state.rich.rect.X+300, state.rich.rect.Y+15
	targetY := caret.Y + caret.Height/2
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(caret.X, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(caret.X, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || !state.selection.editable || state.selection.lastOffset != len("加") {
		t.Fatalf("partial bold selection=%+v", state.selection)
	}
	driver.SetClipboard("续")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	want := []byte("\xef\xbb\xbf# Title续**粗** 尾段\r\n\r\nTail\r\n")
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("partial bold paste=%q, want %q, mode=%v active=%v err=%v", data, want, state.mode, state.rich.active, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, source) {
		t.Fatalf("partial bold Undo=%q, err=%v", data, err)
	}
}

func TestRenderedCrossBlockCutKeepsPartialBoldPrefixAndBOMCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partial-bold-prefix.md")
	source := []byte("\xef\xbb\xbf**加粗** 尾段\r\n\r\nTail\r\n")
	if err := os.WriteFile(path, source, 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	caret, ok := state.rich.caretBoundsAt(len("加"), false)
	if !ok {
		t.Fatal("no caret after bold prefix")
	}
	if err := driver.Click(caret.X, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if got := byteOffsetOfRune(state.rich.input.String(), state.rich.input.Caret()); got != len("加") {
		t.Fatalf("bold prefix caret=%d", got)
	}
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || !state.selection.editable {
		t.Fatalf("bold prefix selection=%+v", state.selection)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		t.Fatal(err)
	}
	if got, want := driver.Clipboard(), "粗 尾段\nTail"; got != want {
		t.Fatalf("bold prefix cut copied %q, want %q", got, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	want := []byte("\xef\xbb\xbf**加**\r\n")
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("bold prefix cut=%q, want %q, mode=%v active=%v err=%v", data, want, state.mode, state.rich.active, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, source) {
		t.Fatalf("bold prefix Undo=%q, err=%v", data, err)
	}
}

func TestRenderedCrossBlockPasteIntoSingleBoldLeafKeepsSuffix(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\n**bold**\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	caret, ok := state.preview.blocks[1].view.CaretAt(len("bo"))
	if !ok {
		t.Fatal("no caret inside single bold block")
	}
	startX, startY := state.rich.rect.X+300, state.rich.rect.Y+15
	targetY := caret.Y + caret.Height/2
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(caret.X, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(caret.X, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || !state.selection.editable {
		t.Fatalf("single bold selection=%+v", state.selection)
	}
	driver.SetClipboard("X")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got, want := state.session.Current().Text(), "# TitleX**ld**\n"; got != want || state.mode != renderedMode || !state.rich.active {
		t.Fatalf("single bold paste=%q mode=%v active=%v, want %q", got, state.mode, state.rich.active, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("single bold Undo=%q", got)
	}
}

func TestRenderedPartialBoldMergeStaysRenderedThroughHistory(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\n**bold** tail\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	caret, ok := state.preview.blocks[1].view.CaretAt(len("bo"))
	if !ok {
		t.Fatal("no caret inside bold suffix")
	}
	startX, startY := state.rich.rect.X+300, state.rich.rect.Y+15
	targetY := caret.Y + caret.Height/2
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(caret.X, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(caret.X, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("X")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# TitleX**ld** tail\n" || state.mode != renderedMode || !state.rich.active || state.rich.input == nil {
		t.Fatalf("partial bold merge=%q mode=%v active=%v", got, state.mode, state.rich.active)
	}
	if state.rich.input.String() != "TitleXld tail" || state.rich.input.Caret() != len("TitleX") {
		t.Fatalf("partial bold input=%q caret=%d", state.rich.input.String(), state.rich.input.Caret())
	}
	if err := driver.Type("Y"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# TitleXY**ld** tail\n" {
		t.Fatalf("typing after partial bold merge=%q", got)
	}
	for _, problem := range headless.CheckLayout(driver.Snapshot()) {
		if problem.Kind == headless.LayoutOverlap || problem.Kind == headless.LayoutSpill || problem.Kind == headless.LayoutCollide {
			t.Fatalf("active mixed heading layout=%+v", problem)
		}
	}
	for _, want := range []string{"# TitleX**ld** tail\n", source} {
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active {
			t.Fatalf("partial bold Undo=%q mode=%v active=%v, want %q", got, state.mode, state.rich.active, want)
		}
	}
	for _, want := range []string{"# TitleX**ld** tail\n", "# TitleXY**ld** tail\n"} {
		if _, err := driver.ShortcutChord(primaryModifier(), 'y'); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != want || state.mode != renderedMode || !state.rich.active {
			t.Fatalf("partial bold Redo=%q mode=%v active=%v, want %q", got, state.mode, state.rich.active, want)
		}
	}
	if err := driver.Type("Z"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "# TitleXYZ**ld** tail\n" {
		t.Fatalf("partial bold redo caret or marker drift=%q", got)
	}
}

func TestRenderedCrossBlockFormattedPastePreservesBOMCRLFAndLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "formatted.md")
	source := []byte("\xef\xbb\xbf# 标题\r\n\r\n**加粗** 后文保留\r\n\r\n[ref](https://example.invalid/keep)\r\n")
	if err := os.WriteFile(path, source, 0644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	state.openFile(path)
	if err := driver.Resize(740, 520); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	view := &state.preview.blocks[1].view
	selected := len("加粗 后")
	caret, ok := view.CaretAt(selected)
	if !ok {
		t.Fatal("no caret after selected plain suffix")
	}
	startX, startY := state.rich.rect.X+300, state.rich.rect.Y+15
	targetY := caret.Y + caret.Height/2
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(caret.X, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(caret.X, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if !state.selection.active || !state.selection.editable || state.selection.lastOffset != selected {
		t.Fatalf("formatted selection at plain boundary=%+v", state.selection)
	}
	driver.SetClipboard("续")
	if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	want := []byte("\xef\xbb\xbf# 标题续文保留\r\n\r\n[ref](https://example.invalid/keep)\r\n")
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("formatted paste saved=%q, want %q, err=%v", data, want, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, source) {
		t.Fatalf("formatted paste Undo saved=%q, err=%v", data, err)
	}
}

func TestRenderedCrossBlockCutWholeLinkPreservesFollowingSource(t *testing.T) {
	state, driver := testDriver(t)
	source := "# Title\n\n[链接](https://example.invalid/selected)\n\nTail [ref](https://example.invalid/keep)\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if err := driver.Key(gfx.KeyDown, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if !state.selection.editable {
		t.Fatalf("whole link selection cannot remove its complete source: %+v", state.selection)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'x'); err != nil {
		t.Fatal(err)
	}
	if got, want := driver.Clipboard(), "\n链接"; got != want {
		t.Fatalf("whole link cut copied %q, want %q", got, want)
	}
	if got, want := state.session.Current().Text(), "# Title\n\nTail [ref](https://example.invalid/keep)\n"; got != want {
		t.Fatalf("whole link cut=%q, want %q", got, want)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("whole link cut Undo=%q", got)
	}
}

func TestRenderedPointerDragHonorsPressedAnchor(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Title\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	startX, startY := state.rich.rect.X+2, state.rich.rect.Y+15
	targetX := state.rich.rect.X + 80
	targetY := state.previewRect.Y + 46 + state.preview.blocks[1].top + 12
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(targetX, targetY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(targetX, targetY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if got := driver.Clipboard(); got != "Title\nBody" {
		t.Fatalf("drag from heading start copied %q", got)
	}
}
