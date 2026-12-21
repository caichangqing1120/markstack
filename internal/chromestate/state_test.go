package chromestate

import (
	"testing"
	"time"
)

func TestH93ChromeState(t *testing.T) {
	t.Run("mode-lock-memory", func(t *testing.T) {
		var state State[string, string]
		if _, ok := state.RestoreModeBeforeLock(); ok {
			t.Fatal("zero state restored a mode")
		}
		state.RememberModeBeforeLock(ViewRendered)
		if mode, ok := state.RestoreModeBeforeLock(); !ok || mode != ViewRendered {
			t.Fatalf("restore = %q, %v", mode, ok)
		}
		state.RememberSourceReturn("doc1", ViewSplit)
		if mode, ok := state.SourceReturnMode("doc1"); !ok || mode != ViewSplit {
			t.Fatalf("source return = %q, %v", mode, ok)
		}
		state.KeepSourceReturn([]any{"doc2"})
		if _, ok := state.SourceReturnMode("doc1"); ok {
			t.Fatal("closed document retained")
		}
		state.RememberSourceReturn("doc2", ViewRead)
		state.ForgetSourceReturn("doc2")
		if _, ok := state.SourceReturnMode("doc2"); ok {
			t.Fatal("forget failed")
		}
	})

	t.Run("wheel-zoom-throttle", func(t *testing.T) {
		var state State[string, string]
		now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
		clock := func() time.Time { return now }
		// Below threshold accumulates, then reaches 36px.
		if step := state.StepZoomWheel(false, -20, true, false, clock); step != 0 {
			t.Fatalf("step=%d, want 0", step)
		}
		now = now.Add(10 * time.Millisecond)
		if step := state.StepZoomWheel(false, -20, true, false, clock); step != 1 {
			t.Fatalf("step=%d, want 1", step)
		}
		// 120ms cooldown.
		now = now.Add(50 * time.Millisecond)
		if step := state.StepZoomWheel(false, -40, true, false, clock); step != 0 {
			t.Fatalf("cooldown step=%d, want 0", step)
		}
		now = now.Add(80 * time.Millisecond)
		if step := state.StepZoomWheel(false, -40, true, false, clock); step != 1 {
			t.Fatalf("after cooldown step=%d, want 1", step)
		}
		// Reversal resets accumulated delta.
		now = now.Add(500 * time.Millisecond)
		if step := state.StepZoomWheel(false, 30, true, false, clock); step != 0 {
			t.Fatalf("reverse below threshold step=%d, want 0", step)
		}
		now = now.Add(10 * time.Millisecond)
		if step := state.StepZoomWheel(false, -20, true, false, clock); step != 0 {
			t.Fatalf("reversal did not reset delta: step=%d", step)
		}
		// >250ms inactivity resets delta.
		now = now.Add(300 * time.Millisecond)
		if step := state.StepZoomWheel(false, -20, true, false, clock); step != 0 {
			t.Fatalf("stale accumulation step=%d", step)
		}
		// Non-precise notches step immediately; positive delta zooms out (-1).
		if step := state.StepZoomWheel(false, 10, false, false, clock); step != -1 {
			t.Fatalf("notch step=%d, want -1", step)
		}
		// Blocked composition clears accumulation.
		state.FontWheelDelta = 50
		if step := state.StepZoomWheel(false, -50, true, true, clock); step != 0 || state.FontWheelDelta != 0 {
			t.Fatalf("blocked step=%d delta=%v", step, state.FontWheelDelta)
		}
		// Switching zoom target resets accumulation.
		if step := state.StepZoomWheel(true, -20, true, false, clock); step != 0 {
			t.Fatalf("target switch step=%d", step)
		}
		if !state.FontWheelUI || state.FontWheelDelta != -20 {
			t.Fatalf("target switch state=%+v", state)
		}
	})

	t.Run("command-frequency-ordering", func(t *testing.T) {
		var state State[string, string]
		state.NoteCommand("b")
		state.NoteCommand("b")
		state.NoteCommand("a")
		state.NoteCommand("a")
		state.NoteCommand("a")
		state.NoteCommand("c")
		order := state.OrderFrequent([]string{"a", "b", "c"})
		if len(order) != 2 || order[0] != "a" || order[1] != "b" {
			t.Fatalf("order = %v", order)
		}
		if state.Uses("c") != 1 {
			t.Fatalf("uses(c)=%d", state.Uses("c"))
		}
	})

	t.Run("reading-selection-text", func(t *testing.T) {
		var reading ReadingSelection
		if reading.Valid(true, true, 1, "x") {
			t.Fatal("zero reading selection valid")
		}
		reading.Source, reading.DocumentID = "hello", 7
		if !reading.Valid(true, true, 7, "hello") || reading.Valid(false, true, 7, "hello") {
			t.Fatal("validity mismatch")
		}
		reading.Selection.Select(TextPoint{Surface: 0, Offset: 1}, TextPoint{Surface: 1, Offset: 3})
		got := reading.Selection.Text(2, "\n", func(surface int, part TextRange) string {
			texts := []string{"hello", "world"}
			start, end := part.Range([]byte(texts[surface]))
			return texts[surface][start:end]
		})
		if got != "ello\nwor" {
			t.Fatalf("selected text = %q", got)
		}
		reading.Selection.SelectAll(3, func(surface int) int { return []int{0, 2, 3}[surface] })
		if reading.Selection.Anchor != (TextPoint{Surface: 1}) || reading.Selection.Focus != (TextPoint{Surface: 2, Offset: 3}) {
			t.Fatalf("select all = %+v", reading.Selection)
		}
		reading.Selection.Clear()
		if !reading.Selection.Empty() {
			t.Fatal("clear failed")
		}
		reading.Reset()
		if reading.Source != "" || reading.DocumentID != 0 {
			t.Fatal("reset failed")
		}
	})
}
