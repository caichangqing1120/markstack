package main

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestFormattingToolbarDetectsMidParagraphInlineState(t *testing.T) {
	state, driver := testDriver(t)
	state.newDocument()
	clickID(t, driver, editModeID)
	clickID(t, driver, sourceID)
	if err := driver.Type("prefix **boldword** tail"); err != nil {
		t.Fatal(err)
	}
	// Move left past " tail**" (7 runes) into "boldword"
	for range 8 {
		if err := driver.Key(gfx.KeyLeft, 0); err != nil {
			t.Fatal(err)
		}
	}
	_, active := state.cachedToolbarFormatState()
	if !active.bold || active.italic || active.inlineCode {
		t.Fatalf("expected bold active mid-paragraph, got %+v", active)
	}
	// Move left past "**boldword**" into "prefix "
	for range 11 {
		if err := driver.Key(gfx.KeyLeft, 0); err != nil {
			t.Fatal(err)
		}
	}
	_, active = state.cachedToolbarFormatState()
	if active.bold {
		t.Fatalf("expected bold cleared outside **boldword**, got %+v", active)
	}
}
