package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedContextHeadingLabelsMatchParagraphMenu(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Heading\n\nBody\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	openRenderedContextForTest(t, state, driver, richInputID)
	clickID(t, driver, renderedContextItems.At(renderedContextParagraph))

	menuLabels := state.menuCtrl().headingMenuItems(false)
	for index := 1; index <= 6; index++ {
		want := menuLabels[index].option.Label
		found := false
		for _, label := range driver.Snapshot().Labels {
			if label.Value == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("right-click heading %d should match the top paragraph menu label %q", index, want)
		}
	}
	if state.mode != renderedMode {
		t.Fatal("opening paragraph styles switched out of rendered mode")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
}
