package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedBackspaceAfterStyledParagraphPreservesMarkup(t *testing.T) {
	const source = "**bold**\n\nTail\n"
	state, driver, filename, original := renderedSourceCollisionFixture(t, source, false, 1200)
	current := state.session.Current()
	_ = source
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if current.Text() != "**bold**Tail\r\n" || state.mode != renderedMode || !state.rich.active || state.rich.input.Caret() != 4 {
		t.Fatalf("styled merge %q", current.Text())
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)

	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll("**bold**\n\nXTail\n", "\n", "\r\n"); current.Text() != want || state.mode != renderedMode {
		t.Fatalf("safe follow-up typing failed: source=%q mode=%v", current.Text(), state.mode)
	}
}
