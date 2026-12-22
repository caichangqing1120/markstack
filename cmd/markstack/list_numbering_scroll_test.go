package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/exporthtml"
	"markstack/internal/markdownview"
)

func TestOrderedItemsNumberFromFirstMarkerPerLevel(t *testing.T) {
	var document markdown.Document
	markdownview.ParseFresh(&document, "1. a\n2. b\n3. c\n3. x\n   4. d\n   7. d2\n3. e\n\n- bullet\n\n1. new\n> 5. quoted\n> 5. quoted\n")
	var got []int
	for _, block := range document.Blocks {
		if block.Kind == markdown.Item {
			got = append(got, block.Number)
		}
	}
	want := []int{1, 2, 3, 4, 4, 5, 5, 0, 1, 5, 6}
	if !slices.Equal(got, want) {
		t.Fatalf("numbers = %v, want %v", got, want)
	}
}

func TestOrderedListDelimiterStartsANewSequence(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   []int
	}{
		{"1. a\n2. b\n1) c\n2) d\n", []int{1, 2, 1, 2}},
		{"3) a\r\n3) b\r\n8. c\r\n8. d\r\n", []int{3, 4, 8, 9}},
		{"> 1. a\n> 1. b\n> 5) c\n> 5) d\n", []int{1, 2, 5, 6}},
		{"1. a\n   1. sub\n   1) other\n   1) next\n1. b\n", []int{1, 1, 1, 2, 2}},
		{"1. a\n0. b\n1. c\n", []int{1, 2, 3}},
	} {
		var document markdown.Document
		markdownview.ParseFresh(&document, tc.source)
		var got []int
		for _, block := range document.Blocks {
			if block.Kind == markdown.Item {
				got = append(got, block.Number)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q: numbers=%v, want %v", tc.source, got, tc.want)
		}
	}
}

func TestSelectedListTextIndentsAsOneItemAndUndoes(t *testing.T) {
	state, driver := testDriver(t)
	const source = "1. 甲\r\n2. 乙\r\n3. 中文条目\r\n4. 丁\r\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(2))
	if err := driver.SelectText(1, 3); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	got := state.session.Current().Text()
	if got != "1. 甲\r\n2. 乙\r\n   1. 中文条目\r\n4. 丁\r\n" {
		t.Fatalf("indented source = %q", got)
	}
	if sel := state.rich.input.Selection(); sel.Start != 1 || sel.End != 3 {
		t.Fatalf("selection moved: %+v", sel)
	}
	fragment, err := exporthtml.MarkdownFragment([]byte(got))
	if err != nil || !strings.Contains(strings.ReplaceAll(string(fragment), "\n", ""), "<li>乙<ol><li>中文条目</li></ol></li>") {
		t.Fatalf("HTML nesting: %s, %v", fragment, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || state.session.Current().Text() != source {
		t.Fatalf("undo = %q, %v", state.session.Current().Text(), err)
	}
}

func TestWheelScrollsPastFocusedWrappedParagraph(t *testing.T) {
	state, driver := testDriver(t)
	long := strings.Repeat("这是一段很长的中文段落用来测试换行，", 30)
	state.session.Current().Replace(long + "\n\n" + strings.Repeat("Later paragraph.\n\n", 80))
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	if !state.rich.active || !state.rich.wrapped {
		t.Fatal("wrapped paragraph is not being edited")
	}
	for step := 1; step <= 6; step++ {
		if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 120}); err != nil {
			t.Fatal(err)
		}
		if want := float32(120 * step); state.previewScroll != want {
			t.Fatalf("after %d wheel steps previewScroll = %v, want %v", step, state.previewScroll, want)
		}
	}
}

func TestWrappedCaretFollowsWindowReflow(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace(strings.Repeat("一段连续输入会产生很多行，光标必须仍然可见。", 35))
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	state.rich.input.MoveTo(state.rich.input.RuneCount(), false)
	for _, size := range [][2]int{{1201, 780}, {740, 520}} {
		if err := driver.Resize(size[0], size[1]); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		caret, ok := state.rich.CaretBounds()
		bounds := state.previewRect
		if !ok || caret.Y < bounds.Y || caret.Y+caret.Height > bounds.Y+bounds.Height {
			t.Fatalf("after resize to %v caret=%+v outside %+v", size, caret, bounds)
		}
	}
}
