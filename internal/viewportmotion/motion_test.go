package viewportmotion

import (
	"testing"
	"time"
)

func TestH96ViewportMotion(t *testing.T) {
	t.Run("tau-45ms-exponential-glide", func(t *testing.T) {
		var c Controller
		c.Enabled = true
		c.GlideBy(100, 0, 1000, 0, 7, "rendered")
		if !c.Active || c.Target != 100 {
			t.Fatalf("glide state = %+v", c)
		}
		// First frame moves one nominal 60Hz frame.
		res := c.Step(16*time.Millisecond, true, false, 7, "rendered", 0, 0, 1000, false)
		if !res.Apply || res.Scroll <= 0 || res.Scroll >= 100 || !res.RequestFrame {
			t.Fatalf("first frame = %+v", res)
		}
		// Advance exactly one tau: remaining should shrink by 1/e.
		var c2 Controller
		c2.Enabled = true
		c2.GlideBy(100, 0, 1000, 0, 7, "rendered")
		c2.Step(16*time.Millisecond, true, false, 7, "rendered", 0, 0, 1000, false)
		pos := c2.Position
		// Step 45ms later: remaining decays by e^-1 from prior remaining.
		res2 := c2.Step(16*time.Millisecond+45*time.Millisecond, true, false, 7, "rendered", float32(pos), 0, 1000, false)
		if !res2.Apply {
			t.Fatal("step did not apply")
		}
		if c2.Active {
			remaining := 100 - c2.Position
			if remaining < 20 || remaining > 60 {
				t.Fatalf("remaining after tau = %v, expected ~e^-1 decay", remaining)
			}
		}
		// Long time settles exactly at target.
		for i := 0; i < 40 && c2.Active; i++ {
			res2 = c2.Step(16*time.Millisecond+45*time.Millisecond+time.Duration(i+1)*30*time.Millisecond, true, false, 7, "rendered", float32(c2.Position), 0, 1000, false)
		}
		if c2.Active || res2.Scroll != 100 {
			t.Fatalf("glide did not settle: active=%v scroll=%v", c2.Active, res2.Scroll)
		}
	})

	t.Run("reduced-motion-jumps-directly", func(t *testing.T) {
		var c Controller
		c.Enabled = true
		c.GlideBy(120, 0, 500, 0, 1, "read")
		res := c.Step(0, true, true, 1, "read", 0, 0, 500, false)
		if !res.Apply || res.Scroll != 120 || c.Active || res.RequestFrame {
			t.Fatalf("reduced motion result = %+v active=%v", res, c.Active)
		}
	})

	t.Run("blocked-and-mode-change-abandon", func(t *testing.T) {
		var c Controller
		c.Enabled = true
		c.GlideBy(120, 0, 500, 0, 1, "read")
		res := c.Step(0, true, false, 1, "read", 0, 0, 500, true)
		if c.Active || res.Apply {
			t.Fatalf("blocked glide should abandon: %+v", res)
		}
		c.GlideBy(120, 0, 500, 0, 1, "read")
		if c.WheelGlides(false, 0, "read") != true || c.WheelGlides(true, 0, "read") || c.WheelGlides(false, 1, "read") || c.WheelGlides(false, 0, "edit") {
			t.Fatal("WheelGlides mismatch")
		}
	})

	t.Run("scroll-motion-and-spring-engine", func(t *testing.T) {
		var motion Motion
		var frames int
		value := motion.Step(0, func(time.Duration) { frames++ }, 0, 100)
		if value != 0 || frames != 1 || !motion.Active {
			t.Fatalf("first motion frame = %v frames=%d active=%v", value, frames, motion.Active)
		}
		if got := motion.Step(200*time.Millisecond, func(time.Duration) { frames++ }, 0, 100); got != 100 || motion.Active {
			t.Fatalf("motion did not settle: %v active=%v", got, motion.Active)
		}
		var engine MotionEngine
		base := time.Unix(0, 0)
		if got := engine.Step(base, false, nil, "k", 10, 100*time.Millisecond); got != 10 {
			t.Fatalf("seed = %v", got)
		}
		engine.Step(base.Add(10*time.Millisecond), false, nil, "k", 20, 100*time.Millisecond)
		got := engine.Step(base.Add(60*time.Millisecond), false, func() {}, "k", 20, 100*time.Millisecond)
		if got <= 10 || got >= 20 {
			t.Fatalf("eased value = %v", got)
		}
		if got := engine.Step(base.Add(200*time.Millisecond), true, nil, "k", 30, 100*time.Millisecond); got != 30 {
			t.Fatalf("reduced motion = %v", got)
		}
	})
}
