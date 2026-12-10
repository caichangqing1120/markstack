package main

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestEditorBlankChromeExitsSpecialEditorsWithoutTouchingSourceOrIME(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		target       gfx.ID
	}{
		{"table", "| A | B |\n| --- | --- |\n| one | two |\n", renderedTableCells.At(2)},
		{"code", "```go\nbody\n```\n", renderedRows.At(0)},
		{"technical", "```mermaid\ngraph TD\nA-->B\n```\n", renderedRows.At(0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(tc.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, tc.target)
			blank := gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, X: state.previewRect.X + 4, Y: state.previewRect.Y - 4}
			if state.table.active {
				state.onTableCellTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"})
			} else {
				state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "候选"})
			}
			state.onPointer(blank)
			if state.pendingCompositionFocus().IsZero() || state.session.Current().Text() != tc.source {
				t.Fatal("blank chrome discarded or committed IME")
			}
			if state.table.active {
				state.onTableCellTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
			} else {
				state.onCodeBlockTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
			}
			state.onPointer(blank)
			if state.table.active || state.codeBlock.active || state.selection.active || state.session.Current().Text() != tc.source {
				t.Fatalf("blank chrome kept editor or changed source: table=%v code=%v selection=%v", state.table.active, state.codeBlock.active, state.selection.active)
			}
			blank.ClickCount = 2
			state.onPointer(blank)
			if state.selection.active || state.rich.active || state.session.Current().Text() != tc.source {
				t.Fatal("blank double click selected distant text")
			}
		})
	}
}
