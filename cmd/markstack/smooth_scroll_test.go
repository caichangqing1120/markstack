package main

import (
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func smoothScrollFixture(t *testing.T) (*model, func(gfx.ScrollEvent), func(time.Duration)) {
	t.Helper()
	state, driver := testDriver(t)
	state.session.Current().Replace(strings.Repeat("Paragraph line for wheel glide.\n\n", 400))
	clickID(t, driver, readModeID)
	state.viewport.Enabled = true
	scroll := func(event gfx.ScrollEvent) {
		t.Helper()
		event.X, event.Y = state.previewRect.X+40, state.previewRect.Y+80
		if err := driver.Scroll(event); err != nil {
			t.Fatal(err)
		}
	}
	advance := func(duration time.Duration) {
		t.Helper()
		if err := driver.Advance(duration); err != nil {
			t.Fatal(err)
		}
	}
	return state, scroll, advance
}

func TestWheelNotchGlidesToTarget(t *testing.T) {
	state, scroll, advance := smoothScrollFixture(t)
	scroll(gfx.ScrollEvent{DeltaY: 120})
	if state.previewScroll <= 0 || state.previewScroll >= 120 {
		t.Fatalf("first frame after a notch should move part of the way, got %v", state.previewScroll)
	}
	advance(40 * time.Millisecond)
	mid := state.previewScroll
	if mid <= 0 || mid >= 120 {
		t.Fatalf("glide should be in flight at 40ms, got %v", mid)
	}
	advance(400 * time.Millisecond)
	if state.previewScroll != 120 || state.viewport.Active {
		t.Fatalf("glide should settle exactly on the target: scroll=%v active=%v", state.previewScroll, state.viewport.Active)
	}
}

func TestWheelNotchesAccumulateWhileGliding(t *testing.T) {
	state, scroll, advance := smoothScrollFixture(t)
	for range 3 {
		scroll(gfx.ScrollEvent{DeltaY: 48})
	}
	advance(500 * time.Millisecond)
	if state.previewScroll != 144 {
		t.Fatalf("three notches should travel their full distance, got %v", state.previewScroll)
	}
	scroll(gfx.ScrollEvent{DeltaY: -48})
	advance(500 * time.Millisecond)
	if state.previewScroll != 96 {
		t.Fatalf("reversing should glide back, got %v", state.previewScroll)
	}
}

func TestPreciseScrollStaysImmediate(t *testing.T) {
	state, scroll, _ := smoothScrollFixture(t)
	scroll(gfx.ScrollEvent{DeltaY: 30, Precise: true})
	if state.previewScroll != 30 || state.viewport.Active {
		t.Fatalf("touchpad scroll should apply immediately: scroll=%v active=%v", state.previewScroll, state.viewport.Active)
	}
}

func TestWheelGlideClampsAtDocumentEnd(t *testing.T) {
	state, scroll, advance := smoothScrollFixture(t)
	_, maximum := state.preview.scrollLimits(state.mode == renderedMode && state.preferences.TypewriterMode, state.previewRect)
	scroll(gfx.ScrollEvent{DeltaY: maximum + 5000})
	advance(time.Second)
	if state.previewScroll != maximum {
		t.Fatalf("glide should stop at the end: got %v want %v", state.previewScroll, maximum)
	}
}

func TestWheelGlideYieldsToOtherScrollChanges(t *testing.T) {
	state, scroll, advance := smoothScrollFixture(t)
	scroll(gfx.ScrollEvent{DeltaY: 600})
	state.previewScroll = 10 // navigation, find, or caret follow moved the view
	advance(500 * time.Millisecond)
	if state.previewScroll != 10 || state.viewport.Active {
		t.Fatalf("glide should abandon a scroll it no longer owns: scroll=%v active=%v", state.previewScroll, state.viewport.Active)
	}
}

func TestWheelGlideHonorsReducedMotion(t *testing.T) {
	state, scroll, _ := smoothScrollFixture(t)
	state.viewport.Reduce = true
	scroll(gfx.ScrollEvent{DeltaY: 120})
	if state.previewScroll != 120 || state.viewport.Active {
		t.Fatalf("reduced motion should keep instant scrolling: scroll=%v active=%v", state.previewScroll, state.viewport.Active)
	}
}

func TestWheelGlideRestoresEditorAfterScrollingBack(t *testing.T) {
	state, driver := testDriver(t)
	state.viewport.Enabled = true
	state.session.Current().Replace("Plain prose.\n\n" + strings.Repeat("More text.\n\n", 60))
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	for _, delta := range []float32{48, -48} {
		for range 2 {
			if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: delta}); err != nil {
				t.Fatal(err)
			}
			if err := driver.Advance(30 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
		}
		if err := driver.Advance(time.Second); err != nil {
			t.Fatal(err)
		}
		if delta > 0 && state.rich.rect.Width != 0 {
			t.Fatal("editor did not leave the viewport")
		}
	}
	if err := driver.Type("X"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(state.session.Current().Text(), "Plain prose.X\n") {
		t.Fatal("glide lost the original insertion point")
	}
}

func TestWheelGlideStopsOnEditorInputAndModeChange(t *testing.T) {
	for _, action := range []string{"typing", "source", "arrow", "switch tab"} {
		t.Run(action, func(t *testing.T) {
			state, driver := testDriver(t)
			state.viewport.Enabled = true
			state.session.Current().Replace(strings.Repeat("这是一段中文长文，测试边滚动边输入。", 90))
			if action == "switch tab" {
				state.session.NewPlainText().Replace("Other")
				state.session.Active = 0
			}
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if err := driver.Scroll(gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 96}); err != nil {
				t.Fatal(err)
			}
			if !state.viewport.Active {
				t.Fatal("expected an active wheel glide")
			}
			switch action {
			case "typing":
				if err := driver.Type("X"); err != nil {
					t.Fatal(err)
				}
			case "arrow":
				if err := driver.Key(gfx.KeyRight, 0); err != nil {
					t.Fatal(err)
				}
			case "source":
				state.cmdReg().setViewMode(editMode)
				if err := driver.Paint(); err != nil {
					t.Fatal(err)
				}
				state.cmdReg().setViewMode(renderedMode)
			case "switch tab":
				clickID(t, driver, tabRows.At(1))
			}
			if state.viewport.Active {
				t.Fatal("prior glide is still active")
			}
			scroll := state.previewScroll
			if err := driver.Advance(time.Second); err != nil || state.previewScroll != scroll {
				t.Fatalf("glide resumed: scroll %v -> %v, err=%v", scroll, state.previewScroll, err)
			}
		})
	}
}

