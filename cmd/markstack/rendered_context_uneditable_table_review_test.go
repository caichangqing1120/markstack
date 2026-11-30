package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
)

func TestRenderedUneditableTableCellFirstRightClickOffersCopy(t *testing.T) {
	const source = "| A | B |\n| --- | --- |\n| [link](https://example.com) | plain |\n"
	block := markdownedit.Parse([]byte(source))[0]
	if len(block.Cells) < 3 || block.Cells[2].Editable {
		t.Fatal("fixture needs a visible but uneditable link cell")
	}
	state, driver := testDriver(t)
	state.session.Current().Replace(source)
	clickID(t, driver, renderedModeID)
	hit := contextMenuHit(t, driver, renderedTableCells.At(2))
	x, y := hit.X+hit.Width-4, hit.Y+hit.Height/2
	if target, ok := driver.HitTest(x, y); !ok || target != renderedTableCells.At(2) {
		t.Fatalf("fixture misses table cell: target=%v ok=%v hit=%+v", target, ok, hit)
	}
	if err := driver.ClickButton(x, y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("right click altered source or mode: %q, %v", state.session.Current().Text(), state.mode)
	}
	if !state.renderedContext.open {
		t.Fatalf("uneditable cell has no safe Copy menu: message=%q focused=%v", state.message, driver.Snapshot().Focused)
	}
	copyAvailable := false
	for _, item := range driver.Snapshot().Hits {
		if item.ID == renderedContextItems.At(renderedContextCopy) && !item.Disabled {
			copyAvailable = true
			break
		}
	}
	if !copyAvailable {
		t.Fatal("uneditable cell context omitted enabled Copy")
	}
	clickID(t, driver, renderedContextItems.At(renderedContextCopy))
	if got := driver.Clipboard(); got != "link" || state.session.Current().Text() != source || state.mode != renderedMode {
		t.Fatalf("Copy yielded %q, source=%q mode=%v; want visible cell text only", got, state.session.Current().Text(), state.mode)
	}
	if err := driver.ClickButton(x, y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !state.renderedContext.open {
		t.Fatal("cannot check stale action without an open cell menu")
	}
	stale := state.renderedContext
	state.session.Current().Replace(source + "tail\n")
	result := state.performRenderedContextAction(stale, renderedContextCopy)
	if result.ClipboardText != "" || state.session.Current().Text() != source+"tail\n" || state.mode != renderedMode {
		t.Fatalf("stale cell Copy escaped identity check: clipboard=%q source=%q mode=%v", result.ClipboardText, state.session.Current().Text(), state.mode)
	}
}
