package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestRenderedBackspaceAfterStyledParagraphRefusesWithHint(t *testing.T) {
	const source = "**bold**\n\nTail\n"
	state, driver, filename, original := renderedSourceCollisionFixture(t, source, false, 1200)
	current := state.session.Current()
	clickID(t, driver, renderedRows.At(1))
	state.rich.input.MoveTo(0, false)
	if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	if current.Text() != strings.ReplaceAll(source, "\n", "\r\n") || current.Dirty() || current.Editor.CanUndo() || state.mode != renderedMode || !state.rich.active || state.rich.input.Caret() != 0 || driver.Snapshot().Focused != richInputID || !strings.Contains(state.message, "源码") {
		t.Fatalf("styled predecessor Backspace lost refusal: source=%q mode=%v focus=%v message=%q", current.Text(), state.mode, driver.Snapshot().Focused, state.message)
	}
	expectRenderedCollisionSave(t, state, driver, filename, original)
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll("**bold**\n\nXTail\n", "\n", "\r\n"); current.Text() != want || state.mode != renderedMode {
		t.Fatalf("safe follow-up typing failed: source=%q mode=%v", current.Text(), state.mode)
	}
}
