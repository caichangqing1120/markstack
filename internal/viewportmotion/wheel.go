package viewportmotion

import (
	"math"
	"time"
)

// Tau is the time constant of the wheel glide: the remaining distance shrinks
// to 1/e every Tau, so a notch settles in about 150 ms.
const Tau = 45 * time.Millisecond

// Controller holds preview wheel glide state, pending anchors, source anchor
// motion and the shared spring motion engine.
type Controller struct {
	Enabled  bool
	Active   bool
	Started  bool
	Reduce   bool
	Target   float32
	Position float64
	Last     time.Duration
	Document int
	Mode     string

	PendingAnchor       int
	SourceAnchor        Motion
	PendingSourceAnchor int
	Motion              MotionEngine
}

// StepResult reports the outcome of one glide frame.
type StepResult struct {
	Scroll       float32
	Apply        bool
	RequestFrame bool
}

// WheelGlides reports whether a wheel event over the preview should animate.
func (c *Controller) WheelGlides(precise bool, pages float32, mode string) bool {
	if !c.Enabled || c.Reduce || precise || pages != 0 {
		return false
	}
	return mode == "rendered" || mode == "read"
}

// GlideBy retargets the glide by delta, clamped to [minimum, maximum].
func (c *Controller) GlideBy(delta, minimum, maximum, current float32, documentID int, mode string) {
	if !c.Active || float32(c.Position) != current || c.Document != documentID || c.Mode != mode {
		c.Target = current
		c.Position = float64(current)
		c.Started = false
	}
	c.Target = max(minimum, min(c.Target+delta, maximum))
	c.Document, c.Mode = documentID, mode
	c.Active = c.Target != current
}

// Stop ends any glide in flight, leaving the scroll position where it is.
func (c *Controller) Stop() { c.Active = false }

// Finish snaps to the target and ends the glide.
func (c *Controller) Finish() float32 {
	c.Active = false
	return c.Target
}

// Step advances the glide for one frame. now and hasClock come from the
// canvas clock; reduce applies the reduced-motion preference; blocked abandons
// the glide when navigation, find, caret follow or another anchor took over.
func (c *Controller) Step(now time.Duration, hasClock, reduce bool, documentID int, mode string, current, minimum, maximum float32, blocked bool) StepResult {
	c.Reduce = reduce
	if !c.Active {
		return StepResult{}
	}
	if documentID != c.Document || mode != c.Mode || current != float32(c.Position) || blocked {
		c.Active = false
		return StepResult{}
	}
	c.Target = max(minimum, min(c.Target, maximum))
	if c.Reduce || !hasClock {
		c.Active = false
		return StepResult{Scroll: c.Target, Apply: true}
	}
	if !c.Started {
		c.Started = true
		c.Last = now - time.Second/60
	}
	elapsed := now - c.Last
	if elapsed > 50*time.Millisecond {
		elapsed = 50 * time.Millisecond
	}
	c.Last = now
	if elapsed <= 0 {
		return StepResult{RequestFrame: true}
	}
	remaining := (float64(c.Target) - c.Position) * math.Exp(-float64(elapsed)/float64(Tau))
	c.Position = float64(c.Target) - remaining
	if math.Abs(remaining) < 0.5 || float32(c.Position) == c.Target {
		c.Active = false
		return StepResult{Scroll: c.Target, Apply: true}
	}
	return StepResult{Scroll: float32(c.Position), Apply: true, RequestFrame: true}
}

// ZoomOffset keeps the same bitmap point beneath the pointer on one axis.
// Both origins are in viewport coordinates. Never pan beyond an image edge.
func ZoomOffset(pointer, viewport, origin, extent, ratio float32) float32 {
	size := extent * ratio
	limit := max(0, (size-viewport)/2)
	anchor := min(max(pointer, origin), origin+extent)
	return min(limit, max(-limit, anchor-(anchor-origin)*ratio-(viewport-size)/2))
}
