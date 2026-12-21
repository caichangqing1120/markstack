package viewportmotion

import (
	"math"
	"time"
)

type springSlot struct {
	current   float32
	from      float32
	target    float32
	startedAt time.Time
	duration  time.Duration
	seeded    bool
}

// MotionEngine smoothly interpolates scalar properties with a critically
// damped cubic ease-out at display refresh rate.
type MotionEngine struct {
	slots map[string]*springSlot
}

// Seed initializes a slot at current with target for deterministic tests.
func (m *MotionEngine) Seed(key string, current, target float32) {
	if m.slots == nil {
		m.slots = make(map[string]*springSlot, 16)
	}
	m.slots[key] = &springSlot{current: current, from: current, target: target, seeded: true}
}

// Step interpolates key toward target over duration.
func (m *MotionEngine) Step(now time.Time, reduce bool, requestFrame func(), key string, target float32, duration time.Duration) float32 {
	if reduce || duration <= 0 {
		if m.slots != nil {
			if slot, ok := m.slots[key]; ok {
				slot.current, slot.from, slot.target, slot.seeded = target, target, target, true
			}
		}
		return target
	}
	if m.slots == nil {
		m.slots = make(map[string]*springSlot, 16)
	}
	slot, ok := m.slots[key]
	if !ok {
		slot = &springSlot{current: target, from: target, target: target, seeded: true}
		m.slots[key] = slot
		return target
	}
	if math.Abs(float64(slot.target-target)) > 0.001 {
		slot.from = slot.current
		slot.target = target
		slot.startedAt = now
		slot.duration = duration
	}
	if math.Abs(float64(slot.current-target)) <= 0.002 {
		slot.current = target
		return target
	}
	elapsed := now.Sub(slot.startedAt)
	if elapsed >= slot.duration || slot.duration <= 0 {
		slot.current = target
		return target
	}
	t := float32(elapsed) / float32(slot.duration)
	inv := 1 - t
	eased := 1 - inv*inv*inv
	slot.current = slot.from + (slot.target-slot.from)*eased
	if requestFrame != nil {
		requestFrame()
	}
	return slot.current
}

// PulseAlpha returns an entrance alpha [startAlpha..1] triggered when open
// transitions to true.
func (m *MotionEngine) PulseAlpha(now time.Time, reduce bool, requestFrame func(), key string, open bool, startAlpha float32, duration time.Duration) float32 {
	if !open {
		if m.slots != nil {
			delete(m.slots, key)
		}
		return 0
	}
	if reduce || duration <= 0 {
		return m.Step(now, reduce, requestFrame, key, 1, 0)
	}
	if m.slots == nil {
		m.slots = make(map[string]*springSlot, 16)
	}
	if _, exists := m.slots[key]; !exists {
		m.slots[key] = &springSlot{
			current:   startAlpha,
			from:      startAlpha,
			target:    1,
			startedAt: now,
			duration:  duration,
			seeded:    true,
		}
	}
	return m.Step(now, reduce, requestFrame, key, 1, duration)
}

// Motion is a cubic ease-out scroll motion used for caret and link reveals.
type Motion struct {
	Start  time.Duration
	From   float32
	Target float32
	Active bool
}

// Step advances the motion for one frame using the canvas clock.
func (m *Motion) Step(now time.Duration, requestFrameIn func(time.Duration), current, target float32) float32 {
	if !m.Active || m.Target != target {
		m.Start, m.From, m.Target = now, current, target
		m.Active = true
	}
	progress := min(1, float32(now-m.Start)/float32(160*time.Millisecond))
	if progress >= 1 || max(target-current, current-target) < 0.5 {
		m.Active = false
		return target
	}
	if requestFrameIn != nil {
		requestFrameIn(time.Second / 60)
	}
	remaining := 1 - progress
	return target + (m.From-target)*remaining*remaining*remaining
}
