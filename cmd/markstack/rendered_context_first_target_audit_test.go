package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestFirstFencedCodeRightClickOpensEditableContext(t *testing.T) {
	state, driver := testDriver(t)
	const source = "```go\nbeta\n```\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	hit := contextMenuHit(t, driver, renderedRows.At(0))
	point := gfx.Point{X: hit.X + 25, Y: hit.Y + min(hit.Height/2, 12)}
	if target, ok := driver.HitTest(point.X, point.Y); !ok || target != renderedRows.At(0) {
		t.Fatalf("pointer does not hit fenced code: target=%v ok=%v hit=%+v", target, ok, hit)
	}
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("first code right click changed source/mode: %q mode=%v", state.session.Current().Text(), state.mode)
	}
	if !state.codeBlock.active || !state.renderedContext.open || state.renderedContext.target != codeInputID {
		t.Fatalf("first right click did not offer editable code menu: code=%v menu=%v target=%v",
			state.codeBlock.active, state.renderedContext.open, state.renderedContext.target)
	}
	for _, item := range driver.Snapshot().Hits {
		if item.ID == renderedContextItems.At(renderedContextPaste) {
			if item.Disabled {
				t.Fatal("editable code did not offer Paste")
			}
			return
		}
	}
	t.Fatal("editable code menu omitted Paste")
}

func TestFirstUneditableFencedCodeRightClickKeepsCopyBlock(t *testing.T) {
	state, driver := testDriver(t)
	const source = "```go\nbody\n"
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	hit := contextMenuHit(t, driver, renderedRows.At(0))
	point := gfx.Point{X: hit.X + 25, Y: hit.Y + min(hit.Height/2, 12)}
	if target, ok := driver.HitTest(point.X, point.Y); !ok || target != renderedRows.At(0) {
		t.Fatalf("pointer does not hit unclosed fence: target=%v ok=%v hit=%+v", target, ok, hit)
	}
	if err := driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode || state.codeBlock.active {
		t.Fatalf("unsafe fence right click changed source/mode or activated editor: %q mode=%v code=%v",
			state.session.Current().Text(), state.mode, state.codeBlock.active)
	}
	if !state.renderedContext.open {
		t.Fatal("unsafe fence lost the non-destructive Copy block menu")
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCopy))
	if got := driver.Clipboard(); got != "body" || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("visible Copy = %q, source=%q, mode=%v", got, state.session.Current().Text(), state.mode)
	}
}
