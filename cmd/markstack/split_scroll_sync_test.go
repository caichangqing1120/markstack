package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestSplitScrollSyncBidirectional(t *testing.T) {
	state, driver := testDriver(t)
	var b strings.Builder
	for i := 1; i <= 80; i++ {
		fmt.Fprintf(&b, "## Section %d\n\nParagraph content for section %d with enough text.\n\n", i, i)
	}
	state.session.Current().Replace(b.String())
	state.session.Current().Editor.MoveTo(0, false)
	clickID(t, driver, splitModeID)
	if state.mode != splitMode {
		t.Fatalf("expected splitMode, got %v", state.mode)
	}
	state.source.ScrollBy(0, -state.source.ScrollY())
	state.previewScroll = 0
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Scroll source down moderately via wheel event and confirm preview follows.
	pt := gfx.Point{X: state.sourceRect.X + 40, Y: state.sourceRect.Y + 40}
	res := state.onScroll(gfx.ScrollEvent{X: pt.X, Y: pt.Y, DeltaY: 300})
	if !res.Handled {
		t.Fatal("source scroll not handled")
	}
	if state.source.ScrollY() <= 0 || state.previewScroll <= 0 {
		t.Fatalf("expected bidirectional source->preview sync: sourceY=%v previewScroll=%v", state.source.ScrollY(), state.previewScroll)
	}

	// Scroll preview down further and confirm source advances.
	prevSourceY := state.source.ScrollY()
	ppt := gfx.Point{X: state.previewRect.X + 40, Y: state.previewRect.Y + 40}
	res2 := state.onScroll(gfx.ScrollEvent{X: ppt.X, Y: ppt.Y, DeltaY: 1200})
	if !res2.Handled {
		t.Fatal("preview scroll not handled")
	}
	if state.source.ScrollY() <= prevSourceY {
		t.Fatalf("expected preview->source sync to advance sourceY beyond %v, got %v", prevSourceY, state.source.ScrollY())
	}
}
