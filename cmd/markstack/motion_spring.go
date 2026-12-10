package main

import (
	"math"
	"time"

	"github.com/vivaui/viva/gfx"
)

type springSlot struct {
	current   float32
	from      float32
	target    float32
	startedAt time.Time
	duration  time.Duration
	seeded    bool
}

type uiMotionEngine struct {
	slots map[string]*springSlot
}

// step smoothly interpolates a scalar property toward target using a critically damped
// cubic ease-out curve at display refresh rate (120Hz via canvas.RequestFrame),
// consuming zero timers or CPU once settled.
func (m *uiMotionEngine) step(canvas *gfx.Canvas, key string, target float32, duration time.Duration) float32 {
	if canvas == nil || canvas.ReduceMotion() || duration <= 0 {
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
	now := time.Now()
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
	canvas.RequestFrame()
	return slot.current
}

// pulseAlpha returns an entrance alpha [startAlpha..1] triggered when open transitions to true.
func (m *uiMotionEngine) pulseAlpha(canvas *gfx.Canvas, key string, open bool, startAlpha float32, duration time.Duration) float32 {
	if !open {
		if m.slots != nil {
			delete(m.slots, key)
		}
		return 0
	}
	if canvas == nil || canvas.ReduceMotion() || duration <= 0 {
		return m.step(canvas, key, 1, 0)
	}
	if m.slots == nil {
		m.slots = make(map[string]*springSlot, 16)
	}
	if _, exists := m.slots[key]; !exists {
		m.slots[key] = &springSlot{
			current:   startAlpha,
			from:      startAlpha,
			target:    1,
			startedAt: time.Now(),
			duration:  duration,
			seeded:    true,
		}
	}
	return m.step(canvas, key, 1, duration)
}
