package main

import (
	"fmt"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"path/filepath"
	"strings"
	"testing"
)

// Includes the native input callback, source synchronization, projection and
// headless painting. Resetting with Backspace is outside the timed interval.
func BenchmarkMEUIInput(b *testing.B) {
	for _, size := range []int{100 << 10, 1 << 20} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			input := "First paragraph 中文.\n\n"
			unit := "An untouched paragraph.\n\n"
			input += strings.Repeat(unit, (size-len(input))/len(unit))
			input += strings.Repeat("\n", size-len(input))
			state, driver := meBenchmarkDriver(b, input)
			b.ReportMetric(float64(len(input)), "source-B")
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if err := driver.Type("x"); err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
					b.Fatal(err)
				}
				if state.session.Current().Text() != input {
					b.Fatal("input reset changed source")
				}
				b.StartTimer()
			}
		})
	}
}
func BenchmarkMEUIPaste10000Lines(b *testing.B) {
	const input = "before\n\nTail\n"
	state, driver := meBenchmarkDriver(b, input)
	state.rich.input.MoveTo(3, false)
	driver.SetClipboard(strings.Repeat("A paragraph\n\n", 5000))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		if strings.Count(state.session.Current().Text(), "A paragraph") != 5000 {
			b.Fatal("paste incomplete")
		}
		if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
			b.Fatal(err)
		}
		if state.session.Current().Text() != input {
			b.Fatal("paste Undo lost source")
		}
		b.StartTimer()
	}
}
func meBenchmarkDriver(b *testing.B, input string) (*model, *app.Driver) {
	b.Helper()
	dir := b.TempDir()
	for _, key := range []string{"SETTINGS", "RECOVERY", "SESSION", "RECENT"} {
		b.Setenv("MARKSTACK_"+key+"_PATH", filepath.Join(dir, key+".json"))
	}
	state := newModel()
	state.session.Current().Replace(input)
	state.mode = renderedMode
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(driver.Close)
	if err := driver.Resize(740, 520); err != nil {
		b.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID == renderedRows.At(0) {
			if err := driver.Click(hit.Bounds.X+10, hit.Bounds.Y+10); err != nil {
				b.Fatal(err)
			}
			break
		}
	}
	if !state.rich.active {
		b.Fatal("first paragraph not active")
	}
	state.rich.input.MoveTo(3, false)
	return state, driver
}
