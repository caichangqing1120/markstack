package main

import (
	"math"
	"time"

	"github.com/vivaui/viva/gfx"
)

// previewWheelTau is the time constant of the wheel glide: the remaining
// distance shrinks to 1/e every tau, so a notch settles in about 150 ms.
const previewWheelTau = 45 * time.Millisecond

// previewWheel glides the rendered/read preview toward the position a notched
// mouse wheel asked for instead of jumping a whole notch in one frame.
// Touchpads and other precise devices already stream small deltas and keep
// scrolling immediately.
type previewWheel struct {
	enabled  bool // set by the desktop runtime; headless tests keep instant scrolling
	active   bool
	started  bool // the glide has taken its first frame step
	reduce   bool // last canvas reduced-motion preference
	target   float32
	position float64 // keep subpixel steps even when a long document has a large offset
	last     time.Duration
	document int
	mode     viewMode
}

// wheelGlides reports whether a wheel event over the preview should animate.
func (state *model) wheelGlides(event gfx.ScrollEvent) bool {
	wheel := &state.wheel
	if !wheel.enabled || wheel.reduce || event.Precise || event.Pages != 0 {
		return false
	}
	return state.mode == renderedMode || state.mode == readMode
}

// glidePreviewBy retargets the glide by delta, clamped to [minimum, maximum].
// Consecutive notches accumulate on the pending target so a fast spin travels
// the full distance.
func (state *model) glidePreviewBy(delta, minimum, maximum float32) {
	wheel := &state.wheel
	current := state.session.Current()
	documentID := 0
	if current != nil {
		documentID = current.ID
	}
	if !wheel.active || float32(wheel.position) != state.previewScroll || wheel.document != documentID || wheel.mode != state.mode {
		wheel.target = state.previewScroll
		wheel.position = float64(state.previewScroll)
		wheel.started = false
	}
	wheel.target = max(minimum, min(wheel.target+delta, maximum))
	wheel.document, wheel.mode = documentID, state.mode
	wheel.active = wheel.target != state.previewScroll
}

// stopPreviewGlide ends any glide in flight, leaving previewScroll where it is.
func (state *model) stopPreviewGlide() {
	state.wheel.active = false
}

// stepPreviewGlide advances the glide for this frame. It runs before the
// preview reads previewScroll, and gives up as soon as anything else moved
// the scroll (navigation, find, caret follow) or the document or mode changed.
func (state *model) stepPreviewGlide(canvas *gfx.Canvas) {
	wheel := &state.wheel
	wheel.reduce = canvas.ReduceMotion()
	if !wheel.active {
		return
	}
	current := state.session.Current()
	if current == nil || current.ID != wheel.document || state.mode != wheel.mode || state.previewScroll != float32(wheel.position) ||
		state.pendingAnchor >= 0 || state.anchor.active || state.historyReveal {
		wheel.active = false
		return
	}
	minimum, maximum := state.previewLimits(state.previewRect)
	wheel.target = max(minimum, min(wheel.target, maximum))
	if wheel.reduce || !canvas.HasClock() {
		state.finishPreviewGlide()
		return
	}
	now := canvas.Now()
	if !wheel.started {
		// The first frame after the notch moves by one nominal 60 Hz frame so
		// the response is visible immediately.
		wheel.started = true
		wheel.last = now - time.Second/60
	}
	elapsed := min(now-wheel.last, 50*time.Millisecond)
	wheel.last = now
	if elapsed <= 0 {
		canvas.RequestFrame()
		return
	}
	remaining := (float64(wheel.target) - wheel.position) * math.Exp(-float64(elapsed)/float64(previewWheelTau))
	wheel.position = float64(wheel.target) - remaining
	if math.Abs(remaining) < 0.5 || float32(wheel.position) == wheel.target {
		state.finishPreviewGlide()
		return
	}
	state.previewScroll = float32(wheel.position)
	canvas.RequestFrame()
}

func (state *model) finishPreviewGlide() {
	state.previewScroll = state.wheel.target
	state.wheel.active = false
}