func TestWheelGlideSettlesAtLargeOffsets(t *testing.T) {
	state := newModel()
	state.mode = readMode
	state.preview.height = 3_000_000
	state.previewScroll = 2_200_000
	state.viewport.GlideBy(48, 0, state.preview.height, state.previewScroll, 0, state.mode)
	var canvas gfx.Canvas
	var now time.Duration
	canvas.SetClock(func() time.Duration { return now })
	for range 144 {
		now += time.Second / 144
		canvas.BeginFrame()
		result := state.viewport.Step(now, canvas.HasClock(), canvas.ReduceMotion(), 0, state.mode, state.previewScroll, 0, state.preview.height, false)
		if result.Apply {
			state.previewScroll = result.Scroll
		}
		canvas.EndFrame()
	}
	if state.viewport.Active || canvas.Animating() || state.previewScroll != 2_200_048 {
		t.Fatalf("glide did not settle at 144Hz: offset=%v active=%v", state.previewScroll, state.viewport.Active)
	}
}

func TestDetachedWindowGetsFreshWheelState(t *testing.T) {
	parent := newModel()
	t.Cleanup(parent.shutdownBackground)
	parent.viewport.Enabled = true
	parent.viewport.Active = true
	parent.viewport.Target = 100
	child := newDetachedWindowModel(parent)
	t.Cleanup(child.shutdownBackground)
	if !child.viewport.WheelGlides(false, 0, child.mode) || child.viewport.Active {
		t.Fatalf("unexpected detached wheel: %+v", child.viewport)
	}
}
